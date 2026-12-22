package window

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"cahut.cloud/internal/windata"
)

// folders returns what the folder of the Window id holds, or nil when it is
// gone.
func (f *fixture) folders(t *testing.T, id int64) []string {
	t.Helper()
	return names(t, filepath.Join(f.s.dir, strconv.FormatInt(id, 10)))
}

// names returns the names of what dir holds, or nil when it is gone.
func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// crashAfter runs call, then puts back what it took from the folders of
// Windows, as if Cahut had stopped once the call was committed, before it
// removed anything.
func (f *fixture) crashAfter(t *testing.T, call func()) {
	t.Helper()
	before := t.TempDir()
	if err := os.CopyFS(before, os.DirFS(f.s.dir)); err != nil {
		t.Fatal(err)
	}
	call()
	for _, id := range names(t, before) {
		for _, name := range names(t, filepath.Join(before, id)) {
			from, to := filepath.Join(before, id, name), filepath.Join(f.s.dir, id, name)
			if _, err := os.Lstat(to); err == nil {
				continue
			}
			if err := os.CopyFS(to, os.DirFS(from)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// leave leaves a folder where a call wrote before a crash cut it short.
func leave(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "clip.mp4"), []byte("a video"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// sweep sweeps as of now plus later, and checks how many folders went.
func (f *fixture) sweep(t *testing.T, later time.Duration, want int) {
	t.Helper()
	n, err := f.s.Sweep(context.Background(), f.db, time.Now().Add(later))
	if err != nil || n != want {
		t.Errorf("Sweep = %d, %v, want %d folders", n, err, want)
	}
}

// day is long enough for a folder without a row to go.
const day = leftFor + time.Minute

func (f *fixture) publishID(t *testing.T, args string) int64 {
	t.Helper()
	w := do[Window](t, f, f.olivier, "publish_window", json.RawMessage(args))
	id, _, err := current(context.Background(), f.db, w.Room, w.Name)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (f *fixture) edit(t *testing.T, window string) {
	t.Helper()
	do[Window](t, f, f.olivier, "update_window", UpdateInput{Window: window, Files: []File{{Path: "more.txt", Content: "more"}}})
}

// TestSweepAfterACommit has Cahut stop between the commit of a call and the
// removal of the folders that the call deleted.
func TestSweepAfterACommit(t *testing.T) {
	f := setup(t)
	id := f.publishID(t, petition("", ""))
	const window = "olivier/save-the-river"
	f.edit(t, window)
	f.crashAfter(t, func() { f.edit(t, window) })
	if got := f.folders(t, id); !slices.Equal(got, []string{"1", "2", "3", "data"}) {
		t.Fatalf("after the crash, the Window has %v", got)
	}
	f.sweep(t, day, 1)
	if got := f.folders(t, id); !slices.Equal(got, []string{"2", "3", "data"}) {
		t.Errorf("after the sweep, the Window has %v", got)
	}
	if d := do[Detail](t, f, f.olivier, "get_window", GetInput{Window: window}); d.Data == nil || len(d.Data.Tables) != 1 || len(d.Files) != 2 {
		t.Errorf("after the sweep, the Window is %+v", d)
	}

	// A Window that is purged, and those of a Room that is deleted, go with
	// their data.
	do[Window](t, f, f.olivier, "trash_window", RefInput{Window: window})
	f.crashAfter(t, func() { do[Window](t, f, person(f.olivier), "purge_window", RefInput{Window: window}) })
	f.team(t)
	w := f.showing(t, f.olivier, "marketing", "Q3", nil)
	of, _, err := current(context.Background(), f.db, w.Room, w.Name)
	if err != nil {
		t.Fatal(err)
	}
	f.crashAfter(t, func() { do[DeletedRoom](t, f, person(f.olivier), "delete_room", DeleteRoomInput{Room: "marketing"}) })
	if !f.files(id) || !f.files(of) {
		t.Fatal("the crash left nothing")
	}
	f.sweep(t, 0, 2)
	if f.files(id) || f.files(of) {
		t.Errorf("after the sweep, %v stay", names(t, f.s.dir))
	}
	f.sweep(t, day, 0)
}

// TestSweepBeforeACommit has Cahut stop while a call writes its files, whose
// rows are never committed.
func TestSweepBeforeACommit(t *testing.T) {
	f := setup(t)
	id := f.publishID(t, deck)
	leave(t, f.s.Dir(id, 2))
	f.sweep(t, leftFor-time.Minute, 0)
	f.sweep(t, day, 1)
	leave(t, f.s.Dir(id+1, 1))
	if err := os.MkdirAll(f.s.dataDir(id+1), 0o700); err != nil {
		t.Fatal(err)
	}
	f.sweep(t, leftFor-time.Minute, 0)
	f.sweep(t, day, 1)
	if got := f.folders(t, id); !slices.Equal(got, []string{"1"}) {
		t.Errorf("the Window has %v, want its version alone", got)
	}
	// Nothing says that a Window with this id is gone: its data stays,
	// until a Window takes the id.
	if got := f.folders(t, id+1); !slices.Equal(got, []string{"data"}) {
		t.Errorf("the Window that was never published has %v, want its data alone", got)
	}
	if next := f.publishID(t, deck); next != id+1 {
		t.Fatalf("the next Window has the id %d, want %d", next, id+1)
	}
	if got := f.folders(t, id+1); !slices.Equal(got, []string{"1"}) {
		t.Errorf("the next Window has %v", got)
	}
}

// TestSweepKeepsWhatItDoesNotKnow puts among the folders of Windows what
// Cahut did not write there.
func TestSweepKeepsWhatItDoesNotKnow(t *testing.T) {
	f := setup(t)
	id := f.publishID(t, deck)
	purged := f.publishID(t, deck)
	do[Window](t, f, f.olivier, "trash_window", RefInput{Window: "olivier/revue-du-3e-trimestre-2"})
	do[Window](t, f, person(f.olivier), "purge_window", RefInput{Window: "olivier/revue-du-3e-trimestre-2"})
	if f.files(purged) {
		t.Fatal("the purge left the folder")
	}
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	leave(t, filepath.Join(elsewhere, "1"))
	of := filepath.Join(f.s.dir, strconv.FormatInt(id, 10))
	for _, dir := range []string{"0", "-1", "+1", "01", "0099", "lost+found", "1.old"} {
		leave(t, filepath.Join(f.s.dir, dir, "1"))
		leave(t, filepath.Join(of, dir))
	}
	for link, to := range map[string]string{
		filepath.Join(f.s.dir, strconv.FormatInt(purged, 10)): elsewhere,
		filepath.Join(f.s.dir, "99"):                          of,
		filepath.Join(of, "2"):                                elsewhere,
		filepath.Join(of, "3"):                                filepath.Join(of, "1"),
	} {
		if err := os.Symlink(to, link); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(of, "4"), []byte("a file"), 0o600); err != nil {
		t.Fatal(err)
	}
	all, inside := names(t, f.s.dir), f.folders(t, id)
	f.sweep(t, day, 0)
	if got := names(t, f.s.dir); !slices.Equal(got, all) {
		t.Errorf("the sweep left %v of %v", got, all)
	}
	if got := f.folders(t, id); !slices.Equal(got, inside) {
		t.Errorf("the sweep left %v of %v in a Window", got, inside)
	}
	if got := names(t, filepath.Join(elsewhere, "1")); !slices.Equal(got, []string{"clip.mp4"}) {
		t.Errorf("behind a link, the sweep left %v", got)
	}

	// A folder that goes takes the links in it, not what they lead to.
	left := f.s.Dir(id, 2)
	if err := os.Remove(left); err != nil {
		t.Fatal(err)
	}
	leave(t, left)
	if err := os.Symlink(elsewhere, filepath.Join(left, "link")); err != nil {
		t.Fatal(err)
	}
	f.sweep(t, day, 1)
	if got := names(t, filepath.Join(elsewhere, "1")); !slices.Equal(got, []string{"clip.mp4"}) {
		t.Errorf("behind a link of a folder that went, the sweep left %v", got)
	}
}

// TestSweepUnderAnOlderDatabase puts back a database older than the folders
// of the Windows, as an update that fails does: these folders may be all
// that is left of what was published since.
func TestSweepUnderAnOlderDatabase(t *testing.T) {
	f := setup(t)
	id := f.publishID(t, deck)
	const window = "olivier/revue-du-3e-trimestre"
	f.edit(t, window)
	// One version since, which took the place of the first.
	if err := os.Rename(f.s.Dir(id, 1), f.s.Dir(id, 3)); err != nil {
		t.Fatal(err)
	}
	f.sweep(t, 30*day, 0)
	if got := f.folders(t, id); !slices.Equal(got, []string{"2", "3"}) {
		t.Errorf("the sweep left the versions %v", got)
	}
	// Two versions since: none that the database names is left.
	if err := os.Rename(f.s.Dir(id, 2), f.s.Dir(id, 4)); err != nil {
		t.Fatal(err)
	}
	// A Window since, which was updated: a crash leaves its first version
	// at most.
	leave(t, f.s.Dir(id+1, 1))
	leave(t, f.s.Dir(id+1, 2))
	f.sweep(t, 30*day, 0)
	if got := f.folders(t, id+1); !slices.Equal(got, []string{"1", "2"}) {
		t.Errorf("the sweep left the versions %v of a Window published since", got)
	}
	// Two Windows since: a crash leaves one at most.
	if err := os.RemoveAll(f.s.Dir(id+1, 2)); err != nil {
		t.Fatal(err)
	}
	leave(t, f.s.Dir(id+2, 1))
	f.sweep(t, 30*day, 0)
	if got := names(t, f.s.dir); len(got) != 3 {
		t.Errorf("the sweep left the Windows %v", got)
	}
	if got := f.folders(t, id); !slices.Equal(got, []string{"3", "4"}) {
		t.Errorf("the sweep left the versions %v", got)
	}
}

// TestSweepUnderAnOlderDatabaseOfOtherWindows has a version that looks as if
// a crash had cut its publication short, in a Cahut where another Window says
// that the database is older than the folders: it is kept, for the newer
// database may come back, and name it.
func TestSweepUnderAnOlderDatabaseOfOtherWindows(t *testing.T) {
	f := setup(t)
	id, gone, other := f.publishID(t, deck), f.publishID(t, deck), f.publishID(t, deck)
	do[Window](t, f, f.olivier, "trash_window", RefInput{Window: "olivier/revue-du-3e-trimestre-2"})
	do[Window](t, f, person(f.olivier), "purge_window", RefInput{Window: "olivier/revue-du-3e-trimestre-2"})
	f.edit(t, "olivier/revue-du-3e-trimestre")
	f.edit(t, "olivier/revue-du-3e-trimestre")
	next := f.s.Dir(id, 4)
	leave(t, next)
	for name, since := range map[string]struct{ dir, moved string }{
		"a Window published":              {dir: f.s.Dir(other+1, 1)},
		"a Window updated":                {dir: f.s.Dir(other, 2)},
		"two Windows published":           {dir: f.s.Dir(other+2, 1)},
		"a Window published and updated":  {dir: f.s.Dir(other+1, 2)},
		"a Window updated twice":          {dir: f.s.Dir(other, 3)},
		"a Window that lost its versions": {dir: f.s.Dir(other, 2), moved: f.s.Dir(other, 1)},
		"a Window purged":                 {dir: filepath.Join(t.TempDir(), "gone"), moved: filepath.Dir(f.s.Dir(other, 1))},
	} {
		if since.moved != "" {
			if err := os.Rename(since.moved, since.dir); err != nil {
				t.Fatal(err)
			}
		} else {
			leave(t, since.dir)
		}
		// What the database gave and names no more goes all the same: no
		// newer one names it either.
		leave(t, f.s.Dir(id, 1))
		f.sweep(t, 30*day, 1)
		if got := f.folders(t, id); !slices.Equal(got, []string{"2", "3", "4"}) {
			t.Errorf("%s since: the sweep left the versions %v", name, got)
		}
		if _, err := os.Stat(since.dir); err != nil {
			t.Errorf("%s since: %v", name, err)
		}
		if since.moved != "" {
			if err := os.Rename(since.dir, since.moved); err != nil {
				t.Fatal(err)
			}
		} else if err := os.RemoveAll(since.dir); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Dir(f.s.Dir(other+1, 1))); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Dir(f.s.Dir(other+2, 1))); err != nil {
			t.Fatal(err)
		}
	}
	// Nothing says so any more: a crash left it. The versions of a Window
	// that is gone say nothing.
	leave(t, f.s.Dir(gone, 7))
	f.sweep(t, day, 2)
	if got := f.folders(t, id); !slices.Equal(got, []string{"2", "3"}) {
		t.Errorf("the sweep left the versions %v", got)
	}
	// The second Window published since, once the first is purged.
	leave(t, f.s.Dir(other+2, 1))
	f.sweep(t, 30*day, 0)
	if !f.files(other + 2) {
		t.Error("the sweep erased a Window published since")
	}
}

// TestSweepDuringAnUpdate sweeps while an update has written the folder of
// its version, and has not committed it: the sweep waits for its end, and
// finds the row. Its age, which the sweep is told is great, does not count.
func TestSweepDuringAnUpdate(t *testing.T) {
	f := setup(t)
	id := f.publishID(t, deck)
	written, swept := make(chan struct{}), make(chan struct{})
	link := linkFile
	t.Cleanup(func() { linkFile = link })
	linkFile = func(root *os.Root, oldname, newname string) error {
		linkFile = link
		if err := link(root, oldname, newname); err != nil {
			return err
		}
		close(written)
		for deadline := time.Now().Add(10 * time.Second); f.db.Write.Stats().WaitCount == 0; time.Sleep(time.Millisecond) {
			select {
			case <-swept:
				t.Error("the sweep did not wait for the update")
				return nil
			default:
			}
			if time.Now().After(deadline) {
				t.Error("the sweep neither ended nor waited")
				return nil
			}
		}
		return nil
	}
	go func() {
		defer close(swept)
		<-written
		if n, err := f.s.Sweep(context.Background(), f.db, time.Now().Add(day)); n != 0 || err != nil {
			t.Errorf("Sweep = %d, %v", n, err)
		}
	}()
	f.edit(t, "olivier/revue-du-3e-trimestre")
	<-swept
	if got := names(t, f.s.Dir(id, 2)); !slices.Equal(got, []string{"img", "index.html", "more.txt"}) {
		t.Errorf("the version of the update holds %v", got)
	}
}

// TestSweepGoesOn has a folder that the sweep cannot remove: it says so, and
// removes the others.
func TestSweepGoesOn(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root removes what it wants")
	}
	f := setup(t)
	one, two := f.publishID(t, deck), f.publishID(t, deck)
	for _, window := range []string{"olivier/revue-du-3e-trimestre", "olivier/revue-du-3e-trimestre-2"} {
		f.edit(t, window)
		f.edit(t, window)
	}
	stuck := f.s.Dir(one, 1)
	leave(t, stuck)
	leave(t, f.s.Dir(two, 1))
	if err := os.Chmod(stuck, 0o500); err != nil { //nolint:gosec // a folder, which its owner lists
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(stuck, 0o700) }) //nolint:gosec // a folder, for the end of the test to remove
	n, err := f.s.Sweep(context.Background(), f.db, time.Now().Add(day))
	if n != 1 || !errors.Is(err, fs.ErrPermission) {
		t.Errorf("Sweep = %d, %v, want one folder and the reason why the other stays", n, err)
	}
	if got := f.folders(t, two); !slices.Equal(got, []string{"2", "3"}) {
		t.Errorf("the second Window has %v", got)
	}
}

// TestSweepStopsTheWorker sweeps a Window that was purged while its
// database was in use.
func TestSweepStopsTheWorker(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	id := f.publishID(t, petition("", ""))
	do[Window](t, f, f.olivier, "trash_window", RefInput{Window: "olivier/save-the-river"})
	do[Window](t, f, person(f.olivier), "purge_window", RefInput{Window: "olivier/save-the-river"})
	// A page that asked for its data just before the purge has its worker
	// start again, in a folder made again.
	if _, err := f.s.data.Exec(ctx, f.s.dataDir(id), windata.AILimits, "CREATE TABLE t (a)", nil, false); err != nil {
		t.Fatal(err)
	}
	if !f.files(id) {
		t.Fatal("the worker made no folder")
	}
	f.sweep(t, 0, 1)
	if f.files(id) {
		t.Errorf("the purged Window has %v", f.folders(t, id))
	}
	// A worker that went on would still read the database it had open.
	if _, err := f.s.data.Query(ctx, f.s.dataDir(id), windata.AILimits, "SELECT a FROM t", nil); err == nil {
		t.Error("the worker of the purged Window went on")
	}
}
