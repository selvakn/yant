// Package svgsafe validates SVG documents before they are stored and later
// inlined into pages (drawing previews are inserted with innerHTML, including
// on public notes).
//
// It parses the document with encoding/xml, so attribute values and text are
// checked after entity/character-reference decoding, and applies an allowlist:
// only drawing elements are permitted, event-handler attributes are rejected,
// and references (href) may point only to fragments or raster data URLs.
package svgsafe

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

// allowedElements are SVG elements needed for static drawings. Anything else
// (script, foreignObject, a, iframe, animate/set, HTML elements, …) is rejected.
var allowedElements = map[string]bool{
	"svg": true, "g": true, "defs": true, "symbol": true, "use": true,
	"title": true, "desc": true, "metadata": true, "style": true,
	"path": true, "rect": true, "circle": true, "ellipse": true, "line": true,
	"polyline": true, "polygon": true, "text": true, "tspan": true, "textPath": true,
	"image": true, "clipPath": true, "mask": true, "pattern": true, "marker": true,
	"linearGradient": true, "radialGradient": true, "stop": true, "filter": true,
}

// allowedDataImages are raster data-URL types permitted in href attributes.
// SVG data URLs are excluded because they can carry their own scripts.
var allowedDataImages = []string{"data:image/png", "data:image/jpeg", "data:image/jpg", "data:image/gif", "data:image/webp"}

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

func dangerousValue(v string) bool {
	n := normalize(v)
	return strings.Contains(n, "javascript:") || strings.Contains(n, "vbscript:") ||
		strings.Contains(n, "data:text/html") || strings.Contains(n, "data:image/svg")
}

func isAllowedElement(name string) bool {
	return allowedElements[name] || (strings.HasPrefix(name, "fe") && len(name) > 2) // filter primitives
}

func checkHref(v string) error {
	n := normalize(v)
	if strings.HasPrefix(n, "#") {
		return nil
	}
	for _, p := range allowedDataImages {
		if strings.HasPrefix(n, p+";") || strings.HasPrefix(n, p+",") {
			return nil
		}
	}
	return fail("href must be a #fragment or raster data URL")
}

// checkCSS rejects style content that can fetch or execute anything beyond
// inline data (fonts embedded by Excalidraw use data: URLs).
func checkCSS(css string) error {
	n := normalize(css)
	if strings.Contains(n, "@import") || strings.Contains(n, "expression(") || dangerousValue(css) {
		return fail("disallowed css")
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

// Check returns nil if data is a well-formed SVG document that is safe to
// inline, or an error wrapping ErrUnsafe describing the first problem found.
func Check(data []byte) error {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true

	depth, roots := 0, 0
	var stack []string
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail("malformed xml: %v", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			if depth == 0 {
				roots++
				if name != "svg" || roots > 1 {
					return fail("document root must be a single <svg> element")
				}
			}
			if !isAllowedElement(name) {
				return fail("element <%s> is not allowed", name)
			}
			for _, a := range t.Attr {
				an := strings.ToLower(a.Name.Local)
				if strings.HasPrefix(an, "on") {
					return fail("event handler attribute %q is not allowed", a.Name.Local)
				}
				if an == "href" {
					if err := checkHref(a.Value); err != nil {
						return err
					}
					continue
				}
				if an == "style" {
					if err := checkCSS(a.Value); err != nil {
						return err
					}
					continue
				}
				if dangerousValue(a.Value) {
					return fail("attribute %q has a disallowed value", a.Name.Local)
				}
			}
			stack = append(stack, name)
			depth++
		case xml.EndElement:
			depth--
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 && stack[len(stack)-1] == "style" {
				if err := checkCSS(string(t)); err != nil {
					return err
				}
			} else if depth == 0 && len(bytes.TrimSpace(t)) > 0 {
				return fail("text outside the root element")
			}
		case xml.Directive:
			return fail("DOCTYPE/entity declarations are not allowed")
		case xml.ProcInst:
			if t.Target != "xml" {
				return fail("processing instruction %q is not allowed", t.Target)
			}
		}
	}
	if roots != 1 {
		return fail("document must contain an <svg> root element")
	}
	return nil
}
