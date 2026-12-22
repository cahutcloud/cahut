package library

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"cahut.cloud/internal/account"
	"cahut.cloud/internal/logbook"
	"cahut.cloud/internal/operation"
	"cahut.cloud/internal/room"
	"cahut.cloud/internal/store"
)

// invoke calls the operation called name for who, with in as its input, and
// returns its answer.
func invoke[Out any](f *fixture, who operation.Actor, name string, in any) (Out, error) {
	args, _ := json.Marshal(in)
	out, err := f.r.Invoke(context.Background(), name, who, args)
	if err != nil {
		var none Out
		return none, err
	}
	return out.(Out), nil
}

// add sends a file that holds body to the library of room, the personal
// Room of who when it is empty.
func (f *fixture) add(t *testing.T, who operation.Actor, room, name, body string) Added {
	t.Helper()
	return f.end(t, f.start(t, who, room, name, int64(len(body))), body)
}

// replace sends a file that holds body in place of the file old.
func (f *fixture) replace(t *testing.T, who operation.Actor, old, name, body string) Added {
	t.Helper()
	out, err := invoke[Started](f, who, "start_upload", StartInput{Replace: old, Name: name, Size: int64(len(body))})
	if err != nil {
		t.Fatal(err)
	}
	return f.end(t, out.Upload, body)
}

// end sends body, all that the upload announced, and ends it.
func (f *fixture) end(t *testing.T, upload, body string) Added {
	t.Helper()
	f.send(t, upload, 0, []byte(body))
	added, err := f.finish(FinishInput{Upload: upload})
	if err != nil {
		t.Fatal(err)
	}
	return added
}

// found returns the file that who names ref, as from_file will find it.
func (f *fixture) found(who operation.Actor, ref string) (Found, error) {
	return operation.Do(context.Background(), f.r, &operation.Op[struct{}, Found]{
		Name:     "find_file",
		ReadOnly: true,
		Run:      func(ctx context.Context, c *operation.Call, _ struct{}) (Found, error) { return Find(ctx, c, ref) },
	}, who, struct{}{})
}

// names returns the names of the files of the library of room, in the order
// of list_files.
func (f *fixture) names(t *testing.T, who operation.Actor, in ListInput) []string {
	t.Helper()
	list, err := invoke[List](f, who, "list_files", in)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, file := range list.Files {
		names = append(names, file.File)
	}
	return names
}

// shown has a version of a Window of olivier show the file id.
func (f *fixture) shown(t *testing.T, file Found) {
	t.Helper()
	at := store.FormatTime(time.Now())
	f.exec(t, `INSERT INTO windows (id, uid, room_id, name, title, kind, version, size, file_count, created_by, created_at, updated_at)
		SELECT 1, 'w', id, 'site', 'Site', 'site', 1, 1, 1, ?, ?, ? FROM rooms WHERE name = 'olivier'`, f.olivier.UserID, at, at)
	f.exec(t, `INSERT INTO window_versions (window_id, number, size, file_count, published_by, published_at) VALUES (1, 1, 1, 1, ?, ?)`, f.olivier.UserID, at)
	f.exec(t, `INSERT INTO window_files (window_id, number, path, content_id, file_id) VALUES (1, 1, 'img/a.jpg', ?, ?)`, file.Content, file.ID)
}

// ai is an AI of who, which reaches the given Rooms only, or every Room of
// who when there is none.
func ai(who operation.Actor, rooms ...int64) operation.Actor {
	return operation.Actor{Kind: operation.AI, Via: "mcp", UserID: who.UserID, Handle: who.Handle, TokenID: 1, Client: "Claude", Rooms: rooms}
}

// TestTwentyPhotosOfOneName ends together the uploads of twenty photos that
// an iPhone calls image.jpg.
func TestTwentyPhotosOfOneName(t *testing.T) {
	f := setup(t)
	var want []string
	uploads := map[string]string{} // what each upload sends
	for n := 1; n <= 20; n++ {
		want = append(want, "olivier/"+numbered("image.jpg", n))
		body := fmt.Sprintf("photo %02d", n)
		upload := f.start(t, f.olivier, "", "image.jpg", int64(len(body)))
		f.send(t, upload, 0, []byte(body))
		uploads[upload] = body
	}
	var mu sync.Mutex
	bodies := map[string]string{} // by the name that the file got
	var wg sync.WaitGroup
	for upload, body := range uploads {
		wg.Go(func() {
			added, err := f.finish(FinishInput{Upload: upload})
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			defer mu.Unlock()
			bodies[added.File.File] = body
		})
	}
	wg.Wait()
	got := f.names(t, f.olivier, ListInput{})
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) || !slices.Contains(want, "olivier/image-20.jpg") {
		t.Errorf("the library holds %q, want %q", got, want)
	}
	// Each name leads to the photo that got it.
	for ref, body := range bodies {
		file, err := f.found(f.olivier, ref)
		if err != nil {
			t.Fatal(err)
		}
		if b := f.read(t, file.UID); string(b) != body {
			t.Errorf("%s holds %q, want %q", ref, b, body)
		}
	}
}

// TestNamesFromMacOS finds a file whatever the Unicode form and the case of
// its name: macOS decomposes its accents, and an AI writes them composed.
func TestNamesFromMacOS(t *testing.T) {
	f := setup(t)
	added := f.add(t, f.olivier, "", "e\u0301quipe.jpg", "photo")
	if added.File.File != "olivier/équipe.jpg" {
		t.Errorf("finish_upload = %q, want the name composed", added.File.File)
	}
	first, err := f.found(f.olivier, "olivier/équipe.jpg")
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"olivier/Équipe.JPG", "olivier/e\u0301quipe.jpg", "olivier/E\u0301QUIPE.jpg"} {
		if got, err := f.found(f.olivier, ref); err != nil || got != first {
			t.Errorf("Find(%q) = %+v, %v, want %+v", ref, got, err, first)
		}
	}
	if added := f.add(t, f.olivier, "", "ÉQUIPE.jpg", "photo"); added.File.File != "olivier/ÉQUIPE-2.jpg" {
		t.Errorf("a file of the same name in another case is %q", added.File.File)
	}
}

// TestScreenshotFromMacOS finds a screenshot, whose name has a narrow space
// that nobody types, by each writing of its name.
func TestScreenshotFromMacOS(t *testing.T) {
	f := setup(t)
	const typed = "olivier/Screenshot 2026-12-22 at 6.04.12 PM.png"
	narrow := strings.Replace(typed, " PM", "\u202FPM", 1)
	added := f.add(t, f.olivier, "", strings.TrimPrefix(narrow, "olivier/"), "photo")
	if added.File.File != typed {
		t.Errorf("finish_upload = %q, want %q", added.File.File, typed)
	}
	for _, ref := range []string{typed, narrow, strings.ReplaceAll(typed, " ", "\u00A0")} {
		if _, err := f.found(f.olivier, ref); err != nil {
			t.Errorf("Find(%q): %v", ref, err)
		}
		if got := f.names(t, f.olivier, ListInput{Query: strings.TrimPrefix(ref, "olivier/")}); !slices.Equal(got, []string{typed}) {
			t.Errorf("a search of %q finds %q", ref, got)
		}
	}
	// It takes the place of the other writings.
	if added := f.add(t, f.olivier, "", strings.TrimPrefix(typed, "olivier/"), "photo"); !strings.HasSuffix(added.File.File, " PM-2.png") {
		t.Errorf("a file of the same name is %q", added.File.File)
	}
}

// TestFind checks how a call names a file: by its Room and its name, which
// may be the one it had on the computer of its person.
func TestFind(t *testing.T) {
	f := setup(t)
	f.add(t, f.olivier, "", "Our team, 2026.jpg", "photo")
	f.add(t, f.olivier, "", "a/b.pdf", "a document")
	f.add(t, f.olivier, "", "file", "no name")
	long := strings.Repeat("é", 200) + ".jpeg"
	f.add(t, f.olivier, "", long, "photo")
	for ref, want := range map[string]Found{
		"olivier/Our team, 2026.jpg": {Name: "Our team, 2026.jpg", Size: 5, Type: "image/jpeg"},
		"olivier/a-b.pdf":            {Name: "a-b.pdf", Size: 10, Type: "application/pdf"},
		"olivier/a/b.pdf":            {Name: "a-b.pdf", Size: 10, Type: "application/pdf"},
		"olivier/" + long:            {Name: strings.Repeat("é", 125) + ".jpeg", Size: 5, Type: "image/jpeg"},
	} {
		got, err := f.found(f.olivier, ref)
		if err != nil || got.Name != want.Name || got.Size != want.Size || got.Type != want.Type || got.ID == 0 || got.Content == 0 || got.UID == "" {
			t.Errorf("Find(%q) = %+v, %v", ref, got, err)
		}
	}
	// What names no file never becomes the one that came without a name.
	for _, ref := range []string{"olivier/", "olivier/..", "olivier/ \u200B", "olivier/other.jpg"} {
		if _, err := f.found(f.olivier, ref); err == nil {
			t.Errorf("Find(%q) found a file", ref)
		} else {
			refused(t, err, "file_not_found")
		}
	}
	for _, ref := range []string{"", "file", "/file"} {
		if got, err := f.found(f.olivier, ref); !errors.Is(err, operation.ErrInvalid) || !strings.Contains(err.Error(), "marketing/team.jpg") {
			t.Errorf("Find(%q) = %+v, %v, want an error that says how to name a file", ref, got, err)
		}
	}
}

// TestOnlyMembersReachTheLibrary refuses the library of a Room to those who
// are not in it, the administrators of the Cahut included.
func TestOnlyMembersReachTheLibrary(t *testing.T) {
	f := setup(t)
	f.marketing(t)
	file := f.add(t, f.olivier, "marketing", "equipe.jpg", "photo").File.File
	person := func(handle string, administers bool) operation.Actor {
		u, err := operation.Do(context.Background(), f.r, account.CreateUser, admin, account.CreateUserInput{Handle: handle, Name: handle, Admin: administers})
		if err != nil {
			t.Fatal(err)
		}
		return operation.Actor{Kind: operation.Person, Via: "api", UserID: u.ID, Handle: handle, Session: 1}
	}
	chief, bruno := person("chief", true), person("bruno", false)
	if _, err := operation.Do(context.Background(), f.r, room.CreateRoom, bruno, room.CreateRoomInput{Title: "Sales"}); err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		who  operation.Actor
		code string // of the refusal
	}{
		"an administrator":         {chief, "not_in_room"},
		"the command line":         {admin, "not_in_room"},
		"a member of another Room": {bruno, "room_not_found"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := map[string]any{
				"list_files":  ListInput{Room: "marketing"},
				"rename_file": RenameFileInput{File: file, Name: "mine.jpg"},
				"delete_file": DeleteFileInput{File: file},
			}
			if tt.who.UserID != 0 { // an upload needs a person before anything else
				calls["start_upload"] = StartInput{Room: "marketing", Name: "mine.jpg", Size: 5}
			}
			for op, in := range calls {
				_, err := invoke[any](f, tt.who, op, in)
				if !errors.Is(err, operation.ErrForbidden) && !errors.Is(err, operation.ErrNotFound) {
					t.Errorf("%s = %v", op, err)
				}
				refused(t, err, tt.code)
			}
			if tt.who.UserID != 0 {
				_, err := invoke[Started](f, tt.who, "start_upload", StartInput{Replace: file, Name: "mine.jpg", Size: 5})
				refused(t, err, tt.code)
			}
			_, err := f.found(tt.who, file)
			refused(t, err, tt.code)
		})
	}
	if got := f.names(t, f.camille, ListInput{Room: "marketing"}); !slices.Equal(got, []string{file}) {
		t.Errorf("a member lists %q", got)
	}
	if n := f.count(t, "SELECT count(*) FROM library_uploads WHERE content_id IS NOT NULL"); n != 0 {
		t.Errorf("%d uploads began", n)
	}
}

// TestListFilesReach has an AI list the library of the Rooms that it was
// granted, and no other, and find there what it publishes. It changes
// nothing in a library.
func TestListFilesReach(t *testing.T) {
	f := setup(t)
	f.marketing(t)
	f.add(t, f.olivier, "marketing", "equipe.jpg", "photo")
	f.add(t, f.olivier, "", "passport.jpg", "photo")
	marketing := int64(f.count(t, "SELECT id FROM rooms WHERE name = 'marketing'"))
	list := func(who operation.Actor, in ListInput) (List, error) { return invoke[List](f, who, "list_files", in) }

	every, some := ai(f.olivier), ai(f.olivier, marketing)
	some.ReadOnly = true
	if got, err := list(every, ListInput{}); err != nil || len(got.Files) != 1 || got.Files[0].File != "olivier/passport.jpg" {
		t.Errorf("an AI that reaches every Room lists %+v, %v", got, err)
	}
	if got, err := list(some, ListInput{Room: "marketing", Query: "equipe"}); err != nil || len(got.Files) != 1 || got.Files[0].File != "marketing/equipe.jpg" {
		t.Errorf("an AI that may only read lists %+v, %v", got, err)
	}
	if _, err := f.found(some, "marketing/equipe.jpg"); err != nil {
		t.Errorf("Find in a Room that the AI reaches: %v", err)
	}
	for _, in := range []ListInput{{}, {Room: "olivier"}} {
		if got, err := list(some, in); !errors.Is(err, operation.ErrNotFound) {
			t.Errorf("list_files %+v of an AI that does not reach the Room = %+v, %v", in, got, err)
		}
	}
	if got, err := f.found(some, "olivier/passport.jpg"); !errors.Is(err, operation.ErrNotFound) {
		t.Errorf("Find in a Room that the AI does not reach = %+v, %v", got, err)
	}

	for name, in := range map[string]any{
		"start_upload": StartInput{Name: "a.jpg", Size: 1},
		"rename_file":  RenameFileInput{File: "marketing/equipe.jpg", Name: "a.jpg"},
		"delete_file":  DeleteFileInput{File: "marketing/equipe.jpg"},
	} {
		if _, err := invoke[any](f, every, name, in); !errors.Is(err, operation.ErrForbidden) {
			t.Errorf("%s by an AI: %v, want it refused", name, err)
		}
	}

	// The Logbook keeps what an AI reads.
	entries, err := logbook.List(context.Background(), f.db.Read, 10)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(entries, func(e logbook.Entry) bool { return e.Operation == "list_files" && e.Target == "marketing" })
	if i < 0 || entries[i].Detail != `query "equipe"; 1 files` || entries[i].Client != "Claude" {
		t.Errorf("the entries of the AI: %+v", entries)
	}
}

func TestListFiles(t *testing.T) {
	f := setup(t)
	if got, err := invoke[List](f, f.olivier, "list_files", ListInput{}); err != nil || got.Files == nil || len(got.Files) != 0 || got.Total != 0 || got.Size != 0 {
		t.Errorf("an empty library = %+v, %v", got, err)
	}
	now := time.Now()
	f.r.Now = func() time.Time { return now }
	for _, name := range []string{"Équipe à Lyon.jpg", "IMG_4213.HEIC", "tarifs-2026.pdf", "🎉.png"} {
		now = now.Add(time.Minute)
		f.add(t, f.olivier, "", name, "12345")
	}
	// At the same time as the one before, with a name that comes after its
	// name: the index of the names would give it last.
	f.add(t, f.olivier, "", "🚀.txt", "1")
	f.add(t, f.camille, "", "equipe.jpg", "hers")

	all, err := invoke[List](f, f.olivier, "list_files", ListInput{Room: "olivier"})
	if err != nil {
		t.Fatal(err)
	}
	if all.Total != 5 || all.Size != 21 || len(all.Files) != 5 {
		t.Errorf("list_files = %d files of %d, %d bytes", len(all.Files), all.Total, all.Size)
	}
	if first := all.Files[1]; first.File != "olivier/🎉.png" || first.Type != "image/png" || first.Size != 5 || !first.Changed.Equal(now.UTC().Truncate(time.Millisecond)) {
		t.Errorf("a file of the list = %+v", first)
	}

	for query, want := range map[string][]string{
		"":              {"🚀.txt", "🎉.png", "tarifs-2026.pdf", "IMG_4213.HEIC", "Équipe à Lyon.jpg"},
		"equipe":        {"Équipe à Lyon.jpg"},
		"E\u0301QUIP":   {"Équipe à Lyon.jpg"},
		"lyon équipe":   {"Équipe à Lyon.jpg"}, // the words, in any order
		"équipe/a lyon": {"Équipe à Lyon.jpg"}, // whatever is between them
		"4213":          {"IMG_4213.HEIC"},     // in the middle of a name
		"26 tarif":      {"tarifs-2026.pdf"},
		"lyon paris":    {},
		"🎉":             {"🎉.png"},
		"_":             {"IMG_4213.HEIC"}, // no word: the characters themselves
		"  ":            {"🚀.txt", "🎉.png", "tarifs-2026.pdf", "IMG_4213.HEIC", "Équipe à Lyon.jpg"},
	} {
		for i := range want {
			want[i] = "olivier/" + want[i]
		}
		if got := f.names(t, f.olivier, ListInput{Query: query}); !slices.Equal(got, want) {
			t.Errorf("a search of %q = %q, want %q", query, got, want)
		}
	}

	// The total and the size count what the limit leaves out.
	got, err := invoke[List](f, f.olivier, "list_files", ListInput{Query: ".", Limit: 1})
	if err != nil || len(got.Files) != 1 || got.Files[0].File != "olivier/🚀.txt" || got.Total != 5 || got.Size != 21 {
		t.Errorf("list_files with a limit = %+v, %v", got, err)
	}
	for _, limit := range []int{-1, MaxFiles + 1} {
		if _, err := invoke[List](f, f.olivier, "list_files", ListInput{Limit: limit}); !errors.Is(err, operation.ErrInvalid) {
			t.Errorf("limit %d: %v", limit, err)
		}
	}
	id, _ := f.content(t, now)
	f.exec(t, `WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 150)
		INSERT INTO library_files (room_id, name, name_key, content_id, changed_at)
		SELECT (SELECT id FROM rooms WHERE name = 'camille'), i || '.jpg', i || '.jpg', ?, ? FROM n`, id, store.FormatTime(now))
	if got, err := invoke[List](f, f.camille, "list_files", ListInput{}); err != nil || len(got.Files) != 100 || got.Total != 151 {
		t.Errorf("list_files without a limit = %d files of %d, %v", len(got.Files), got.Total, err)
	}
	if got, err := invoke[List](f, f.camille, "list_files", ListInput{Limit: MaxFiles}); err != nil || len(got.Files) != 151 {
		t.Errorf("list_files with the highest limit = %d files, %v", len(got.Files), err)
	}
}

// TestListFilesNotes checks that a list says what an AI must know of its
// files before it places them, once each, and nothing of those that it
// leaves out.
func TestListFilesNotes(t *testing.T) {
	f := setup(t)
	now := time.Now()
	f.r.Now = func() time.Time { return now }
	for _, file := range []struct {
		name, warning string
		located       bool
	}{
		{"tarifs.pdf", "", false}, {"plan.pdf", "", false}, {"IMG_1.HEIC", warningHEIC, false},
		{"clip.mov", warningHEVC, false}, {"beach.jpg", "", true}, {"team.jpg", "", false},
	} {
		now = now.Add(time.Second)
		f.add(t, f.olivier, "", file.name, "12345")
		f.exec(t, "UPDATE library_contents SET warning = ?, located = ? WHERE id = (SELECT content_id FROM library_files WHERE name = ?)",
			file.warning, file.located, file.name)
	}
	const (
		pdf     = "Link to a PDF in a new tab: browsers do not show one inside a Window."
		heic    = "Most browsers do not show a HEIC photo: ask for a JPEG."
		hevc    = "Many browsers do not play an HEVC video."
		located = "A file marked located may still say where it was taken: tell the user before others see it."
	)
	for name, tt := range map[string]struct {
		in   ListInput
		want []string
	}{
		"a photo":           {ListInput{Query: "team"}, nil},
		"no file":           {ListInput{Query: "none"}, nil},
		"two PDFs":          {ListInput{Query: "pdf"}, []string{pdf}},
		"a HEIC":            {ListInput{Query: "heic"}, []string{heic}},
		"a video in HEVC":   {ListInput{Query: "clip"}, []string{hevc}},
		"a located photo":   {ListInput{Query: "beach"}, []string{located}},
		"all of them":       {ListInput{}, []string{pdf, heic, hevc, located}},
		"the two latest":    {ListInput{Limit: 2}, []string{located}},
		"the latest of all": {ListInput{Limit: 1}, nil},
	} {
		got, err := invoke[List](f, ai(f.olivier), "list_files", tt.in)
		if err != nil || !slices.Equal(got.Notes, tt.want) {
			t.Errorf("%s: notes = %q, %v, want %q", name, got.Notes, err, tt.want)
		}
	}
}

func TestRenameFile(t *testing.T) {
	f := setup(t)
	added := f.add(t, f.olivier, "", "photo.jpg", "photo")
	f.add(t, f.olivier, "", "tour.jpg", "tour")
	f.add(t, f.camille, "", "lyon.jpg", "lyon")
	before, err := f.found(f.olivier, "olivier/photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	at := "olivier/photo.jpg"
	for _, tt := range [][2]string{
		{"Photo.JPG", "Photo.JPG"}, // its own name in another case
		{"Photo.JPG", "Photo.JPG"},
		{"lyon.jpg", "lyon.jpg"}, // taken in another library only
		{" a/b\u200B.jpg ", "a-b.jpg"},
		{"e\u0301te\u0301.jpg", "été.jpg"},
	} {
		got, err := invoke[File](f, f.olivier, "rename_file", RenameFileInput{File: at, Name: tt[0]})
		if err != nil || got.File != "olivier/"+tt[1] || got.Size != 5 {
			t.Fatalf("rename_file %s to %q = %+v, %v", at, tt[0], got, err)
		}
		// It is not a newer file, which would come first in the list.
		if !got.Changed.Equal(added.Changed) {
			t.Errorf("rename_file moved the date of %s", at)
		}
		at = got.File
		if after, err := f.found(f.olivier, at); err != nil || after.ID != before.ID || after.Content != before.Content {
			t.Errorf("%s = %+v, %v, want the file %+v", at, after, err, before)
		}
	}
	_, err = f.found(f.olivier, "olivier/photo.jpg")
	refused(t, err, "file_not_found")
	if added := f.add(t, f.olivier, "", "photo.jpg", "new"); added.File.File != "olivier/photo.jpg" {
		t.Errorf("the name that was left goes to %q", added.File.File)
	}

	// Renaming never takes the name of another file, nor makes one up.
	for _, name := range []string{"tour.jpg", "TOUR.jpg"} {
		_, err := invoke[File](f, f.olivier, "rename_file", RenameFileInput{File: at, Name: name})
		refused(t, err, "file_name_taken")
	}
	for _, name := range []string{"", " .. "} {
		_, err := invoke[File](f, f.olivier, "rename_file", RenameFileInput{File: at, Name: name})
		refused(t, err, "name_empty")
	}
	_, err = invoke[File](f, f.olivier, "rename_file", RenameFileInput{File: "olivier/gone.jpg", Name: "a.jpg"})
	refused(t, err, "file_not_found")
}

// uploading starts to replace the file old, for who, and sends body.
func (f *fixture) uploading(t *testing.T, who operation.Actor, old, name, body string) string {
	t.Helper()
	out, err := invoke[Started](f, who, "start_upload", StartInput{Replace: old, Name: name, Size: int64(len(body))})
	if err != nil {
		t.Fatal(err)
	}
	f.send(t, out.Upload, 0, []byte(body))
	return out.Upload
}

func TestReplaceKeepsTheName(t *testing.T) {
	f := setup(t)
	f.marketing(t)
	now := time.Now().Add(-time.Hour)
	f.r.Now = func() time.Time { return now }
	f.add(t, f.olivier, "marketing", "equipe.jpg", "former")
	f.add(t, f.olivier, "marketing", "tour.jpg", "tour")
	before, err := f.found(f.olivier, "marketing/equipe.jpg")
	if err != nil {
		t.Fatal(err)
	}

	now = now.Add(time.Minute)
	upload := f.uploading(t, f.camille, "marketing/equipe.jpg", "IMG_1.PNG", "a newer photo")
	if b := f.read(t, before.UID); string(b) != "former" {
		t.Errorf("the file holds %q before the end of the upload", b)
	}
	added, err := f.finish(FinishInput{Upload: upload})
	if err != nil {
		t.Fatal(err)
	}
	// What the file holds changes, its type included, and nothing else.
	if added.File.File != "marketing/equipe.jpg" || added.Type != "image/png" || added.Size != 13 || !added.Changed.Equal(now.UTC().Truncate(time.Millisecond)) {
		t.Errorf("finish_upload = %+v", added)
	}
	after, err := f.found(f.olivier, "marketing/equipe.jpg")
	if err != nil || after.ID != before.ID || after.Content == before.Content || string(f.read(t, after.UID)) != "a newer photo" {
		t.Errorf("the file is %+v, %v, and was %+v", after, err, before)
	}
	if got := f.names(t, f.olivier, ListInput{Room: "marketing"}); !slices.Equal(got, []string{"marketing/equipe.jpg", "marketing/tour.jpg"}) {
		t.Errorf("the library holds %q, want the file replaced first", got)
	}
	// Nothing keeps what it held.
	if n := f.count(t, "SELECT count(*) FROM library_contents WHERE id = ?", before.Content); n != 0 || slices.Contains(f.onDisk(t), before.UID) {
		t.Error("the former content is still there")
	}
	if n := f.count(t, "SELECT count(*) FROM library_files WHERE id = ? AND added_by = ?", after.ID, f.camille.UserID); n != 1 {
		t.Error("the file is not said to come from who replaced it")
	}
	// Its end may be asked again.
	if again, err := f.finish(FinishInput{Upload: upload}); err != nil || again.File.File != added.File.File || again.Size != added.Size {
		t.Errorf("finish_upload again = %+v, %v", again, err)
	}

	// A canceled replacement replaces nothing.
	if err := f.cancel(f.uploading(t, f.camille, "marketing/equipe.jpg", "a.jpg", "canceled")); err != nil {
		t.Fatal(err)
	}
	if got, err := f.found(f.olivier, "marketing/equipe.jpg"); err != nil || got != after {
		t.Errorf("after a canceled upload, the file is %+v, %v", got, err)
	}
	// One that comes without a name has the type that the kept name gives.
	if got := f.replace(t, f.camille, "marketing/equipe.jpg", "", "a photo"); got.File.File != "marketing/equipe.jpg" || got.Type != "image/jpeg" {
		t.Errorf("a replacement without a name = %+v", got)
	}
}

// TestCanceledReplacementNamesItsFile checks that the Logbook says which
// file was to be replaced, by the name that it has now, and not the name of
// what was sent.
func TestCanceledReplacementNamesItsFile(t *testing.T) {
	f := setup(t)
	f.marketing(t)
	f.add(t, f.olivier, "marketing", "equipe.jpg", "former")
	upload := f.uploading(t, f.camille, "marketing/equipe.jpg", "IMG_1.jpg", "newer")
	if _, err := invoke[File](f, f.olivier, "rename_file", RenameFileInput{File: "marketing/equipe.jpg", Name: "team.jpg"}); err != nil {
		t.Fatal(err)
	}
	if err := f.cancel(upload); err != nil {
		t.Fatal(err)
	}
	entries, err := logbook.List(context.Background(), f.db.Read, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Operation != "cancel_upload" || entries[0].Target != "marketing/team.jpg" || entries[0].UserHandle != "camille" {
		t.Errorf("the entry of the cancellation: %+v", entries)
	}
}

// TestReplaceAFileThatChanged ends a replacement after its file was
// renamed, replaced or deleted by someone else.
func TestReplaceAFileThatChanged(t *testing.T) {
	f := setup(t)
	f.marketing(t)
	f.add(t, f.olivier, "marketing", "equipe.jpg", "former")
	before, err := f.found(f.olivier, "marketing/equipe.jpg")
	if err != nil {
		t.Fatal(err)
	}
	upload := f.uploading(t, f.camille, "marketing/equipe.jpg", "a.jpg", "of camille")
	if _, err := invoke[File](f, f.olivier, "rename_file", RenameFileInput{File: "marketing/equipe.jpg", Name: "Team.jpg"}); err != nil {
		t.Fatal(err)
	}
	f.add(t, f.olivier, "marketing", "equipe.jpg", "another file, of the former name")
	f.replace(t, f.olivier, "marketing/team.jpg", "b.jpg", "of olivier")
	added, err := f.finish(FinishInput{Upload: upload})
	if err != nil || added.File.File != "marketing/Team.jpg" {
		t.Fatalf("finish_upload = %+v, %v, want the file under its new name", added, err)
	}
	after, err := f.found(f.olivier, "marketing/team.jpg")
	if err != nil || after.ID != before.ID || string(f.read(t, after.UID)) != "of camille" {
		t.Errorf("the file is %+v, %v, want what came last", after, err)
	}
	if n := len(f.onDisk(t)); n != 2 || f.count(t, "SELECT count(*) FROM library_contents") != 2 {
		t.Errorf("%d contents on the disk, want those of the two files", n)
	}

	// The upload goes with its file, and what it sent too.
	upload = f.uploading(t, f.camille, "marketing/team.jpg", "a.jpg", "too late")
	if _, err := invoke[DeletedFile](f, f.olivier, "delete_file", DeleteFileInput{File: "marketing/team.jpg"}); err != nil {
		t.Fatal(err)
	}
	_, err = f.finish(FinishInput{Upload: upload})
	refused(t, err, "upload_ended")
	_, err = f.s.Received(context.Background(), f.db, upload)
	refused(t, err, "upload_ended")
	if got := f.names(t, f.olivier, ListInput{Room: "marketing"}); !slices.Equal(got, []string{"marketing/equipe.jpg"}) || len(f.onDisk(t)) != 1 {
		t.Errorf("the library holds %q, and %d files on the disk", got, len(f.onDisk(t)))
	}
}

func TestStartReplaceRefuses(t *testing.T) {
	f := setup(t)
	f.marketing(t)
	f.add(t, f.olivier, "marketing", "equipe.jpg", "former")
	_, err := invoke[Started](f, f.olivier, "start_upload", StartInput{Replace: "marketing/other.jpg", Name: "a.jpg", Size: 5})
	refused(t, err, "file_not_found")
	_, err = invoke[Started](f, f.olivier, "start_upload", StartInput{Replace: "marketing/equipe.jpg", Name: "a.jpg"})
	refused(t, err, "file_empty")
	if _, err := invoke[Started](f, f.olivier, "start_upload", StartInput{Room: "olivier", Replace: "marketing/equipe.jpg", Name: "a.jpg", Size: 5}); !errors.Is(err, operation.ErrInvalid) {
		t.Errorf("a file of another Room than the one given: %v", err)
	}
	if _, err := invoke[Started](f, f.olivier, "start_upload", StartInput{Room: "marketing", Replace: "marketing/equipe.jpg", Name: "a.jpg", Size: 5}); err != nil {
		t.Errorf("a file of the Room given: %v", err)
	}
}

// TestReplaceAFileThatAWindowShows leaves the Window as it is.
func TestReplaceAFileThatAWindowShows(t *testing.T) {
	f := setup(t)
	f.add(t, f.olivier, "", "equipe.jpg", "former")
	file, err := f.found(f.olivier, "olivier/equipe.jpg")
	if err != nil {
		t.Fatal(err)
	}
	f.shown(t, file)
	f.replace(t, f.olivier, "olivier/equipe.jpg", "a.jpg", "newer")
	if n := f.count(t, "SELECT content_id FROM window_files"); int64(n) != file.Content || string(f.read(t, file.UID)) != "former" {
		t.Error("the Window does not show the former content any more")
	}
}

// TestDeleteAFileThatAWindowShows deletes a file that a version of a Window
// shows, which keeps its content, then one that nothing shows.
func TestDeleteAFileThatAWindowShows(t *testing.T) {
	f := setup(t)
	f.add(t, f.olivier, "", "equipe.jpg", "photo")
	f.add(t, f.olivier, "", "tour.jpg", "tour")
	shown, err := f.found(f.olivier, "olivier/equipe.jpg")
	if err != nil {
		t.Fatal(err)
	}
	f.shown(t, shown)
	for name, freed := range map[string]bool{"equipe.jpg": false, "tour.jpg": true} {
		got, err := invoke[DeletedFile](f, f.olivier, "delete_file", DeleteFileInput{File: "olivier/" + strings.ToUpper(name)})
		if err != nil || got.File != "olivier/"+name || got.Freed != freed {
			t.Errorf("delete_file %s = %+v, %v, want freed %t", name, got, err, freed)
		}
		_, err = invoke[DeletedFile](f, f.olivier, "delete_file", DeleteFileInput{File: "olivier/" + name})
		refused(t, err, "file_not_found")
	}
	if left := f.onDisk(t); !slices.Equal(left, []string{shown.UID}) || string(f.read(t, shown.UID)) != "photo" {
		t.Errorf("on the disk: %q, want the content that the Window shows", left)
	}
	if n := f.count(t, "SELECT count(*) FROM window_files WHERE content_id = ? AND file_id IS NULL", shown.Content); n != 1 {
		t.Error("the Window lost its file, or still names the one that was deleted")
	}
}

// TestDeleteAFileThatChanged deletes a file as list_files showed it, and
// not what came in its place since.
func TestDeleteAFileThatChanged(t *testing.T) {
	f := setup(t)
	now := time.Date(2026, 12, 22, 10, 0, 0, 120_456_789, time.UTC) // the Cahut keeps its milliseconds
	f.r.Now = func() time.Time { return now }
	f.add(t, f.olivier, "", "equipe.jpg", "former")
	f.add(t, f.olivier, "", "tour.jpg", "tour")
	// shown returns the changed_at of each file, as the console reads it.
	shown := func() map[string]json.RawMessage {
		t.Helper()
		out, err := invoke[List](f, f.olivier, "list_files", ListInput{})
		if err != nil {
			t.Fatal(err)
		}
		var list struct {
			Files []struct {
				File    string          `json:"file"`
				Changed json.RawMessage `json:"changed_at"`
			} `json:"files"`
		}
		b, _ := json.Marshal(out)
		if err := json.Unmarshal(b, &list); err != nil {
			t.Fatal(err)
		}
		at := map[string]json.RawMessage{}
		for _, file := range list.Files {
			at[file.File] = file.Changed
		}
		return at
	}
	del := func(file string, at json.RawMessage) error {
		_, err := invoke[DeletedFile](f, f.olivier, "delete_file", map[string]any{"file": file, "changed_at": at})
		return err
	}

	before := shown()
	now = now.Add(time.Millisecond)
	f.replace(t, f.olivier, "olivier/equipe.jpg", "", "newer")
	refused(t, del("olivier/equipe.jpg", before["olivier/equipe.jpg"]), "file_changed")
	// Another file that took the name is not the one that was shown either.
	if _, err := invoke[File](f, f.olivier, "rename_file", RenameFileInput{File: "olivier/tour.jpg", Name: "lyon.jpg"}); err != nil {
		t.Fatal(err)
	}
	f.add(t, f.olivier, "", "tour.jpg", "another")
	refused(t, del("olivier/tour.jpg", before["olivier/tour.jpg"]), "file_changed")
	if n := f.count(t, "SELECT count(*) FROM library_files"); n != 3 || len(f.onDisk(t)) != 3 {
		t.Errorf("%d files in the library, and %d on the disk, want 3", n, len(f.onDisk(t)))
	}

	// A new name changes nothing of what was shown.
	for file, at := range map[string]json.RawMessage{
		"olivier/lyon.jpg":   before["olivier/tour.jpg"],
		"olivier/equipe.jpg": shown()["olivier/equipe.jpg"],
		"olivier/tour.jpg":   json.RawMessage(`"2026-12-22T11:00:00.121999+01:00"`), // another writing of the same time
	} {
		if err := del(file, at); err != nil {
			t.Errorf("delete_file %s, unchanged since %s: %v", file, at, err)
		}
	}
}

// TestLibraryLogbook reads what the Logbook keeps of a file: its name, its
// size and who changed it, and never what opens or holds it.
func TestLibraryLogbook(t *testing.T) {
	f := setup(t)
	f.marketing(t)
	var secrets []string
	body := strings.Repeat("secret", 250) // 1.5 kB
	upload := f.start(t, f.camille, "marketing", "equipe.jpg", int64(len(body)))
	f.end(t, upload, body)
	secrets = append(secrets, upload, "secretsecret")
	upload = f.uploading(t, f.camille, "marketing/equipe.jpg", "IMG_1.jpg", body+body)
	if _, err := f.finish(FinishInput{Upload: upload}); err != nil {
		t.Fatal(err)
	}
	secrets = append(secrets, upload)
	if _, err := invoke[File](f, f.olivier, "rename_file", RenameFileInput{File: "marketing/EQUIPE.jpg", Name: "team.jpg"}); err != nil {
		t.Fatal(err)
	}
	if _, err := invoke[File](f, f.olivier, "rename_file", RenameFileInput{File: "marketing/equipe.jpg", Name: "team.jpg"}); err == nil {
		t.Fatal("a file that is not there any more was renamed")
	}
	file, err := f.found(f.olivier, "marketing/team.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := invoke[DeletedFile](f, f.olivier, "delete_file", DeleteFileInput{File: "marketing/team.jpg"}); err != nil {
		t.Fatal(err)
	}
	secrets = append(secrets, file.UID)

	entries, err := logbook.List(context.Background(), f.db.Read, 7)
	if err != nil {
		t.Fatal(err)
	}
	marketing := int64(f.count(t, "SELECT id FROM rooms WHERE name = 'marketing'"))
	slices.Reverse(entries)
	for i, want := range []logbook.Entry{
		{Operation: "start_upload", UserHandle: "camille", Target: "marketing/equipe.jpg", Detail: "1.5 kB", Outcome: logbook.OK},
		{Operation: "finish_upload", UserHandle: "camille", Target: "marketing/equipe.jpg", Detail: "1.5 kB", Outcome: logbook.OK},
		{Operation: "start_upload", UserHandle: "camille", Target: "marketing/equipe.jpg", Detail: "3 kB, in place of 1.5 kB", Outcome: logbook.OK},
		{Operation: "finish_upload", UserHandle: "camille", Target: "marketing/equipe.jpg", Detail: "3 kB, in place of 1.5 kB", Outcome: logbook.OK},
		{Operation: "rename_file", UserHandle: "olivier", Target: "marketing/equipe.jpg", Detail: "to marketing/team.jpg, 3 kB", Outcome: logbook.OK},
		{Operation: "rename_file", UserHandle: "olivier", Target: "marketing/equipe.jpg", Outcome: logbook.Failed},
		{Operation: "delete_file", UserHandle: "olivier", Target: "marketing/team.jpg", Detail: "3 kB", Outcome: logbook.OK},
	} {
		got := entries[i]
		if got.Operation != want.Operation || got.UserHandle != want.UserHandle || got.Target != want.Target || got.Detail != want.Detail ||
			got.Outcome != want.Outcome || got.RoomID != marketing {
			t.Errorf("entry %d = %+v, want %+v", i, got, want)
		}
	}
	all, _ := json.Marshal(entries)
	for _, secret := range secrets {
		if bytes.Contains(all, []byte(secret)) {
			t.Errorf("the Logbook holds %q", secret)
		}
	}
}

// TestRoomCountsItsFiles reads the number of files of a Room in get_room.
func TestRoomCountsItsFiles(t *testing.T) {
	f := setup(t)
	f.marketing(t)
	f.add(t, f.olivier, "marketing", "a.jpg", "a")
	f.add(t, f.camille, "marketing", "b.jpg", "b")
	f.add(t, f.olivier, "", "c.jpg", "c")
	f.start(t, f.olivier, "marketing", "d.jpg", 1) // which has not ended
	d, err := operation.Do(context.Background(), f.r, room.GetRoom, f.camille, room.GetInput{Room: "marketing"})
	if err != nil || d.Files != 2 {
		t.Errorf("get_room = %+v, %v, want 2 files", d, err)
	}
}
