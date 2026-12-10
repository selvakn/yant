// Package svgsafe sanitizes SVG documents before they are stored and served.
// Drawing previews are inserted into pages with innerHTML (including on
// public notes and the blog), so an SVG must not be able to run script there,
// nor when it is opened directly.
//
// Sanitize parses the document with encoding/xml, applies an allowlist and
// then re-serializes the parsed tree. Storing the re-serialized output rather
// than the original bytes matters: the browser parses inline SVG with the
// HTML parser, which treats comments, processing instructions and CDATA
// differently from XML. Constructs such as `<!--><img onerror=…>-->` are a
// harmless comment to an XML parser but live markup to an HTML parser. The
// output contains no comments, processing instructions, CDATA or doctype,
// every text node and attribute value is escaped, and every element and
// attribute name comes from the allowlist, so both parsers build the same
// tree.
//
// What is allowed is driven by real exports from the Excalidraw and tldraw
// editors (see testdata/ and frontend-build/svg-fixtures):
//   - SVG drawing elements, filters, gradients, <style> with inline data: fonts
//   - <foreignObject> containing a small set of XHTML text elements (tldraw
//     renders all text labels this way)
//   - links (<a>) to http, https, mailto and same-site paths, which open in a
//     new tab; links to anything else are unwrapped, keeping their content
//   - raster or SVG data: images on <image>; other references are #fragments
package svgsafe

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

const (
	nsSVG   = "http://www.w3.org/2000/svg"
	nsXHTML = "http://www.w3.org/1999/xhtml"

	maxDepth = 512
)

// svgElements are SVG elements needed for static drawings. Anything else
// (script, iframe, animate/set, HTML elements outside foreignObject, …) is
// rejected. Filter primitives (fe*) are allowed separately.
var svgElements = map[string]bool{
	"svg": true, "g": true, "defs": true, "symbol": true, "use": true,
	"title": true, "desc": true, "metadata": true, "style": true,
	"path": true, "rect": true, "circle": true, "ellipse": true, "line": true,
	"polyline": true, "polygon": true, "text": true, "tspan": true, "textPath": true,
	"image": true, "clipPath": true, "mask": true, "pattern": true, "marker": true,
	"linearGradient": true, "radialGradient": true, "stop": true, "filter": true,
	"a": true, "foreignObject": true,
}

// textOnlySVG are SVG elements that may contain text but no child elements.
// title and desc are HTML integration points for the HTML parser, so child
// elements there would be parsed as HTML.
var textOnlySVG = map[string]bool{"title": true, "desc": true, "metadata": true, "style": true}

// htmlElements are the XHTML elements allowed inside <foreignObject> (tldraw
// rich text: paragraphs, lists, headings, inline marks and links).
var htmlElements = map[string]bool{
	"div": true, "p": true, "span": true, "br": true, "hr": true,
	"strong": true, "b": true, "em": true, "i": true, "u": true, "s": true,
	"del": true, "ins": true, "code": true, "pre": true, "mark": true,
	"sub": true, "sup": true, "small": true, "blockquote": true,
	"ul": true, "ol": true, "li": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"a": true,
}

var htmlVoid = map[string]bool{"br": true, "hr": true}

// htmlAttrs are the attributes kept on XHTML elements; others are dropped.
// href/target/rel on <a> are handled separately.
var htmlAttrs = map[string]bool{"style": true, "dir": true, "class": true, "lang": true, "title": true, "start": true, "value": true}

// imageDataURLs are data-URL types permitted in <image>/<feImage> href.
// SVG loaded through <image> runs without script.
var imageDataURLs = []string{
	"data:image/png", "data:image/jpeg", "data:image/jpg", "data:image/gif",
	"data:image/webp", "data:image/avif", "data:image/svg+xml",
}

// inertDecl matches `interactivity: inert`-style declarations. tldraw's
// export inlines the computed style of its (inert) export container into the
// rich-text HTML, which would make links in the preview unclickable.
var inertDecl = regexp.MustCompile(`(?i)(^|;)\s*interactivity\s*:[^;]*`)

// cleanStyle rewrites a style attribute before it is checked.
func cleanStyle(v string) string {
	return inertDecl.ReplaceAllString(v, "$1")
}

// ErrUnsafe is wrapped by all validation failures.
var ErrUnsafe = errors.New("unsafe or invalid svg")

func fail(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrUnsafe, fmt.Sprintf(format, args...))
}

// normalize lowercases and strips whitespace/control characters, which
// browsers ignore inside URL schemes (e.g. "java\tscript:").
func normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r <= 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func dangerousScheme(n string) bool {
	return strings.Contains(n, "javascript:") || strings.Contains(n, "vbscript:") ||
		strings.Contains(n, "livescript:") || strings.Contains(n, "data:text/html") ||
		strings.Contains(n, "data:application/xhtml")
}

func isSVGElement(name string) bool {
	return svgElements[name] || (strings.HasPrefix(name, "fe") && len(name) > 2)
}

// checkCSS rejects style content that can run script or fetch anything
// beyond inline data: (fonts and images embedded by the editors).
func checkCSS(css string) error {
	n := normalize(css)
	if dangerousScheme(n) {
		return fail("disallowed css")
	}
	// Backslash escapes can spell url( or a scheme in a way the checks below
	// would not see; the editors never emit them.
	if strings.ContainsRune(n, '\\') {
		return fail("css escapes are not allowed")
	}
	for _, bad := range []string{"@import", "expression(", "-moz-binding", "image-set(", "image(", "src(", "element(", "cross-fade("} {
		if strings.Contains(n, bad) {
			return fail("disallowed css %q", bad)
		}
	}
	for i := 0; ; {
		j := strings.Index(n[i:], "url(")
		if j < 0 {
			return nil
		}
		rest := strings.TrimLeft(n[i+j+4:], `"'`)
		if !strings.HasPrefix(rest, "data:") && !strings.HasPrefix(rest, "#") {
			return fail("css url() must be a data: or #fragment URL")
		}
		i += j + 4
	}
}

// checkAttrValue validates a non-href attribute value. Presentation
// attributes (fill, filter, clip-path, …) are parsed as CSS by browsers, so
// they get the CSS rules; identifiers and labels only get the scheme check.
func checkAttrValue(name, value string) error {
	if name == "id" || name == "class" || strings.HasPrefix(name, "aria-") || strings.HasPrefix(name, "data-") {
		if dangerousScheme(normalize(value)) {
			return fail("attribute %q has a disallowed value", name)
		}
		return nil
	}
	if err := checkCSS(value); err != nil {
		return fail("attribute %q has a disallowed value", name)
	}
	return nil
}

// imageHref validates href on <image>/<feImage>.
func imageHref(v string) error {
	n := normalize(v)
	if strings.HasPrefix(n, "#") {
		return nil
	}
	for _, p := range imageDataURLs {
		if strings.HasPrefix(n, p+";") || strings.HasPrefix(n, p+",") {
			return nil
		}
	}
	return fail("image href must be a #fragment or image data URL")
}

// fragmentHref validates href on referencing elements such as <use>.
func fragmentHref(v string) error {
	if strings.HasPrefix(normalize(v), "#") {
		return nil
	}
	return fail("href must be a #fragment")
}

// linkHref reports whether an <a> href may be kept. Script URLs are an error;
// other unsupported targets make the caller unwrap the link.
func linkHref(v string) (bool, error) {
	n := normalize(v)
	if dangerousScheme(n) || strings.HasPrefix(n, "data:") {
		return false, fail("link href %q is not allowed", v)
	}
	if strings.HasPrefix(n, "https://") || strings.HasPrefix(n, "http://") || strings.HasPrefix(n, "mailto:") {
		return true, nil
	}
	if strings.HasPrefix(n, "/") && !strings.HasPrefix(n, "//") && !strings.HasPrefix(n, `/\`) {
		return true, nil
	}
	return false, nil
}

type attr struct{ name, value string }

type frame struct {
	name     string // element name as written; "" when the element is unwrapped
	html     bool   // children are XHTML (inside foreignObject)
	nsChild  bool   // child XHTML elements need an xmlns declaration
	textOnly bool
	void     bool
	isStyle  bool
}

type writer struct{ bytes.Buffer }

func (w *writer) escape(s string, inAttr bool) {
	for _, r := range s {
		switch r {
		case '&':
			w.WriteString("&amp;")
		case '<':
			w.WriteString("&lt;")
		case '>':
			w.WriteString("&gt;")
		case '"':
			if inAttr {
				w.WriteString("&quot;")
			} else {
				w.WriteRune(r)
			}
		case '\t', '\n', '\r':
			if inAttr {
				fmt.Fprintf(w, "&#%d;", r)
			} else {
				w.WriteRune(r)
			}
		default:
			w.WriteRune(r)
		}
	}
}

func (w *writer) start(name string, attrs []attr, selfClose bool) {
	w.WriteByte('<')
	w.WriteString(name)
	seen := map[string]bool{}
	for _, a := range attrs {
		if seen[a.name] {
			continue
		}
		seen[a.name] = true
		w.WriteByte(' ')
		w.WriteString(a.name)
		w.WriteString(`="`)
		w.escape(a.value, true)
		w.WriteByte('"')
	}
	if selfClose {
		w.WriteString("/>")
	} else {
		w.WriteByte('>')
	}
}

// svgAttrs validates the attributes of an SVG element. keep=false means the
// element (an <a> with an unsupported target) should be unwrapped.
func svgAttrs(el string, in []xml.Attr) (out []attr, keep bool, err error) {
	keep = true
	hasHref := false
	for _, a := range in {
		local := a.Name.Local
		lower := strings.ToLower(local)
		switch {
		case strings.HasPrefix(lower, "on"):
			return nil, false, fail("event handler attribute %q is not allowed", local)
		case a.Name.Space == "xmlns" || (a.Name.Space == "" && lower == "xmlns"):
			continue // namespace declarations; the output declares its own
		case lower == "href": // plain, xlink: or any other prefix
			switch el {
			case "a":
				ok, err := linkHref(a.Value)
				if err != nil {
					return nil, false, err
				}
				if !ok {
					keep = false
					continue
				}
			case "image", "feImage":
				if err := imageHref(a.Value); err != nil {
					return nil, false, err
				}
			default:
				if err := fragmentHref(a.Value); err != nil {
					return nil, false, err
				}
			}
			hasHref = true
			out = append(out, attr{"href", a.Value})
		case a.Name.Space != "":
			continue // namespaced attributes (xml:space, xlink:title, …)
		case el == "a" && (lower == "target" || lower == "rel"):
			continue // forced below
		case lower == "style":
			v := cleanStyle(a.Value)
			if err := checkCSS(v); err != nil {
				return nil, false, err
			}
			out = append(out, attr{local, v})
		default:
			if err := checkAttrValue(lower, a.Value); err != nil {
				return nil, false, err
			}
			out = append(out, attr{local, a.Value})
		}
	}
	if el == "a" {
		if !keep || !hasHref {
			return nil, false, nil
		}
		out = append(out, attr{"target", "_blank"}, attr{"rel", "noopener noreferrer"})
	}
	return out, true, nil
}

// htmlAttrList validates the attributes of an XHTML element inside
// foreignObject, dropping anything not in htmlAttrs.
func htmlAttrList(el string, in []xml.Attr) (out []attr, keep bool, err error) {
	keep = true
	hasHref := false
	for _, a := range in {
		local := a.Name.Local
		lower := strings.ToLower(local)
		switch {
		case strings.HasPrefix(lower, "on"):
			return nil, false, fail("event handler attribute %q is not allowed", local)
		case lower == "href":
			if el != "a" {
				continue
			}
			ok, err := linkHref(a.Value)
			if err != nil {
				return nil, false, err
			}
			if !ok {
				keep = false
				continue
			}
			hasHref = true
			out = append(out, attr{"href", a.Value})
		case a.Name.Space != "" || !htmlAttrs[lower]:
			continue
		case lower == "style":
			v := cleanStyle(a.Value)
			if err := checkCSS(v); err != nil {
				return nil, false, err
			}
			out = append(out, attr{lower, v})
		default:
			if dangerousScheme(normalize(a.Value)) {
				return nil, false, fail("attribute %q has a disallowed value", local)
			}
			out = append(out, attr{lower, a.Value})
		}
	}
	if el == "a" {
		if !keep || !hasHref {
			return nil, false, nil
		}
		out = append(out, attr{"target", "_blank"}, attr{"rel", "noopener noreferrer"})
	}
	return out, true, nil
}

// Sanitize validates data as an SVG drawing and returns a re-serialized copy
// that is safe to inline into a page or serve directly. It returns an error
// wrapping ErrUnsafe if the document is malformed or contains script,
// event handlers, external references or disallowed elements.
func Sanitize(data []byte) ([]byte, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true

	var w writer
	var stack []frame
	// <style> text is checked as a whole when the element closes: comments
	// and CDATA split it into several tokens, and dropping the comments joins
	// them, so checking each token alone would miss e.g. "@im<!---->port".
	var css strings.Builder
	roots := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fail("malformed xml: %v", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if len(stack) >= maxDepth {
				return nil, fail("document is nested too deeply")
			}
			name, space := t.Name.Local, t.Name.Space
			var parent *frame
			if len(stack) > 0 {
				parent = &stack[len(stack)-1]
				if parent.textOnly || parent.void {
					return nil, fail("<%s> may not contain elements", parent.name)
				}
			} else {
				roots++
				if name != "svg" || roots > 1 {
					return nil, fail("document root must be a single <svg> element")
				}
			}

			f := frame{name: name}
			var attrs []attr
			keep := true
			if parent != nil && parent.html {
				if space != nsXHTML || !htmlElements[name] {
					return nil, fail("element <%s> is not allowed inside foreignObject", name)
				}
				if attrs, keep, err = htmlAttrList(name, t.Attr); err != nil {
					return nil, err
				}
				f.html = true
				f.void = htmlVoid[name]
				if keep && parent.nsChild {
					attrs = append([]attr{{"xmlns", nsXHTML}}, attrs...)
				}
				f.nsChild = !keep && parent.nsChild
			} else {
				if (space != "" && space != nsSVG) || !isSVGElement(name) {
					return nil, fail("element <%s> is not allowed", name)
				}
				if attrs, keep, err = svgAttrs(name, t.Attr); err != nil {
					return nil, err
				}
				if parent == nil {
					attrs = append([]attr{{"xmlns", nsSVG}}, attrs...)
				}
				f.textOnly = textOnlySVG[name]
				f.isStyle = name == "style"
				if name == "foreignObject" {
					f.html, f.nsChild = true, true
				}
			}
			if !keep {
				f.name = "" // unwrap: children are written to the parent
			} else {
				w.start(name, attrs, f.void)
			}
			stack = append(stack, f)

		case xml.EndElement:
			f := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if f.isStyle {
				if err := checkCSS(css.String()); err != nil {
					return nil, err
				}
				w.escape(css.String(), false)
				css.Reset()
			}
			if f.name != "" && !f.void {
				w.WriteString("</")
				w.WriteString(f.name)
				w.WriteByte('>')
			}

		case xml.CharData:
			if len(stack) == 0 {
				if len(bytes.TrimSpace(t)) > 0 {
					return nil, fail("text outside the root element")
				}
				continue
			}
			top := stack[len(stack)-1]
			if top.void && len(bytes.TrimSpace(t)) > 0 {
				return nil, fail("<%s> may not contain text", top.name)
			}
			if top.isStyle {
				css.Write(t)
				continue
			}
			w.escape(string(t), false)

		case xml.Comment:
			// dropped

		case xml.Directive:
			return nil, fail("DOCTYPE/entity declarations are not allowed")

		case xml.ProcInst:
			if t.Target != "xml" {
				return nil, fail("processing instruction %q is not allowed", t.Target)
			}
			// the XML declaration is dropped
		}
	}
	if roots != 1 {
		return nil, fail("document must contain an <svg> root element")
	}
	return w.Bytes(), nil
}

// Check reports whether data would be accepted by Sanitize.
func Check(data []byte) error {
	_, err := Sanitize(data)
	return err
}
