package handlers

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/selvakn/yant/internal/auth"
	"github.com/selvakn/yant/internal/models"
)

// RegisterAPIRoutes mounts the bearer-token JSON API at /api/v1.
// It must be registered outside the session-protected group: the API
// authenticates exclusively with personal access tokens.
func (h *Handler) RegisterAPIRoutes(r chi.Router) {
	r.Route("/api/v1", func(r chi.Router) {
		r.Use(auth.RequireToken(h.authenticateToken, func(id int64) { models.TouchAPIToken(h.db, id) }))
		r.Get("/me", h.APIMeGET)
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
