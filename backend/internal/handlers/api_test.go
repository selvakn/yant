package handlers_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/selvakn/yant/internal/models"
)

// ── API test helpers ─────────────────────────────────────────────────────────

// apiToken creates (or reuses) user `username` and returns a fresh token secret.
func (a *testApp) apiToken(t *testing.T, username string) string {
	t.Helper()
	u, err := models.GetOrCreateUser(a.db, username)
	if err != nil {
		t.Fatalf("user: %v", err)
	}
	_, secret, err := models.CreateAPIToken(a.db, u.ID, "test", nil)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	return secret
}

// api sends a request with a bearer token (no cookie jar) and returns status + body.
func (a *testApp) api(t *testing.T, token, method, path string, body any, contentType ...string) (int, []byte) {
	t.Helper()
	var r io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		r = strings.NewReader(b)
	case []byte:
		r = bytes.NewReader(b)
	default:
		buf, _ := json.Marshal(b)
		r = bytes.NewReader(buf)
	}
	req, err := http.NewRequest(method, a.url(path), r)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if len(contentType) > 0 {
		req.Header.Set("Content-Type", contentType[0])
	} else if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

func decode[T any](t *testing.T, b []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
	return v
}

func errCode(t *testing.T, b []byte) string {
	t.Helper()
	v := decode[struct {
		Error struct{ Code, Message string }
	}](t, b)
	return v.Error.Code
}

// ── /api/v1/me & auth ────────────────────────────────────────────────────────

func TestAPIMe_ValidToken(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	status, body := app.api(t, tok, "GET", "/api/v1/me", nil)
	if status != 200 {
		t.Fatalf("status %d %s", status, body)
	}
	if got := decode[map[string]string](t, body)["username"]; got != "alice" {
		t.Errorf("username %q", got)
	}
}

func TestAPI_RejectsBadTokens(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	u, _ := models.GetUserByUsername(app.db, "alice")

	for name, token := range map[string]string{"missing": "", "unknown": "yant_doesnotexist", "garbage": "abc"} {
		status, body := app.api(t, token, "GET", "/api/v1/me", nil)
		if status != 401 || errCode(t, body) != "unauthorized" {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}

	models.DisableUser(app.db, u.ID)
	if status, _ := app.api(t, tok, "GET", "/api/v1/me", nil); status != 401 {
		t.Errorf("disabled user: %d", status)
	}
	models.EnableUser(app.db, u.ID)

	toks, _ := models.ListAPITokens(app.db, u.ID)
	models.RevokeAPIToken(app.db, u.ID, toks[0].ID)
	if status, _ := app.api(t, tok, "GET", "/api/v1/me", nil); status != 401 {
		t.Errorf("revoked: %d", status)
	}
}

func TestAPI_SessionCookieNotAccepted(t *testing.T) {
	app := newTestApp(t)
	app.login(t, "alice")
	resp := app.get(t, "/api/v1/me") // cookie jar client, no bearer
	defer resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Errorf("session-only request got %d", resp.StatusCode)
	}
}

func TestAPI_TokenIgnoredOnHTMLRoutes(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	req, _ := http.NewRequest("GET", app.url("/notes"), nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/login" {
		t.Errorf("expected redirect to /login, got %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestAPI_TouchesLastUsed(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	app.api(t, tok, "GET", "/api/v1/me", nil)
	u, _ := models.GetUserByUsername(app.db, "alice")
	toks, _ := models.ListAPITokens(app.db, u.ID)
	if toks[0].LastUsedAt == nil {
		t.Error("last_used_at not set")
	}
}
