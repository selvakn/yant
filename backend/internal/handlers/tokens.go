package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/selvakn/yant/internal/models"
)

// RegisterTokenRoutes mounts the personal access token settings page.
// Must be called inside the session-protected route group.
func (h *Handler) RegisterTokenRoutes(r chi.Router) {
	r.Get("/settings/tokens", h.TokensPageGET)
	r.Post("/settings/tokens", h.TokensCreatePOST)
	r.Post("/settings/tokens/{id}/revoke", h.TokenRevokePOST)
}

type tokenView struct {
	models.APIToken
	Status string
}

func (h *Handler) renderTokensPage(w http.ResponseWriter, r *http.Request, status int, extra map[string]any) {
	userID := userIDFromSession(r)
	toks, err := models.ListAPITokens(h.db, userID)
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	now := time.Now().UTC()
	views := make([]tokenView, 0, len(toks))
	for _, t := range toks {
		views = append(views, tokenView{APIToken: t, Status: t.Status(now)})
	}
	data := map[string]any{
		"Tokens":  views,
		"MinDate": now.AddDate(0, 0, 1).Format("2006-01-02"),
		"BaseURL": baseURLFromRequest(r),
	}
	for k, v := range extra {
		data[k] = v
	}
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	h.render(w, r, "settings/tokens.html", data)
}

// TokensPageGET lists the user's tokens (never their secrets).
func (h *Handler) TokensPageGET(w http.ResponseWriter, r *http.Request) {
	h.renderTokensPage(w, r, http.StatusOK, nil)
}

// TokensCreatePOST creates a token and renders the page with the one-time secret.
func (h *Handler) TokensCreatePOST(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromSession(r)
	name := r.FormValue("name")

	var expiresAt *time.Time
	if d := r.FormValue("expires_on"); d != "" {
		day, err := time.Parse("2006-01-02", d)
		if err != nil {
			h.renderTokensPage(w, r, http.StatusBadRequest, map[string]any{"FormError": "Invalid expiry date.", "FormName": name})
			return
		}
		end := day.Add(24*time.Hour - time.Second) // valid through the end of that day (UTC)
		expiresAt = &end
	}

	tok, secret, err := models.CreateAPIToken(h.db, userID, name, expiresAt)
	if errors.Is(err, models.ErrTokenLimitReached) {
		h.renderTokensPage(w, r, http.StatusUnprocessableEntity, map[string]any{
			"FormError": fmt.Sprintf("You already have %d active tokens. Revoke one to create another.", models.MaxActiveTokensPerUser),
			"FormName":  name,
		})
		return
	}
	if err != nil {
		h.renderTokensPage(w, r, http.StatusBadRequest, map[string]any{"FormError": capitalize(err.Error()) + ".", "FormName": name})
		return
	}

	_ = models.WriteAuditLog(h.db, usernameFromSession(r), "token.create", "api_token", strconv.FormatInt(tok.ID, 10), tok.Name)
	h.renderTokensPage(w, r, http.StatusOK, map[string]any{"NewSecret": secret, "NewToken": tok})
}

// TokenRevokePOST revokes one of the user's tokens.
func (h *Handler) TokenRevokePOST(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromSession(r)
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	tok, err := models.GetAPIToken(h.db, userID, id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := models.RevokeAPIToken(h.db, userID, id); err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	_ = models.WriteAuditLog(h.db, usernameFromSession(r), "token.revoke", "api_token", strconv.FormatInt(id, 10), tok.Name)

	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", "/settings/tokens")
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, "/settings/tokens", http.StatusSeeOther)
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func baseURLFromRequest(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
