package library

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"cahut.cloud/internal/account"
	"cahut.cloud/internal/address"
	"cahut.cloud/internal/operation"
	"cahut.cloud/internal/room"
	"cahut.cloud/internal/store"
)

var admin = operation.Actor{Kind: operation.Admin, Via: "cli"}

type fixture struct {
	r       *operation.Registry
	db      *store.DB
	s       *Service
	olivier operation.Actor // in the console
	camille operation.Actor
}

// setup opens a Cahut with a library, and two people with their personal
// Rooms.
func setup(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	db, err := store.Open(ctx, filepath.Join(dir, "cahut.db"), store.CahutSchema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	f := &fixture{
		r:  operation.NewRegistry(db),
		db: db,
		s:  NewService(filepath.Join(dir, "library"), "https://cahut.test/", "https://cahut.test/console/", []byte("the key of a library in tests")),
	}
	account.Register(f.r)
	room.Register(f.r)
	f.s.Register(f.r)
	for _, handle := range []string{"olivier", "camille"} {
		u, err := operation.Do(ctx, f.r, account.CreateUser, admin, account.CreateUserInput{Handle: handle, Name: handle})
		if err != nil {
			t.Fatal(err)
		}
		a := operation.Actor{Kind: operation.Person, Via: "api", UserID: u.ID, Handle: handle, Session: 1}
		if handle == "olivier" {
			f.olivier = a
		} else {
			f.camille = a
		}
	}
	return f
}

func (f *fixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.db.Write.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func (f *fixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := f.db.Read.QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// put writes a file into the folder of the library, last changed at at.
func (f *fixture) put(t *testing.T, name string, at time.Time) {
	t.Helper()
	if err := os.MkdirAll(f.s.dir, 0o750); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(f.s.dir, name)
	if err := os.WriteFile(p, []byte("a photo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

// content makes a content of the library, with its file and its thumbnail,
// and returns its id and its uid.
func (f *fixture) content(t *testing.T, at time.Time) (int64, string) {
	t.Helper()
	uid := address.NewID()
	f.exec(t, "INSERT INTO library_contents (uid, size, type, created_at) VALUES (?, 7, 'image/jpeg', ?)", uid, store.FormatTime(at))
	f.put(t, uid, at)
	f.put(t, uid+".thumb", at)
	return int64(f.count(t, "SELECT id FROM library_contents WHERE uid = ?", uid)), uid
}

// onDisk returns the names of the files of the library on the disk.
func (f *fixture) onDisk(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(f.s.dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// withThumbs returns the names of the files of the contents uids.
func withThumbs(uids ...string) []string {
	var names []string
	for _, uid := range uids {
		names = append(names, uid, uid+".thumb")
	}
	slices.Sort(names)
	return names
}

// TestCollect checks that a content goes, from the database and from the
// disk, once no file, no upload and no version of a Window keeps it, and
// only when the call that collects it succeeds.
func TestCollect(t *testing.T) {
	f := setup(t)
	now := time.Now()
	at := store.FormatTime(now)
	personal := f.count(t, "SELECT id FROM rooms WHERE name = 'olivier'")

	byFile, ofFile := f.content(t, now)
	f.exec(t, `INSERT INTO library_files (room_id, name, name_key, content_id, added_by, changed_at) VALUES (?, 'a.jpg', 'a.jpg', ?, ?, ?)`,
		personal, byFile, f.olivier.UserID, at)
	byUpload, ofUpload := f.content(t, now)
	f.exec(t, `INSERT INTO library_uploads (hash, content_id, room_id, user_id, name, originals, created_at) VALUES (x'01', ?, ?, ?, 'b.jpg', 0, ?)`,
		byUpload, personal, f.olivier.UserID, at)
	byVersion, ofVersion := f.content(t, now)
	f.exec(t, `INSERT INTO windows (id, uid, room_id, name, title, kind, version, size, file_count, created_by, created_at, updated_at)
		VALUES (1, 'w', ?, 'site', 'Site', 'site', 1, 1, 1, ?, ?, ?)`, personal, f.olivier.UserID, at, at)
	f.exec(t, `INSERT INTO window_versions (window_id, number, size, file_count, published_by, published_at) VALUES (1, 1, 1, 1, ?, ?)`, f.olivier.UserID, at)
	f.exec(t, `INSERT INTO window_files (window_id, number, path, content_id) VALUES (1, 1, 'img/c.jpg', ?)`, byVersion)
	_, ofNothing := f.content(t, now)

	collect := func(fail error) error {
		_, err := operation.Do(context.Background(), f.r, &operation.Op[struct{}, struct{}]{
			Name: "collect",
			Run: func(ctx context.Context, c *operation.Call, _ struct{}) (struct{}, error) {
				if err := f.s.Collect(ctx, c); err != nil {
					t.Errorf("Collect: %v", err)
				}
				if len(f.onDisk(t)) != 8 {
					t.Errorf("files left the disk before the call was committed: %q", f.onDisk(t))
				}
				return struct{}{}, fail
			},
		}, admin, struct{}{})
		return err
	}

	if err := collect(operation.Invalidf("the call fails after it")); err == nil {
		t.Fatal("the call succeeded")
	}
	if n := f.count(t, "SELECT count(*) FROM library_contents"); n != 4 || len(f.onDisk(t)) != 8 {
		t.Errorf("a call that failed left %d contents and %q, want them all", n, f.onDisk(t))
	}

	if err := collect(nil); err != nil {
		t.Fatal(err)
	}
	if got, want := f.onDisk(t), withThumbs(ofFile, ofUpload, ofVersion); !slices.Equal(got, want) {
		t.Errorf("on the disk: %q, want %q without %s", got, want, ofNothing)
	}
	if n := f.count(t, "SELECT count(*) FROM library_contents WHERE uid = ?", ofNothing); n != 0 {
		t.Error("the content that nothing keeps is still in the database")
	}

	// What kept them goes: the Window with its versions, the upload, and
	// the Room with its files.
	f.exec(t, "DELETE FROM windows WHERE id = 1")
	f.exec(t, "DELETE FROM rooms WHERE id = ?", personal)
	f.exec(t, "DELETE FROM library_uploads")
	f.put(t, "a", now) // so that the folder holds 8 files again, as collect checks
	f.put(t, "b", now)
	if err := collect(nil); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, "SELECT count(*) FROM library_contents"); n != 0 || !slices.Equal(f.onDisk(t), []string{"a", "b"}) {
		t.Errorf("%d contents left, and %q", n, f.onDisk(t))
	}
}

// TestForget checks that an upload left unfinished goes after a day, with
// what it sent, and so do the files that a crash left on the disk without a
// row.
func TestForget(t *testing.T) {
	f := setup(t)
	now := time.Now()
	old, recent := now.Add(-25*time.Hour), now.Add(-23*time.Hour)
	personal := f.count(t, "SELECT id FROM rooms WHERE name = 'olivier'")
	upload := func(hash string, content any, at time.Time) {
		f.exec(t, `INSERT INTO library_uploads (hash, content_id, room_id, user_id, name, originals, created_at) VALUES (?, ?, ?, ?, 'a.jpg', 0, ?)`,
			[]byte(hash), content, personal, f.olivier.UserID, store.FormatTime(at))
	}
	left, _ := f.content(t, old)
	upload("left", left, old)
	under, ofUnder := f.content(t, recent)
	upload("under way", under, recent)
	upload("ended", nil, old)

	// A file of the library stays, whatever its age.
	kept, ofFile := f.content(t, old)
	f.exec(t, `INSERT INTO library_files (room_id, name, name_key, content_id, changed_at) VALUES (?, 'b.jpg', 'b.jpg', ?, ?)`,
		personal, kept, store.FormatTime(old))

	orphan, young := address.NewID(), address.NewID()
	f.put(t, orphan, old)
	f.put(t, orphan+".thumb", old)
	f.put(t, address.NewID()+".first", old)
	f.put(t, young, recent)
	f.put(t, "notes.txt", old) // not a content of the library: Cahut leaves it

	n, err := f.s.Forget(context.Background(), f.db, now)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Errorf("Forget = %d, want 3: the content of the upload, and the two without a row", n)
	}
	want := append(withThumbs(ofUnder, ofFile), young, "notes.txt")
	slices.Sort(want)
	if got := f.onDisk(t); !slices.Equal(got, want) {
		t.Errorf("on the disk: %q, want %q", got, want)
	}
	if n := f.count(t, "SELECT count(*) FROM library_uploads"); n != 1 {
		t.Errorf("%d uploads left, want the one of 23 hours", n)
	}
	if n, err := f.s.Forget(context.Background(), f.db, now); err != nil || n != 0 {
		t.Errorf("Forget again = %d, %v", n, err)
	}
}

// TestForgetWithoutALibrary checks a Cahut that never received a file, whose
// folder does not exist.
func TestForgetWithoutALibrary(t *testing.T) {
	f := setup(t)
	if n, err := f.s.Forget(context.Background(), f.db, time.Now()); err != nil || n != 0 {
		t.Errorf("Forget = %d, %v", n, err)
	}
}

// TestIndexes checks that deleting a content or a file looks at the rows
// that refer to it, and not at every row: SQLite reads them for each one
// that goes, and a Room goes with all of its files.
func TestIndexes(t *testing.T) {
	f := setup(t)
	for table, columns := range map[string][]string{
		"library_files":   {"content_id"},
		"library_uploads": {"content_id", "file_id", "replaces"},
		"window_files":    {"content_id", "file_id"},
	} {
		for _, column := range columns {
			var id, parent, unused int
			var plan string
			err := f.db.Read.QueryRowContext(context.Background(), "EXPLAIN QUERY PLAN SELECT 1 FROM "+table+" WHERE "+column+" = 1").Scan(&id, &parent, &unused, &plan)
			if err != nil || !strings.HasPrefix(plan, "SEARCH") {
				t.Errorf("%s by %s: %q, %v, want a search in an index", table, column, plan, err)
			}
		}
	}
}
