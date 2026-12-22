package mediatype

import (
	"mime"
	"testing"
)

func TestOf(t *testing.T) {
	// A server whose files give other types: they change nothing to those
	// that Cahut declares.
	for ext, typ := range map[string]string{".ts": "video/mp2t", ".srt": "application/x-subrip", ".js": "application/x-javascript", ".md": "text/html"} {
		if err := mime.AddExtensionType(ext, typ); err != nil {
			t.Fatal(err)
		}
	}
	for p, want := range map[string]struct {
		typ  string
		text bool
	}{
		"index.html":           {"text/html; charset=utf-8", true},
		"css/deck.css":         {"text/css; charset=utf-8", true},
		"app.js":               {"text/javascript; charset=utf-8", true},
		"lib/three.module.mjs": {"text/javascript; charset=utf-8", true},
		"data/q3.json":         {"application/json", true},
		"data/rooms.geojson":   {"application/geo+json", true},
		"data/log.jsonl":       {"text/plain; charset=utf-8", true},
		"app.js.map":           {"application/json", true},
		"site.webmanifest":     {"application/manifest+json", true},
		"img/logo.svg":         {"image/svg+xml", true},
		"feed.xml":             {"text/xml; charset=utf-8", true},
		"notes.txt":            {"text/plain; charset=utf-8", true},
		"NOTES.MD":             {"text/markdown; charset=utf-8", true},
		"notes.markdown":       {"text/markdown; charset=utf-8", true},
		"data/q3.csv":          {"text/csv; charset=utf-8", true},
		"data/q3.tsv":          {"text/tab-separated-values; charset=utf-8", true},
		"talk.vtt":             {"text/vtt; charset=utf-8", true},
		"talk.srt":             {"text/plain; charset=utf-8", true},
		"config.yaml":          {"text/plain; charset=utf-8", true},
		"config.yml":           {"text/plain; charset=utf-8", true},
		"config.toml":          {"text/plain; charset=utf-8", true},
		"server.log":           {"text/plain; charset=utf-8", true},
		"src/app.ts":           {"text/plain; charset=utf-8", true},
		"src/app.tsx":          {"text/plain; charset=utf-8", true},
		"src/app.jsx":          {"text/plain; charset=utf-8", true},
		"img/logo.png":         {"image/png", false}, // Go gives it
		"data.no-such-type":    {Unknown, false},
		"LICENSE":              {Unknown, false},
	} {
		if typ := Of(p); typ != want.typ || IsText(typ) != want.text {
			t.Errorf("%s is %q, text %v, want %q, text %v", p, typ, IsText(typ), want.typ, want.text)
		}
	}
}

func TestIsText(t *testing.T) {
	for typ, want := range map[string]bool{
		"application/javascript": true, "application/xml": true, "application/xhtml+xml": true, "application/rss+xml": true,
		"application/ld+json": true, "text/x-python; charset=utf-8": true,
		"font/woff2": false, "application/pdf": false, "application/zip": false, "video/mp4": false, "": false,
	} {
		if IsText(typ) != want {
			t.Errorf("IsText(%q) = %v", typ, !want)
		}
	}
}
