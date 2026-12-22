package window

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"cahut.cloud/internal/operation"
	"cahut.cloud/internal/skill"
)

// MinFreeSpace is the space that a publication leaves free on the disk of
// the server, which all its Cahuts and their databases share: below it, a
// Cahut refuses to publish, rather than let a full disk stop them all.
// Quotas for each Cahut come after the V0.
const MinFreeSpace = 1 << 30

// freeSpace returns the bytes free for Cahut on the disk that holds dir,
// or on that of its nearest folder that exists. Tests replace it.
var freeSpace = func(dir string) (uint64, error) {
	for {
		var st syscall.Statfs_t
		err := syscall.Statfs(dir, &st)
		if err == nil {
			// The size of a block is an int64 on Linux and a uint32 on
			// macOS: its text reads the same on both.
			block, err := strconv.ParseUint(fmt.Sprint(st.Bsize), 10, 64)
			return st.Bavail * block, err
		}
		if parent := filepath.Dir(dir); parent != dir && errors.Is(err, fs.ErrNotExist) {
			dir = parent
			continue
		}
		return 0, err
	}
}

// checkSpace refuses a publication of size bytes when the disk is short of
// space.
func (s *Service) checkSpace(size int64) error {
	free, err := freeSpace(s.dir)
	if err != nil {
		return err
	}
	if free < MinFreeSpace+uint64(size) { //nolint:gosec // size is positive
		return operation.Invalidf("the disk of the server is almost full, with %d MiB free: nothing was published. "+
			"Ask its administrator to make room, or purge Windows from the trash", free>>20)
	}
	return nil
}

// Limits of a publication.
const (
	MaxFiles = 500
	MaxSize  = 32 << 20 // bytes, all files decoded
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
	data []byte // nil for a file that is kept
	kept bool   // the file stays as it is in the version before, which writeVersion links to
}

// copier returns the bytes of the file of a skill that a file of a
// publication copies with from_skill, and what the Logbook keeps of it.
type copier func(ref string) ([]byte, string, error)

// fromSkills is the copier of the call c, which reads the skills that the
// person it acts for reads. See docs/adr/0064-the-skills-of-a-cahut.md.
func fromSkills(ctx context.Context, c *operation.Call) copier {
	return func(ref string) ([]byte, string, error) {
		f, logged, err := skill.FileOf(ctx, c, ref)
		return f.Content, logged, err
	}
}

// decode checks the files of a publication and decodes their contents,
// with from for those that copy a file of a skill. It returns too what the
// Logbook keeps of the files copied.
func decode(files []File, from copier) ([]decoded, int64, []string, error) {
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
func decodeFiles(files []File, from copier) ([]decoded, int64, []string, error) {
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

		var data []byte
		switch {
		case f.FromSkill != "" && f.Content != "":
			return nil, 0, nil, operation.Invalidf("file %q: give its content or from_skill, not both", f.Path)
		case f.FromSkill != "":
			var logged string
			var err error
			if data, logged, err = from(f.FromSkill); err != nil {
				return nil, 0, nil, fmt.Errorf("file %q: %w", f.Path, err)
			}
			copied = append(copied, logged)
		case f.Content == "":
			return nil, 0, nil, operation.Invalidf("file %q has no content: give its content, or from_skill to copy a file of a skill, such as charte-acme/assets/logo.svg", f.Path)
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
		if size += f.size; size > MaxSize {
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
// where the file system has no hard links. The writes go through an os.Root,
// so that no path can leave the folder of the version.
//
// Versions share the files that stay: no file changes once it is written.
func (s *Service) writeVersion(id int64, version, from int, files []decoded) error {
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
		if !f.kept {
			if err := createFile(dir, f.path, bytes.NewReader(f.data)); err != nil {
				return err
			}
			continue
		}
		old := path.Join(before, f.path)
		if linkFile(root, old, path.Join(name, f.path)) == nil {
			continue
		}
		if err := copyFile(root, old, dir, f.path); err != nil {
			return err
		}
	}
	return nil
}

// copyFile copies the file oldname of from to a new file of to.
func copyFile(from *os.Root, oldname string, to *os.Root, newname string) error {
	f, err := from.Open(oldname)
	if err != nil {
		return err
	}
	defer f.Close()
	return createFile(to, newname, f)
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
		files = append(files, FileInfo{Path: p, Size: info.Size(), Type: mediaType(p)})
		return nil
	})
	return files, err
}

// readContents fills in the contents of the files at paths, among files,
// which listFiles gave for dir: text as UTF-8, anything else in base64.
// Without paths, it fills in those of every text file, and leaves the others
// as they are.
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
		asked[p] = f
	}
	if len(paths) == 0 {
		for p, f := range held {
			if isText(f.Type) {
				asked[p] = f
			}
		}
	}
	var size int64
	for _, f := range asked {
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
		case isText(f.Type) && utf8.Valid(data):
			f.Content, f.Encoding = string(data), "utf-8"
		case len(paths) > 0:
			f.Content, f.Encoding = base64.StdEncoding.EncodeToString(data), "base64"
		}
	}
	return nil
}

func mediaType(p string) string {
	if t := mime.TypeByExtension(path.Ext(p)); t != "" {
		return t
	}
	return "application/octet-stream"
}

func isText(mediaType string) bool {
	t, _, _ := strings.Cut(mediaType, ";")
	switch t {
	case "application/json", "application/javascript", "application/xml", "image/svg+xml":
		return true
	}
	return strings.HasPrefix(t, "text/")
}
