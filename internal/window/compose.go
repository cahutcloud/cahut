package window

import (
	"bytes"
	"cmp"
	"os"
	"slices"
	"unicode/utf8"

	"cahut.cloud/internal/operation"
)

// MaxEdits is the most edits that an update takes. Each reads the whole
// text of its file, in the transaction of the call, which the rest of the
// Cahut waits for.
const MaxEdits = 500

// Edit changes text inside a file that stays.
type Edit struct {
	Path    string `json:"path"`
	Find    string `json:"find" jsonschema:"exact text, which the file holds once"`
	Replace string `json:"replace,omitempty" jsonschema:"the text that takes its place; without it, the text goes"`
	All     bool   `json:"all,omitempty" jsonschema:"change every occurrence"`
}

// composed is a version of a Window made from another, and how it was made.
type composed struct {
	files  []decoded // every file of the version, by path
	size   int64
	copied []string // from skills, for the Logbook
	// How many files the update wrote, edited and removed, and how many
	// stayed.
	wrote, edited, removed, kept int
}

// compose makes the files of a new version of the Window with the given id
// from those of its version version: it adds or replaces files, with from
// for those that copy a file of a skill, applies edits in order, each to
// what the ones before it left, and takes away the paths of remove. Every
// other file stays, and its content is not read. The version that results
// is checked whole. See docs/adr/0066-an-update-gives-what-changes.md.
func (s *Service) compose(id int64, version int, files []File, edits []Edit, remove []string, from copier) (composed, error) {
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
	held, err := listFiles(dir, false)
	if err != nil {
		return composed{}, err
	}
	byPath := make(map[string]decoded, len(held)+len(given))
	for _, f := range held {
		byPath[f.Path] = decoded{path: f.Path, size: f.Size, kept: true}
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
		out.size += f.size
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return composed{}, err
	}
	defer root.Close()
	for i, e := range edits {
		f, ok := byPath[e.Path]
		if !ok {
			return composed{}, operation.Invalidf("edit %d: the Window has no file %q", i+1, e.Path)
		}
		if f.kept {
			text := isText(mediaType(f.path))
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
		if f.data, err = e.apply(i+1, f.data, MaxSize-out.size); err != nil {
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
	find := []byte(e.Find)
	times := bytes.Count(text, find)
	if times == 1 && bytes.Index(text, find) != bytes.LastIndex(text, find) {
		// Count leaves out a place that overlaps the one before, such as
		// the second "</div></div>" of "</div></div></div>".
		times = 2
	}
	switch {
	case times == 0:
		return nil, operation.Invalidf("edit %d: %q does not hold the text to find", n, e.Path)
	case times > 1 && !e.All:
		return nil, operation.Invalidf("edit %d: %q holds the text to find %d times: give more text around it, or set all", n, e.Path, times)
	}
	// Checked before the text is made: a short call could ask for more
	// than the server has memory.
	if grown := int64(times) * int64(len(e.Replace)-len(e.Find)); grown > 0 && grown > room {
		return nil, errTooLarge
	}
	return bytes.ReplaceAll(text, find, []byte(e.Replace)), nil
}
