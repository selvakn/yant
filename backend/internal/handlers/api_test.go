package handlers_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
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

// ── Notes API (US2) ──────────────────────────────────────────────────────────

type apiNoteResp struct {
	Slug     string   `json:"slug"`
	Title    string   `json:"title"`
	Tags     []string `json:"tags"`
	Archived bool     `json:"archived"`
	URL      string   `json:"url"`
	Body     string   `json:"body"`
	Drawings []struct {
		DrawingID string `json:"drawing_id"`
		Marker    string `json:"marker"`
		ToolType  string `json:"tool_type"`
	} `json:"drawings"`
}

func (a *testApp) apiCreateNote(t *testing.T, tok, title, body string) apiNoteResp {
	t.Helper()
	status, b := a.api(t, tok, "POST", "/api/v1/notes", map[string]string{"title": title, "body": body})
	if status != 201 {
		t.Fatalf("create: %d %s", status, b)
	}
	return decode[apiNoteResp](t, b)
}

func gitLog(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "log", "--format=%an|%s").CombinedOutput()
	if err != nil {
		t.Fatalf("git log: %v %s", err, out)
	}
	return string(out)
}

func TestAPINotes_CreateGetRoundTrip(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	body := "# Plan ✓\r\n\nUnicode: café 日本語\n\n- [ ] task\n\n#work #ideas\n"

	created := app.apiCreateNote(t, tok, "Weekly Plan", body)
	if created.Slug == "" || created.Title != "Weekly Plan" || created.Body != body || created.URL != "/notes/"+created.Slug {
		t.Fatalf("created: %+v", created)
	}
	if len(created.Tags) != 2 {
		t.Errorf("tags not synced: %v", created.Tags)
	}
	if created.Drawings == nil {
		t.Error("drawings should be [] not null")
	}

	status, b := app.api(t, tok, "GET", "/api/v1/notes/"+created.Slug, nil)
	got := decode[apiNoteResp](t, b)
	if status != 200 || got.Body != body {
		t.Fatalf("get: %d body mismatch %q", status, got.Body)
	}

	if log := gitLog(t, app.notesDir); !strings.Contains(log, "alice|create: "+created.Slug) {
		t.Errorf("commit not authored by alice: %s", log)
	}

	// visible in the HTML UI too
	app.login(t, "alice")
	if html := bodyStr(t, app.get(t, "/notes")); !strings.Contains(html, "Weekly Plan") {
		t.Error("note not in UI list")
	}
}

func TestAPINotes_CreateDefaultsAndErrors(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")

	n := app.apiCreateNote(t, tok, "", "")
	if n.Title != "Untitled Note" {
		t.Errorf("default title %q", n.Title)
	}

	if status, b := app.api(t, tok, "POST", "/api/v1/notes", "{not json"); status != 400 || errCode(t, b) != "bad_request" {
		t.Errorf("bad json: %d %s", status, b)
	}

	big := strings.Repeat("a", 5*1024*1024+1)
	if status, b := app.api(t, tok, "POST", "/api/v1/notes", map[string]string{"title": "big", "body": big}); status != 413 || errCode(t, b) != "note_too_large" {
		t.Errorf("too large: %d %.200s", status, b)
	}
}

func TestAPINotes_NoteLimit(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	for i := 1; i < models.MaxNotesPerUser; i++ { // one already created below the loop
		app.apiCreateNote(t, tok, fmt.Sprintf("n%d", i), "")
	}
	app.apiCreateNote(t, tok, "last", "")
	status, b := app.api(t, tok, "POST", "/api/v1/notes", map[string]string{"title": "over"})
	if status != 422 || errCode(t, b) != "note_limit_reached" {
		t.Errorf("limit: %d %s", status, b)
	}
}

func TestAPINotes_ListAndTagFilter(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	app.apiCreateNote(t, tok, "Work one", "#work")
	app.apiCreateNote(t, tok, "Home", "#home")
	arch := app.apiCreateNote(t, tok, "Old work", "#work")
	u, _ := models.GetUserByUsername(app.db, "alice")
	models.ArchiveNote(app.db, u.ID, arch.Slug)

	bobTok := app.apiToken(t, "bob")
	app.apiCreateNote(t, bobTok, "Bob work", "#work")

	type list struct {
		Notes []apiNoteResp `json:"notes"`
	}
	_, b := app.api(t, tok, "GET", "/api/v1/notes", nil)
	all := decode[list](t, b)
	if len(all.Notes) != 2 {
		t.Errorf("expected 2 active notes, got %d", len(all.Notes))
	}
	_, b = app.api(t, tok, "GET", "/api/v1/notes?tag=work", nil)
	work := decode[list](t, b)
	if len(work.Notes) != 1 || work.Notes[0].Title != "Work one" || work.Notes[0].Body != "" {
		t.Errorf("tag filter: %+v", work.Notes)
	}

	// archived note readable by slug
	status, b := app.api(t, tok, "GET", "/api/v1/notes/"+arch.Slug, nil)
	if status != 200 || !decode[apiNoteResp](t, b).Archived {
		t.Errorf("archived get: %d %s", status, b)
	}
}

func TestAPINotes_Update(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	n := app.apiCreateNote(t, tok, "Original", "first body #a")

	// title only keeps body
	status, b := app.api(t, tok, "PUT", "/api/v1/notes/"+n.Slug, map[string]string{"title": "Renamed"})
	got := decode[apiNoteResp](t, b)
	if status != 200 || got.Title != "Renamed" || got.Body != "first body #a" || got.Slug != n.Slug {
		t.Fatalf("title-only: %d %+v", status, got)
	}

	// body only keeps title, re-syncs tags
	status, b = app.api(t, tok, "PUT", "/api/v1/notes/"+n.Slug, map[string]string{"body": "second #b"})
	got = decode[apiNoteResp](t, b)
	if status != 200 || got.Title != "Renamed" || got.Body != "second #b" || len(got.Tags) != 1 || got.Tags[0] != "b" {
		t.Fatalf("body-only: %d %+v", status, got)
	}

	if log := gitLog(t, app.notesDir); !strings.Contains(log, "alice|update: "+n.Slug) {
		t.Errorf("no update commit: %s", log)
	}

	big := strings.Repeat("a", 5*1024*1024+1)
	if status, b := app.api(t, tok, "PUT", "/api/v1/notes/"+n.Slug, map[string]string{"body": big}); status != 413 {
		t.Errorf("too large: %d %.100s", status, b)
	}
	if status, _ := app.api(t, tok, "PUT", "/api/v1/notes/"+n.Slug, "nope"); status != 400 {
		t.Errorf("bad json: %d", status)
	}
}

func TestAPINotes_UpdateArchivedConflict(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	n := app.apiCreateNote(t, tok, "Old", "x")
	u, _ := models.GetUserByUsername(app.db, "alice")
	models.ArchiveNote(app.db, u.ID, n.Slug)
	status, b := app.api(t, tok, "PUT", "/api/v1/notes/"+n.Slug, map[string]string{"body": "y"})
	if status != 409 || errCode(t, b) != "note_archived" {
		t.Errorf("archived update: %d %s", status, b)
	}
}

func TestAPINotes_OtherUsersNotesNotFound(t *testing.T) {
	app := newTestApp(t)
	aliceTok := app.apiToken(t, "alice")
	bobTok := app.apiToken(t, "bob")
	n := app.apiCreateNote(t, aliceTok, "Secret", "private")

	for _, req := range []struct{ method, path string }{
		{"GET", "/api/v1/notes/" + n.Slug},
		{"PUT", "/api/v1/notes/" + n.Slug},
		{"GET", "/api/v1/notes/does-not-exist"},
	} {
		status, b := app.api(t, bobTok, req.method, req.path, map[string]string{"body": "hacked"})
		if status != 404 || errCode(t, b) != "not_found" {
			t.Errorf("%s %s: %d %s", req.method, req.path, status, b)
		}
	}
	_, b := app.api(t, aliceTok, "GET", "/api/v1/notes/"+n.Slug, nil)
	if decode[apiNoteResp](t, b).Body != "private" {
		t.Error("alice's note modified")
	}
}

// ── Search & tags (US4) ──────────────────────────────────────────────────────

func TestAPISearch(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	app.apiCreateNote(t, tok, "Cluster notes", "Running kubernetes on <arm64> & friends")
	app.apiCreateNote(t, tok, "Groceries", "milk eggs")
	bobTok := app.apiToken(t, "bob")
	app.apiCreateNote(t, bobTok, "Bob k8s", "kubernetes secrets")

	type resp struct {
		Results []struct {
			Slug    string `json:"slug"`
			Title   string `json:"title"`
			Score   int    `json:"score"`
			Snippet string `json:"snippet"`
		} `json:"results"`
		Semantic bool `json:"semantic"`
	}
	status, b := app.api(t, tok, "GET", "/api/v1/search?q=kubernetes", nil)
	r := decode[resp](t, b)
	if status != 200 || len(r.Results) != 1 || r.Results[0].Title != "Cluster notes" || r.Semantic {
		t.Fatalf("search: %d %s", status, b)
	}
	if s := r.Results[0].Snippet; strings.Contains(s, "<mark") || !strings.Contains(s, "kubernetes") || !strings.Contains(s, "<arm64> & friends") {
		t.Errorf("snippet not plain text: %q", s)
	}
	if r.Results[0].Score <= 0 {
		t.Errorf("score %d", r.Results[0].Score)
	}

	status, b = app.api(t, tok, "GET", "/api/v1/search?q=", nil)
	if status != 200 || !strings.Contains(string(b), `"results":[`) {
		t.Errorf("empty query: %d %s", status, b)
	}
}

func TestAPITags(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	app.apiCreateNote(t, tok, "a", "#work #idea")
	app.apiCreateNote(t, tok, "b", "#work")
	arch := app.apiCreateNote(t, tok, "c", "#archived-only")
	u, _ := models.GetUserByUsername(app.db, "alice")
	models.ArchiveNote(app.db, u.ID, arch.Slug)

	type resp struct {
		Tags []struct {
			Name  string `json:"name"`
			Count int    `json:"count"`
		} `json:"tags"`
	}
	_, b := app.api(t, tok, "GET", "/api/v1/tags", nil)
	got := map[string]int{}
	for _, tg := range decode[resp](t, b).Tags {
		got[tg.Name] = tg.Count
	}
	if got["work"] != 2 || got["idea"] != 1 || len(got) != 2 {
		t.Errorf("tags: %v", got)
	}
}

// ── Review fixes ─────────────────────────────────────────────────────────────

func TestAPINotes_TitleOnlyUpdateKeepsBodyWhenUnreadable(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	n := app.apiCreateNote(t, tok, "Keep me", "precious content #tag")
	u, _ := models.GetUserByUsername(app.db, "alice")
	path := filepath.Join(app.notesDir, fmt.Sprintf("%d", u.ID), n.Slug+".md")

	if err := os.Chmod(path, 0o200); err != nil { // write-only: reads fail, writes would succeed
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0o644) })
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("running with privileges that bypass file permissions")
	}

	status, b := app.api(t, tok, "PUT", "/api/v1/notes/"+n.Slug, map[string]string{"title": "Renamed"})
	if status != 500 || errCode(t, b) != "internal" {
		t.Fatalf("expected 500, got %d %s", status, b)
	}
	os.Chmod(path, 0o644)
	data, _ := os.ReadFile(path)
	if string(data) != "precious content #tag" {
		t.Errorf("body was modified: %q", data)
	}
	got, _ := models.GetNote(app.db, u.ID, n.Slug)
	if got.Title != "Keep me" || len(got.Tags) != 1 {
		t.Errorf("metadata changed: %+v", got)
	}
}

func TestAPINotes_EscapedJSONWithinNoteLimit(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	// 2 MB of '<' escaped as < is 12 MB of JSON, but only 2 MB of markdown.
	body := strings.Repeat("<", 2<<20)
	payload := `{"title":"escaped","body":"` + strings.Repeat(`<`, 2<<20) + `"}`
	status, b := app.api(t, tok, "POST", "/api/v1/notes", payload)
	if status != 201 {
		t.Fatalf("escaped body rejected: %d %.200s", status, b)
	}
	if decode[apiNoteResp](t, b).Body != body {
		t.Error("body mismatch")
	}
}

func TestAPINotes_OversizedJSONIs413(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	payload := `{"title":"big","body":"` + strings.Repeat("a", 31<<20) + `"}`
	status, b := app.api(t, tok, "POST", "/api/v1/notes", payload)
	if status != 413 || errCode(t, b) != "payload_too_large" {
		t.Errorf("expected 413 payload_too_large, got %d %.200s", status, b)
	}
}
