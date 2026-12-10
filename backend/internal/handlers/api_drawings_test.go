package handlers_test

import (
	"strings"
	"testing"

	"github.com/selvakn/yant/internal/models"
)

const testScene = `{"type":"excalidraw","version":2,"source":"yant-agent","elements":[{"id":"r1","type":"rectangle","x":10,"y":10,"width":100,"height":50}],"appState":{"viewBackgroundColor":"#ffffff"},"files":{}}`

const testSVG = `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 70"><rect x="10" y="10" width="100" height="50"/><text>phase one = done</text></svg>`

type apiDrawingResp struct {
	DrawingID   string `json:"drawing_id"`
	DisplayName string `json:"display_name"`
	ToolType    string `json:"tool_type"`
	Marker      string `json:"marker"`
}

func (a *testApp) apiCreateDrawing(t *testing.T, tok, slug, name string) apiDrawingResp {
	t.Helper()
	status, b := a.api(t, tok, "POST", "/api/v1/notes/"+slug+"/drawings", map[string]string{"display_name": name})
	if status != 201 {
		t.Fatalf("create drawing: %d %s", status, b)
	}
	return decode[apiDrawingResp](t, b)
}

func TestAPIDrawings_FullFlow(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	n := app.apiCreateNote(t, tok, "Arch", "# Arch\n")

	d := app.apiCreateDrawing(t, tok, n.Slug, "System overview")
	if d.DrawingID == "" || d.ToolType != "excalidraw" || d.Marker != "![[draw:"+d.DrawingID+"]]" || d.DisplayName != "System overview" {
		t.Fatalf("drawing: %+v", d)
	}

	// no scene yet
	if status, b := app.api(t, tok, "GET", "/api/v1/notes/"+n.Slug+"/drawings/"+d.DrawingID, nil); status != 404 || errCode(t, b) != "not_found" {
		t.Errorf("get before put: %d %s", status, b)
	}

	status, b := app.api(t, tok, "PUT", "/api/v1/notes/"+n.Slug+"/drawings/"+d.DrawingID, testScene)
	if status != 200 || decode[apiDrawingResp](t, b).DrawingID != d.DrawingID {
		t.Fatalf("put scene: %d %s", status, b)
	}
	status, b = app.api(t, tok, "GET", "/api/v1/notes/"+n.Slug+"/drawings/"+d.DrawingID, nil)
	if status != 200 || string(b) != testScene {
		t.Fatalf("scene round trip: %d %s", status, b)
	}
	if log := gitLog(t, app.notesDir); !strings.Contains(log, "alice|update drawing: "+n.Slug+"/"+d.DrawingID) {
		t.Errorf("drawing commit missing: %s", log)
	}

	if status, b := app.api(t, tok, "PUT", "/api/v1/notes/"+n.Slug+"/drawings/"+d.DrawingID+"/svg", testSVG, "image/svg+xml"); status != 204 {
		t.Fatalf("put svg: %d %s", status, b)
	}

	// insert marker; note lists the drawing
	status, b = app.api(t, tok, "PUT", "/api/v1/notes/"+n.Slug, map[string]string{"body": "# Arch\n\n" + d.Marker + "\n"})
	got := decode[apiNoteResp](t, b)
	if status != 200 || len(got.Drawings) != 1 || got.Drawings[0].DrawingID != d.DrawingID {
		t.Fatalf("note drawings: %d %+v", status, got.Drawings)
	}

	// browser UI serves the preview and the scene
	app.login(t, "alice")
	svg := bodyStr(t, app.get(t, "/notes/"+n.Slug+"/drawings/"+d.DrawingID+"/svg"))
	if svg != mustSanitize(t, testSVG) {
		t.Errorf("UI svg mismatch: %q", svg)
	}
	if scene := bodyStr(t, app.get(t, "/notes/"+n.Slug+"/drawings/"+d.DrawingID)); !strings.Contains(scene, `"rectangle"`) {
		t.Errorf("UI scene: %s", scene)
	}
	if html := bodyStr(t, app.get(t, "/notes/"+n.Slug)); !strings.Contains(html, `data-drawing-id="`+d.DrawingID+`"`) {
		t.Error("reader does not embed drawing")
	}
}

func TestAPIDrawings_CreateValidation(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	n := app.apiCreateNote(t, tok, "N", "")
	path := "/api/v1/notes/" + n.Slug + "/drawings"

	if status, b := app.api(t, tok, "POST", path, map[string]string{"display_name": "x", "tool_type": "tldraw"}); status != 400 || errCode(t, b) != "unsupported_tool_type" {
		t.Errorf("tldraw: %d %s", status, b)
	}
	if status, b := app.api(t, tok, "POST", path, map[string]string{"display_name": ""}); status != 422 || errCode(t, b) != "drawing_name_invalid" {
		t.Errorf("empty name: %d %s", status, b)
	}
	if status, b := app.api(t, tok, "POST", path, map[string]string{"display_name": strings.Repeat("x", 101)}); status != 422 {
		t.Errorf("long name: %d %s", status, b)
	}
	if status, _ := app.api(t, tok, "POST", path, "nope"); status != 400 {
		t.Errorf("bad json: %d", status)
	}
	if status, _ := app.api(t, tok, "POST", "/api/v1/notes/missing/drawings", map[string]string{"display_name": "x"}); status != 404 {
		t.Errorf("missing note: %d", status)
	}
}

func TestAPIDrawings_SceneValidation(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	n := app.apiCreateNote(t, tok, "N", "")
	d := app.apiCreateDrawing(t, tok, n.Slug, "D")
	path := "/api/v1/notes/" + n.Slug + "/drawings/" + d.DrawingID

	for name, body := range map[string]string{
		"not json":       "<svg/>",
		"wrong type":     `{"type":"tldraw","elements":[]}`,
		"no elements":    `{"type":"excalidraw"}`,
		"elements isn't": `{"type":"excalidraw","elements":{}}`,
	} {
		if status, b := app.api(t, tok, "PUT", path, body); status != 400 || errCode(t, b) != "invalid_scene" {
			t.Errorf("%s: %d %s", name, status, b)
		}
	}

	big := `{"type":"excalidraw","elements":[],"pad":"` + strings.Repeat("x", 10<<20) + `"}`
	if status, b := app.api(t, tok, "PUT", path, big); status != 413 || errCode(t, b) != "payload_too_large" {
		t.Errorf("too large: %d %.100s", status, b)
	}

	if status, _ := app.api(t, tok, "PUT", "/api/v1/notes/"+n.Slug+"/drawings/nope1234", testScene); status != 404 {
		t.Errorf("unknown drawing: %d", status)
	}
	if status, _ := app.api(t, tok, "GET", "/api/v1/notes/"+n.Slug+"/drawings/nope1234", nil); status != 404 {
		t.Errorf("unknown drawing get: %d", status)
	}
}

func TestAPIDrawings_SVGValidation(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	n := app.apiCreateNote(t, tok, "N", "")
	d := app.apiCreateDrawing(t, tok, n.Slug, "D")
	path := "/api/v1/notes/" + n.Slug + "/drawings/" + d.DrawingID + "/svg"

	for name, body := range map[string]string{
		"not svg":        `{"type":"excalidraw"}`,
		"unclosed":       `<svg xmlns="http://www.w3.org/2000/svg">`,
		"script":         `<svg><script>alert(1)</script></svg>`,
		"onload":         `<svg onload="alert(1)"></svg>`,
		"foreign object": `<svg><foreignObject><div/></foreignObject></svg>`,
		"js href":        `<svg><a href="javascript:alert(1)"><text>x</text></a></svg>`,
	} {
		if status, b := app.api(t, tok, "PUT", path, body, "image/svg+xml"); status != 400 || errCode(t, b) != "invalid_svg" {
			t.Errorf("%s: %d %s", name, status, b)
		}
	}
	if status, _ := app.api(t, tok, "PUT", path, "\xef\xbb\xbf  <svg></svg>", "image/svg+xml"); status != 204 {
		t.Errorf("BOM + whitespace svg: %d", status)
	}
	big := "<svg>" + strings.Repeat(" ", 5<<20) + "</svg>"
	if status, _ := app.api(t, tok, "PUT", path, big, "image/svg+xml"); status != 413 {
		t.Errorf("too large: %d", status)
	}
}

func TestAPIDrawings_OtherUsersNote404(t *testing.T) {
	app := newTestApp(t)
	aliceTok := app.apiToken(t, "alice")
	bobTok := app.apiToken(t, "bob")
	n := app.apiCreateNote(t, aliceTok, "N", "")
	d := app.apiCreateDrawing(t, aliceTok, n.Slug, "D")
	base := "/api/v1/notes/" + n.Slug + "/drawings"

	checks := []struct{ method, path, body string }{
		{"POST", base, `{"display_name":"x"}`},
		{"GET", base + "/" + d.DrawingID, ""},
		{"PUT", base + "/" + d.DrawingID, testScene},
		{"PUT", base + "/" + d.DrawingID + "/svg", testSVG},
	}
	for _, c := range checks {
		var body any
		if c.body != "" {
			body = c.body
		}
		if status, _ := app.api(t, bobTok, c.method, c.path, body); status != 404 {
			t.Errorf("%s %s: %d", c.method, c.path, status)
		}
	}
}

func TestAPIDrawings_ArchivedNoteIsReadOnly(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	n := app.apiCreateNote(t, tok, "Old", "")
	d := app.apiCreateDrawing(t, tok, n.Slug, "D")
	base := "/api/v1/notes/" + n.Slug + "/drawings"
	if status, _ := app.api(t, tok, "PUT", base+"/"+d.DrawingID, testScene); status != 200 {
		t.Fatalf("seed scene: %d", status)
	}
	u, _ := models.GetUserByUsername(app.db, "alice")
	models.ArchiveNote(app.db, u.ID, n.Slug)

	writes := []struct{ method, path, body, ct string }{
		{"POST", base, `{"display_name":"new"}`, "application/json"},
		{"PUT", base + "/" + d.DrawingID, testScene, "application/json"},
		{"PUT", base + "/" + d.DrawingID + "/svg", testSVG, "image/svg+xml"},
	}
	for _, w := range writes {
		status, b := app.api(t, tok, w.method, w.path, w.body, w.ct)
		if status != 409 || errCode(t, b) != "note_archived" {
			t.Errorf("%s %s: %d %s", w.method, w.path, status, b)
		}
	}
	if status, b := app.api(t, tok, "GET", base+"/"+d.DrawingID, nil); status != 200 || string(b) != testScene {
		t.Errorf("read on archived note: %d", status)
	}
}

func TestAPIDrawings_SVGEncodedScriptURLRejected(t *testing.T) {
	app := newTestApp(t)
	tok := app.apiToken(t, "alice")
	n := app.apiCreateNote(t, tok, "N", "")
	d := app.apiCreateDrawing(t, tok, n.Slug, "D")
	path := "/api/v1/notes/" + n.Slug + "/drawings/" + d.DrawingID + "/svg"
	for _, svg := range []string{
		`<svg xmlns="http://www.w3.org/2000/svg"><a href="java&#115;cript:alert(document.domain)"><text>x</text></a></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg"><image href="java&#x73;cript:alert(1)"/></svg>`,
	} {
		if status, b := app.api(t, tok, "PUT", path, svg, "image/svg+xml"); status != 400 || errCode(t, b) != "invalid_svg" {
			t.Errorf("accepted %q: %d %s", svg, status, b)
		}
	}
}
