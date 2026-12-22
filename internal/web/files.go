package web

import (
	"mime"
	"net/http"
	"strings"
	"time"
)

// filePolicy is the Content Security Policy of the files of a library,
// served at the origin self. Anything may be in a library, a page or a
// drawing with scripts too, and it is served at the origin of the console:
// the sandbox gives it an origin of its own and, without a flag, runs no
// script, sends no form and opens no window. The rest lets the browser show
// a photo, a video or a page by itself, and load nothing from elsewhere. See
// docs/adr/0010-windows-in-a-csp-sandbox.md and
// docs/adr/0067-a-library-of-files-in-each-room.md.
//
// Chrome shows a PDF in a tab so, though not in a frame that is sandboxed.
func filePolicy(self string) string {
	return "sandbox; default-src 'none'; img-src " + self + " data:; media-src " + self +
		"; style-src 'unsafe-inline'; form-action 'none'; base-uri 'none'"
}

// serveFile serves a file of a library to the console, or its thumbnail, at
// the address that preview_files gave. Browsers show the types that they
// know, and download the others.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request) {
	c := siteOf(r).cahut
	f, err := c.Library.Open(r.Context(), c.DB, r.PathValue("capability"), r.PathValue("name"), time.Now())
	if isNotFound(err) {
		http.Error(w, "This address no longer opens its file: open the file from the console again.", http.StatusNotFound)
		return
	}
	if err != nil {
		s.internal(w, "open a file of a library", err)
		return
	}
	defer f.Close()

	h := w.Header()
	h.Set("Content-Security-Policy", filePolicy(strings.TrimSuffix(s.cfg.BaseURL(c.Domain), "/")))
	// The page that a browser makes around a video has the opaque origin of
	// the sandbox, and asks for the video as another origin would. The
	// answer depends on the address alone, and on no cookie.
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer") // the address is a capability
	// The browser asks each time whether the address still opens the file:
	// what it keeps does not outlive the session.
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", `"`+f.Tag+`"`)
	h.Set("Content-Type", f.Type)
	// The name that the file gets when it is saved.
	h.Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": f.Name}))
	http.ServeContent(w, r, "", time.Time{}, f.File)
}
