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

// TestTypesOfMedia checks the photos, the videos and the sounds that phones
// and cameras give, some of which neither Go nor many servers know: a
// browser shows a file of a Window only under its type.
func TestTypesOfMedia(t *testing.T) {
	for ext, typ := range map[string]string{".mov": "application/x-server", ".heic": "application/x-server", ".m4a": "audio/mpeg", ".wav": "audio/x-wav"} {
		if err := mime.AddExtensionType(ext, typ); err != nil {
			t.Fatal(err)
		}
	}
	for p, want := range map[string]string{
		"IMG_4213.MOV":  "video/quicktime",
		"clip.m4v":      "video/mp4",
		"clip.mp4":      "video/mp4",
		"clip.webm":     "video/webm",
		"clip.3gp":      "video/3gpp",
		"clip.avi":      "video/x-msvideo",
		"IMG_4213.HEIC": "image/heic",
		"photo.heif":    "image/heic",
		"photo.hif":     "image/heic",
		"photo.avif":    "image/avif",
		"photo.webp":    "image/webp",
		"photo.dng":     "image/x-adobe-dng",
		"photo.jpg":     "image/jpeg",
		"photo.jpeg":    "image/jpeg",
		"photo.png":     "image/png",
		"photo.gif":     "image/gif",
		"scan.tif":      "image/tiff",
		"memo.m4a":      "audio/mp4",
		"memo.mp3":      "audio/mpeg",
		"memo.wav":      "audio/wav",
		"tarifs.pdf":    "application/pdf",
	} {
		if typ := Of(p); typ != want || IsText(typ) {
			t.Errorf("%s is %q, want %q", p, typ, want)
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
