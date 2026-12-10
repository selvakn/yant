package handlers_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/selvakn/yant/internal/models"
	"github.com/selvakn/yant/internal/storage"
	"github.com/selvakn/yant/internal/svgsafe"
)

func mustSanitize(t *testing.T, svg string) string {
	t.Helper()
	out, err := svgsafe.Sanitize([]byte(svg))
	if err != nil {
		t.Fatalf("sanitize %q: %v", svg, err)
	}
	return string(out)
}

// maliciousSVGs must be rejected by every SVG upload route.
var maliciousSVGs = map[string]string{
	"script":          `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
	"onload":          `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`,
	"js link":         `<svg xmlns="http://www.w3.org/2000/svg"><a href="javascript:alert(1)"><text>x</text></a></svg>`,
	"entity js link":  `<svg xmlns="http://www.w3.org/2000/svg"><a href="java&#115;cript:alert(document.domain)"><text>x</text></a></svg>`,
	"entity js image": `<svg xmlns="http://www.w3.org/2000/svg"><image href="java&#x73;cript:alert(1)"/></svg>`,
	"fO img onerror":  `<svg xmlns="http://www.w3.org/2000/svg"><foreignObject><img xmlns="http://www.w3.org/1999/xhtml" src="x" onerror="alert(1)"/></foreignObject></svg>`,
	"fO js link":      `<svg xmlns="http://www.w3.org/2000/svg"><foreignObject><a xmlns="http://www.w3.org/1999/xhtml" href="javascript:alert(1)">x</a></foreignObject></svg>`,
	"remote css":      `<svg xmlns="http://www.w3.org/2000/svg"><style>rect{fill:url(https://evil.example/t)}</style></svg>`,
	"not svg":         `{"type":"excalidraw"}`,
}

// htmlBypassSVG is accepted by an XML parser but becomes live markup for the
// HTML parser unless the document is re-serialized.
const htmlBypassSVG = `<svg xmlns="http://www.w3.org/2000/svg"><!--><img src=x onerror=alert(1)>--><rect width="1" height="1"/></svg>`

func editorFixtures(t *testing.T) map[string][]byte {
	t.Helper()
	files, _ := filepath.Glob("../svgsafe/testdata/*.svg")
	if len(files) == 0 {
		t.Fatal("no editor export fixtures found")
	}
	out := map[string][]byte{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(f)] = b
	}
	return out
}

type svgRoute struct {
	name    string
	putPath string
	getPath string
	ownerID int64
	slug    string
	id      string
	app     *testApp
}

// ownerSVGRoute logs in as alice and returns her drawing's SVG route.
func ownerSVGRoute(t *testing.T) svgRoute {
	app := newTestApp(t)
	app.login(t, "alice")
	app.postForm(t, "/notes", map[string][]string{"title": {"SVG"}, "body": {"x"}})
	u, _ := models.GetUserByUsername(app.db, "alice")
	notes, _ := models.ListNotes(app.db, u.ID, "", false)
	note, _ := models.GetNote(app.db, u.ID, notes[0].Slug)
	d, _ := models.CreateDrawing(app.db, note.ID, "D", "excalidraw")
	p := "/notes/" + note.Slug + "/drawings/" + d.DrawingID + "/svg"
	return svgRoute{"owner", p, p, u.ID, note.Slug, d.DrawingID, app}
}

// sharedSVGRoute returns the shared-note SVG route for bob, an editor of
// alice's note.
func sharedSVGRoute(t *testing.T) svgRoute {
	app := newTestApp(t)
	ownerID, slug := shareTestNote(t, app, "alice", "bob", "edit")
	note, _ := models.GetNote(app.db, ownerID, slug)
	d, _ := models.CreateDrawing(app.db, note.ID, "D", "tldraw")
	p := "/shared/alice/" + slug + "/drawings/" + d.DrawingID + "/svg"
	return svgRoute{"shared", p, p, ownerID, slug, d.DrawingID, app}
}

func (r svgRoute) put(t *testing.T, body []byte) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("PUT", r.app.url(r.putPath), bytes.NewReader(body))
	req.Header.Set("Content-Type", "image/svg+xml")
	resp, err := r.app.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, bodyStr(t, resp)
}

func (r svgRoute) stored(t *testing.T) ([]byte, bool) {
	t.Helper()
	b, err := storage.ReadDrawingSVG(r.app.notesDir, r.ownerID, r.slug, r.id)
	return b, err == nil
}

func browserSVGRoutes(t *testing.T) []func(*testing.T) svgRoute {
	return []func(*testing.T) svgRoute{ownerSVGRoute, sharedSVGRoute}
}

func TestBrowserSVGPUT_rejects_unsafe(t *testing.T) {
	for _, mk := range browserSVGRoutes(t) {
		r := mk(t)
		for name, svg := range maliciousSVGs {
			status, body := r.put(t, []byte(svg))
			if status != http.StatusBadRequest {
				t.Errorf("%s/%s: expected 400, got %d", r.name, name, status)
				continue
			}
			var e map[string]string
			if err := json.Unmarshal([]byte(body), &e); err != nil || e["error"] == "" {
				t.Errorf("%s/%s: expected JSON error body, got %q", r.name, name, body)
			}
			if _, ok := r.stored(t); ok {
				t.Errorf("%s/%s: rejected SVG was stored", r.name, name)
			}
		}
	}
}

func TestBrowserSVGPUT_accepts_editor_exports(t *testing.T) {
	fixtures := editorFixtures(t)
	for _, mk := range browserSVGRoutes(t) {
		r := mk(t)
		for name, svg := range fixtures {
			status, body := r.put(t, svg)
			if status != http.StatusOK {
				t.Errorf("%s/%s: expected 200, got %d %s", r.name, name, status, body)
				continue
			}
			got, ok := r.stored(t)
			if !ok || string(got) != mustSanitize(t, string(svg)) {
				t.Errorf("%s/%s: stored SVG is not the sanitized upload", r.name, name)
			}
			served := bodyStr(t, r.app.get(t, r.getPath))
			if served != string(got) {
				t.Errorf("%s/%s: served SVG differs from stored", r.name, name)
			}
		}
	}
}

func TestBrowserSVGPUT_neutralizes_parser_differential(t *testing.T) {
	for _, mk := range browserSVGRoutes(t) {
		r := mk(t)
		if status, body := r.put(t, []byte(htmlBypassSVG)); status != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d %s", r.name, status, body)
		}
		got, _ := r.stored(t)
		if strings.Contains(string(got), "<img") || strings.Contains(string(got), "<!--") {
			t.Errorf("%s: stored SVG still contains live markup: %s", r.name, got)
		}
	}
}

func TestBrowserSVGPUT_too_large(t *testing.T) {
	for _, mk := range browserSVGRoutes(t) {
		r := mk(t)
		big := "<svg>" + strings.Repeat(" ", 5<<20) + "</svg>"
		if status, _ := r.put(t, []byte(big)); status != http.StatusRequestEntityTooLarge {
			t.Errorf("%s: expected 413, got %d", r.name, status)
		}
	}
}

func TestSharedSVGPUT_viewer_forbidden(t *testing.T) {
	app := newTestApp(t)
	ownerID, slug := shareTestNote(t, app, "alice", "bob", "read")
	note, _ := models.GetNote(app.db, ownerID, slug)
	d, _ := models.CreateDrawing(app.db, note.ID, "D", "tldraw")
	r := svgRoute{"viewer", "/shared/alice/" + slug + "/drawings/" + d.DrawingID + "/svg", "", ownerID, slug, d.DrawingID, app}
	if status, _ := r.put(t, []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)); status == http.StatusOK {
		t.Fatal("viewer could upload an SVG preview")
	}
}

func TestSVGGET_security_headers_and_legacy_files(t *testing.T) {
	r := ownerSVGRoute(t)
	note, _ := models.GetNote(r.app.db, r.ownerID, r.slug)
	token, _ := models.PublishNote(r.app.db, note.ID)
	public := "/p/" + token + "/drawings/" + r.id + "/svg"
	ua := unauthClient(t)

	write := func(svg string) {
		if err := storage.WriteDrawingSVG(r.app.notesDir, r.ownerID, r.slug, r.id, []byte(svg)); err != nil {
			t.Fatal(err)
		}
	}

	// A preview stored before validation existed, containing script.
	write(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	for _, c := range []struct {
		name string
		get  func() *http.Response
	}{
		{"owner", func() *http.Response { return r.app.get(t, r.getPath) }},
		{"public", func() *http.Response {
			resp, err := ua.Get(r.app.url(public))
			if err != nil {
				t.Fatal(err)
			}
			return resp
		}},
	} {
		resp := c.get()
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: unsafe stored SVG served with %d", c.name, resp.StatusCode)
		}
	}

	// A stored preview that relies on an XML/HTML parser difference is
	// served re-serialized, with headers that stop direct-open script.
	write(htmlBypassSVG)
	resp, err := ua.Get(r.app.url(public))
	if err != nil {
		t.Fatal(err)
	}
	body := bodyStr(t, resp)
	if resp.StatusCode != http.StatusOK || strings.Contains(body, "<img") {
		t.Errorf("public: %d %s", resp.StatusCode, body)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "sandbox") {
		t.Errorf("public: missing CSP, got %q", csp)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("public: missing nosniff")
	}
}
