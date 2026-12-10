package handlers

import (
	"encoding/json"
	"io"
	"log"
	"net/http"

	"github.com/selvakn/yant/internal/svgsafe"
)

// svgPreviewCSP applies when a preview is opened directly (the response is
// then an SVG document on the app's origin). It blocks script and every
// fetch except inline data: images and fonts. It has no effect when the
// preview is fetched and inlined into a page.
const svgPreviewCSP = "default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:; sandbox"

// readPreviewSVG reads and sanitizes an SVG preview uploaded by a browser
// drawing editor. On failure it writes a JSON error ({"error": "..."}) that
// the editor shows to the user, and returns false.
func readPreviewSVG(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxSVGBytes+1))
	if err != nil {
		writePreviewError(w, http.StatusBadRequest, "failed to read request body")
		return nil, false
	}
	if len(body) > maxSVGBytes {
		writePreviewError(w, http.StatusRequestEntityTooLarge, "drawing preview is larger than 5 MB")
		return nil, false
	}
	clean, err := svgsafe.Sanitize(body)
	if err != nil {
		writePreviewError(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	return clean, true
}

func writePreviewError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": msg}) //nolint:errcheck
}

// writePreviewSVG serves a stored SVG preview. Stored files are sanitized
// again on the way out so previews written before uploads were validated
// cannot run script; a file that fails is treated as missing, which makes
// the pages show their "preview unavailable" placeholder.
func writePreviewSVG(w http.ResponseWriter, r *http.Request, data []byte) {
	clean, err := svgsafe.Sanitize(data)
	if err != nil {
		log.Printf("drawing svg: refusing to serve stored preview %s: %v", r.URL.Path, err)
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Security-Policy", svgPreviewCSP)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(clean) //nolint:errcheck
}
