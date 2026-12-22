package library

import (
	"strings"
	"testing"
)

func TestCleanName(t *testing.T) {
	for name, want := range map[string]string{
		"team.jpg":                         "team.jpg",
		`a/b\c.jpg`:                        "a-b-c.jpg",
		".env":                             "env",
		"":                                 "file",
		" .. ":                             "file",
		" photo.jpg ":                      "photo.jpg",
		"a\x00\n.jpg":                      "a.jpg",
		"a\xff.jpg":                        "a\uFFFD.jpg",
		"e\u0301quipe.jpg":                 "équipe.jpg", // as macOS writes it
		strings.Repeat("é", 150) + ".jpeg": strings.Repeat("é", 125) + ".jpeg",

		// What nobody sees may show a name for another, or hide a text that
		// an AI reads.
		"a\u202Egpj.exe":           "agpj.exe",
		"a\u2066\u2069\u200F.jpg":  "a.jpg",
		"te\u200Bam\uFEFF.jpg":     "team.jpg",
		"soft\u00ADware.pdf":       "software.pdf",
		"a\U000E0068\U000E0069.md": "a.md",
		"two\u2028lines.txt":       "two lines.txt",
		"team\u3164.jpg":           "team.jpg", // a letter that shows nothing
		"\u200B.env":               "env",
		"\u200D.env":               "env",
		"\u200D":                   "file",
		// Emoji and Persian need the characters that join, or do not.
		"👩\u200D🚀.png":      "👩\u200D🚀.png",
		"می\u200Cخواهم.pdf": "می\u200Cخواهم.pdf",
	} {
		if got := cleanName(name); got != want {
			t.Errorf("cleanName(%q) = %q, want %q", name, got, want)
		}
	}
}
