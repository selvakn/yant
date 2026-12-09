package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"regexp"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/selvakn/yant/internal/auth"
	"github.com/selvakn/yant/internal/models"
	"github.com/selvakn/yant/internal/storage"
)

// RegisterAPIRoutes mounts the bearer-token JSON API at /api/v1.
// It must be registered outside the session-protected group: the API
// authenticates exclusively with personal access tokens.
func (h *Handler) RegisterAPIRoutes(r chi.Router) {
	r.Route("/api/v1", func(r chi.Router) {
		r.Use(auth.RequireToken(h.authenticateToken, func(id int64) { models.TouchAPIToken(h.db, id) }))
		r.Get("/me", h.APIMeGET)
		r.Get("/notes", h.APINotesListGET)
		r.Post("/notes", h.APINoteCreatePOST)
		r.Get("/notes/{slug}", h.APINoteGET)
		r.Put("/notes/{slug}", h.APINoteUpdatePUT)
		r.Get("/search", h.APISearchGET)
		r.Get("/tags", h.APITagsGET)
		h.registerAPIDrawingRoutes(r)
	})
}

func (h *Handler) authenticateToken(secret string) (auth.APIIdentity, error) {
	tok, username, err := models.AuthenticateAPIToken(h.db, secret)
	if err != nil {
		return auth.APIIdentity{}, err
	}
	return auth.APIIdentity{UserID: tok.UserID, Username: username, TokenID: tok.ID}, nil
}

// APIMeGET returns the token owner's username — a cheap credentials check.
func (h *Handler) APIMeGET(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"username": auth.APIUser(r).Username})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeAPIError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

// maxAPIJSONBody bounds note request bodies. JSON may escape every byte of
// markdown as \uXXXX (6 bytes), so allow 6x the 5 MB note limit plus room for
// the title and envelope; the decoded body is then checked against the note limit.
const maxAPIJSONBody = maxNoteSizeBytes*6 + 64*1024

type apiNoteSummary struct {
	Slug      string    `json:"slug"`
	Title     string    `json:"title"`
	Tags      []string  `json:"tags"`
	Archived  bool      `json:"archived"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	URL       string    `json:"url"`
}

type apiDrawing struct {
	DrawingID   string    `json:"drawing_id"`
	DisplayName string    `json:"display_name"`
	ToolType    string    `json:"tool_type"`
	Marker      string    `json:"marker"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type apiNote struct {
	apiNoteSummary
	Body     string       `json:"body"`
	Drawings []apiDrawing `json:"drawings"`
}

func noteSummaryJSON(n *models.Note) apiNoteSummary {
	tags := n.Tags
	if tags == nil {
		tags = []string{}
	}
	return apiNoteSummary{
		Slug: n.Slug, Title: n.Title, Tags: tags, Archived: n.Archived,
		CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt, URL: "/notes/" + n.Slug,
	}
}

func drawingJSON(d models.NoteDrawing) apiDrawing {
	return apiDrawing{
		DrawingID: d.DrawingID, DisplayName: d.DisplayName, ToolType: d.ToolType,
		Marker: "![[draw:" + d.DrawingID + "]]", CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
	}
}

// fullNoteJSON loads the note's body and drawings from disk/DB.
func (h *Handler) fullNoteJSON(userID int64, n *models.Note) (apiNote, error) {
	body, err := storage.ReadNote(h.notesDir, userID, n.Slug)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return apiNote{}, err
	}
	h.migrateLegacyDrawingIfNeeded(userID, n.ID, n.Slug)
	ds, err := models.ListDrawings(h.db, n.ID)
	if err != nil {
		return apiNote{}, err
	}
	out := apiNote{apiNoteSummary: noteSummaryJSON(n), Body: body, Drawings: make([]apiDrawing, 0, len(ds))}
	for _, d := range ds {
		out.Drawings = append(out.Drawings, drawingJSON(d))
	}
	return out, nil
}

func (h *Handler) writeFullNote(w http.ResponseWriter, status int, userID int64, n *models.Note) {
	out, err := h.fullNoteJSON(userID, n)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal", "failed to load note")
		return
	}
	writeJSON(w, status, out)
}

// decodeJSONBody decodes a bounded JSON body. It writes the error response and
// returns false on failure.
func decodeJSONBody(w http.ResponseWriter, r *http.Request, v any) bool {
	data, ok := readLimited(w, r, maxAPIJSONBody)
	if !ok {
		return false
	}
	if err := json.Unmarshal(data, v); err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "request body must be valid JSON")
		return false
	}
	return true
}

// APINotesListGET lists the user's active notes, optionally filtered by ?tag=.
func (h *Handler) APINotesListGET(w http.ResponseWriter, r *http.Request) {
	id := auth.APIUser(r)
	notes, err := models.ListNotes(h.db, id.UserID, r.URL.Query().Get("tag"), false)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal", "failed to list notes")
		return
	}
	out := make([]apiNoteSummary, 0, len(notes))
	for _, n := range notes {
		out = append(out, noteSummaryJSON(n))
	}
	writeJSON(w, http.StatusOK, map[string]any{"notes": out})
}

// APINoteGET returns a note with its raw markdown body and drawings.
func (h *Handler) APINoteGET(w http.ResponseWriter, r *http.Request) {
	id := auth.APIUser(r)
	n, err := models.GetNote(h.db, id.UserID, chi.URLParam(r, "slug"))
	if err != nil || n == nil {
		writeAPIError(w, http.StatusNotFound, "not_found", "note not found")
		return
	}
	h.writeFullNote(w, http.StatusOK, id.UserID, n)
}

type apiNoteInput struct {
	Title *string `json:"title"`
	Body  *string `json:"body"`
}

func tooLarge(body string) bool { return len(body) > maxNoteSizeBytes }

// APINoteCreatePOST creates a note from {title, body}.
func (h *Handler) APINoteCreatePOST(w http.ResponseWriter, r *http.Request) {
	id := auth.APIUser(r)
	var in apiNoteInput
	if !decodeJSONBody(w, r, &in) {
		return
	}
	title, body := "", ""
	if in.Title != nil {
		title = *in.Title
	}
	if in.Body != nil {
		body = *in.Body
	}
	if title == "" {
		title = "Untitled Note"
	}
	if tooLarge(body) {
		writeAPIError(w, http.StatusRequestEntityTooLarge, "note_too_large", "note content exceeds 5 MB")
		return
	}

	slug, err := models.GenerateSlug(h.db, id.UserID, title)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal", "failed to generate slug")
		return
	}
	isAdmin := models.IsUserAdmin(h.db, id.UserID)
	n, err := models.CreateNote(h.db, id.UserID, title, slug, int64(len(body)), isAdmin)
	if errors.Is(err, models.ErrNoteLimitReached) {
		writeAPIError(w, http.StatusUnprocessableEntity, "note_limit_reached",
			fmt.Sprintf("note limit reached (maximum %d notes)", models.MaxNotesPerUser))
		return
	}
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal", "failed to create note")
		return
	}
	if err := h.persistNoteBody(id.UserID, id.Username, n, title, body, "create"); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal", "failed to write note")
		return
	}
	n, _ = models.GetNote(h.db, id.UserID, slug)
	h.writeFullNote(w, http.StatusCreated, id.UserID, n)
}

// APINoteUpdatePUT updates a note's title and/or body; omitted fields are kept.
func (h *Handler) APINoteUpdatePUT(w http.ResponseWriter, r *http.Request) {
	id := auth.APIUser(r)
	slug := chi.URLParam(r, "slug")
	n, err := models.GetNote(h.db, id.UserID, slug)
	if err != nil || n == nil {
		writeAPIError(w, http.StatusNotFound, "not_found", "note not found")
		return
	}
	if n.Archived {
		writeAPIError(w, http.StatusConflict, "note_archived", "note is archived; restore it before editing")
		return
	}
	var in apiNoteInput
	if !decodeJSONBody(w, r, &in) {
		return
	}

	title := n.Title
	if in.Title != nil {
		title = *in.Title
		if title == "" {
			title = "Untitled Note"
		}
	}
	var body string
	if in.Body != nil {
		body = *in.Body
	} else {
		existing, err := storage.ReadNote(h.notesDir, id.UserID, slug)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			// Never write back an empty body because the current one couldn't be read.
			writeAPIError(w, http.StatusInternalServerError, "internal", "failed to read current note body")
			return
		}
		body = existing
	}
	if tooLarge(body) {
		writeAPIError(w, http.StatusRequestEntityTooLarge, "note_too_large", "note content exceeds 5 MB")
		return
	}

	n, err = models.UpdateNote(h.db, id.UserID, slug, title, int64(len(body)))
	if err != nil || n == nil {
		writeAPIError(w, http.StatusInternalServerError, "internal", "failed to update note")
		return
	}
	if err := h.persistNoteBody(id.UserID, id.Username, n, title, body, "update"); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal", "failed to write note")
		return
	}
	n, _ = models.GetNote(h.db, id.UserID, slug)
	h.writeFullNote(w, http.StatusOK, id.UserID, n)
}

var htmlTagRe = regexp.MustCompile(`<[^>]*>`)

// plainText converts a highlighted HTML snippet to plain text.
func plainText(h string) string {
	return html.UnescapeString(htmlTagRe.ReplaceAllString(h, ""))
}

type apiSearchResult struct {
	apiNoteSummary
	Score   int    `json:"score"`
	Snippet string `json:"snippet"`
}

// APISearchGET searches the user's active notes (semantic when enabled).
func (h *Handler) APISearchGET(w http.ResponseWriter, r *http.Request) {
	id := auth.APIUser(r)
	results, err := h.searchNotes(id.UserID, r.URL.Query().Get("q"), false)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal", "search failed")
		return
	}
	out := make([]apiSearchResult, 0, len(results))
	for _, res := range results {
		out = append(out, apiSearchResult{
			apiNoteSummary: noteSummaryJSON(res.Note),
			Score:          res.Score,
			Snippet:        plainText(string(res.BodySnippet)),
		})
	}
	semantic := h.semanticSearchEnabled && h.embedder.Load() != nil
	writeJSON(w, http.StatusOK, map[string]any{"results": out, "semantic": semantic})
}

// APITagsGET lists the user's tags (active notes) with note counts.
func (h *Handler) APITagsGET(w http.ResponseWriter, r *http.Request) {
	id := auth.APIUser(r)
	tags, err := models.ListTagsForUser(h.db, id.UserID, false)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal", "failed to list tags")
		return
	}
	type tagJSON struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	out := make([]tagJSON, 0, len(tags))
	for _, t := range tags {
		out = append(out, tagJSON{Name: t.Name, Count: t.Count})
	}
	writeJSON(w, http.StatusOK, map[string]any{"tags": out})
}
