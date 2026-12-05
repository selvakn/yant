package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"regexp"

	"github.com/go-chi/chi/v5"

	"github.com/selvakn/yant/internal/auth"
	"github.com/selvakn/yant/internal/models"
	"github.com/selvakn/yant/internal/storage"
	"github.com/selvakn/yant/internal/versioning"
)

const (
	maxSceneBytes = 10 << 20 // same as the browser editor
	maxSVGBytes   = 5 << 20
)

func (h *Handler) registerAPIDrawingRoutes(r chi.Router) {
	r.Post("/notes/{slug}/drawings", h.APIDrawingCreatePOST)
	r.Get("/notes/{slug}/drawings/{drawingID}", h.APIDrawingGET)
	r.Put("/notes/{slug}/drawings/{drawingID}", h.APIDrawingPUT)
	r.Put("/notes/{slug}/drawings/{drawingID}/svg", h.APIDrawingSVGPUT)
}

// apiNoteFromRequest loads the token owner's note named by {slug}, writing a
// 404 if it doesn't exist.
func (h *Handler) apiNoteFromRequest(w http.ResponseWriter, r *http.Request) (*models.Note, bool) {
	n, err := models.GetNote(h.db, auth.APIUser(r).UserID, chi.URLParam(r, "slug"))
	if err != nil || n == nil {
		writeAPIError(w, http.StatusNotFound, "not_found", "note not found")
		return nil, false
	}
	return n, true
}

func (h *Handler) apiDrawingFromRequest(w http.ResponseWriter, r *http.Request) (*models.Note, *models.NoteDrawing, bool) {
	n, ok := h.apiNoteFromRequest(w, r)
	if !ok {
		return nil, nil, false
	}
	h.migrateLegacyDrawingIfNeeded(n.UserID, n.ID, n.Slug)
	d, err := models.GetDrawing(h.db, n.ID, chi.URLParam(r, "drawingID"))
	if err != nil || d == nil {
		writeAPIError(w, http.StatusNotFound, "not_found", "drawing not found")
		return nil, nil, false
	}
	return n, d, true
}

// readLimited reads up to max bytes; it writes 413 and returns false if the body is larger.
func readLimited(w http.ResponseWriter, r *http.Request, max int64) ([]byte, bool) {
	data, err := io.ReadAll(io.LimitReader(r.Body, max+1))
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "failed to read request body")
		return nil, false
	}
	if int64(len(data)) > max {
		writeAPIError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body too large")
		return nil, false
	}
	return data, true
}

// APIDrawingCreatePOST creates an Excalidraw drawing record on a note. The
// caller inserts the returned marker into the note body.
func (h *Handler) APIDrawingCreatePOST(w http.ResponseWriter, r *http.Request) {
	n, ok := h.apiNoteFromRequest(w, r)
	if !ok {
		return
	}
	var in struct {
		DisplayName string `json:"display_name"`
		ToolType    string `json:"tool_type"`
	}
	if !decodeJSONBody(w, r, &in) {
		return
	}
	if in.ToolType == "" {
		in.ToolType = string(storage.DrawingExcalidraw)
	}
	if in.ToolType != string(storage.DrawingExcalidraw) {
		writeAPIError(w, http.StatusBadRequest, "unsupported_tool_type", "only excalidraw drawings are supported by the API")
		return
	}
	h.migrateLegacyDrawingIfNeeded(n.UserID, n.ID, n.Slug)
	d, err := models.CreateDrawing(h.db, n.ID, in.DisplayName, in.ToolType)
	if err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, "drawing_name_invalid", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, drawingJSON(d))
}

// APIDrawingGET returns the stored Excalidraw scene JSON verbatim.
func (h *Handler) APIDrawingGET(w http.ResponseWriter, r *http.Request) {
	n, d, ok := h.apiDrawingFromRequest(w, r)
	if !ok {
		return
	}
	data, err := storage.ReadDrawingByID(h.notesDir, n.UserID, n.Slug, d.DrawingID, storage.DrawingType(d.ToolType))
	if err != nil {
		writeAPIError(w, http.StatusNotFound, "not_found", "drawing has no scene yet")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

// validScene checks the body is an Excalidraw scene: {"type":"excalidraw","elements":[...]}.
func validScene(data []byte) bool {
	var scene struct {
		Type     string          `json:"type"`
		Elements json.RawMessage `json:"elements"`
	}
	if err := json.Unmarshal(data, &scene); err != nil {
		return false
	}
	el := bytes.TrimSpace(scene.Elements)
	return scene.Type == "excalidraw" && len(el) > 0 && el[0] == '['
}

// APIDrawingPUT replaces a drawing's scene and records a version commit.
func (h *Handler) APIDrawingPUT(w http.ResponseWriter, r *http.Request) {
	n, d, ok := h.apiDrawingFromRequest(w, r)
	if !ok {
		return
	}
	if d.ToolType != string(storage.DrawingExcalidraw) {
		writeAPIError(w, http.StatusBadRequest, "unsupported_tool_type", "only excalidraw drawings can be edited via the API")
		return
	}
	data, ok := readLimited(w, r, maxSceneBytes)
	if !ok {
		return
	}
	if !validScene(data) {
		writeAPIError(w, http.StatusBadRequest, "invalid_scene", `body must be an Excalidraw scene: {"type":"excalidraw","elements":[...]}`)
		return
	}

	dt := storage.DrawingType(d.ToolType)
	if err := storage.WriteDrawingByID(h.notesDir, n.UserID, n.Slug, d.DrawingID, dt, data); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal", "failed to write drawing")
		return
	}
	models.UpdateDrawingTimestamp(h.db, n.ID, d.DrawingID)

	username := auth.APIUser(r).Username
	relPath := storage.DrawingRelPathByID(n.UserID, n.Slug, d.DrawingID, dt)
	if err := versioning.CommitFileAs(h.notesDir, relPath, "update drawing: "+n.Slug+"/"+d.DrawingID, username, username+"@yant.local"); err != nil {
		log.Printf("versioning: commit drawing %s/%s: %v", n.Slug, d.DrawingID, err)
	}

	updated, err := models.GetDrawing(h.db, n.ID, d.DrawingID)
	if err != nil || updated == nil {
		updated = d
	}
	writeJSON(w, http.StatusOK, drawingJSON(*updated))
}

// svgScriptRe matches scripting constructs that have no place in a drawing
// preview (the SVG is served from the app's origin).
var svgScriptRe = regexp.MustCompile(`(?i)<script|<foreignobject|javascript:|<[^>]*\son[a-z]+\s*=`)

// validSVG performs a basic sanity check that the body is an SVG document
// without scripting content.
func validSVG(data []byte) bool {
	if svgScriptRe.Match(data) {
		return false
	}
	s := bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	if bytes.HasPrefix(s, []byte("<?xml")) {
		if i := bytes.Index(s, []byte("?>")); i >= 0 {
			s = bytes.TrimSpace(s[i+2:])
		}
	}
	return bytes.HasPrefix(s, []byte("<svg")) && bytes.Contains(s, []byte("</svg>"))
}

// APIDrawingSVGPUT stores the drawing's SVG preview used for inline rendering.
func (h *Handler) APIDrawingSVGPUT(w http.ResponseWriter, r *http.Request) {
	n, d, ok := h.apiDrawingFromRequest(w, r)
	if !ok {
		return
	}
	data, ok := readLimited(w, r, maxSVGBytes)
	if !ok {
		return
	}
	if !validSVG(data) {
		writeAPIError(w, http.StatusBadRequest, "invalid_svg", "body must be an SVG document")
		return
	}
	if err := storage.WriteDrawingSVG(h.notesDir, n.UserID, n.Slug, d.DrawingID, data); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal", "failed to write svg")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
