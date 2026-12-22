// Package mediatype gives the media type of a file from its name.
//
// Go knows few types by itself, and reads the others from the files of the
// machine, which differ from one server to the next. The text files that
// Windows and skills commonly hold have their type here, so that an AI
// reads and edits them, and that readers get them, in the same way on every
// server. So do the photos, the videos and the sounds of phones and cameras
// that Go does not know, or that servers name differently: a browser shows
// them under their type only.
package mediatype

import (
	"mime"
	"path"
	"strings"
)

// Unknown is the type of a file whose name says nothing of what it holds.
const Unknown = "application/octet-stream"

const plain = "text/plain; charset=utf-8"

// types holds the types that depend on no server, by extension. Those of
// source code and of settings are plain text, which no browser runs.
var types = map[string]string{
	// As Go gives them, where no file of the server says otherwise.
	".css":  "text/css; charset=utf-8",
	".csv":  "text/csv; charset=utf-8",
	".htm":  "text/html; charset=utf-8",
	".html": "text/html; charset=utf-8",
	".ics":  "text/calendar; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".json": "application/json",
	".mjs":  "text/javascript; charset=utf-8",
	".svg":  "image/svg+xml",
	".txt":  plain,
	".vtt":  "text/vtt; charset=utf-8",
	".xml":  "text/xml; charset=utf-8",

	// Go does not know these.
	".geojson":     "application/geo+json",
	".jsonl":       plain,
	".jsx":         plain,
	".log":         plain,
	".map":         "application/json",
	".markdown":    "text/markdown; charset=utf-8",
	".md":          "text/markdown; charset=utf-8",
	".srt":         plain,
	".toml":        plain,
	".ts":          plain, // TypeScript: many servers take it for a video
	".tsv":         "text/tab-separated-values; charset=utf-8",
	".tsx":         plain,
	".webmanifest": "application/manifest+json",
	".yaml":        plain,
	".yml":         plain,

	// Photos, videos and sounds.
	".3gp":  "video/3gpp",
	".avi":  "video/x-msvideo",
	".dng":  "image/x-adobe-dng",
	".heic": "image/heic",
	".heif": "image/heic",
	".hif":  "image/heic",
	".m4a":  "audio/mp4", // as Go gives it, and .wav: some servers say otherwise
	".m4v":  "video/mp4",
	".mov":  "video/quicktime",
	".wav":  "audio/wav",
}

// Of returns the media type of the file at p, from its extension, or
// Unknown.
func Of(p string) string {
	ext := path.Ext(p)
	if t, ok := types[strings.ToLower(ext)]; ok {
		return t
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return Unknown
}

// IsText reports whether a file of the media type t reads as text.
func IsText(t string) bool {
	t, _, _ = strings.Cut(t, ";")
	switch t {
	case "application/json", "application/javascript", "application/xml":
		return true
	}
	return strings.HasPrefix(t, "text/") || strings.HasSuffix(t, "+json") || strings.HasSuffix(t, "+xml")
}
