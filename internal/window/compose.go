package window

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"os"
	"slices"
	"unicode/utf8"

	"cahut.cloud/internal/mediatype"
	"cahut.cloud/internal/operation"
)

// Limits of the edits of an update. They apply in the transaction of the
// call, which holds the one write connection of the Cahut, and each reads
// its whole file: their number alone would let 500 edits of a large page
// stop the Cahut for a minute.
const (
	MaxEdits    = 500
	MaxSearched = 256 << 20 // bytes, the size of its file counted for each edit
)

// maxOnTheWay is the most that the files of a version total between two
// edits, in bytes. One edit may grow a page that the next one shrinks: the
// version that results is held to MaxSize, and this bounds the memory.
const maxOnTheWay = 2 * MaxSize

// Edit changes text inside a file that stays.
type Edit struct {
	Path    string `json:"path"`
	Find    string `json:"find" jsonschema:"exact text, which the file holds once"`
	Replace string `json:"replace,omitempty" jsonschema:"the text that takes its place; without it, the text goes"`
	All     bool   `json:"all,omitempty" jsonschema:"change every occurrence"`
}

// composed is a version of a Window made from another, and how it was made.
type composed struct {
	files   []decoded // every file of the version, by path
	size    int64     // of them all, but those of a library
	written int64     // of those that do not stay, which the disk takes anew
	copied  []string  // from skills, for the Logbook
	// How many files the update wrote, edited and removed, and how many
	// stayed.
	wrote, edited, removed, kept int
}

// compose makes the files of a new version of the Window with the given id
// from those of its version version, as tx reads it: it adds or replaces
// files, with from for those that copy a file of a skill or show one of a
// library, applies edits in order, each to what the ones before it left, and
// takes away the paths of remove. Every other file stays, and its content is
// not read. The version that results is checked whole. See
// docs/adr/0066-an-update-gives-what-changes.md.
func (s *Service) compose(ctx context.Context, tx *sql.Tx, id int64, version int, files []File, edits []Edit, remove []string, from sources) (composed, error) {
	given, _, copied, err := decodeFiles(files, from)
	if err != nil {
		return composed{}, err
	}
	if len(edits) > MaxEdits {
		return composed{}, operation.Invalidf("%d edits, more than the %d allowed: give the files that change the most whole in files", len(edits), MaxEdits)
	}
	if err := checkLists(given, edits, remove); err != nil {
		return composed{}, err
	}

	dir := s.Dir(id, version)
	held, err := listFiles(dir)
	if err != nil {
		return composed{}, err
	}
	shared, err := placed(ctx, tx, id, version)
	if err != nil {
		return composed{}, err
	}
	byPath := make(map[string]decoded, len(held)+len(given))
	for _, f := range held {
		byPath[f.Path] = decoded{path: f.Path, size: f.Size, kept: true, content: shared[f.Path].content, file: shared[f.Path].file}
	}
	for _, p := range remove {
		if _, ok := byPath[p]; !ok {
			return composed{}, operation.Invalidf("the Window has no file %q to remove", p)
		}
		delete(byPath, p)
	}
	for _, f := range given {
		byPath[f.path] = f
	}
	out := composed{copied: copied, wrote: len(given), removed: len(remove)}
	for _, f := range byPath {
		out.size += f.own()
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return composed{}, err
	}
	defer root.Close()
	var searched int64
	for i, e := range edits {
		f, ok := byPath[e.Path]
		if !ok {
			return composed{}, operation.Invalidf("edit %d: the Window has no file %q", i+1, e.Path)
		}
		if f.content != 0 {
			return composed{}, operation.Invalidf("edit %d: %q is a file of a library: place another one there with from_file, or give it whole in files", i+1, e.Path)
		}
		if searched += f.size; searched > MaxSearched {
			return composed{}, operation.Invalidf("edit %d: the edits of this call search more than %d MiB in all: give %q whole in files", i+1, MaxSearched>>20, e.Path)
		}
		if f.kept {
			text := mediatype.IsText(mediatype.Of(f.path))
			if text {
				if f.data, err = root.ReadFile(f.path); err != nil {
					return composed{}, err
				}
				text = utf8.Valid(f.data)
			}
			if !text {
				return composed{}, operation.Invalidf("edit %d: %q is not a text file: give it whole in files", i+1, e.Path)
			}
			f.kept = false
			out.edited++
		}
		if f.data, err = e.apply(i+1, f.data, maxOnTheWay-out.size); err != nil {
			return composed{}, err
		}
		out.size += int64(len(f.data)) - f.size
		f.size = int64(len(f.data))
		byPath[e.Path] = f
	}

	out.files = make([]decoded, 0, len(byPath))
	for _, f := range byPath {
		out.files = append(out.files, f)
		if f.kept {
			out.kept++
		} else {
			out.written += f.own()
		}
	}
	slices.SortFunc(out.files, func(a, b decoded) int { return cmp.Compare(a.path, b.path) })
	return out, checkWhole(out.files)
}

// checkLists refuses a path that an update names in two of its lists, or
// twice in remove: what it asks for would depend on their order.
func checkLists(files []decoded, edits []Edit, remove []string) error {
	list := map[string]string{} // the list that names each path
	for _, f := range files {
		list[f.path] = "files"
	}
	for _, e := range edits {
		if list[e.Path] == "files" {
			return operation.Invalidf("%q is in files and in edits: name it once", e.Path)
		}
		list[e.Path] = "edits"
	}
	for _, p := range remove {
		switch list[p] {
		case "":
			list[p] = "remove"
		case "remove":
			return operation.Invalidf("file %q appears twice in remove", p)
		default:
			return operation.Invalidf("%q is in %s and in remove: name it once", p, list[p])
		}
	}
	return nil
}

// apply returns text with the change of e, the edit number n of its call,
// when it grows by room bytes at most.
func (e Edit) apply(n int, text []byte, room int64) ([]byte, error) {
	if e.Find == "" {
		return nil, operation.Invalidf("edit %d: find is empty: give the text of %q to change", n, e.Path)
	}
	find, replace := []byte(e.Find), []byte(e.Replace)
	first := bytes.Index(text, find)
	if first < 0 {
		return nil, operation.Invalidf("edit %d: %q does not hold the text to find", n, e.Path)
	}
	times := 1
	if e.All {
		times = bytes.Count(text, find)
	} else if bytes.Contains(text[first+1:], find) {
		// Count leaves out a place that overlaps the one before, such as
		// the second "</div></div>" of "</div></div></div>".
		return nil, operation.Invalidf("edit %d: %q holds the text to find %d times: give more text around it, or set all", n, e.Path, max(bytes.Count(text, find), 2))
	}
	// Checked before the text is made: a short call could ask for more
	// than the server has memory.
	if grown := int64(times) * int64(len(replace)-len(find)); grown > 0 && grown > room {
		return nil, operation.Invalidf("edit %d: with this change the files total more than %d MiB, and a Window holds %d MiB at most", n, maxOnTheWay>>20, MaxSize>>20)
	}
	if e.All {
		return bytes.ReplaceAll(text, find, replace), nil
	}
	return slices.Concat(text[:first], replace, text[first+len(find):]), nil
}
