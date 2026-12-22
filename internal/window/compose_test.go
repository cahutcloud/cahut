package window

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"cahut.cloud/internal/operation"
)

// The Window that the tests of compose start from.
const (
	composePage  = "<h1>Q3</h1><p>Q3</p>"
	composeStyle = "h1 { color: red }\n\n\n"
	composeImage = "\x89PNG\r\n\x1a\n"
)

// publishFiles publishes a Window with the files given, by path, and
// returns the id that its folder has.
func publishFiles(t *testing.T, f *fixture, files map[string]string) int64 {
	t.Helper()
	in := PublishInput{Title: "Q3", Kind: Site, Declaration: &Declaration{}}
	for _, p := range slices.Sorted(maps.Keys(files)) {
		in.Files = append(in.Files, File{Path: p, Content: base64.StdEncoding.EncodeToString([]byte(files[p])), Encoding: "base64"})
	}
	args, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	w, err := f.invoke(t, f.olivier, "publish_window", string(args))
	if err != nil {
		t.Fatalf("publish_window: %v", err)
	}
	id, _, err := current(context.Background(), f.db, "olivier", w.(Window).Name)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// compose composes a version, as an update does in its transaction.
func (f *fixture) compose(id int64, version int, files []File, edits []Edit, remove []string, from sources) (composed, error) {
	ctx := context.Background()
	tx, err := f.db.Read.BeginTx(ctx, nil)
	if err != nil {
		return composed{}, err
	}
	defer tx.Rollback() //nolint:errcheck // it only reads
	return f.s.compose(ctx, tx, id, version, files, edits, remove, from)
}

// onDisk returns the content of every file of a version, by path.
func onDisk(t *testing.T, s *Service, id int64, version int) map[string]string {
	t.Helper()
	files := map[string]string{}
	fsys := os.DirFS(s.Dir(id, version))
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		files[p] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestCompose(t *testing.T) {
	f := setup(t)
	before := map[string]string{"index.html": composePage, "css/a.css": composeStyle, "img/a.png": composeImage}
	id := publishFiles(t, f, before)
	more := func(n int) []File {
		var files []File
		for i := range n {
			files = append(files, File{Path: fmt.Sprintf("more/%d.txt", i), Content: "x"})
		}
		return files
	}

	tests := map[string]struct {
		files  []File
		edits  []Edit
		remove []string
		// The files that differ from those before, with "" for those that
		// are gone, and what the call did.
		want                         map[string]string
		wrote, edited, removed, kept int
		// What the refusal says, in place of a version.
		refused string
	}{
		"nothing": {kept: 3},
		"a file more": {files: []File{{Path: "b.css", Content: "p {}"}},
			want: map[string]string{"b.css": "p {}"}, wrote: 1, kept: 3},
		"a file replaced": {files: []File{{Path: "css/a.css", Content: "p {}"}},
			want: map[string]string{"css/a.css": "p {}"}, wrote: 1, kept: 2},
		"an edit": {edits: []Edit{{Path: "index.html", Find: "<h1>Q3", Replace: "<h1>Q4"}},
			want: map[string]string{"index.html": "<h1>Q4</h1><p>Q3</p>"}, edited: 1, kept: 2},
		"an edit of every occurrence": {edits: []Edit{{Path: "index.html", Find: "Q3", Replace: "Q4", All: true}},
			want: map[string]string{"index.html": "<h1>Q4</h1><p>Q4</p>"}, edited: 1, kept: 2},
		"an edit on what the one before left": {edits: []Edit{
			{Path: "index.html", Find: "<h1>Q3", Replace: "<h1>Q4"}, {Path: "index.html", Find: "<h1>Q4</h1>"}},
			want: map[string]string{"index.html": "<p>Q3</p>"}, edited: 1, kept: 2},
		"a file removed": {remove: []string{"css/a.css"},
			want: map[string]string{"css/a.css": ""}, removed: 1, kept: 2},
		"all at once": {files: []File{{Path: "b.css", Content: "p {}"}}, edits: []Edit{{Path: "index.html", Find: "<h1>Q3", Replace: "<h1>Q4"}}, remove: []string{"css/a.css"},
			want: map[string]string{"b.css": "p {}", "index.html": "<h1>Q4</h1><p>Q3</p>", "css/a.css": ""}, wrote: 1, edited: 1, removed: 1, kept: 1},
		"a file in place of a folder": {files: []File{{Path: "css", Content: "x"}}, remove: []string{"css/a.css"},
			want: map[string]string{"css": "x", "css/a.css": ""}, wrote: 1, removed: 1, kept: 2},

		"a text held twice": {edits: []Edit{{Path: "index.html", Find: "Q3", Replace: "Q4"}},
			refused: `edit 1: "index.html" holds the text to find 2 times: give more text around it, or set all`},
		"a text held twice, one over the other": {edits: []Edit{{Path: "css/a.css", Find: "\n\n", Replace: "\n"}},
			refused: `edit 1: "css/a.css" holds the text to find 2 times: give more text around it, or set all`},
		"a text not held": {edits: []Edit{{Path: "index.html", Find: "Q9", Replace: "Q4"}},
			refused: `edit 1: "index.html" does not hold the text to find`},
		"a second edit that does not apply": {edits: []Edit{{Path: "index.html", Find: "<h1>Q3", Replace: "<h1>Q4"}, {Path: "index.html", Find: "<h1>Q3"}},
			refused: `edit 2: "index.html" does not hold the text to find`},
		"an edit without a text to find": {edits: []Edit{{Path: "index.html", Replace: "Q4", All: true}},
			refused: `edit 1: find is empty`},
		"an edit of no file": {edits: []Edit{{Path: "x.html", Find: "a", Replace: "b"}},
			refused: `edit 1: the Window has no file "x.html"`},
		"an edit of an image": {edits: []Edit{{Path: "img/a.png", Find: "a", Replace: "b"}},
			refused: `edit 1: "img/a.png" is not a text file: give it whole in files`},
		"too many edits": {edits: slices.Repeat([]Edit{{Path: "index.html", Find: "<h1>", Replace: "<h1>"}}, MaxEdits+1),
			refused: `501 edits, more than the 500 allowed`},

		"no index.html left": {remove: []string{"index.html"},
			refused: `index.html is missing`},
		"no file to remove": {remove: []string{"none.css"},
			refused: `the Window has no file "none.css" to remove`},
		"a file removed twice": {remove: []string{"css/a.css", "css/a.css"},
			refused: `file "css/a.css" appears twice in remove`},
		"a path in files and in remove": {files: []File{{Path: "css/a.css", Content: "p {}"}}, remove: []string{"css/a.css"},
			refused: `"css/a.css" is in files and in remove: name it once`},
		"a path in files and in edits": {files: []File{{Path: "css/a.css", Content: "p {}"}}, edits: []Edit{{Path: "css/a.css", Find: "p"}},
			refused: `"css/a.css" is in files and in edits: name it once`},
		"a path in edits and in remove": {edits: []Edit{{Path: "css/a.css", Find: "red"}}, remove: []string{"css/a.css"},
			refused: `"css/a.css" is in edits and in remove: name it once`},

		"another case": {files: []File{{Path: "CSS/a.css", Content: "p {}"}},
			refused: `"CSS/a.css" and "css/a.css" differ by their case alone`},
		"a file where a folder stays": {files: []File{{Path: "img", Content: "x"}},
			refused: `"img" is both a file and the folder of "img/a.png"`},
		"a path outside": {files: []File{{Path: "../1/index.html", Content: "x"}},
			refused: `path "../1/index.html"`},
		"too many files": {files: more(498),
			refused: `501 files, more than the 500 allowed`},
		"too many bytes with those that stay": {files: []File{{Path: "b.txt", Content: strings.Repeat("x", MaxSize)}},
			refused: `files total more than 32 MiB`},
	}
	version := 1
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := f.compose(id, 1, tt.files, tt.edits, tt.remove, sources{})
			if tt.refused != "" {
				if !errors.Is(err, operation.ErrInvalid) || !strings.Contains(err.Error(), tt.refused) {
					t.Fatalf("err = %v, want ErrInvalid with %q", err, tt.refused)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.wrote != tt.wrote || got.edited != tt.edited || got.removed != tt.removed || got.kept != tt.kept {
				t.Errorf("%d written, %d edited, %d removed, %d kept; want %d, %d, %d, %d",
					got.wrote, got.edited, got.removed, got.kept, tt.wrote, tt.edited, tt.removed, tt.kept)
			}

			want := maps.Clone(before)
			for p, content := range tt.want {
				if want[p] = content; content == "" {
					delete(want, p)
				}
			}
			var size int64
			for _, content := range want {
				size += int64(len(content))
			}
			if got.size != size {
				t.Errorf("size = %d, want %d", got.size, size)
			}
			var paths []string
			for _, file := range got.files {
				paths = append(paths, file.path)
			}
			if !slices.Equal(paths, slices.Sorted(maps.Keys(want))) {
				t.Errorf("files = %q, want them by path", paths)
			}

			version++
			if err := f.s.writeVersion(context.Background(), id, version, 1, got.files); err != nil {
				t.Fatal(err)
			}
			if on := onDisk(t, f.s, id, version); !maps.Equal(on, want) {
				t.Errorf("on the disk: %q, want %q", on, want)
			}
		})
	}
	if on := onDisk(t, f.s, id, 1); !maps.Equal(on, before) {
		t.Errorf("the version before became %q", on)
	}
}

// TestComposeEditsTextOnly checks that an edit leaves alone a page that
// get_window gives in base64, since it is not in UTF-8.
func TestComposeEditsTextOnly(t *testing.T) {
	f := setup(t)
	id := publishFiles(t, f, map[string]string{"index.html": "<p>caf\xe9 Q3</p>"})
	_, err := f.compose(id, 1, nil, []Edit{{Path: "index.html", Find: "Q3", Replace: "Q4"}}, nil, sources{})
	if want := `edit 1: "index.html" is not a text file: give it whole in files`; !errors.Is(err, operation.ErrInvalid) || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want ErrInvalid with %q", err, want)
	}
}

// TestComposeBoundsWhatEditsSearch checks that a few edits of a large page
// are refused once they search more than MaxSearched, since the Cahut waits
// for them.
func TestComposeBoundsWhatEditsSearch(t *testing.T) {
	f := setup(t)
	id := publishFiles(t, f, map[string]string{"index.html": "<h1>Q3</h1>" + strings.Repeat("x", 31<<20), "a.css": "p {}"})
	// Eight edits of the page search 248 MiB, and that of the style sheet
	// four bytes more.
	edits := slices.Repeat([]Edit{{Path: "index.html", Find: "<h1>Q3", Replace: "<h1>Q3"}}, 8)
	edits = append(edits, Edit{Path: "a.css", Find: "p", Replace: "b"})
	if _, err := f.compose(id, 1, nil, edits, nil, sources{}); err != nil {
		t.Errorf("edits that search 248 MiB: %v", err)
	}
	_, err := f.compose(id, 1, nil, append(edits, edits[0]), nil, sources{})
	want := `edit 10: the edits of this call search more than 256 MiB in all: give "index.html" whole in files`
	if !errors.Is(err, operation.ErrInvalid) || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want ErrInvalid with %q", err, want)
	}
}

// TestComposeBoundsWhatEditsMake checks that the size of a Window bounds the
// version that results, not what each edit leaves on the way, and that an
// edit which would fill the memory is refused before its text is made.
func TestComposeBoundsWhatEditsMake(t *testing.T) {
	f := setup(t)
	id := publishFiles(t, f, map[string]string{"index.html": strings.Repeat("x", 1<<10)})
	long := strings.Repeat("y", 40<<10)
	grow := Edit{Path: "index.html", Find: "x", Replace: long, All: true} // to 40 MiB
	shrink := Edit{Path: "index.html", Find: long, Replace: "z", All: true}

	v, err := f.compose(id, 1, nil, []Edit{grow, shrink}, nil, sources{})
	if err != nil || v.size != 1<<10 || string(v.files[0].data) != strings.Repeat("z", 1<<10) {
		t.Errorf("a page that grows, then shrinks: %d bytes, %v", v.size, err)
	}
	fill := Edit{Path: "index.html", Find: "x", Replace: strings.Repeat("y", 1<<20), All: true} // to 1 GiB
	for want, edits := range map[string][]Edit{
		"files total more than 32 MiB": {grow},
		"edit 2: with this change the files total more than 64 MiB, and a Window holds 32 MiB at most": {
			{Path: "index.html", Find: "x", Replace: "x", All: true}, fill},
	} {
		if _, err := f.compose(id, 1, nil, edits, nil, sources{}); !errors.Is(err, operation.ErrInvalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want ErrInvalid with %q", err, want)
		}
	}
}

// TestComposeCopiesFromSkills checks that a file of a skill goes into the
// new version, and that the Logbook can name it.
func TestComposeCopiesFromSkills(t *testing.T) {
	f := setup(t)
	id := publishFiles(t, f, map[string]string{"index.html": composePage})
	from := func(ref string) ([]byte, string, error) { return []byte("<svg/>"), "logged " + ref, nil }
	got, err := f.compose(id, 1, []File{{Path: "logo.svg", FromSkill: "charte-acme/logo.svg"}}, nil, nil, sources{skill: from})
	if err != nil {
		t.Fatal(err)
	}
	if got.wrote != 1 || !slices.Equal(got.copied, []string{"logged charte-acme/logo.svg"}) || string(got.files[1].data) != "<svg/>" {
		t.Errorf("composed = %+v", got)
	}
}

// sameFile reports whether versions 1 and 2 of a Window share the file p on
// the disk.
func sameFile(t *testing.T, s *Service, id int64, p string) bool {
	t.Helper()
	one, err := os.Stat(filepath.Join(s.Dir(id, 1), p))
	if err != nil {
		t.Fatal(err)
	}
	two, err := os.Stat(filepath.Join(s.Dir(id, 2), p))
	if err != nil {
		t.Fatal(err)
	}
	return os.SameFile(one, two)
}

func TestUpdateLinksTheFilesThatStay(t *testing.T) {
	f := setup(t)
	before := map[string]string{"index.html": composePage, "img/a.png": composeImage}
	after := map[string]string{"index.html": "<h1>Q4</h1>", "img/a.png": composeImage}
	id := publishFiles(t, f, before)
	v, err := f.compose(id, 1, []File{{Path: "index.html", Content: "<h1>Q4</h1>"}}, nil, nil, sources{})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.writeVersion(context.Background(), id, 2, 1, v.files); err != nil {
		t.Fatal(err)
	}
	if !sameFile(t, f.s, id, "img/a.png") {
		t.Error("img/a.png is written again, though it stays")
	}
	if sameFile(t, f.s, id, "index.html") {
		t.Error("the versions share index.html, which changes")
	}
	if one, two := onDisk(t, f.s, id, 1), onDisk(t, f.s, id, 2); !maps.Equal(one, before) || !maps.Equal(two, after) {
		t.Errorf("version 1 holds %q, and version 2 %q", one, two)
	}

	// The file outlives the version that it came from.
	if err := os.RemoveAll(f.s.Dir(id, 1)); err != nil {
		t.Fatal(err)
	}
	if two := onDisk(t, f.s, id, 2); !maps.Equal(two, after) {
		t.Errorf("once version 1 is gone, version 2 holds %q", two)
	}
}

// TestUpdateCopiesWithoutLinks checks that the files that stay are copied
// on a disk that has no hard links.
func TestUpdateCopiesWithoutLinks(t *testing.T) {
	f := setup(t)
	before := map[string]string{"index.html": composePage, "img/a.png": composeImage}
	id := publishFiles(t, f, before)
	v, err := f.compose(id, 1, nil, nil, nil, sources{})
	if err != nil {
		t.Fatal(err)
	}
	defer func(old func(*os.Root, string, string) error) { linkFile = old }(linkFile)
	linkFile = func(*os.Root, string, string) error { return errors.ErrUnsupported }
	if err := f.s.writeVersion(context.Background(), id, 2, 1, v.files); err != nil {
		t.Fatal(err)
	}
	if two := onDisk(t, f.s, id, 2); !maps.Equal(two, before) || sameFile(t, f.s, id, "img/a.png") {
		t.Errorf("version 2 holds %q, or links to version 1", two)
	}
}

// TestCopiesStopWithTheirCall checks that no copy goes on once nobody waits
// for its call: that of a file that stays, on a disk without hard links, and
// that of a file of a library, which may weigh 500 MB.
func TestCopiesStopWithTheirCall(t *testing.T) {
	f := setup(t)
	id := publishFiles(t, f, map[string]string{"index.html": composePage})
	f.addFile(t, f.olivier, "", "team.jpg", "a photo")
	content := f.contents(t)[0]
	// The library copies a content that is longer than its row says.
	if err := os.WriteFile(content, []byte("a photo, and more"), 0o600); err != nil {
		t.Fatal(err)
	}
	defer func(old func(*os.Root, string, string) error) { linkFile = old }(linkFile)
	linkFile = func(*os.Root, string, string) error { return errors.ErrUnsupported }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for i, one := range []decoded{
		{path: "index.html", size: int64(len(composePage)), kept: true},
		{path: "img/a.jpg", size: 7, content: 1, uid: filepath.Base(content)},
	} {
		if err := f.s.writeVersion(ctx, id, i+2, 1, []decoded{one}); !errors.Is(err, context.Canceled) {
			t.Errorf("the copy of %s in a call that ended: %v", one.path, err)
		}
	}
}

// TestWriteVersionLeavesTheOneBefore checks that a file is never written
// over one that the version before shares, as a disk that ignores the case
// or the form of accents could make of two paths.
func TestWriteVersionLeavesTheOneBefore(t *testing.T) {
	f := setup(t)
	before := map[string]string{"index.html": composePage}
	id := publishFiles(t, f, before)
	err := f.s.writeVersion(context.Background(), id, 2, 1, []decoded{
		{path: "index.html", size: int64(len(composePage)), kept: true},
		{path: "index.html", size: 1, data: []byte("x")},
	})
	if !errors.Is(err, fs.ErrExist) {
		t.Errorf("err = %v, want ErrExist", err)
	}
	if one := onDisk(t, f.s, id, 1); !maps.Equal(one, before) {
		t.Errorf("version 1 became %q", one)
	}
}
