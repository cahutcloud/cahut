package window

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"cahut.cloud/internal/account"
	"cahut.cloud/internal/disk"
	"cahut.cloud/internal/library"
	"cahut.cloud/internal/logbook"
	"cahut.cloud/internal/operation"
)

// do calls the operation called name for who, with in as its input, and
// returns its answer.
func do[Out any](t *testing.T, f *fixture, who operation.Actor, name string, in any) Out {
	t.Helper()
	args, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.invoke(t, who, name, string(args))
	if err != nil {
		t.Fatalf("%s %s: %v", name, args, err)
	}
	return out.(Out)
}

// refuses calls the operation called name for who, which refuses it, and
// returns why.
func refuses(t *testing.T, f *fixture, who operation.Actor, name string, in any) error {
	t.Helper()
	args, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.invoke(t, who, name, string(args)); err == nil {
		t.Fatalf("%s %.200s went through", name, args)
	}
	return err
}

// upload sends to a library, for who, a file that holds size bytes of body,
// as in says, and returns what the end of its upload says, each time that it
// is asked.
func (f *fixture) upload(t *testing.T, who operation.Actor, in library.StartInput, body io.Reader) func() library.Added {
	t.Helper()
	started := do[library.Started](t, f, person(who), "start_upload", in)
	if n, err := f.lib.Receive(context.Background(), f.db, started.Upload, 0, body); err != nil || n != in.Size {
		t.Fatalf("a part of %s = %d bytes, %v", in.Name, n, err)
	}
	visitor := operation.Actor{Kind: operation.Visitor, Via: "api"}
	return func() library.Added {
		t.Helper()
		return do[library.Added](t, f, visitor, "finish_upload", library.FinishInput{Upload: started.Upload})
	}
}

// send sends to a library, for who, a file that holds size bytes of body,
// as in says, and returns it as room/name.
func (f *fixture) send(t *testing.T, who operation.Actor, in library.StartInput, body io.Reader) string {
	t.Helper()
	return f.upload(t, who, in, body)().File.File
}

// addFile sends a file that holds body to the library of room, the personal
// Room of who when it is empty.
func (f *fixture) addFile(t *testing.T, who operation.Actor, room, name, body string) string {
	t.Helper()
	return f.send(t, who, library.StartInput{Room: room, Name: name, Size: int64(len(body))}, strings.NewReader(body))
}

// replaceFile sends a file that holds body in place of file.
func (f *fixture) replaceFile(t *testing.T, who operation.Actor, file, body string) {
	t.Helper()
	f.send(t, who, library.StartInput{Replace: file, Size: int64(len(body))}, strings.NewReader(body))
}

// team makes the team Room marketing, of olivier, with camille in it, and
// returns its id.
func (f *fixture) team(t *testing.T) int64 {
	t.Helper()
	if _, err := f.invoke(t, person(f.olivier), "create_room", `{"title": "Marketing"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.invoke(t, person(f.olivier), "add_room_member", `{"room": "marketing", "user": "camille"}`); err != nil {
		t.Fatal(err)
	}
	return int64(f.count(t, "SELECT id FROM rooms WHERE name = 'marketing'"))
}

// showing publishes, for who, a Window titled title in room, with a page and
// the files of a library given, by path.
func (f *fixture) showing(t *testing.T, who operation.Actor, room, title string, files map[string]string) Window {
	t.Helper()
	in := PublishInput{Title: title, Kind: Site, Room: room, Declaration: &Declaration{}, Files: []File{{Path: "index.html", Content: "<h1>" + title + "</h1>"}}}
	for p, ref := range files {
		in.Files = append(in.Files, File{Path: p, FromFile: ref})
	}
	return do[Window](t, f, who, "publish_window", in)
}

// folder returns the folder of the current version of the Window w.
func (f *fixture) folder(t *testing.T, w Window) string {
	t.Helper()
	id, version, err := current(context.Background(), f.db, w.Room, w.Name)
	if err != nil {
		t.Fatal(err)
	}
	return f.s.Dir(id, version)
}

// contents returns the files that the library keeps on the disk.
func (f *fixture) contents(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(f.lib.Dir(), "*"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// same reports whether two paths lead to one file of the disk.
func same(t *testing.T, a, b string) bool {
	t.Helper()
	one, err := os.Stat(a)
	if err != nil {
		t.Fatal(err)
	}
	two, err := os.Stat(b)
	if err != nil {
		t.Fatal(err)
	}
	return os.SameFile(one, two)
}

func reads(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// shownTo returns the names of the Windows that show file, as list_files
// gives them to who.
func (f *fixture) shownTo(t *testing.T, who operation.Actor, file string) []string {
	t.Helper()
	room, name, _ := strings.Cut(file, "/")
	files := do[library.List](t, f, who, "list_files", library.ListInput{Room: room, Query: name}).Files
	if len(files) != 1 || files[0].File != file {
		t.Fatalf("list_files gives %+v, want %s alone", files, file)
	}
	return files[0].Windows
}

// limited returns the AI a when it reaches the Rooms rooms only.
func limited(a operation.Actor, rooms ...int64) operation.Actor {
	a.Rooms = rooms
	return a
}

// TestFilesNameOnlyWindowsInReach checks that a file names the Windows that
// show it to those alone who may open them with get_window.
func TestFilesNameOnlyWindowsInReach(t *testing.T) {
	f := setup(t)
	marketing := f.team(t)
	file := f.addFile(t, f.olivier, "marketing", "team.jpg", "a photo")
	photo := map[string]string{"img/team.jpg": file, "img/again.jpg": file}
	f.showing(t, f.olivier, "marketing", "Plan", photo)
	f.showing(t, f.olivier, "", "Site", photo)
	f.showing(t, f.camille, "marketing", "Draft", photo)
	do[AccessSet](t, f, f.camille, "set_window_access", AccessInput{Window: "marketing/draft", Access: AccessAuthor})
	f.showing(t, f.olivier, "marketing", "Old", photo)
	do[Window](t, f, f.olivier, "trash_window", RefInput{Window: "marketing/old"})
	f.showing(t, f.olivier, "marketing", "Former", photo)
	do[Window](t, f, f.olivier, "update_window", UpdateInput{Window: "marketing/former", Remove: []string{"img/team.jpg", "img/again.jpg"}})

	for name, tt := range map[string]struct {
		who  operation.Actor
		want []string
	}{
		"a member of both Rooms":           {person(f.olivier), []string{"marketing/plan", "olivier/site"}},
		"their AI":                         {f.olivier, []string{"marketing/plan", "olivier/site"}},
		"their AI, limited to one Room":    {limited(f.olivier, marketing), []string{"marketing/plan"}},
		"a member of one, with their own":  {person(f.camille), []string{"marketing/draft", "marketing/plan"}},
		"the AI of the member of one Room": {f.camille, []string{"marketing/draft", "marketing/plan"}},
	} {
		got := f.shownTo(t, tt.who, file)
		slices.Sort(got)
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s reads %q, want %q", name, got, tt.want)
		}
	}

	// rename_file, and delete_file as it deletes, say so too.
	renamed := do[library.File](t, f, person(f.camille), "rename_file", library.RenameFileInput{File: file, Name: "us.jpg"})
	if len(renamed.Windows) != 2 {
		t.Errorf("rename_file = %+v", renamed)
	}
	deleted := do[library.DeletedFile](t, f, person(f.camille), "delete_file", library.DeleteFileInput{File: "marketing/us.jpg"})
	if slices.Sort(deleted.Windows); deleted.Freed || !slices.Equal(deleted.Windows, []string{"marketing/draft", "marketing/plan"}) {
		t.Errorf("delete_file = %+v", deleted)
	}
}

// TestReferencesAreForReadersOfTheLibrary checks that get_window says which
// files come from a library to every member of the Room of the Window, and
// which file of which library to those alone who read that library.
func TestReferencesAreForReadersOfTheLibrary(t *testing.T) {
	f := setup(t)
	marketing := f.team(t)
	file := f.addFile(t, f.olivier, "", "passport.jpg", "a photo")
	f.showing(t, f.olivier, "marketing", "Plan", map[string]string{"img/a.jpg": file})
	replaced := false
	// reference returns from_file of the photo, as who reads it, and checks
	// that they learn with it, and only so, that the library has another.
	reference := func(who operation.Actor) string {
		t.Helper()
		files := do[Detail](t, f, who, "get_window", GetInput{Window: "marketing/plan"}).Files
		if len(files) != 2 || files[0].Path != "img/a.jpg" || !files[0].Library || files[0].Size != 7 || files[0].Type != "image/jpeg" {
			t.Fatalf("files = %+v", files)
		}
		page, _ := json.Marshal(files[1])
		if strings.Contains(string(page), "library") || strings.Contains(string(page), "from_file") {
			t.Errorf("a file of the Window itself = %s", page)
		}
		if want := replaced && files[0].FromFile != ""; files[0].Outdated != want {
			t.Errorf("%s reads outdated %t with from_file %q, want %t", who.Handle, files[0].Outdated, files[0].FromFile, want)
		}
		return files[0].FromFile
	}
	all := map[string]operation.Actor{"olivier": person(f.olivier), "his AI": f.olivier, "his AI, limited to the Room of the Window": limited(f.olivier, marketing),
		"camille": person(f.camille), "her AI": f.camille}
	check := func(want map[string]string) {
		t.Helper()
		for name, who := range all {
			if got := reference(who); got != want[name] {
				t.Errorf("%s reads from_file %q, want %q", name, got, want[name])
			}
		}
	}
	check(map[string]string{"olivier": file, "his AI": file})
	do[library.File](t, f, person(f.olivier), "rename_file", library.RenameFileInput{File: file, Name: "me.jpg"})
	check(map[string]string{"olivier": "olivier/me.jpg", "his AI": "olivier/me.jpg"})
	f.replaceFile(t, f.olivier, "olivier/me.jpg", "a newer one")
	replaced = true
	check(map[string]string{"olivier": "olivier/me.jpg", "his AI": "olivier/me.jpg"})
	do[library.DeletedFile](t, f, person(f.olivier), "delete_file", library.DeleteFileInput{File: "olivier/me.jpg"})
	check(nil)
}

// TestPlaceAFileOfAnotherRoom checks from which libraries a person, and
// their AI, place files, and that a refusal tells nothing of the others.
func TestPlaceAFileOfAnotherRoom(t *testing.T) {
	f := setup(t)
	marketing := f.team(t)
	own := f.addFile(t, f.olivier, "", "passport.jpg", "his")
	team := f.addFile(t, f.olivier, "marketing", "team.jpg", "theirs")
	hers := f.addFile(t, f.camille, "", "secret-plan.jpg", "hers")
	u, err := operation.Do(context.Background(), f.r, account.CreateUser, operation.Actor{Kind: operation.Admin, Via: "cli"},
		account.CreateUserInput{Handle: "chief", Name: "Chief", Admin: true})
	if err != nil {
		t.Fatal(err)
	}
	chief := operation.Actor{Kind: operation.Person, Via: "api", UserID: u.ID, Handle: "chief", Session: 1}

	w := f.showing(t, f.olivier, "marketing", "Plan", map[string]string{"img/a.jpg": own, "img/b.jpg": "marketing/TEAM.jpg"})
	if got := reads(t, filepath.Join(f.folder(t, w), "img/a.jpg")); got != "his" {
		t.Errorf("a file of a personal Room in a Window of a team holds %q", got)
	}
	do[Window](t, f, limited(f.olivier, marketing), "update_window", UpdateInput{Window: "marketing/plan", Files: []File{{Path: "img/c.jpg", FromFile: team}}})

	for name, tt := range map[string]struct {
		who  operation.Actor
		file string
	}{
		"a file of somebody else":                     {f.olivier, hers},
		"a file that somebody else does not have":     {f.olivier, "camille/none.jpg"},
		"a file of no Room":                           {f.olivier, "nowhere/none.jpg"},
		"a file that the library does not hold":       {f.olivier, "marketing/none.jpg"},
		"a Room out of the reach of the AI":           {limited(f.olivier, marketing), own},
		"no file, in a Room out of its reach":         {limited(f.olivier, marketing), "olivier/none.jpg"},
		"a file of somebody else, out of its reach":   {limited(f.olivier, marketing), hers},
		"an administrator, for the file of a Room":    {chief, team},
		"an administrator, for the file of a person":  {chief, own},
		"an administrator, for none in a team's Room": {chief, "marketing/none.jpg"},
	} {
		t.Run(name, func(t *testing.T) {
			room := "marketing"
			if tt.who.UserID == chief.UserID {
				room = ""
			}
			err := refuses(t, f, tt.who, "publish_window", PublishInput{Title: "Q3", Kind: Site, Room: room, Declaration: &Declaration{},
				Files: []File{{Path: "index.html", Content: "x"}, {Path: "img/x.jpg", FromFile: tt.file}}})
			want := fmt.Sprintf(`file "img/x.jpg": not found: no file %q: list_files gives the names of the files of a Room`, tt.file)
			if !errors.Is(err, operation.ErrNotFound) || err.Error() != want {
				t.Errorf("err = %v, want %s", err, want)
			}
			var refusal *operation.Refusal
			if !errors.As(err, &refusal) || refusal.Code != "file_not_found" {
				t.Errorf("the refusal has the code %+v", refusal)
			}
			// The Logbook, which the administrators read, does not name a file
			// that may be in a personal Room.
			entries, err := logbook.List(context.Background(), f.db.Read, 1)
			if err != nil {
				t.Fatal(err)
			}
			_, base, _ := strings.Cut(tt.file, "/")
			if kept, _ := json.Marshal(entries); strings.Contains(string(kept), base) || !strings.Contains(string(kept), "from_file names no file that the person reads") {
				t.Errorf("the Logbook keeps %s", kept)
			}
		})
	}
	err = refuses(t, f, f.olivier, "publish_window", PublishInput{Title: "Q3", Kind: Site, Declaration: &Declaration{}, Files: []File{{Path: "index.html", FromFile: "passport.jpg"}}})
	if !errors.Is(err, operation.ErrInvalid) || !strings.Contains(err.Error(), "marketing/team.jpg") {
		t.Errorf("a file named without its Room: %v", err)
	}
	if entries, err := logbook.List(context.Background(), f.db.Read, 1); err != nil || strings.Contains(entries[0].Error, "passport") {
		t.Errorf("the Logbook keeps %+v, %v", entries, err)
	}
}

// TestLibraryFilesDoNotCountInAWindow checks that the 32 MiB of a Window
// count its own files only, and its 500 files count all.
func TestLibraryFilesDoNotCountInAWindow(t *testing.T) {
	f := setup(t)
	const mib = 1 << 20
	file := f.send(t, f.olivier, library.StartInput{Name: "clip.mp4", Size: 40 * mib}, io.LimitReader(zeros{}, 40*mib))
	page := strings.Repeat("x", mib)
	w := do[Window](t, f, f.olivier, "publish_window", PublishInput{Title: "Site", Kind: Site, Declaration: &Declaration{},
		Files: []File{{Path: "index.html", Content: page}, {Path: "clip.mp4", FromFile: file}}})
	if w.Size != mib || w.FileCount != 2 {
		t.Errorf("published: %d bytes in %d files, want 1 MiB in 2", w.Size, w.FileCount)
	}
	w = do[Window](t, f, f.olivier, "update_window", UpdateInput{Window: w.ID, Files: []File{{Path: "a.txt", Content: page}, {Path: "again.mp4", FromFile: file}}})
	if w.Size != 2*mib || w.FileCount != 4 {
		t.Errorf("updated: %d bytes in %d files, want 2 MiB in 4", w.Size, w.FileCount)
	}
	d := do[Detail](t, f, f.olivier, "get_window", GetInput{Window: w.ID, IncludeContent: true})
	if len(d.Versions) != 2 || d.Versions[0].Size != 2*mib || d.Versions[1].Size != mib {
		t.Errorf("versions = %+v", d.Versions)
	}

	var many []File
	for i := range MaxFiles - 3 {
		many = append(many, File{Path: fmt.Sprintf("clips/%d.mp4", i), FromFile: file})
	}
	err := refuses(t, f, f.olivier, "update_window", UpdateInput{Window: w.ID, Files: many})
	if !strings.Contains(err.Error(), "501 files, more than the 500 allowed") {
		t.Errorf("501 files, most of a library: %v", err)
	}
}

// zeros reads as bytes without end.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// TestAPageKeepsAFileDeletedFromTheLibrary follows a photo that a Window
// alone keeps: through an update, a rollback and the trash, until no version
// shows it.
func TestAPageKeepsAFileDeletedFromTheLibrary(t *testing.T) {
	f := setup(t)
	file := f.addFile(t, f.olivier, "", "team.jpg", "a photo")
	w := f.showing(t, f.olivier, "", "Site", map[string]string{"img/a.jpg": file})
	if got := do[library.DeletedFile](t, f, person(f.olivier), "delete_file", library.DeleteFileInput{File: file}); got.Freed {
		t.Errorf("delete_file = %+v, though a Window shows the file", got)
	}
	shows := func(when string, versions int) {
		t.Helper()
		if got := reads(t, filepath.Join(f.folder(t, w), "img/a.jpg")); got != "a photo" {
			t.Errorf("%s: the photo holds %q", when, got)
		}
		if n := f.count(t, "SELECT count(*) FROM window_files WHERE path = 'img/a.jpg' AND file_id IS NULL"); n != versions {
			t.Errorf("%s: %d versions show the photo, want %d", when, n, versions)
		}
		kept := f.contents(t)
		if len(kept) != 1 || !same(t, kept[0], filepath.Join(f.folder(t, w), "img/a.jpg")) {
			t.Errorf("%s: the disk keeps %q, want the photo once", when, kept)
		}
	}
	shows("once deleted", 1)
	page := func(text string) UpdateInput {
		return UpdateInput{Window: "olivier/site", Edits: []Edit{{Path: "index.html", Find: "<h1>", Replace: "<h1>" + text}}}
	}
	do[Window](t, f, f.olivier, "update_window", page("2"))
	shows("after an update", 2)
	do[Window](t, f, f.olivier, "update_window", page("3"))
	shows("after two", 2)

	do[Window](t, f, f.olivier, "update_window", UpdateInput{Window: "olivier/site", Remove: []string{"img/a.jpg"}})
	if n := f.count(t, "SELECT count(*) FROM window_files"); n != 1 || len(f.contents(t)) != 1 {
		t.Errorf("%d versions show the photo, and the disk keeps %q, want the previous version to", n, f.contents(t))
	}
	do[Window](t, f, f.olivier, "rollback_window", RefInput{Window: "olivier/site"})
	shows("after a rollback", 1)
	do[Window](t, f, f.olivier, "trash_window", RefInput{Window: "olivier/site"})
	do[Window](t, f, f.olivier, "restore_window", RefInput{Window: "olivier/site"})
	shows("back from the trash", 1)
	// This update drops the version without the photo, and the next one the
	// last that shows it.
	do[Window](t, f, f.olivier, "update_window", UpdateInput{Window: "olivier/site", Remove: []string{"img/a.jpg"}})
	do[Window](t, f, f.olivier, "update_window", page("5"))
	if n := f.count(t, "SELECT count(*) FROM library_contents"); n != 0 || len(f.contents(t)) != 0 {
		t.Errorf("once no version shows the photo, %d contents stay, and the disk keeps %q", n, f.contents(t))
	}
}

// TestReplacingLeavesWindowsAsTheyAre checks that a Window goes on with the
// photo that it showed, until an update places the new one.
func TestReplacingLeavesWindowsAsTheyAre(t *testing.T) {
	f := setup(t)
	file := f.addFile(t, f.olivier, "", "team.jpg", "former")
	w := f.showing(t, f.olivier, "", "Site", map[string]string{"img/a.jpg": file})
	f.replaceFile(t, f.olivier, file, "a newer one")
	photo := func() string { return reads(t, filepath.Join(f.folder(t, w), "img/a.jpg")) }
	// outdated checks what get_window says of the photo beside from_file.
	outdated := func(when string, want bool) {
		t.Helper()
		got := do[Detail](t, f, f.olivier, "get_window", GetInput{Window: w.ID}).Files[0]
		if got.Path != "img/a.jpg" || got.FromFile != file || got.Outdated != want {
			t.Errorf("%s: %+v, want outdated %t", when, got, want)
		}
	}
	outdated("after a replacement", true)
	if got := photo(); got != "former" {
		t.Errorf("after a replacement, the Window shows %q", got)
	}
	if got := f.shownTo(t, f.olivier, file); len(got) != 0 {
		t.Errorf("%q show the new photo, want none yet", got)
	}
	do[Window](t, f, f.olivier, "update_window", UpdateInput{Window: w.ID, Edits: []Edit{{Path: "index.html", Find: "Site", Replace: "Q4"}}})
	if got := photo(); got != "former" {
		t.Errorf("after an update that does not name it, the Window shows %q", got)
	}
	outdated("after an update that does not name it", true)
	do[Window](t, f, f.olivier, "update_window", UpdateInput{Window: w.ID, Files: []File{{Path: "img/a.jpg", FromFile: file}}})
	if got := photo(); got != "a newer one" {
		t.Errorf("after an update that places it again, the Window shows %q", got)
	}
	outdated("after an update that places it again", false)
	if got := f.shownTo(t, f.olivier, file); !slices.Equal(got, []string{"olivier/site"}) {
		t.Errorf("%q show the new photo", got)
	}
	do[Window](t, f, f.olivier, "rollback_window", RefInput{Window: w.ID})
	if got := photo(); got != "former" {
		t.Errorf("after a rollback, the Window shows %q", got)
	}
	outdated("after a rollback", true)
}

// TestReplaceNamesTheWindowsToUpdate checks that the end of an upload that
// replaces a file names, to the person who sent it, the Windows that show
// what the file held, and that this person may update.
func TestReplaceNamesTheWindowsToUpdate(t *testing.T) {
	f := setup(t)
	f.team(t)
	file := f.addFile(t, f.olivier, "marketing", "team.jpg", "former")
	photo := map[string]string{"img/team.jpg": file, "img/again.jpg": file}
	f.showing(t, f.olivier, "marketing", "Plan", photo)
	f.showing(t, f.olivier, "", "Site", photo)
	f.showing(t, f.camille, "marketing", "Draft", photo)
	do[AccessSet](t, f, f.camille, "set_window_access", AccessInput{Window: "marketing/draft", Access: AccessAuthor})
	f.showing(t, f.olivier, "marketing", "Old", photo)
	do[Window](t, f, f.olivier, "trash_window", RefInput{Window: "marketing/old"})
	f.showing(t, f.olivier, "marketing", "Without", photo)
	do[Window](t, f, f.olivier, "update_window", UpdateInput{Window: "marketing/without", Remove: []string{"img/team.jpg", "img/again.jpg"}})
	f.showing(t, f.olivier, "marketing", "Withdrawn", photo)
	if _, err := f.db.Write.ExecContext(context.Background(), "UPDATE windows SET withdrawn_at = '2026-12-22T10:00:00Z', withdrawn_reason = 'Spam' WHERE name = 'withdrawn'"); err != nil {
		t.Fatal(err)
	}

	names := func(when string, got library.Added, want ...string) {
		t.Helper()
		if slices.Sort(got.Outdated); !slices.Equal(got.Outdated, want) {
			t.Errorf("%s, finish_upload names %q, want %q", when, got.Outdated, want)
		}
	}
	replace := func(who operation.Actor, body string) func() library.Added {
		t.Helper()
		return f.upload(t, who, library.StartInput{Replace: file, Size: int64(len(body))}, strings.NewReader(body))
	}
	end := replace(f.olivier, "newer")
	names("once olivier replaced the photo", end(), "marketing/plan", "olivier/site")
	// An answer that was lost on its way is asked again.
	names("asked again", end(), "marketing/plan", "olivier/site")

	// What an update placed again is not to update any more. A Window that
	// shows what the file held two replacements ago is.
	do[Window](t, f, f.olivier, "update_window", UpdateInput{Window: "marketing/plan",
		Files: []File{{Path: "img/team.jpg", FromFile: file}, {Path: "img/again.jpg", FromFile: file}}})
	names("once a Window was updated", end(), "olivier/site")
	names("once camille replaced it too", replace(f.camille, "the newest")(), "marketing/draft", "marketing/plan")
	names("once olivier did again", replace(f.olivier, "the very newest")(), "marketing/plan", "olivier/site")

	// The console finds the file and its Windows again with it, whatever names
	// they take.
	do[Window](t, f, f.camille, "rename_window", RenameInput{Window: "marketing/plan", Name: "strategy"})
	do[library.File](t, f, person(f.camille), "rename_file", library.RenameFileInput{File: file, Name: "crew.jpg"})
	renamed := end()
	names("once camille renamed the photo and a Window", renamed, "marketing/strategy", "olivier/site")
	if renamed.File.File != "marketing/crew.jpg" {
		t.Errorf("once camille renamed the photo, finish_upload names it %s, want marketing/crew.jpg", renamed.File.File)
	}

	names("for a file that replaces nothing",
		f.upload(t, f.olivier, library.StartInput{Room: "marketing", Name: "team.jpg", Size: 5}, strings.NewReader("other"))())
}

// TestEditsAndPathsLeaveLibraryFiles checks that an update edits no file of
// a library, a text one included, and that get_window gives the content of
// none.
func TestEditsAndPathsLeaveLibraryFiles(t *testing.T) {
	f := setup(t)
	file := f.addFile(t, f.olivier, "", "notes.txt", "some notes")
	page := f.addFile(t, f.olivier, "", "page.html", "<p>a page</p>")
	f.showing(t, f.olivier, "", "Site", map[string]string{"notes.txt": file, "page.html": page})
	err := refuses(t, f, f.olivier, "update_window", UpdateInput{Window: "olivier/site", Edits: []Edit{{Path: "notes.txt", Find: "some", Replace: "no"}}})
	if want := `edit 1: "notes.txt" is a file of a library: place another one there with from_file, or give it whole in files`; !errors.Is(err, operation.ErrInvalid) || !strings.Contains(err.Error(), want) {
		t.Errorf("an edit of a file of a library: %v, want %s", err, want)
	}
	for name, in := range map[string]GetInput{
		"paths":           {Window: "olivier/site", Paths: []string{"index.html", "notes.txt"}},
		"include_content": {Window: "olivier/site", IncludeContent: true},
	} {
		files := do[Detail](t, f, f.olivier, "get_window", in).Files
		if len(files) != 3 || files[0].Content != "<h1>Site</h1>" {
			t.Fatalf("%s: files = %+v", name, files)
		}
		if got, want := files[1], (FileInfo{Path: "notes.txt", Size: 10, Type: "text/plain; charset=utf-8", Library: true, FromFile: file}); got != want {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
	// The content that the call gives takes its place.
	do[Window](t, f, f.olivier, "update_window", UpdateInput{Window: "olivier/site", Files: []File{{Path: "notes.txt", Content: "mine"}}})
	got := do[Detail](t, f, f.olivier, "get_window", GetInput{Window: "olivier/site", Paths: []string{"notes.txt"}}).Files[1]
	if got.Content != "mine" || got.Library || got.FromFile != "" {
		t.Errorf("once given whole: %+v", got)
	}
}

// TestSearchReadsPagesOfLibraries checks that a search finds a Window by the
// pages that it shows from a library, as by its own: up to a bound, since
// such a file may weigh 500 MB, and by the pages alone.
func TestSearchReadsPagesOfLibraries(t *testing.T) {
	f := setup(t)
	finds := func(word string, want ...string) {
		t.Helper()
		var got []string
		for _, w := range do[List](t, f, f.olivier, "list_windows", ListInput{Query: word}).Windows {
			got = append(got, w.Name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("a search for %s finds %q, want %q", word, got, want)
		}
	}
	comment := "<!--" + strings.Repeat("x", 1<<20) + "-->"
	small := f.addFile(t, f.olivier, "", "page.html", "<p>xylophone</p>")
	// The end of its upload has not cut this one to its size yet.
	if err := os.WriteFile(f.contents(t)[0], []byte("<p>xylophone</p><p>zither</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	long := f.addFile(t, f.olivier, "", "long.html", "<p>clarinet</p>"+comment+"<p>bassoon</p>")
	notes := f.addFile(t, f.olivier, "", "notes.txt", "a trombone")
	w := f.showing(t, f.olivier, "", "Site", map[string]string{"page.html": small, "long.html": long, "notes.txt": notes})
	for range 2 {
		finds("xylophone", "site")
		finds("clarinet", "site")
		for _, word := range []string{"zither", "bassoon", "trombone"} {
			finds(word)
		}
		// The pages stay in the next version, which reads them in the one
		// before, whatever becomes of the library.
		for _, content := range f.contents(t) {
			if err := os.Remove(content); err != nil {
				t.Fatal(err)
			}
		}
		do[Window](t, f, f.olivier, "update_window", UpdateInput{Window: w.ID, Edits: []Edit{{Path: "index.html", Find: "<h1>", Replace: "<h1>- "}}})
	}

	// Pages without a word do not have a call read gigabytes: those of a
	// library stop at 32 MiB together, and those of the Window are all read.
	blank, tuba := f.addFile(t, f.olivier, "", "blank.html", comment), f.addFile(t, f.olivier, "", "tuba.html", "<p>tuba</p>")
	many := map[string]string{"z.html": tuba}
	for i := range 32 {
		many[fmt.Sprintf("a/%d.html", i)] = blank
	}
	f.showing(t, f.olivier, "", "Oboe", many)
	finds("tuba")
	finds("oboe", "oboe")
	delete(many, "a/0.html")
	f.showing(t, f.olivier, "", "Viola", many)
	finds("tuba", "viola")
}

// TestPublishWhereACrashLeftFiles publishes a Window under an id that a call
// took before it: Cahut stopped between the files of that call and its
// commit, and left a folder and a database that no row names.
func TestPublishWhereACrashLeftFiles(t *testing.T) {
	f := setup(t)
	first := do[Window](t, f, f.olivier, "publish_window", json.RawMessage(petition(`, "INSERT INTO signatures (name, email) VALUES ('Ana', 'ana@example.com')"`, "")))
	id, _, err := current(context.Background(), f.db, first.Room, first.Name)
	if err != nil {
		t.Fatal(err)
	}
	f.s.data.Stop(f.s.dataDir(id))
	left := filepath.Dir(f.s.Dir(id+1, 1))
	if err := os.CopyFS(left, os.DirFS(filepath.Dir(f.s.Dir(id, 1)))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(left, "1", "clip.mp4"), []byte("a video"), 0o600); err != nil {
		t.Fatal(err)
	}

	w := do[Window](t, f, f.olivier, "publish_window", json.RawMessage(petition("", "")))
	if got := f.folder(t, w); got != f.s.Dir(id+1, 1) {
		t.Fatalf("the Window is in %s, not in the folder left", got)
	}
	d := do[Detail](t, f, f.olivier, "get_window", GetInput{Window: w.ID})
	if len(d.Files) != 1 || d.Files[0].Path != "index.html" {
		t.Errorf("files = %+v", d.Files)
	}
	if d.Data == nil || len(d.Data.Tables) != 1 || d.Data.Tables[0].Rows != 0 {
		t.Errorf("data = %+v, want an empty table", d.Data)
	}
}

func TestOneSourceForAFile(t *testing.T) {
	f := setup(t)
	file := f.addFile(t, f.olivier, "", "team.jpg", "a photo")
	const skill = "charte-acme/assets/logo.svg"
	for name, given := range map[string]File{
		"none":                    {},
		"an encoding alone":       {Encoding: "base64"},
		"content and from_file":   {Content: "x", FromFile: file},
		"content and from_skill":  {Content: "x", FromSkill: skill},
		"from_skill and the file": {FromSkill: skill, FromFile: file},
		"all three":               {Content: "x", FromSkill: skill, FromFile: file},
	} {
		given.Path = "a.jpg"
		err := refuses(t, f, f.olivier, "publish_window", PublishInput{Title: "Q3", Kind: Site, Declaration: &Declaration{}, Files: []File{{Path: "index.html", Content: "x"}, given}})
		if want := `file "a.jpg": give one of content, from_skill and from_file`; !errors.Is(err, operation.ErrInvalid) || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%s: %v, want %s", name, err, want)
		}
	}
	// An AI that writes the bytes of a photo itself gets them wrong: it reads
	// how to have the photo.
	photo := File{Path: "a.jpg", Content: "/9j/4AAQSkZJRg…", Encoding: "base64"}
	err := refuses(t, f, f.olivier, "publish_window", PublishInput{Title: "Q3", Kind: Site, Declaration: &Declaration{}, Files: []File{{Path: "index.html", Content: "x"}, photo}})
	const want = `file "a.jpg": content is not valid base64; never write an image in base64: list_files with upload_link gives a link to send it`
	if !errors.Is(err, operation.ErrInvalid) || !strings.HasSuffix(err.Error(), want) {
		t.Errorf("a base64 that does not decode: %v, want %s", err, want)
	}
}

// TestLogbookCountsLibraryFiles checks that the Logbook says how many files
// of a version come from a library, and never which.
func TestLogbookCountsLibraryFiles(t *testing.T) {
	f := setup(t)
	a, b := f.addFile(t, f.olivier, "", "passport.jpg", "a photo"), f.addFile(t, f.olivier, "", "visa.jpg", "another")
	w := f.showing(t, f.olivier, "", "Site", map[string]string{"img/a.jpg": a, "img/b.jpg": b})
	f.updated(t, `{"window": "olivier/site", "files": [{"path": "b.txt", "content": "x"}, {"path": "img/a.jpg", "from_file": "olivier/passport.jpg"}]}`)
	f.updated(t, `{"window": "olivier/site", "remove": ["img/a.jpg", "img/b.jpg"]}`)
	entries, err := logbook.List(context.Background(), f.db.Read, 3)
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(entries)
	for i, want := range []string{
		`site "Site", id ` + w.ID + `, 3 files, 13 bytes, 2 from the library; `,
		`version 2, "Site", 4 files, 14 bytes, 2 written, 0 edited, 0 removed, 2 kept, 2 from the library; `,
		`version 3, "Site", 2 files, 14 bytes, 0 written, 0 edited, 2 removed, 2 kept; `,
	} {
		if !strings.HasPrefix(entries[i].Detail, want) {
			t.Errorf("the Logbook says %q, want %q", entries[i].Detail, want)
		}
	}
	if kept, _ := json.Marshal(entries); strings.Contains(string(kept), "passport") || strings.Contains(string(kept), "visa") {
		t.Errorf("the Logbook names files: %s", kept)
	}
}

// TestUpdateKeepsAFileThatTheLibraryLost checks that an update links the
// photos that stay to those of the version before: after a power cut, the
// library may have lost its own link to them.
func TestUpdateKeepsAFileThatTheLibraryLost(t *testing.T) {
	f := setup(t)
	file := f.addFile(t, f.olivier, "", "team.jpg", "a photo")
	w := f.showing(t, f.olivier, "", "Site", map[string]string{"img/a.jpg": file})
	if err := os.Remove(f.contents(t)[0]); err != nil {
		t.Fatal(err)
	}
	do[Window](t, f, f.olivier, "update_window", UpdateInput{Window: w.ID, Edits: []Edit{{Path: "index.html", Find: "Site", Replace: "Q4"}}})
	if got := reads(t, filepath.Join(f.folder(t, w), "img/a.jpg")); got != "a photo" {
		t.Errorf("the photo holds %q", got)
	}
	err := refuses(t, f, f.olivier, "update_window", UpdateInput{Window: w.ID, Files: []File{{Path: "img/b.jpg", FromFile: file}}})
	if want := `file "img/b.jpg": `; !errors.Is(err, operation.ErrNotFound) || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "replace it") {
		t.Errorf("a file whose content is lost: %v", err)
	}
	if n := f.count(t, "SELECT version FROM windows"); n != 2 {
		t.Errorf("version %d, want the refused one gone", n)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(f.folder(t, w)), "3")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder of the refused version stays: %v", err)
	}
	// What the refusal asks for repairs the file.
	f.replaceFile(t, f.olivier, file, "a photo again")
	do[Window](t, f, f.olivier, "update_window", UpdateInput{Window: w.ID, Files: []File{{Path: "img/b.jpg", FromFile: file}}})
	if got := reads(t, filepath.Join(f.folder(t, w), "img/b.jpg")); got != "a photo again" {
		t.Errorf("once replaced, the file holds %q", got)
	}
}

// TestCopiesOfLibraryFilesNeedRoom checks that, on a disk without hard
// links, the copy of a file of a library that stays is refused when it would
// fill the disk: such a file may weigh far more than a Window.
func TestCopiesOfLibraryFilesNeedRoom(t *testing.T) {
	f := setup(t)
	file := f.addFile(t, f.olivier, "", "clip.mp4", strings.Repeat("x", 1000))
	w := f.showing(t, f.olivier, "", "Site", map[string]string{"clip.mp4": file})
	link, free := linkFile, disk.Free
	defer func() { linkFile, disk.Free = link, free }()
	linkFile = func(*os.Root, string, string) error { return errors.ErrUnsupported }
	update := UpdateInput{Window: w.ID, Edits: []Edit{{Path: "index.html", Find: "<h1>", Replace: "<h1>-"}}}

	disk.Free = func(string) (int64, error) { return disk.MinFreeSpace + 999, nil }
	if err := refuses(t, f, f.olivier, "update_window", update); !errors.Is(err, operation.ErrInvalid) || !strings.Contains(err.Error(), "almost full") {
		t.Errorf("a copy of 1,000 bytes with room for 999: %v", err)
	}
	disk.Free = func(string) (int64, error) { return disk.MinFreeSpace + 1000, nil }
	do[Window](t, f, f.olivier, "update_window", update)
	photo := filepath.Join(f.folder(t, w), "clip.mp4")
	if len(reads(t, photo)) != 1000 || same(t, photo, f.contents(t)[0]) {
		t.Error("the version links to the content, or holds another")
	}
}
