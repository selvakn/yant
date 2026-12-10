package svgsafe

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func TestSanitize_AllowsDrawings(t *testing.T) {
	ok := map[string]string{
		"minimal":       `<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
		"no namespace":  `<svg><rect width="1" height="1"/></svg>`,
		"xml decl":      "\xef\xbb\xbf<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<svg xmlns=\"http://www.w3.org/2000/svg\"><rect x=\"1\" y=\"1\" width=\"5\" height=\"5\"/></svg>",
		"comment":       `<!-- svg-source:excalidraw --><svg xmlns="http://www.w3.org/2000/svg"><g><path d="M0 0L1 1"/></g></svg>`,
		"text":          `<svg xmlns="http://www.w3.org/2000/svg"><text><tspan x="0" y="10">phase one = done &amp; onward</tspan></text></svg>`,
		"font style":    `<svg xmlns="http://www.w3.org/2000/svg"><defs><style class="style-fonts">@font-face{font-family:Excalifont;src:url(data:font/woff2;base64,AAAA);}</style></defs></svg>`,
		"fragment":      `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><defs><marker id="m"/></defs><use xlink:href="#m"/><path marker-end="url(#m)"/></svg>`,
		"png image":     `<svg xmlns="http://www.w3.org/2000/svg"><image href="data:image/png;base64,iVBOR" width="10" height="10"/></svg>`,
		"svg image":     `<svg xmlns="http://www.w3.org/2000/svg"><image href="data:image/svg+xml;base64,PHN2Zz4=" width="10" height="10"/></svg>`,
		"filter":        `<svg xmlns="http://www.w3.org/2000/svg"><filter id="f"><feGaussianBlur stdDeviation="2"/></filter></svg>`,
		"inline css":    `<svg xmlns="http://www.w3.org/2000/svg"><rect style="fill:#fff;stroke:url(#g)"/></svg>`,
		"https link":    `<svg xmlns="http://www.w3.org/2000/svg"><a href="https://example.com"><text>x</text></a></svg>`,
		"mailto link":   `<svg xmlns="http://www.w3.org/2000/svg"><a href="mailto:a@example.com"><text>x</text></a></svg>`,
		"path link":     `<svg xmlns="http://www.w3.org/2000/svg"><a href="/notes/other"><text>x</text></a></svg>`,
		"foreignObject": `<svg xmlns="http://www.w3.org/2000/svg"><foreignObject width="10" height="10"><div xmlns="http://www.w3.org/1999/xhtml" style="display:flex"><p dir="auto">hi <strong>there</strong><br/><a href="https://example.com">link</a></p></div></foreignObject></svg>`,
	}
	for name, svg := range ok {
		if err := Check([]byte(svg)); err != nil {
			t.Errorf("%s: unexpected error %v", name, err)
		}
	}
}

func TestSanitize_RejectsUnsafe(t *testing.T) {
	bad := map[string]string{
		"script":                      `<svg><script>alert(1)</script></svg>`,
		"onload":                      `<svg onload="alert(1)"></svg>`,
		"onclick upper":               `<svg><rect ONCLICK="alert(1)"/></svg>`,
		"namespaced onload":           `<svg xmlns:x="urn:x"><rect x:onload="alert(1)"/></svg>`,
		"js link":                     `<svg><a href="javascript:alert(1)"><text>x</text></a></svg>`,
		"js link upper attr":          `<svg><a HREF="javascript:alert(1)"><text>x</text></a></svg>`,
		"entity js href":              `<svg><image href="java&#115;cript:alert(document.domain)"/></svg>`,
		"entity js link":              `<svg><a href="java&#115;cript:alert(document.domain)"><text>x</text></a></svg>`,
		"tab js href":                 "<svg><use href=\"java\tscript:alert(1)\"/></svg>",
		"xlink js":                    `<svg xmlns:xlink="http://www.w3.org/1999/xlink"><use xlink:href="javascript:alert(1)"/></svg>`,
		"undeclared xlink":            `<svg><use xlink:href="javascript:alert(1)"/></svg>`,
		"data html link":              `<svg><a href="data:text/html,<script>alert(1)</script>"><text>x</text></a></svg>`,
		"svg data on use":             `<svg><use href="data:image/svg+xml;base64,PHN2Zz4="/></svg>`,
		"external image":              `<svg><image href="https://evil.example/x.png"/></svg>`,
		"external use":                `<svg><use href="https://evil.example/x.svg#a"/></svg>`,
		"animate":                     `<svg><animate attributeName="href" to="javascript:alert(1)"/></svg>`,
		"set":                         `<svg><set attributeName="onmouseover" to="alert(1)"/></svg>`,
		"js in attr":                  `<svg><rect fill="url(javascript:alert(1))"/></svg>`,
		"remote fill":                 `<svg><rect fill="url(https://evil.example/x.svg#p)"/></svg>`,
		"css import":                  `<svg><style>@import url(https://evil.example/x.css);</style></svg>`,
		"css import split by comment": `<svg><style>@im<!--x-->port 'https://evil.example/a.css';</style></svg>`,
		"css import split by CDATA":   `<svg><style>@im<![CDATA[port]]> 'https://evil.example/a.css';</style></svg>`,
		"css url split by comment":    `<svg><style>rect{fill:u<!---->rl(https://evil.example/t)}</style></svg>`,
		"css remote url":              `<svg><style>rect{fill:url(https://evil.example/t)}</style></svg>`,
		"css escaped url":             `<svg><style>rect{background:u\72l(https://evil.example/t)}</style></svg>`,
		"css image-set":               `<svg><style>rect{background:image-set("https://evil.example/t" 1x)}</style></svg>`,
		"inline css remote":           `<svg><rect style="background:url(https://evil.example)"/></svg>`,
		"doctype":                     `<!DOCTYPE svg [<!ENTITY x "javascript:">]><svg></svg>`,
		"html root":                   `<html><svg></svg></html>`,
		"two roots":                   `<svg></svg><svg></svg>`,
		"not xml":                     `{"type":"excalidraw"}`,
		"unclosed":                    `<svg xmlns="http://www.w3.org/2000/svg">`,
		"empty":                       ``,
		"xhtml ns script":             `<svg xmlns:h="http://www.w3.org/1999/xhtml"><h:script>alert(1)</h:script></svg>`,
		"stylesheet PI":               `<?xml-stylesheet href="https://evil.example/x.xsl"?><svg></svg>`,
		"html outside fO":             `<svg xmlns:h="http://www.w3.org/1999/xhtml"><h:div>x</h:div></svg>`,
		"fO without ns":               `<svg><foreignObject><div/></foreignObject></svg>`,
		"fO script":                   `<svg><foreignObject><script xmlns="http://www.w3.org/1999/xhtml">alert(1)</script></foreignObject></svg>`,
		"fO img":                      `<svg><foreignObject><img xmlns="http://www.w3.org/1999/xhtml" src="x" onerror="alert(1)"/></foreignObject></svg>`,
		"fO iframe":                   `<svg><foreignObject><iframe xmlns="http://www.w3.org/1999/xhtml" src="https://evil.example"/></foreignObject></svg>`,
		"fO svg":                      `<svg><foreignObject><svg/></foreignObject></svg>`,
		"fO onclick":                  `<svg><foreignObject><div xmlns="http://www.w3.org/1999/xhtml" onclick="alert(1)">x</div></foreignObject></svg>`,
		"fO js link":                  `<svg><foreignObject><a xmlns="http://www.w3.org/1999/xhtml" href="javascript:alert(1)">x</a></foreignObject></svg>`,
		"fO css remote":               `<svg><foreignObject><div xmlns="http://www.w3.org/1999/xhtml" style="background:url(https://evil.example)">x</div></foreignObject></svg>`,
		"element in title":            `<svg><title><a href="https://example.com">x</a></title></svg>`,
		"element in style":            `<svg><style><rect/></style></svg>`,
	}
	for name, svg := range bad {
		err := Check([]byte(svg))
		if err == nil {
			t.Errorf("%s: expected rejection", name)
			continue
		}
		if !errors.Is(err, ErrUnsafe) {
			t.Errorf("%s: error should wrap ErrUnsafe: %v", name, err)
		}
	}
}

// parserDifferentials are documents that are harmless to an XML parser but
// contain live markup for the HTML parser used by innerHTML. They must be
// either rejected or neutralized by re-serialization.
var parserDifferentials = map[string]string{
	"PI before root":    `<?xml version="1.0" x=">" <img src=x onerror=alert(1)> ?><svg xmlns="http://www.w3.org/2000/svg"></svg>`,
	"PI inside":         `<svg xmlns="http://www.w3.org/2000/svg"><?xml x="><img src=x onerror=alert(1)>"?></svg>`,
	"abrupt comment":    `<svg xmlns="http://www.w3.org/2000/svg"><!--><img src=x onerror=alert(1)>--></svg>`,
	"abrupt comment 2":  `<svg xmlns="http://www.w3.org/2000/svg"><!---><img src=x onerror=alert(1)>--></svg>`,
	"CDATA in style":    `<svg xmlns="http://www.w3.org/2000/svg"><style><![CDATA[</style><img src=x onerror=alert(1)>]]></style></svg>`,
	"CDATA in title":    `<svg xmlns="http://www.w3.org/2000/svg"><title><![CDATA[</title><img src=x onerror=alert(1)>]]></title></svg>`,
	"CDATA in fO":       `<svg xmlns="http://www.w3.org/2000/svg"><foreignObject><div xmlns="http://www.w3.org/1999/xhtml"><![CDATA[><img src=x onerror=alert(1)>]]></div></foreignObject></svg>`,
	"CDATA in fO title": `<svg xmlns="http://www.w3.org/2000/svg"><text><![CDATA[</text></svg><img src=x onerror=alert(1)>]]></text></svg>`,
	"escaped text":      `<svg xmlns="http://www.w3.org/2000/svg"><text>&lt;img src=x onerror=alert(1)&gt;</text></svg>`,
	"self-closed div":   `<svg xmlns="http://www.w3.org/2000/svg"><foreignObject><div xmlns="http://www.w3.org/1999/xhtml"/></foreignObject><style>&lt;/style&gt;&lt;img src=x onerror=alert(1)&gt;</style></svg>`,
}

func TestSanitize_ParserDifferentials(t *testing.T) {
	for name, svg := range parserDifferentials {
		out, err := Sanitize([]byte(svg))
		if err != nil {
			continue // rejected outright is fine
		}
		assertSafeInHTML(t, name, out)
	}
}

func TestSanitize_EditorExports(t *testing.T) {
	files, _ := filepath.Glob("testdata/*.svg")
	if len(files) == 0 {
		t.Fatal("no fixtures in testdata/")
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out, err := Sanitize(data)
		if err != nil {
			t.Errorf("%s: rejected real export: %v", f, err)
			continue
		}
		again, err := Sanitize(out)
		if err != nil || !bytes.Equal(again, out) {
			t.Errorf("%s: sanitize is not idempotent (err=%v)", f, err)
		}
		assertSafeInHTML(t, f, out)
	}
}

func TestSanitize_PreservesExportContent(t *testing.T) {
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		out, err := Sanitize(data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return string(out)
	}
	ex := read("excalidraw-links.svg")
	for _, want := range []string{
		`href="https://example.com/docs?a=1&amp;b=2" target="_blank" rel="noopener noreferrer"`,
		`href="mailto:someone@example.com"`,
		`href="https://www.youtube.com/watch?v=dQw4w9WgXcQ"`,
	} {
		if !strings.Contains(ex, want) {
			t.Errorf("excalidraw links: missing %s", want)
		}
	}
	img := read("excalidraw-images.svg")
	for _, want := range []string{`href="data:image/png;base64,`, `href="data:image/svg+xml;base64,`, `<use href="#image-`} {
		if !strings.Contains(img, want) {
			t.Errorf("excalidraw images: missing %s", want)
		}
	}
	tl := read("tldraw-rich-links.svg")
	for _, want := range []string{
		`<foreignObject`,
		`<div xmlns="http://www.w3.org/1999/xhtml"`,
		`href="https://example.com/docs?a=1&amp;b=2"`,
		`target="_blank" rel="noopener noreferrer"`,
		`<strong`, `<code`, `<li`,
		`item &lt;one&gt;`,
		`@font-face`,
	} {
		if !strings.Contains(tl, want) {
			t.Errorf("tldraw rich links: missing %s", want)
		}
	}
	if strings.Contains(tl, "interactivity") {
		t.Error("tldraw rich links: inert styles kept, links would not be clickable")
	}
	if !strings.Contains(read("tldraw-shapes-text.svg"), "Hello &amp; &lt;world&gt;") {
		t.Error("tldraw shapes: label text lost")
	}
	if !strings.Contains(read("excalidraw-shapes-text.svg"), "Phase one &amp; &lt;done&gt;") {
		t.Error("excalidraw shapes: label text lost")
	}
}

func TestSanitize_Links(t *testing.T) {
	cases := map[string]string{
		// unsupported targets are unwrapped, keeping the content
		`<svg><a href="ftp://example.com"><text>x</text></a></svg>`:                                                         `<svg xmlns="http://www.w3.org/2000/svg"><text>x</text></svg>`,
		`<svg><a href="//evil.example"><text>x</text></a></svg>`:                                                            `<svg xmlns="http://www.w3.org/2000/svg"><text>x</text></svg>`,
		`<svg><a><text>x</text></a></svg>`:                                                                                  `<svg xmlns="http://www.w3.org/2000/svg"><text>x</text></svg>`,
		`<svg><a href="#frag"><text>x</text></a></svg>`:                                                                     `<svg xmlns="http://www.w3.org/2000/svg"><text>x</text></svg>`,
		`<svg><foreignObject><p xmlns="http://www.w3.org/1999/xhtml"><a href="about:blank">x</a></p></foreignObject></svg>`: `<svg xmlns="http://www.w3.org/2000/svg"><foreignObject><p xmlns="http://www.w3.org/1999/xhtml">x</p></foreignObject></svg>`,
		`<svg><foreignObject><a xmlns="http://www.w3.org/1999/xhtml" href="tel:1"><b>x</b></a></foreignObject></svg>`:       `<svg xmlns="http://www.w3.org/2000/svg"><foreignObject><b xmlns="http://www.w3.org/1999/xhtml">x</b></foreignObject></svg>`,
		// kept links always open in a new tab without an opener
		`<svg><a href="https://e.example" target="_self" rel="opener"><text>x</text></a></svg>`:                      `<svg xmlns="http://www.w3.org/2000/svg"><a href="https://e.example" target="_blank" rel="noopener noreferrer"><text>x</text></a></svg>`,
		`<svg xmlns:xlink="http://www.w3.org/1999/xlink"><a xlink:href="https://e.example"><text>x</text></a></svg>`: `<svg xmlns="http://www.w3.org/2000/svg"><a href="https://e.example" target="_blank" rel="noopener noreferrer"><text>x</text></a></svg>`,
	}
	for in, want := range cases {
		out, err := Sanitize([]byte(in))
		if err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		if string(out) != want {
			t.Errorf("%s:\n got  %s\n want %s", in, out, want)
		}
	}
}

func TestSanitize_DropsNonContent(t *testing.T) {
	in := "<?xml version=\"1.0\"?>\n<!-- c --><svg xmlns=\"http://www.w3.org/2000/svg\" xmlns:xlink=\"http://www.w3.org/1999/xlink\" xml:space=\"preserve\"><!-- inner --><text x=\"1\">a<![CDATA[<b>]]></text></svg>\n"
	want := `<svg xmlns="http://www.w3.org/2000/svg"><text x="1">a&lt;b&gt;</text></svg>`
	out, err := Sanitize([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != want {
		t.Errorf("got  %s\nwant %s", out, want)
	}
}

func TestSanitize_DepthLimit(t *testing.T) {
	deep := "<svg>" + strings.Repeat("<g>", maxDepth) + strings.Repeat("</g>", maxDepth) + "</svg>"
	if err := Check([]byte(deep)); err == nil {
		t.Error("expected deeply nested document to be rejected")
	}
}

// assertSafeInHTML parses out the way innerHTML does (HTML fragment parser,
// <div> context) and checks that only allowlisted elements and safe
// attributes come out.
func assertSafeInHTML(t *testing.T, name string, out []byte) {
	t.Helper()
	ctx := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(bytes.NewReader(out), ctx)
	if err != nil {
		t.Errorf("%s: html parse: %v", name, err)
		return
	}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Namespace {
			case "svg":
				if !isSVGElement(n.Data) {
					t.Errorf("%s: HTML parser produced <svg:%s>", name, n.Data)
				}
			case "":
				if !htmlElements[n.Data] {
					t.Errorf("%s: HTML parser produced <%s>", name, n.Data)
				}
			default:
				t.Errorf("%s: HTML parser produced <%s:%s>", name, n.Namespace, n.Data)
			}
			for _, a := range n.Attr {
				k := strings.ToLower(a.Key)
				if strings.HasPrefix(k, "on") {
					t.Errorf("%s: <%s %s> survived", name, n.Data, a.Key)
				}
				if dangerousScheme(normalize(a.Val)) {
					t.Errorf("%s: <%s %s=%q> survived", name, n.Data, a.Key, a.Val)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	for _, n := range nodes {
		walk(n)
	}
}
