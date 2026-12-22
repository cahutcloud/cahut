package window

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"cahut.cloud/internal/disk"
	"cahut.cloud/internal/library"
	"cahut.cloud/internal/mediatype"
	"cahut.cloud/internal/operation"
	"cahut.cloud/internal/skill"
)

// Limits of a publication.
const (
	MaxFiles = 500
	MaxSize  = 32 << 20 // bytes, all files decoded, but those of a library
)

// MaxContent is the most that get_window returns of the contents of files,
// in bytes, before the base64 of those that are not text.
const MaxContent = 4 << 20

// errTooLarge refuses a version whose files pass MaxSize.
var errTooLarge = operation.Invalidf("files total more than %d MiB", MaxSize>>20)

// decoded is a file of a version of a Window.
type decoded struct {
	path string
	size int64
	data []byte // nil for a file that is kept, and for one of a library
	kept bool   // the file stays as it is in the version before, which writeVersion links to

	// For a file of a library, the id of what it holds; the uid of that,
	// when the call places it; and the id of the file in its library, zero
	// once it is deleted there.
	content int64
	uid     string
	file    int64
}

// own returns the size of f as that of a Window counts it: a file of a
// library, which the disk keeps once for all, weighs nothing there.
func (f decoded) own() int64 {
	if f.content != 0 {
		return 0
	}
	return f.size
}

// sources give the files that a publication names in place of giving their
// contents.
type sources struct {
	// skill returns the bytes of the file of a skill that a file copies with
	// from_skill, and what the Logbook keeps of it.
	skill func(ref string) ([]byte, string, error)
	// library returns the file of a library that a file shows with from_file.
	library func(ref string) (library.Found, error)
}

// sourcesOf returns the sources of the call c, which reads the skills and
// the libraries that the person it acts for reads.
func sourcesOf(ctx context.Context, c *operation.Call) sources {
	return sources{skill: fromSkills(ctx, c), library: fromLibraries(ctx, c)}
}

// fromSkills finds the files that a publication copies from skills. See
// docs/adr/0064-the-skills-of-a-cahut.md.
func fromSkills(ctx context.Context, c *operation.Call) func(ref string) ([]byte, string, error) {
	return func(ref string) ([]byte, string, error) {
		f, logged, err := skill.FileOf(ctx, c, ref)
		return f.Content, logged, err
	}
}

// decode checks the files of a publication and decodes their contents, with
// from for those that copy a file of a skill or show one of a library. It
// returns too their size, but that of the files of a library, and what the
// Logbook keeps of the files copied.
func decode(files []File, from sources) ([]decoded, int64, []string, error) {
	if len(files) == 0 {
		return nil, 0, nil, operation.Invalidf("files is empty: publish at least index.html")
	}
	out, size, copied, err := decodeFiles(files, from)
	if err != nil {
		return nil, 0, nil, err
	}
	if err := checkWhole(out); err != nil {
		return nil, 0, nil, err
	}
	return out, size, copied, nil
}

// decodeFiles decodes the files that a call gives, as decode does, whether
// or not they make a whole version. It stops at the limits of one, before
// it holds more in memory.
func decodeFiles(files []File, from sources) ([]decoded, int64, []string, error) {
	if len(files) > MaxFiles {
		return nil, 0, nil, tooManyFiles(len(files))
	}
	var copied []string
	out := make([]decoded, 0, len(files))
	seen := map[string]bool{}
	var size int64
	for _, f := range files {
		if err := checkPath(f.Path); err != nil {
			return nil, 0, nil, err
		}
		if seen[f.Path] {
			return nil, 0, nil, operation.Invalidf("file %q appears twice", f.Path)
		}
		seen[f.Path] = true
		given := 0
		for _, source := range []string{f.Content, f.FromSkill, f.FromFile} {
			if source != "" {
				given++
			}
		}
		if given != 1 {
			return nil, 0, nil, operation.Invalidf("file %q: give one of content, from_skill and from_file", f.Path)
		}

		var data []byte
		switch {
		case f.FromFile != "":
			found, err := from.library(f.FromFile)
			if err != nil {
				return nil, 0, nil, fmt.Errorf("file %q: %w", f.Path, err)
			}
			out = append(out, decoded{path: f.Path, size: found.Size, content: found.Content, uid: found.UID, file: found.ID})
			continue
		case f.FromSkill != "":
			var logged string
			var err error
			if data, logged, err = from.skill(f.FromSkill); err != nil {
				return nil, 0, nil, fmt.Errorf("file %q: %w", f.Path, err)
			}
			copied = append(copied, logged)
		default:
			switch f.Encoding {
			case "", "utf-8", "utf8":
				data = []byte(f.Content)
			case "base64":
				var err error
				if data, err = base64.StdEncoding.DecodeString(f.Content); err != nil {
					return nil, 0, nil, operation.Invalidf("file %q: content is not valid base64", f.Path)
				}
			default:
				return nil, 0, nil, operation.Invalidf("file %q: encoding %q, use utf-8 or base64", f.Path, f.Encoding)
			}
		}
		size += int64(len(data))
		if size > MaxSize {
			return nil, 0, nil, errTooLarge
		}
		out = append(out, decoded{path: f.Path, size: int64(len(data)), data: data})
	}
	return out, size, copied, nil
}

// checkWhole checks the files of a whole version, given by the call or kept
// from the version before.
func checkWhole(files []decoded) error {
	if len(files) > MaxFiles {
		return tooManyFiles(len(files))
	}
	var size int64
	paths := map[string]string{} // by lowercase path, so that no two files collide on a case-insensitive disk
	for _, f := range files {
		if size += f.own(); size > MaxSize {
			return errTooLarge
		}
		key := strings.ToLower(f.path)
		if other, ok := paths[key]; ok {
			return operation.Invalidf("%q and %q differ by their case alone", other, f.path)
		}
		paths[key] = f.path
	}
	if _, ok := paths["index.html"]; !ok {
		return operation.Invalidf("index.html is missing: it is the page that opens")
	}
	for _, f := range files {
		for dir := path.Dir(f.path); dir != "."; dir = path.Dir(dir) {
			if _, ok := paths[strings.ToLower(dir)]; ok {
				return operation.Invalidf("%q is both a file and the folder of %q", dir, f.path)
			}
		}
	}
	return nil
}

// tooManyFiles refuses a version of n files.
func tooManyFiles(n int) error {
	return operation.Invalidf("%d files, more than the %d allowed", n, MaxFiles)
}

// checkPath accepts clean, relative paths with / as separator, and no
// hidden or special parts.
func checkPath(p string) error {
	switch {
	case p == "":
		return operation.Invalidf("a file has an empty path")
	case len(p) > 255:
		return operation.Invalidf("path %.40q... is longer than 255 bytes", p)
	case !utf8.ValidString(p) || strings.ContainsFunc(p, unicode.IsControl) || strings.Contains(p, `\`):
		return operation.Invalidf("path %q: use printable characters and / as separator", p)
	case path.IsAbs(p) || path.Clean(p) != p:
		return operation.Invalidf("path %q: use a clean relative path, such as img/logo.svg", p)
	}
	for _, part := range strings.Split(p, "/") {
		if strings.HasPrefix(part, ".") {
			return operation.Invalidf("path %q: no part may start with a dot", p)
		}
	}
	return nil
}

// linkFile makes newname a hard link to oldname, both in root. Tests replace
// it.
var linkFile = (*os.Root).Link

// writeVersion writes files as the version version of the Window with the
// given id, whose folder must not exist yet. A file that is kept becomes a
// link to that of the version from, which costs the disk nothing, or a copy
// where the file system has no hard links, which stops once ctx is done. The
// writes go through an os.Root, so that no path can leave the folder of the
// version; the library places its own files, at paths that checkPath
// accepted.
//
// Versions share the files that stay, and the library those that it places:
// no file changes once it is written.
func (s *Service) writeVersion(ctx context.Context, id int64, version, from int, files []decoded) error {
	window := filepath.Dir(s.Dir(id, version))
	if err := os.MkdirAll(window, 0o750); err != nil {
		return err
	}
	root, err := os.OpenRoot(window)
	if err != nil {
		return err
	}
	defer root.Close()
	name, before := strconv.Itoa(version), strconv.Itoa(from)
	if err := root.Mkdir(name, 0o750); err != nil {
		return err
	}
	dir, err := root.OpenRoot(name)
	if err != nil {
		return err
	}
	defer dir.Close()
	for _, f := range files {
		if d := path.Dir(f.path); d != "." {
			if err := dir.MkdirAll(d, 0o750); err != nil {
				return err
			}
		}
		switch {
		case f.kept:
			err = keepFile(ctx, root, before, name, f)
		case f.content != 0:
			if err = s.files.Place(ctx, f.uid, f.size, filepath.Join(window, name, filepath.FromSlash(f.path))); err != nil {
				err = fmt.Errorf("file %q: %w", f.path, err)
			}
		default:
			err = createFile(dir, f.path, bytes.NewReader(f.data))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// keepFile has the version to of a Window, whose folder is root, show the
// file f as the version from does.
func keepFile(ctx context.Context, root *os.Root, from, to string, f decoded) error {
	old, kept := path.Join(from, f.path), path.Join(to, f.path)
	if linkFile(root, old, kept) == nil {
		return nil
	}
	// A file of a library may weigh far more than what a call may write, for
	// which the disk was checked.
	if f.content != 0 {
		if err := disk.Check(root.Name(), f.size); err != nil {
			return err
		}
	}
	return copyFile(ctx, root, old, kept)
}

// copyFile copies the file oldname to a new file, newname, both in root,
// until ctx is done.
func copyFile(ctx context.Context, root *os.Root, oldname, newname string) error {
	f, err := root.Open(oldname)
	if err != nil {
		return err
	}
	defer f.Close()
	return createFile(root, newname, &boundReader{ctx: ctx, r: f})
}

// boundReader stops the copy that reads it once its context is done.
type boundReader struct {
	ctx context.Context
	r   io.Reader
}

func (b *boundReader) Read(p []byte) (int, error) {
	if err := b.ctx.Err(); err != nil {
		return 0, err
	}
	return b.r.Read(p)
}

// createFile writes what r holds to a new file of root. It fails when the
// file exists, rather than write over one that another version shares.
func createFile(root *os.Root, name string, r io.Reader) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// listFiles lists the files under dir, without their contents.
func listFiles(dir string) ([]FileInfo, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	fsys := root.FS()

	files := []FileInfo{}
	err = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		files = append(files, FileInfo{Path: p, Size: info.Size(), Type: mediatype.Of(p)})
		return nil
	})
	return files, err
}

// readContents fills in the contents of the files at paths, among files,
// which listFiles gave for dir: text as UTF-8, anything else in base64.
// Without paths, it fills in those of every text file, and leaves the others
// as they are. It gives the content of no file of a library, however it is
// asked for: files say which they are.
func readContents(dir string, files []FileInfo, paths []string) error {
	held := make(map[string]*FileInfo, len(files))
	for i := range files {
		held[files[i].Path] = &files[i]
	}
	asked := map[string]*FileInfo{}
	for _, p := range paths {
		f, ok := held[p]
		if !ok {
			return operation.NotFoundf("the Window has no file %q", p)
		}
		if !f.Library {
			asked[p] = f
		}
	}
	if len(paths) == 0 {
		for p, f := range held {
			if mediatype.IsText(f.Type) && !f.Library {
				asked[p] = f
			}
		}
	}
	var size int64
	for _, f := range files {
		if asked[f.Path] == nil {
			continue
		}
		if f.Size > MaxContent {
			return operation.Invalidf("%q alone holds %d bytes, more than the %d that a call returns: leave it out, and name the other files in paths", f.Path, f.Size, MaxContent)
		}
		size += f.Size
	}
	if size > MaxContent {
		return operation.Invalidf("the files asked for hold %d bytes, more than the %d that a call returns: name fewer files in paths", size, MaxContent)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for p, f := range asked {
		data, err := root.ReadFile(p)
		if err != nil {
			return err
		}
		switch {
		case mediatype.IsText(f.Type) && utf8.Valid(data):
			f.Content, f.Encoding = string(data), "utf-8"
		case len(paths) > 0:
			f.Content, f.Encoding = base64.StdEncoding.EncodeToString(data), "base64"
		}
	}
	return nil
}
