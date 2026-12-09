package svgsafe

import (
	"errors"
	"testing"
)

func TestCheck_AllowsDrawings(t *testing.T) {
	ok := map[string]string{
		"minimal":    `<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
		"xml decl":   "\xef\xbb\xbf<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<svg xmlns=\"http://www.w3.org/2000/svg\"><rect x=\"1\" y=\"1\" width=\"5\" height=\"5\"/></svg>",
		"comment":    `<!-- svg-source:excalidraw --><svg xmlns="http://www.w3.org/2000/svg"><g><path d="M0 0L1 1"/></g></svg>`,
		"text":       `<svg xmlns="http://www.w3.org/2000/svg"><text><tspan x="0" y="10">phase one = done &amp; onward</tspan></text></svg>`,
		"font style": `<svg xmlns="http://www.w3.org/2000/svg"><defs><style class="style-fonts">@font-face{font-family:Excalifont;src:url(data:font/woff2;base64,AAAA);}</style></defs></svg>`,
		"fragment":   `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><defs><marker id="m"/></defs><use xlink:href="#m"/><path marker-end="url(#m)"/></svg>`,
		"png image":  `<svg xmlns="http://www.w3.org/2000/svg"><image href="data:image/png;base64,iVBOR" width="10" height="10"/></svg>`,
		"filter":     `<svg xmlns="http://www.w3.org/2000/svg"><filter id="f"><feGaussianBlur stdDeviation="2"/></filter></svg>`,
		"inline css": `<svg xmlns="http://www.w3.org/2000/svg"><rect style="fill:#fff;stroke:url(#g)"/></svg>`,
	}
	for name, svg := range ok {
		if err := Check([]byte(svg)); err != nil {
			t.Errorf("%s: unexpected error %v", name, err)
		}
	}
}

func TestCheck_RejectsUnsafe(t *testing.T) {
	bad := map[string]string{
		"script":            `<svg><script>alert(1)</script></svg>`,
		"onload":            `<svg onload="alert(1)"></svg>`,
		"onclick upper":     `<svg><rect ONCLICK="alert(1)"/></svg>`,
		"foreignObject":     `<svg><foreignObject><div/></foreignObject></svg>`,
		"anchor":            `<svg><a href="https://example.com"><text>x</text></a></svg>`,
		"entity js href":    `<svg><image href="java&#115;cript:alert(document.domain)"/></svg>`,
		"tab js href":       "<svg><use href=\"java\tscript:alert(1)\"/></svg>",
		"xlink js":          `<svg xmlns:xlink="http://www.w3.org/1999/xlink"><use xlink:href="javascript:alert(1)"/></svg>`,
		"svg data href":     `<svg><image href="data:image/svg+xml;base64,PHN2Zz4="/></svg>`,
		"external href":     `<svg><image href="https://evil.example/x.png"/></svg>`,
		"animate":           `<svg><animate attributeName="href" to="javascript:alert(1)"/></svg>`,
		"set":               `<svg><set attributeName="onmouseover" to="alert(1)"/></svg>`,
		"js in attr":        `<svg><rect fill="url(javascript:alert(1))"/></svg>`,
		"css import":        `<svg><style>@import url(https://evil.example/x.css);</style></svg>`,
		"css remote url":    `<svg><style>rect{fill:url(https://evil.example/t)}</style></svg>`,
		"inline css remote": `<svg><rect style="background:url(https://evil.example)"/></svg>`,
		"doctype":           `<!DOCTYPE svg [<!ENTITY x "javascript:">]><svg></svg>`,
		"html root":         `<html><svg></svg></html>`,
		"two roots":         `<svg></svg><svg></svg>`,
		"not xml":           `{"type":"excalidraw"}`,
		"unclosed":          `<svg xmlns="http://www.w3.org/2000/svg">`,
		"empty":             ``,
		"xhtml ns script":   `<svg xmlns:h="http://www.w3.org/1999/xhtml"><h:script>alert(1)</h:script></svg>`,
		"stylesheet PI":     `<?xml-stylesheet href="https://evil.example/x.xsl"?><svg></svg>`,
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
