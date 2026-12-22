package cahut

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"cahut.cloud/internal/account"
	"cahut.cloud/internal/credential"
	"cahut.cloud/internal/disk"
	"cahut.cloud/internal/knock"
	"cahut.cloud/internal/library"
	"cahut.cloud/internal/operation"
	"cahut.cloud/internal/room"
	"cahut.cloud/internal/settings"
	"cahut.cloud/internal/window"
)

const mb = 1_000_000

// openLibraries opens a Cahut on a disk that has room for its files, which
// hold nothing but their size.
func openLibraries(t *testing.T) *limits {
	free := disk.Free
	disk.Free = func(string) (int64, error) { return 1 << 40, nil }
	t.Cleanup(func() { disk.Free = free })
	return openLimits(t)
}

// holder calls the operations that the secret of an upload opens.
var holder = operation.Actor{Kind: operation.Visitor, Via: "api"}

func (l *limits) exec(query string, args ...any) {
	l.t.Helper()
	if _, err := l.c.DB.Write.ExecContext(l.ctx, query, args...); err != nil {
		l.t.Fatalf("%s: %v", query, err)
	}
}

// start starts an upload of size bytes, which replaces the file replace
// unless it is empty.
func (l *limits) start(who operation.Actor, room, name string, size int64, replace string) (string, error) {
	l.t.Helper()
	out, err := l.invoke(who, "start_upload", library.StartInput{Room: room, Name: name, Size: size, Replace: replace})
	if err != nil {
		return "", err
	}
	return out.(library.Started).Upload, nil
}

func (l *limits) mustStart(who operation.Actor, room, name string, size int64) string {
	l.t.Helper()
	upload, err := l.start(who, room, name, size, "")
	if err != nil {
		l.t.Fatalf("start_upload %s of %s: %v", name, settings.Bytes(size), err)
	}
	return upload
}

// where returns the path of what an upload under way sent.
func (l *limits) where(upload string) string {
	l.t.Helper()
	var uid string
	err := l.c.DB.Read.QueryRowContext(l.ctx, "SELECT c.uid FROM library_uploads u JOIN library_contents c ON c.id = u.content_id WHERE u.hash = ?",
		credential.Hash(upload)).Scan(&uid)
	if err != nil {
		l.t.Fatal(err)
	}
	return filepath.Join(l.c.Library.Dir(), uid)
}

// arrive gives an upload size bytes, last sent silent ago.
func (l *limits) arrive(upload string, size int64, silent time.Duration) {
	l.t.Helper()
	path, at := l.where(upload), time.Now().Add(-silent)
	if err := errors.Join(os.Truncate(path, size), os.Chtimes(path, at, at)); err != nil {
		l.t.Fatal(err)
	}
}

func (l *limits) finish(upload string) (library.Added, error) {
	l.t.Helper()
	out, err := l.invoke(holder, "finish_upload", library.FinishInput{Upload: upload})
	if err != nil {
		return library.Added{}, err
	}
	return out.(library.Added), nil
}

// add sends a file of size bytes to the library of room, and returns it as
// room/name.
func (l *limits) add(who operation.Actor, room, name string, size int64) string {
	l.t.Helper()
	upload := l.mustStart(who, room, name, size)
	l.arrive(upload, size, 0)
	f, err := l.finish(upload)
	if err != nil {
		l.t.Fatalf("finish_upload %s: %v", name, err)
	}
	return f.File.File
}

// show publishes a Window in room, as who, with a page of 10 bytes and the
// file of a library, at the path shown.
func (l *limits) show(who operation.Actor, room, title, file string) {
	l.t.Helper()
	_, err := l.invoke(who, "publish_window", map[string]any{
		"title": title, "kind": "document", "room": room, "declaration": map[string]any{"scripts": false},
		"files": []map[string]string{{"path": "index.html", "content": "0123456789"}, {"path": "shown", "from_file": file}},
	})
	l.ok(err, "publish_window")
}

// hide takes the file of show away from a new version of a Window.
func (l *limits) hide(who operation.Actor, window string) {
	l.t.Helper()
	_, err := l.invoke(who, "update_window", map[string]any{"window": window, "remove": []string{"shown"}})
	l.ok(err, "update_window")
}

// kept returns how many contents the database holds, and how many files the
// disk does.
func (l *limits) kept() (contents, files int) {
	l.t.Helper()
	if err := l.c.DB.Read.QueryRowContext(l.ctx, "SELECT count(*) FROM library_contents").Scan(&contents); err != nil {
		l.t.Fatal(err)
	}
	entries, err := os.ReadDir(l.c.Library.Dir())
	if err != nil {
		l.t.Fatal(err)
	}
	return contents, len(entries)
}

func (l *limits) keeps(n int, when string) {
	l.t.Helper()
	if contents, files := l.kept(); contents != n || files != n {
		l.t.Errorf("%s: the Cahut keeps %d contents and %d files, want %d", when, contents, files, n)
	}
}

func (l *limits) list(who operation.Actor, room string) library.List {
	l.t.Helper()
	out, err := l.invoke(who, "list_files", library.ListInput{Room: room})
	if err != nil {
		l.t.Fatal(err)
	}
	return out.(library.List)
}

func TestDiskCountsAFileOnce(t *testing.T) {
	l := openLibraries(t)
	olivier, alice, bob := l.person("olivier", true), l.person("alice", false), l.person("bob", false)
	if _, err := l.setKind(settings.Individual, settings.Limits{}); err != nil {
		t.Fatal(err)
	}
	// count checks what the Cahut keeps, and what alice keeps in it.
	count := func(when string, all, files int64) {
		t.Helper()
		if u := l.about(olivier).Usage; u.Disk != all || u.Files != files {
			t.Errorf("%s: the Cahut keeps %d bytes, %d of files, want %d and %d", when, u.Disk, u.Files, all, files)
		}
		if u := l.about(alice).Yours; u.Disk != all || u.Files != files {
			t.Errorf("%s: alice keeps %d bytes, %d of files, want %d and %d", when, u.Disk, u.Files, all, files)
		}
		if u := l.about(bob).Yours; u.Disk != 0 || u.Files != 0 {
			t.Errorf("%s: bob keeps %d bytes, %d of files, want none", when, u.Disk, u.Files)
		}
	}
	file := l.add(alice, "", "clip.mov", 300*mb)
	count("in the library", 300*mb, 300*mb)

	l.show(alice, "", "Site", file)
	l.ok(l.update(alice, "alice/site", 10), "update")
	count("in the library and in two versions", 300*mb+20, 300*mb)

	// A Window keeps what the library no longer holds, until its versions
	// go.
	_, err := l.invoke(alice, "delete_file", map[string]string{"file": file})
	l.ok(err, "delete_file")
	count("in two versions", 300*mb+20, 300*mb)
	l.hide(alice, "alice/site")
	count("in the previous version", 300*mb+20, 300*mb)
	l.keeps(1, "with a version that shows the file")
	l.ok(l.update(alice, "alice/site", 10), "update")
	count("once no version shows it", 20, 0)
	l.keeps(0, "once no version shows the file")
}

// TestUpdateCountsWhatItFrees checks that an update counts as free, under a
// limit, the files of a library that the version it drops alone keeps.
func TestUpdateCountsWhatItFrees(t *testing.T) {
	l := openLibraries(t)
	olivier := l.person("olivier", true)
	file := l.add(olivier, "", "clip.mov", 300*mb)
	l.show(olivier, "", "Site", file)
	l.hide(olivier, "olivier/site")
	l.set(settings.Limits{Disk: n(300*mb + 20)})
	l.refused(l.update(olivier, "olivier/site", 21), "this Cahut keeps 300 MB, and 11 bytes more")
	_, err := l.invoke(olivier, "delete_file", map[string]string{"file": file})
	l.ok(err, "delete_file")
	l.ok(l.update(olivier, "olivier/site", 1000), "an update that frees more than it adds")
	if u := l.about(olivier).Usage; u.Disk != 1010 || u.Files != 0 {
		t.Errorf("the Cahut keeps %d bytes, %d of files, want 1,010 and none", u.Disk, u.Files)
	}
}

// TestPurgeAWindowOfALibrary checks that the last Window that shows a file
// takes it from the disk.
func TestPurgeAWindowOfALibrary(t *testing.T) {
	l := openLibraries(t)
	olivier := l.person("olivier", true)
	file := l.add(olivier, "", "clip.mov", mb)
	l.show(olivier, "", "Site", file)
	for _, step := range [][3]string{{"delete_file", "file", file}, {"trash_window", "window", "olivier/site"}} {
		_, err := l.invoke(olivier, step[0], map[string]string{step[1]: step[2]})
		l.ok(err, step[0])
		l.keeps(1, "after "+step[0])
	}
	// An AI knocks first: the file stays.
	if _, err := l.invoke(l.aiOf(olivier), "purge_window", map[string]string{"window": "olivier/site"}); !errors.Is(err, operation.ErrApprovalRequired) {
		t.Fatalf("purge_window by an AI: %v", err)
	}
	l.keeps(1, "with a Knock that waits")
	_, err := l.invoke(olivier, "purge_window", map[string]string{"window": "olivier/site"})
	l.ok(err, "purge_window")
	l.keeps(0, "after purge_window")
}

func TestDiskCountsUploads(t *testing.T) {
	l := openLibraries(t)
	olivier := l.person("olivier", true)
	l.set(settings.Limits{Disk: n(1000 * mb)})
	l.add(olivier, "", "kept.mov", 100*mb)
	upload := l.mustStart(olivier, "", "one.mov", 500*mb)
	if u := l.about(olivier).Usage; u.Disk != 600*mb || u.Files != 600*mb {
		t.Errorf("with an upload of 500 MB that sent nothing, the Cahut keeps %+v", u)
	}
	_, err := l.start(olivier, "", "two.mov", 500*mb, "")
	l.refused(err, "this Cahut keeps 600 MB, and 500 MB more would take it past its limit of 1 GB, set by the administrators of its server: "+
		"delete files that no Window shows, or purge Windows from the trash, which still count, or ask")
	l.says(err, "cahut_disk_limit", `{"used":600000000,"added":500000000,"limit":1000000000,"remedy":"files","ask":"server"}`)
	l.set(settings.Limits{Disk: n(600 * mb)})
	l.refused(l.publish(olivier, "", "Notes", 10), "keeps 600 MB, and 10 bytes more")

	// The end of an upload checks the limit again, which counts it once.
	l.arrive(upload, 500*mb, 0)
	l.set(settings.Limits{Disk: n(400 * mb)})
	_, err = l.finish(upload)
	l.refused(err, "this Cahut keeps 100 MB, and 500 MB more would take it past its limit of 400 MB")
	l.says(err, "cahut_disk_limit", `{"used":100000000,"added":500000000,"limit":400000000,"remedy":"files","ask":"cahut"}`)
	if got := l.list(olivier, ""); got.Total != 1 {
		t.Errorf("after a refused upload, the library holds %+v", got)
	}
	l.set(settings.Limits{Disk: n(600 * mb)})
	_, err = l.finish(upload)
	l.ok(err, "finish_upload at the limit")

	// A replacement counts with the file that it replaces while it is on
	// its way, and alone once it ended.
	_, err = l.start(olivier, "", "", 100*mb, "olivier/one.mov")
	l.refused(err, "keeps 600 MB, and 100 MB more")
	l.set(settings.Limits{Disk: n(700 * mb)})
	upload, err = l.start(olivier, "", "", 100*mb, "olivier/one.mov")
	l.ok(err, "replace")
	l.arrive(upload, 100*mb, 0)
	l.set(settings.Limits{Disk: n(200 * mb)})
	_, err = l.finish(upload)
	l.ok(err, "finish_upload of a replacement")
	if u := l.about(olivier).Usage; u.Disk != 200*mb {
		t.Errorf("after a replacement by 100 MB, the Cahut keeps %+v", u)
	}
}

// TestDiskCountsWhatIsKept ends the upload of a photo that weighs less once
// it is clean: the limits count what the Cahut keeps of it.
func TestDiskCountsWhatIsKept(t *testing.T) {
	l := openLibraries(t)
	olivier := l.person("olivier", true)
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 800, 600)), nil); err != nil {
		t.Fatal(err)
	}
	drawn := int64(photo.Len())
	photo.Write(make([]byte, 2*mb)) // the video that a phone hides after it
	size := int64(photo.Len())

	l.set(settings.Limits{Disk: n(size)})
	upload := l.mustStart(olivier, "", "photo.jpg", size)
	if u := l.about(olivier).Usage; u.Files != size {
		t.Errorf("on its way, the photo counts for %d bytes, want the %d announced", u.Files, size)
	}
	l.set(settings.Limits{Disk: n(drawn - 1)})
	if err := os.WriteFile(l.where(upload), photo.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := l.finish(upload)
	l.refused(err, "past its limit of "+settings.Bytes(drawn-1))
	if u := l.about(olivier).Usage; u.Files != size {
		t.Errorf("once refused, the photo counts for %d bytes, want the %d announced", u.Files, size)
	}

	// The limit has no place for what was sent, and has one for what is left.
	l.set(settings.Limits{Disk: n(drawn)})
	added, err := l.finish(upload)
	l.ok(err, "finish_upload")
	if u := l.about(olivier).Usage; added.Size != drawn || u.Files != drawn || u.Disk != drawn {
		t.Errorf("the photo of %d bytes = %+v, and the Cahut keeps %+v", drawn, added.File, u)
	}
	if got := l.list(olivier, ""); got.Size != drawn {
		t.Errorf("the library weighs %d bytes, want %d", got.Size, drawn)
	}
}

func TestStalledUploadsGiveWay(t *testing.T) {
	l := openLibraries(t)
	olivier, alice, bob := l.person("olivier", true), l.person("alice", false), l.person("bob", false)
	if _, err := l.setKind(settings.Individual, settings.Limits{DiskPerPerson: n(1000 * mb)}); err != nil {
		t.Fatal(err)
	}
	const refusal = "your Windows and your files keep 600 MB, and 500 MB more would take them past the limit of each person in this Cahut, 1 GB"
	underWay := func(upload string) bool {
		t.Helper()
		_, err := l.c.Library.Received(l.ctx, l.c.DB, upload)
		if err != nil && !errors.Is(err, operation.ErrNotFound) {
			t.Fatal(err)
		}
		return err == nil
	}

	// An upload that advances keeps its place, however long ago it started.
	l.add(alice, "", "kept.mov", 100*mb)
	first := l.mustStart(alice, "", "one.mov", 500*mb)
	l.exec("UPDATE library_uploads SET created_at = '2020-01-01T00:00:00.000Z'")
	l.arrive(first, 100*mb, 9*time.Minute)
	_, err := l.start(alice, "", "two.mov", 500*mb, "")
	l.refused(err, refusal)
	l.says(err, "person_disk_limit", `{"person":"","used":600000000,"added":500000000,"limit":1000000000,"remedy":"files","ask":"cahut"}`)
	// One that is silent gives it to an upload of the same person, and to
	// no other, nor to one that has room beside it.
	l.arrive(first, 100*mb, 11*time.Minute)
	l.mustStart(olivier, "", "other.mov", 500*mb)
	l.mustStart(olivier, "", "another.mov", 500*mb)
	_, err = l.start(olivier, "", "one-more.mov", 1, "")
	l.refused(err, "keep 1 GB, and 1 bytes more")
	small := l.mustStart(alice, "", "small.mov", 100*mb)
	if !underWay(first) {
		t.Fatal("an upload gave way to one that did not need its place")
	}
	l.ok(cancel(l, small), "cancel_upload")
	path := l.where(first)
	second := l.mustStart(alice, "", "two.mov", 500*mb)
	if _, err := os.Stat(path); underWay(first) || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the silent upload stays: %v", err)
	}
	_, err = l.finish(first)
	if !errors.Is(err, operation.ErrNotFound) {
		t.Errorf("finish_upload of the one that gave way: %v", err)
	}

	// Those that are silent stay when they would give way for nothing.
	l.ok(cancel(l, second), "cancel_upload")
	l.add(alice, "", "kept-too.mov", 450*mb)
	older, newer := l.mustStart(alice, "", "older.mov", 200*mb), l.mustStart(alice, "", "newer.mov", 200*mb)
	l.arrive(older, 0, 3*time.Hour)
	l.arrive(newer, 0, 2*time.Hour)
	_, err = l.start(alice, "", "large.mov", 451*mb, "")
	l.refused(err, "your Windows and your files keep")
	if !underWay(older) || !underWay(newer) {
		t.Error("uploads gave way to one that was refused")
	}
	// The one that has been silent for the longest goes first, and alone
	// when this is enough.
	l.mustStart(alice, "", "medium.mov", 250*mb)
	if underWay(older) || !underWay(newer) {
		t.Errorf("the older upload stays: %t, the newer one stays: %t, want the newer one alone", underWay(older), underWay(newer))
	}

	// Under a limit of the whole Cahut, an upload gives way to its person
	// alone.
	if _, err := l.setKind("", settings.Limits{Disk: n(2000 * mb)}); err != nil {
		t.Fatal(err)
	}
	_, err = l.start(olivier, "", "theirs.mov", 1*mb, "")
	l.refused(err, "this Cahut keeps 2 GB")
	// A member learns no count of the whole Cahut, not even in the values.
	_, err = l.start(bob, "", "theirs.mov", 1*mb, "")
	l.refused(err, "this Cahut has no room for 1 MB more, under the limit that the administrators of its server set: delete files")
	l.says(err, "cahut_disk_no_room", `{"added":1000000,"remedy":"files","ask":"cahut"}`)
	if !underWay(newer) {
		t.Error("an upload gave way to one of another person")
	}
	l.mustStart(alice, "", "mine.mov", 1*mb)
	if underWay(newer) {
		t.Error("the silent upload stays under a limit of the whole Cahut")
	}
}

func cancel(l *limits, upload string) error {
	_, err := l.invoke(holder, "cancel_upload", library.CancelInput{Upload: upload})
	return err
}

func TestPhotosUntilTheLimit(t *testing.T) {
	l := openLibraries(t)
	olivier := l.person("olivier", true)
	l.set(settings.Limits{Disk: n(1270 * 1000)})
	// A browser sends a few at a time: the first ones start together.
	var kept []string
	refusals := 0
	for batch := range 5 {
		var uploads []string
		for i := range 4 {
			upload, err := l.start(olivier, "", fmt.Sprintf("photo-%02d.jpg", 4*batch+i+1), 100*1000, "")
			if err != nil {
				l.refused(err, "past its limit of 1.3 MB")
				refusals++
				continue
			}
			uploads = append(uploads, upload)
		}
		for _, upload := range uploads {
			l.arrive(upload, 100*1000, 0)
			f, err := l.finish(upload)
			if err != nil {
				t.Fatal(err)
			}
			kept = append(kept, f.File.File)
		}
	}
	if len(kept) != 12 || refusals != 8 {
		t.Errorf("%d photos kept and %d refused, want 12 and 8", len(kept), refusals)
	}
	if got := l.list(olivier, ""); got.Total != 12 || got.Size != 1200*1000 {
		t.Errorf("the library holds %d photos of %d bytes", got.Total, got.Size)
	}
	l.keeps(12, "after the photos that fit")
}

// team makes the team Room marketing, of olivier, with camille in it.
func (l *limits) team(olivier operation.Actor) {
	l.t.Helper()
	_, err := l.createRoom(olivier, room.CreateRoomInput{Title: "Marketing"})
	l.ok(err, "create_room")
	_, err = operation.Do(l.ctx, l.c.Registry, room.AddMember, olivier, room.MemberInput{Room: "marketing", User: "camille"})
	l.ok(err, "add_room_member")
}

// aiOf returns an AI of who, with a token of its own.
func (l *limits) aiOf(who operation.Actor) operation.Actor {
	l.t.Helper()
	token, err := operation.Do(l.ctx, l.c.Registry, account.CreateToken, l.admin, account.CreateTokenInput{User: who.Handle, Name: "Claude Code"})
	if err != nil {
		l.t.Fatal(err)
	}
	ai := asAI(who)
	ai.TokenID = token.ID
	return ai
}

// knockOf has an AI of who call an operation that knocks, and returns what
// its Knock says.
func (l *limits) knockOf(who operation.Actor, op string, args any) string {
	l.t.Helper()
	if _, err := l.invoke(l.aiOf(who), op, args); !errors.Is(err, operation.ErrApprovalRequired) {
		l.t.Fatalf("%s by an AI: %v", op, err)
	}
	out, err := l.invoke(who, "list_knocks", map[string]any{})
	if err != nil {
		l.t.Fatal(err)
	}
	return out.(knock.List).Knocks[0].Detail
}

func TestDeleteRoomTakesItsLibrary(t *testing.T) {
	l := openLibraries(t)
	olivier, camille := l.person("olivier", true), l.person("camille", false)
	l.team(olivier)
	shown := l.add(camille, "marketing", "shown.jpg", 1000)
	l.add(olivier, "marketing", "alone.jpg", 2000)
	l.mustStart(camille, "marketing", "on-its-way.jpg", 3000)
	l.show(olivier, "", "Site", shown)
	l.show(olivier, "marketing", "Plan", "marketing/alone.jpg")
	l.keeps(3, "before")

	in := window.DeleteRoomInput{Room: "marketing"}
	if got := l.knockOf(olivier, "delete_room", in); got != `"Marketing", 1 Windows, 2 files` {
		t.Errorf("the Knock says %q", got)
	}
	l.keeps(3, "with a Knock that waits")

	out, err := l.invoke(olivier, "delete_room", in)
	if d, _ := out.(window.DeletedRoom); err != nil || d.Files != 2 || d.Windows != 1 {
		t.Fatalf("delete_room = %+v, %v", out, err)
	}
	l.keeps(1, "after delete_room, with a Window of another Room that shows a file")
	if u := l.about(olivier).Usage; u.Files != 1000 || u.Disk != 1010 {
		t.Errorf("after delete_room, the Cahut keeps %+v", u)
	}
	_, err = l.invoke(olivier, "trash_window", map[string]string{"window": "olivier/site"})
	l.ok(err, "trash_window")
	_, err = l.invoke(olivier, "purge_window", map[string]string{"window": "olivier/site"})
	l.ok(err, "purge_window")
	l.keeps(0, "after the last Window that shows a file")
}

func TestDeleteAPersonLeavesTheirFiles(t *testing.T) {
	l := openLibraries(t)
	olivier, camille := l.person("olivier", true), l.person("camille", false)
	l.team(olivier)
	_, err := l.createRoom(camille, room.CreateRoomInput{Title: "Alone"})
	l.ok(err, "create_room")
	l.add(camille, "marketing", "team.jpg", 1000)
	l.add(camille, "", "portrait.jpg", 1000)
	l.add(camille, "alone", "one.jpg", 1000)
	l.add(camille, "alone", "two.jpg", 1000)
	l.mustStart(camille, "marketing", "on-its-way.jpg", 1000)

	// The person reads what would go, by Room.
	out, err := l.invoke(camille, "check_account_deletion", map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]int{}
	for _, r := range slices.Concat(out.(window.AccountDeletion).Rooms, out.(window.AccountDeletion).Left) {
		files[r.Room] = r.Files
	}
	if want := map[string]int{"camille": 1, "alone": 2, "marketing": 1}; fmt.Sprint(files) != fmt.Sprint(want) {
		t.Errorf("check_account_deletion counts the files %v, want %v", files, want)
	}

	in := map[string]string{"user": "camille"}
	if got := l.knockOf(olivier, "delete_user", in); !strings.HasSuffix(got, "Rooms camille alone, 0 Windows, 3 files") {
		t.Errorf("the Knock says %q", got)
	}
	l.keeps(5, "with a Knock that waits")
	out, err = l.invoke(olivier, "delete_user", in)
	if d, _ := out.(window.DeletedUser); err != nil || d.Files != 3 {
		t.Fatalf("delete_user = %+v, %v", out, err)
	}
	if got := l.list(olivier, "marketing"); got.Total != 1 || got.Files[0].File != "marketing/team.jpg" {
		t.Errorf("the library of the team = %+v", got)
	}
	var orphans int
	if err := l.c.DB.Read.QueryRowContext(l.ctx, "SELECT count(*) FROM library_files WHERE added_by IS NULL").Scan(&orphans); err != nil || orphans != 1 {
		t.Errorf("%d files without an author, %v, want the one that stays", orphans, err)
	}
	l.keeps(1, "after delete_user")
}
