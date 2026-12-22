package library

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	// maxName is the length of a name in bytes, as that of a path in a
	// Window.
	maxName = 255
	// maxExtension is the length up to which the end of a name, from its
	// last dot, is an extension, which a cut keeps.
	maxExtension = 16
	// noName names a file that comes without a name.
	noName = "file"
)

// The characters that join the letters around them, or keep them apart, in
// emoji and in scripts such as Persian and Hindi.
const (
	joiner    = '\u200D'
	nonJoiner = '\u200C'
)

// blank reports whether r shows nothing at an end of a name: a space, or a
// character that joins what is around it.
func blank(r rune) bool {
	return unicode.IsSpace(r) || r == joiner || r == nonJoiner
}

// cleanName returns name as the library keeps it: composed, without what
// the path of a file in a Window refuses, nor what nobody sees. It never
// refuses: a file is never lost for its name.
func cleanName(name string) string {
	return cmp.Or(clean(name), noName)
}

// clean returns name as cleanName does, or nothing when nothing is left of
// it, for the calls that name a file: they do not mean the one that came
// without a name. It leaves the names of the library as they are.
func clean(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case r == '/' || r == '\\':
			return '-'
		case r == joiner || r == nonJoiner:
			return r
		case unicode.In(r, unicode.Z):
			// The one that people and AIs type, for every space, and for the
			// ends of lines and paragraphs: macOS writes a narrow one before
			// the PM of its screenshots, and nobody would find them.
			return ' '
		case unicode.Is(unicode.Prepended_Concatenation_Mark, r):
			return r // the marks that enclose Arabic numbers, which show
		case unicode.In(r, unicode.Cc, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point):
			// The marks of direction show a name in another order, such as
			// an .exe as a .jpg, and the tags hide a text that an AI reads.
			return -1
		}
		return r
	}, strings.ToValidUTF8(name, "\uFFFD"))
	name = strings.TrimLeftFunc(norm.NFC.String(name), func(r rune) bool { return r == '.' || blank(r) })
	name = strings.TrimRightFunc(name, blank)
	return numbered(name, 1)
}

// numbered returns name for the nth file that bears it: photo.jpg, then
// photo-2.jpg. It cuts it before its extension when it is too long.
func numbered(name string, n int) string {
	ext := path.Ext(name)
	if len(ext) > maxExtension || strings.Contains(ext, " ") {
		ext = "" // the end of a sentence
	}
	stem := strings.TrimSuffix(name, ext)
	if n > 1 {
		ext = fmt.Sprintf("-%d%s", n, ext)
	}
	if most := maxName - len(ext); len(stem) > most {
		for most > 0 && !utf8.RuneStart(stem[most]) {
			most--
		}
		stem = strings.TrimRightFunc(stem[:most], blank)
	}
	return stem + ext
}

// nameKey returns what two names of a library may not share: the name
// composed and in lowercase, for macOS decomposes the names of its files,
// and people write them in any case. Each letter has the lowercase that
// Unicode gives it alone, in no language: İ is an i as I is, the Turkish ı
// is another letter, and ß is not ss. Lowercase may compose what uppercase
// does not.
func nameKey(name string) string {
	return norm.NFC.String(strings.Map(lower, norm.NFC.String(name)))
}

// lower returns the lowercase of r, and one for the letters that have two
// under one uppercase: ς ends the Greek words that σ does not, and the micro
// sign is a mu.
func lower(r rune) rune {
	switch r {
	case 'ς':
		return 'σ'
	case '\u00B5':
		return '\u03BC'
	}
	return unicode.ToLower(r)
}

// freeName returns the name that a file called name takes in the Room room:
// its own, or the first free one among name-2, name-3 and so on. Called in
// the transaction that adds the file, it gives each name once.
func freeName(ctx context.Context, tx *sql.Tx, room int64, name string) (string, error) {
	for n := 1; ; n++ {
		free := numbered(name, n)
		var taken bool
		err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM library_files WHERE room_id = ? AND name_key = ?)",
			room, nameKey(free)).Scan(&taken)
		if err != nil || !taken {
			return free, err
		}
	}
}
