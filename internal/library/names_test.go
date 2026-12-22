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

		// A name that is cut ends with something to see, as any other.
		strings.Repeat("a", 254) + " b": strings.Repeat("a", 254),

		// What nobody sees may show a name for another, or hide a text that
		// an AI reads.
		"a\u202Egpj.exe":           "agpj.exe",
		"a\u2066\u2069\u200F.jpg":  "a.jpg",
		"te\u200Bam\uFEFF.jpg":     "team.jpg",
		"soft\u00ADware.pdf":       "software.pdf",
		"a\U000E0068\U000E0069.md": "a.md",
		"two\u2028lines.txt":       "two lines.txt",
		// Every space is the one that people and AIs type. macOS writes
		// another before the AM and PM of its screenshots.
		"at 6.04.12\u202FPM.png":                 "at 6.04.12 PM.png",
		"\u3000a\u00A0b\u2009c\u2003d\u3000.txt": "a b c d .txt",
		"\u00A0":                                 "file",
		"team\u3164.jpg":                         "team.jpg", // a letter that shows nothing
		"\u200B.env":                             "env",
		"\u200D.env":                             "env",
		"\u200D":                                 "file",
		// Emoji and Persian need the characters that join, or do not.
		"👩\u200D🚀.png":      "👩\u200D🚀.png",
		"می\u200Cخواهم.pdf": "می\u200Cخواهم.pdf",
	} {
		if got := cleanName(name); got != want {
			t.Errorf("cleanName(%q) = %q, want %q", name, got, want)
		}
		// A file is found by the name that the library gave it.
		if again := cleanName(want); again != want {
			t.Errorf("cleanName(%q) = %q, and not itself", want, again)
		}
	}
}

// TestNameKey says which names are the same in a library: those that differ
// by their case or their Unicode form, letter for letter and in no
// particular language.
func TestNameKey(t *testing.T) {
	for _, tt := range []struct {
		a, b string
		same bool
	}{
		{"Équipe.JPG", "équipe.jpg", true},
		{"E\u0301quipe.jpg", "équipe.jpg", true},
		{"J\u030C.txt", "\u01F0.txt", true}, // composed in lowercase only
		{"İstanbul.jpg", "istanbul.jpg", true},
		{"I\u0307stanbul.jpg", "istanbul.jpg", true},
		{"STRAẞE.jpg", "straße.jpg", true},
		{"ΟΔΟΣ.jpg", "οδος.jpg", true}, // the sigma that ends a word
		{"ΟΔΟΣ.jpg", "οδοσ.jpg", true},
		{"\u00B5m.jpg", "\u03BCm.jpg", true}, // the micro sign, and the letter mu
		{"\u00B5m.jpg", "\u039Cm.jpg", true},
		{"strasse.jpg", "straße.jpg", false},
		{"ısı.jpg", "isi.jpg", false},
		{"equipe.jpg", "équipe.jpg", false},
	} {
		if same := nameKey(tt.a) == nameKey(tt.b); same != tt.same {
			t.Errorf("%q and %q are the same name: %t, want %t", tt.a, tt.b, same, tt.same)
		}
		// A search finds a name in all of its writings.
		if tt.same && (!holds(tt.a, wordsOf(tt.b)) || !holds(tt.b, wordsOf(tt.a))) {
			t.Errorf("a search of %q does not find %q, or the other way round", tt.a, tt.b)
		}
	}
}
