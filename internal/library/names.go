package library

import (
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

// cleanName returns name as the library keeps it: composed, without what
// the path of a file in a Window refuses. It never refuses: a file is never
// lost for its name.
func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case r == '/' || r == '\\':
			return '-'
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, strings.ToValidUTF8(name, "\uFFFD"))
	name = strings.TrimLeftFunc(norm.NFC.String(name), func(r rune) bool { return r == '.' || unicode.IsSpace(r) })
	name = strings.TrimRightFunc(name, unicode.IsSpace)
	if name == "" {
		return noName
	}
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
		stem = stem[:most]
	}
	return stem + ext
}

// nameKey returns what two names of a library may not share: the name
// composed and in lowercase, for macOS decomposes the names of its files,
// and people write them in any case.
func nameKey(name string) string {
	return norm.NFC.String(strings.ToLower(norm.NFC.String(name)))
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
