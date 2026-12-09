package auth

import (
	"context"
	"net/http"
	"strings"
)

// APIIdentity is the authenticated owner of a bearer token.
type APIIdentity struct {
	UserID   int64
	Username string
	TokenID  int64
}

type apiUserKey struct{}

// WithAPIUser returns a context carrying the API identity.
func WithAPIUser(ctx context.Context, id APIIdentity) context.Context {
	return context.WithValue(ctx, apiUserKey{}, id)
}

// APIUser returns the bearer-token identity for the request (zero value if none).
func APIUser(r *http.Request) APIIdentity {
	id, _ := r.Context().Value(apiUserKey{}).(APIIdentity)
	return id
}

// TokenAuthenticator resolves a bearer secret to an identity.
type TokenAuthenticator func(secret string) (APIIdentity, error)

// RequireToken authenticates requests with "Authorization: Bearer <token>".
// It never consults the session cookie. On success, touch (if non-nil) is
// called with the token ID and the identity is stored in the request context.
func RequireToken(authenticate TokenAuthenticator, touch func(tokenID int64)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			secret, ok := bearerToken(r)
			if !ok {
				unauthorized(w)
				return
			}
			id, err := authenticate(secret)
			if err != nil || id.UserID == 0 {
				unauthorized(w)
				return
			}
			if touch != nil {
				touch(id.TokenID)
			}
			next.ServeHTTP(w, r.WithContext(WithAPIUser(r.Context(), id)))
		})
	}
}

func bearerToken(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	scheme, token, found := strings.Cut(h, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="yant"`)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"error":{"code":"unauthorized","message":"missing, invalid, expired or revoked API token"}}` + "\n"))
}
