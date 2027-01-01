package cahut

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"io/fs"
	"math/rand/v2"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"cahut.cloud/internal/credential"
	"cahut.cloud/internal/disk"
	"cahut.cloud/internal/library"
	"cahut.cloud/internal/operation"
	"cahut.cloud/internal/room"
	"cahut.cloud/internal/settings"
	"cahut.cloud/internal/store"
	"cahut.cloud/internal/windata"
	"cahut.cloud/internal/window"
)

// A crash is how a call ends when Cahut stops in the middle of it.
type crash int

const (
	// afterCommit stops Cahut once the call is committed, before it removed
	// all that the call deleted.
	afterCommit crash = iota
	// beforeCommit stops it before the commit, while the call writes its
	// files.
	beforeCommit
	// powerCut loses the commit of a call that ended: SQLite does not sync
	// each of them, and the disk keeps what the call did to the files.
	powerCut
)

// TestLifeOfContents has people send files, place them in Windows, publish,
// roll back, purge and delete at random, in a Cahut that crashes. It checks
// all along that the database, the disk, the counts and the addresses agree,
// and that the sweeps leave on the disk what the rows name, whole, and
// nothing else.
//
// Its seed is always the same. To have it go on with others, for a minute in
// each of its three Cahuts, then to run again one that failed:
//
//	CAHUT_TEST_LIFE=1m go test ./internal/cahut -run TestLifeOfContents
//	CAHUT_TEST_SEED=42 go test ./internal/cahut -run TestLifeOfContents
func TestLifeOfContents(t *testing.T) {
	long, _ := time.ParseDuration(os.Getenv("CAHUT_TEST_LIFE"))
	seed, _ := strconv.ParseUint(os.Getenv("CAHUT_TEST_SEED"), 10, 64)
	steps := 200
	if seed != 0 {
		steps = 1000
	}
	free := disk.Free
	disk.Free = func(string) (int64, error) { return 1 << 40, nil }
	t.Cleanup(func() { disk.Free = free })
	for _, tt := range []struct {
		name    string
		crashes []crash
	}{
		{"without a crash", nil},
		{"with crashes", []crash{afterCommit, beforeCommit}},
		{"with power cuts", []crash{afterCommit, beforeCommit, powerCut}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			newLife(t, seed).run(tt.crashes, func(step int) bool { return step <= steps })
			for end := time.Now().Add(long); time.Now().Before(end) && !t.Failed(); {
				newLife(t, rand.Uint64()).run(tt.crashes, func(step int) bool { return step <= 1000 && time.Now().Before(end) }) //nolint:gosec // a seed, not a secret
			}
		})
	}
}

// life is a Cahut that people use at random.
type life struct {
	*limits
	r       *rand.Rand
	dir     string
	people  []operation.Actor // the first one administers the Cahut, and stays
	named   int               // how many people and Rooms got a name
	uploads []string          // their secrets
	sends   map[string][]byte // what each upload sends, by its secret
	wants   map[string][]byte // what the library is to keep of it, by its secret
	holds   map[string][]byte // what each content holds, by its uid
	opens   []opens
	clean   bool            // no crash left anything behind
	lossy   bool            // a power cut lost commits: files that rows name may be gone
	spare   map[string]bool // the folders without a row that the sweep keeps, for several crashes left them
	log     []string
}

// opens is an address that opened a file for a person.
type opens struct {
	who  operation.Actor
	path string
}

func newLife(t *testing.T, seed uint64) *life {
	dir := t.TempDir()
	x := &life{limits: &limits{t: t, ctx: context.Background(), admin: operation.Actor{Kind: operation.Admin, Via: "cli"}},
		r: rand.New(rand.NewPCG(seed, 0)), dir: dir, //nolint:gosec // the same calls for the same seed
		sends: map[string][]byte{}, wants: map[string][]byte{}, holds: map[string][]byte{}, clean: true}
	x.note("seed %d", seed)
	x.open()
	t.Cleanup(func() { x.c.Close() })
	x.join("root", true)
	x.join("ana", false)
	x.join("ben", false)
	return x
}

func (x *life) open() {
	c, err := Open(x.ctx, Config{Dir: x.dir, Domain: "cahut.example.com"})
	if err != nil {
		x.t.Fatal(err)
	}
	x.c = c
}

// join adds a person, who is signed in.
func (x *life) join(handle string, isAdmin bool) {
	p := x.person(handle, isAdmin)
	now := store.FormatTime(time.Now())
	err := x.c.DB.Write.QueryRowContext(x.ctx, "INSERT INTO sessions (user_id, hash, created_at, last_used_at, expires_at) VALUES (?, ?, ?, ?, ?) RETURNING id",
		p.UserID, credential.Hash(handle), now, now, store.FormatTime(time.Now().AddDate(1, 0, 0))).Scan(&p.Session)
	if err != nil {
		x.t.Fatal(err)
	}
	x.people = append(x.people, p)
}

// run takes steps for as long as goOn says, then sweeps, and checks what
// stays.
func (x *life) run(crashes []crash, goOn func(step int) bool) {
	for step := 1; goOn(step) && !x.t.Failed(); step++ {
		if len(crashes) > 0 && x.pick(10) == 0 {
			x.crash(crashes[x.pick(len(crashes))])
		} else {
			x.step()
		}
		if step%5 == 0 {
			x.check()
		}
	}
	x.sweep(48 * time.Hour)
	x.check()
}

func (x *life) pick(n int) int { return x.r.IntN(n) }

func (x *life) note(format string, args ...any) {
	x.log = append(x.log, fmt.Sprintf(format, args...))
}

// fail reports what is wrong, after the seed and the last steps.
func (x *life) fail(format string, args ...any) {
	x.t.Helper()
	x.t.Errorf("%s\n%s\n... %s", fmt.Sprintf(format, args...), x.log[0], strings.Join(x.log[max(1, len(x.log)-15):], "\n    "))
}

// texts returns the rows of a query of one column.
func (x *life) texts(query string, args ...any) []string {
	x.t.Helper()
	rows, err := x.c.DB.Read.QueryContext(x.ctx, query, args...)
	if err != nil {
		x.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			x.t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		x.t.Fatal(err)
	}
	return out
}

// one returns a row of a query of one column, or nothing.
func (x *life) one(query string, args ...any) string {
	x.t.Helper()
	all := x.texts(query, args...)
	if len(all) == 0 {
		return ""
	}
	return all[x.pick(len(all))]
}

// file names a file that who reads, or now and then any file.
func (x *life) file(who operation.Actor) string {
	if x.pick(12) == 0 {
		return x.one("SELECT r.name || '/' || f.name FROM library_files f JOIN rooms r ON r.id = f.room_id ORDER BY f.id")
	}
	return x.one(`SELECT r.name || '/' || f.name FROM library_files f JOIN rooms r ON r.id = f.room_id JOIN room_members m ON m.room_id = r.id
		WHERE m.user_id = ? ORDER BY f.id`, who.UserID)
}

// room names a Room of who, or now and then any Room.
func (x *life) room(who operation.Actor) string {
	if x.pick(15) == 0 {
		return x.one("SELECT name FROM rooms ORDER BY id")
	}
	return x.one("SELECT r.name FROM rooms r JOIN room_members m ON m.room_id = r.id WHERE m.user_id = ? ORDER BY r.id", who.UserID)
}

func (x *life) team() string {
	return x.one("SELECT name FROM rooms WHERE kind = 'team' ORDER BY id")
}

// do calls an operation, which may refuse, and never fails.
func (x *life) do(who operation.Actor, name string, args any) (any, error) {
	out, err := x.invoke(who, name, args)
	x.note("%s %.200s by %s: %v", name, fmt.Sprintf("%+v", args), who.Handle, err)
	// After a power cut, a Window may lack the folder that its rows name.
	lost := x.lossy && errors.Is(err, fs.ErrNotExist) && strings.Contains(err.Error(), "windows")
	if err != nil && !operation.Public(err) && !lost {
		x.fail("%s failed: %v", name, err)
	}
	return out, err
}

// step has someone do something.
func (x *life) step() {
	ways := []struct {
		weight int
		run    func(who operation.Actor)
	}{
		{20, x.send},
		{5, func(operation.Actor) { x.onUpload(func(u string) { x.receive(u, 1+x.pick(len(x.sends[u]))) }) }},
		{7, func(operation.Actor) { x.onUpload(x.end) }},
		{2, func(operation.Actor) {
			x.onUpload(func(u string) { _, _ = x.do(holder, "cancel_upload", library.CancelInput{Upload: u}) })
		}},
		{8, func(who operation.Actor) { x.onFile(who, "delete_file", nil) }},
		{2, func(who operation.Actor) {
			x.onFile(who, "rename_file", map[string]string{"name": fmt.Sprintf("n%d.jpg", x.pick(20))})
		}},
		{14, x.publishAny},
		{18, x.updateAny},
		{5, func(who operation.Actor) { x.onWindow(who, "rollback_window") }},
		{5, func(who operation.Actor) { x.onWindow(who, "trash_window", "purge_window") }},
		{2, func(who operation.Actor) { x.onWindow(who, "trash_window") }},
		{2, func(who operation.Actor) { x.onWindow(who, "restore_window") }},
		{4, x.meet},
		{2, x.leave},
		{1, func(operation.Actor) {
			most := []int64{1 << 30, int64(20_000 + x.pick(100_000))}[x.pick(2)]
			x.note("the disk is limited to %d bytes", most)
			x.set(settings.Limits{Disk: n(most)})
		}},
		{4, func(operation.Actor) { x.sweep([]time.Duration{0, 48 * time.Hour}[x.pick(2)]) }},
		{4, x.preview},
	}
	total := 0
	for _, w := range ways {
		total += w.weight
	}
	at := x.pick(total)
	for _, w := range ways {
		if at -= w.weight; at < 0 {
			w.run(x.people[x.pick(len(x.people))])
			return
		}
	}
}

func (x *life) onUpload(do func(upload string)) {
	if len(x.uploads) > 0 {
		do(x.uploads[x.pick(len(x.uploads))])
	}
}

func (x *life) onFile(who operation.Actor, name string, args map[string]string) {
	if f := x.file(who); f != "" {
		in := map[string]string{"file": f}
		for k, v := range args {
			in[k] = v
		}
		_, _ = x.do(who, name, in)
	}
}

func (x *life) windowOf(who operation.Actor) string {
	return x.one(`SELECT r.name || '/' || w.name FROM windows w JOIN rooms r ON r.id = w.room_id JOIN room_members m ON m.room_id = r.id
		WHERE m.user_id = ? ORDER BY w.id`, who.UserID)
}

func (x *life) onWindow(who operation.Actor, names ...string) {
	if w := x.windowOf(who); w != "" {
		for _, name := range names {
			_, _ = x.do(who, name, window.RefInput{Window: w})
		}
	}
}

// send starts an upload, and most often sends it and ends it. A photo goes
// with bytes after its image, which the library takes away unless the person
// keeps the original.
func (x *life) send(who operation.Actor) {
	i := x.pick(1 << 24)
	in := library.StartInput{Room: x.room(who), Name: []string{"a.jpg", "b.jpg", "clip.mov", "doc.pdf", "page.html"}[x.pick(5)], Originals: x.pick(4) == 0}
	body := []byte(fmt.Sprintf("body %d %s", i, strings.Repeat("z", x.pick(5000))))
	want := body
	if x.pick(3) == 0 {
		want = tinyPhoto(x.t, i)
		body = slices.Concat(want, bytes.Repeat([]byte("video "), 1+x.pick(500)))
		if in.Originals {
			want = body
		}
	}
	if x.pick(4) == 0 {
		in.Room, in.Replace = "", x.file(who)
	}
	in.Size = int64(len(body))
	out, err := x.do(who, "start_upload", in)
	if err != nil {
		return
	}
	u := out.(library.Started).Upload
	x.uploads = append(x.uploads, u)
	x.sends[u], x.wants[u] = body, want
	if x.pick(4) != 0 {
		x.receive(u, len(body))
		if x.pick(5) != 0 {
			x.end(u)
		}
	}
}

// tinyPhoto returns a photo that no other i gives.
func tinyPhoto(t *testing.T, i int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 24, 16))
	sum := sha256.Sum256([]byte(strconv.Itoa(i)))
	for at := range img.Pix {
		img.Pix[at] = sum[at%len(sum)]
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// receive sends the next n bytes of an upload.
func (x *life) receive(u string, n int) {
	body := x.sends[u]
	at, err := x.c.Library.Received(x.ctx, x.c.DB, u)
	if err == nil {
		to := min(len(body), int(at)+n)
		_, err = x.c.Library.Receive(x.ctx, x.c.DB, u, at, bytes.NewReader(body[at:to]))
		x.note("bytes %d to %d of an upload: %v", at, to, err)
	}
	// After a power cut, an upload may have no file any more.
	if err != nil && !operation.Public(err) && (!x.lossy || !errors.Is(err, fs.ErrNotExist)) {
		x.fail("the bytes of an upload: %v", err)
	}
}

func (x *life) end(u string) {
	if _, err := x.do(holder, "finish_upload", library.FinishInput{Upload: u}); err != nil {
		return
	}
	// Another file may have taken the place of this one since.
	for _, uid := range x.texts(`SELECT c.uid FROM library_uploads u JOIN library_files f ON f.id = u.file_id JOIN library_contents c ON c.id = f.content_id
		WHERE u.hash = ?`, credential.Hash(u)) {
		if x.holds[uid] == nil {
			x.holds[uid] = x.wants[u]
		}
	}
}

// publishAny publishes a Window that shows some files, and now and then
// keeps data: its title, which never changes.
func (x *life) publishAny(who operation.Actor) {
	title := fmt.Sprintf("W %d", x.pick(1<<20))
	files := []window.File{{Path: "index.html", Content: "<h1>" + title + "</h1>"}}
	for i := range x.pick(3) {
		if f := x.file(who); f != "" {
			files = append(files, window.File{Path: fmt.Sprintf("f%d", i), FromFile: f})
		}
	}
	declaration := map[string]any{"scripts": false}
	if x.pick(4) == 0 {
		declaration = map[string]any{"scripts": true, "data": map[string]any{
			"migrations": []string{"CREATE TABLE mark (title TEXT NOT NULL)", "INSERT INTO mark VALUES ('" + title + "')"},
		}}
	}
	_, _ = x.do(who, "publish_window", map[string]any{"title": title, "kind": "site", "room": x.room(who), "declaration": declaration, "files": files})
}

func (x *life) updateAny(who operation.Actor) {
	in := window.UpdateInput{Window: x.windowOf(who)}
	if in.Window == "" {
		return
	}
	for _, i := range x.r.Perm(3)[:x.pick(3)] {
		f := window.File{Path: fmt.Sprintf("f%d", i)}
		if f.FromFile = x.file(who); f.FromFile == "" || x.pick(3) == 0 {
			f.FromFile, f.Content = "", fmt.Sprintf("own %d", x.pick(100_000))
		}
		in.Files = append(in.Files, f)
	}
	if gone := fmt.Sprintf("f%d", x.pick(3)); x.pick(3) == 0 && !slices.ContainsFunc(in.Files, func(f window.File) bool { return f.Path == gone }) {
		in.Remove = []string{gone}
	}
	if len(in.Files) == 0 || x.pick(3) == 0 {
		in.Edits = []window.Edit{{Path: "index.html", Find: "<h1>", Replace: "<h1>- "}}
	}
	_, _ = x.do(who, "update_window", in)
}

// meet makes a team Room, or changes who is in one.
func (x *life) meet(who operation.Actor) {
	team, other := x.team(), x.people[x.pick(len(x.people))]
	switch k := x.pick(5); {
	case k < 2 || team == "":
		x.named++
		_, _ = x.do(who, "create_room", room.CreateRoomInput{Title: fmt.Sprintf("Team %d", x.named)})
	case k < 4:
		_, _ = x.do(x.people[0], "add_room_member", room.MemberInput{Room: team, User: other.Handle})
	default:
		_, _ = x.do(x.people[0], "remove_room_member", room.MemberInput{Room: team, User: other.Handle})
	}
}

// leave deletes a Room or a person, or has someone come.
func (x *life) leave(operation.Actor) {
	switch k := x.pick(4); {
	case k == 0:
		if team := x.team(); team != "" {
			_, _ = x.do(x.people[0], "delete_room", window.DeleteRoomInput{Room: team})
		}
	case k == 1 && len(x.people) > 3:
		i := 1 + x.pick(len(x.people)-1)
		if _, err := x.do(x.people[0], "delete_user", map[string]string{"user": x.people[i].Handle}); err == nil {
			x.people = slices.Delete(x.people, i, i+1)
		}
	case len(x.people) < 6:
		x.named++
		x.join(fmt.Sprintf("p%d", x.named), false)
	}
}

func (x *life) preview(who operation.Actor) {
	f := x.file(who)
	if f == "" {
		return
	}
	out, err := x.do(who, "preview_files", library.PreviewFilesInput{Files: []string{f}})
	if err != nil {
		return
	}
	for _, p := range out.(library.FilePreviews).Previews {
		x.opens = append(x.opens[max(0, len(x.opens)-20):], opens{who: who, path: p.Open})
	}
}

// inWindows returns the folder of a version of a Window, or of its data,
// that holds the file at p, a path in the folder of the Cahut.
func inWindows(p string) (folder string, ok bool) {
	parts := strings.Split(p, "/")
	if parts[0] != "windows" || len(parts) < 4 {
		return "", false
	}
	return path.Join(parts[:3]...), true
}

// tree returns the files under dir, by their path in it, without the
// database of the Cahut.
func (x *life) tree(dir string) map[string][]byte {
	x.t.Helper()
	files, fsys := map[string][]byte{}, os.DirFS(dir)
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || strings.HasPrefix(p, "cahut.db") {
			return err
		}
		files[p], err = fs.ReadFile(fsys, p)
		return err
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		x.t.Fatal(err)
	}
	return files
}

// write writes the file at p, a path in the folder of the Cahut.
func (x *life) write(p string, data []byte) {
	x.t.Helper()
	root, err := os.OpenRoot(x.dir)
	if err != nil {
		x.t.Fatal(err)
	}
	defer root.Close()
	if err := errors.Join(root.MkdirAll(path.Dir(p), 0o750), root.WriteFile(p, data, 0o600)); err != nil {
		x.t.Fatal(err)
	}
}

// sortedPaths returns the paths of files in order, for a seed to pick the
// same ones each time.
func sortedPaths(files map[string][]byte) []string {
	var paths []string
	for p := range files {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	return paths
}

// crash takes a step that kind cuts, and opens the Cahut again.
func (x *life) crash(kind crash) {
	x.note("%s:", []string{"a crash after the commit of", "a crash before the commit of", "a power cut that loses"}[kind])
	x.c.Close()
	saved := filepath.Join(x.t.TempDir(), "saved")
	if err := os.CopyFS(saved, os.DirFS(x.dir)); err != nil {
		x.t.Fatal(err)
	}
	people, uploads := slices.Clone(x.people), slices.Clone(x.uploads)
	x.open()
	x.step()
	x.c.Close()

	before, after := x.tree(saved), x.tree(x.dir)
	folders := map[string]bool{} // those of versions and of data that the call left
	for p := range after {
		if folder, ok := inWindows(p); ok {
			folders[folder] = true
		}
	}
	part := x.pick(2) == 0
	if kind != powerCut {
		// What the call deleted or cut is still there, but for what it had
		// the time to remove after its commit.
		for _, p := range sortedPaths(before) {
			was, is := before[p], after[p]
			folder, ok := inWindows(p)
			if ok && (folders[folder] || kind == afterCommit && part && x.pick(2) == 0) {
				continue
			}
			if len(is) < len(was) {
				x.write(p, append(is, make([]byte, len(was)-len(is))...))
			}
			if is == nil {
				x.write(p, was)
			}
		}
	}
	if kind == beforeCommit && part {
		// The call wrote some of its files only.
		for _, p := range sortedPaths(after) {
			if folder, ok := inWindows(p); ok && before[p] == nil && path.Base(folder) != "data" && x.pick(2) == 0 {
				if err := os.Remove(filepath.Join(x.dir, p)); err != nil {
					x.t.Fatal(err)
				}
			}
		}
	}
	if kind != afterCommit {
		for _, name := range []string{"cahut.db", "cahut.db-wal", "cahut.db-shm"} {
			if err := os.Remove(filepath.Join(x.dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				x.t.Fatal(err)
			}
			if b, err := os.ReadFile(filepath.Join(saved, name)); err == nil {
				x.write(name, b)
			}
		}
		x.people, x.uploads = people, uploads
	}
	x.clean, x.lossy = false, x.lossy || kind == powerCut
	if err := os.RemoveAll(saved); err != nil {
		x.t.Fatal(err)
	}
	x.open()
}

// numbers lists the folders of dir, a path in the folder of the Cahut, that a
// number names.
func (x *life) numbers(dir string) []int {
	x.t.Helper()
	entries, err := os.ReadDir(filepath.Join(x.dir, dir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		x.t.Fatal(err)
	}
	var out []int
	for _, e := range entries {
		if n, err := strconv.Atoi(e.Name()); err == nil && e.IsDir() {
			out = append(out, n)
		}
	}
	return out
}

// sweep does what the server does every hour, later than now. It takes
// nothing of what the rows name, nor of the data of the Windows that exist.
func (x *life) sweep(later time.Duration) {
	x.t.Helper()
	x.note("sweeps, %s later", later)
	now := time.Now().Add(later)
	if _, err := x.c.Library.Forget(x.ctx, x.c.DB, now); err != nil {
		x.fail("Forget: %v", err)
	}
	before := x.tree(x.dir)
	if _, err := x.c.Windows.Sweep(x.ctx, x.c.DB, now); err != nil {
		x.fail("Sweep: %v", err)
	}
	after := x.tree(x.dir)

	stay := map[string]bool{}
	for _, folder := range x.texts("SELECT 'windows/' || window_id || '/' || number FROM window_versions UNION SELECT 'windows/' || id || '/data' FROM windows") {
		stay[folder] = true
	}
	for p, b := range before {
		if folder, _ := inWindows(p); stay[folder] && !bytes.Equal(after[p], b) {
			x.fail("the sweep took %s", p)
		}
	}
	// A Window that is gone keeps nothing, whatever its age.
	var last int
	if err := x.c.DB.Read.QueryRowContext(x.ctx, "SELECT coalesce(max(seq), 0) FROM sqlite_sequence WHERE name = 'windows'").Scan(&last); err != nil {
		x.t.Fatal(err)
	}
	for _, id := range x.numbers("windows") {
		if id <= last && !stay[fmt.Sprintf("windows/%d/data", id)] {
			x.fail("the sweep left the Window %d, which is gone", id)
		}
	}
	if later <= 24*time.Hour || x.lossy {
		return
	}
	x.clean, x.spare = true, map[string]bool{}
	for folder, next := range x.unnamed() {
		if !next {
			x.fail("the sweep left %s, which no row names any more", folder)
		}
		x.spare[folder] = true
	}
	if len(x.spare) == 1 {
		x.fail("the sweep left %v, which one crash left", x.spare)
	}
}

// unnamed returns the folders of versions that no row names, and whether each
// is the next one of its Window, whose publication never ended.
func (x *life) unnamed() map[string]bool {
	x.t.Helper()
	last, named := map[int]int{}, map[string]bool{}
	for _, v := range x.texts("SELECT window_id || '/' || number FROM window_versions") {
		var id, number int
		if _, err := fmt.Sscanf(v, "%d/%d", &id, &number); err != nil {
			x.t.Fatal(err)
		}
		last[id], named["windows/"+v] = max(last[id], number), true
	}
	out := map[string]bool{}
	for _, id := range x.numbers("windows") {
		for _, number := range x.numbers(fmt.Sprintf("windows/%d", id)) {
			if folder := fmt.Sprintf("windows/%d/%d", id, number); !named[folder] {
				out[folder] = number == last[id]+1
			}
		}
	}
	return out
}

// check compares the rows, the disk, the counts and the addresses.
func (x *life) check() {
	x.t.Helper()
	x.checkContents()
	x.checkVersions()
	x.checkData()
	x.checkAddresses()
}

func (x *life) checkContents() {
	x.t.Helper()
	if n := len(x.texts(`SELECT id FROM library_contents EXCEPT SELECT * FROM (SELECT content_id FROM library_files
		UNION SELECT content_id FROM library_uploads WHERE content_id IS NOT NULL UNION SELECT content_id FROM window_files)`)); n != 0 {
		x.fail("%d contents have a row, and nothing keeps them", n)
	}
	rows, err := x.c.DB.Read.QueryContext(x.ctx, "SELECT uid, size, thumbnail, EXISTS (SELECT 1 FROM library_uploads WHERE content_id = c.id) FROM library_contents c")
	if err != nil {
		x.t.Fatal(err)
	}
	defer rows.Close()
	files := x.tree(x.c.Library.Dir())
	var sum int64
	expected := map[string]bool{}
	for rows.Next() {
		var uid string
		var size int64
		var thumb, sending bool
		if err := rows.Scan(&uid, &size, &thumb, &sending); err != nil {
			x.t.Fatal(err)
		}
		sum += size
		// An upload whose end was refused keeps its thumbnail for the next
		// time that it ends.
		expected[uid], expected[uid+".thumb"] = true, thumb || sending
		b, ok := files[uid]
		switch {
		case !ok && x.lossy || sending:
		case !ok:
			x.fail("the content %s has no file", uid)
		case int64(len(b)) < size || x.clean && int64(len(b)) != size:
			x.fail("the content %s has %d bytes, its row %d", uid, len(b), size)
		case x.holds[uid] != nil && !bytes.Equal(b[:size], x.holds[uid]):
			x.fail("the content %s holds other bytes than its person sent", uid)
		case thumb && files[uid+".thumb"] == nil && !x.lossy:
			x.fail("the content %s lost its thumbnail", uid)
		}
	}
	if err := rows.Err(); err != nil {
		x.t.Fatal(err)
	}
	for name := range files {
		if x.clean && !expected[name] {
			x.fail("%s stays in the library, and no row names it", name)
		}
	}
	var own int64
	if err := x.c.DB.Read.QueryRowContext(x.ctx, "SELECT coalesce(sum(size), 0) + (SELECT coalesce(sum(data_size), 0) FROM windows) FROM window_versions").Scan(&own); err != nil {
		x.t.Fatal(err)
	}
	if u := x.about(x.people[0]).Usage; u.Files != sum || u.Disk != sum+own {
		x.fail("get_cahut counts %d bytes of files and %d in all, want %d and %d", u.Files, u.Disk, sum, sum+own)
	}
}

func (x *life) checkVersions() {
	x.t.Helper()
	if n := len(x.texts("SELECT number FROM window_versions v JOIN windows w ON w.id = v.window_id WHERE number NOT IN (version, coalesce(previous, 0))")); n != 0 {
		x.fail("%d versions are neither current nor previous", n)
	}
	for _, v := range x.texts("SELECT window_id || '/' || number || '/' || file_count FROM window_versions") {
		var id, number, count int
		if _, err := fmt.Sscanf(v, "%d/%d/%d", &id, &number, &count); err != nil {
			x.t.Fatal(err)
		}
		if x.lossy {
			continue
		}
		files := x.tree(filepath.Join(x.dir, fmt.Sprintf("windows/%d/%d", id, number)))
		if len(files) != count {
			x.fail("the version %d of the Window %d has %d files, its row %d", number, id, len(files), count)
		}
		for _, shown := range x.texts("SELECT c.uid || ' ' || f.path FROM window_files f JOIN library_contents c ON c.id = f.content_id WHERE f.window_id = ? AND f.number = ?", id, number) {
			uid, p, _ := strings.Cut(shown, " ")
			if want := x.holds[uid]; want != nil && !bytes.Equal(files[p], want) {
				x.fail("the version %d of the Window %d shows other bytes at %s than those of the library", number, id, p)
			}
		}
	}
	if !x.clean {
		return
	}
	for folder := range x.unnamed() {
		if !x.spare[folder] {
			x.fail("%s stays, and no row names it", folder)
		}
	}
}

// checkData reads what the Windows that keep data hold.
func (x *life) checkData() {
	x.t.Helper()
	if x.lossy {
		return
	}
	for _, w := range x.texts(`SELECT w.id || ' ' || w.title FROM windows w JOIN window_versions v ON v.window_id = w.id AND v.number = w.version
		WHERE json_extract(v.declaration, '$.data') IS NOT NULL`) {
		id, title, _ := strings.Cut(w, " ")
		dir := filepath.Join(x.dir, "windows", id, "data")
		got, err := x.c.Data.Query(x.ctx, dir, windata.AILimits, "SELECT title FROM mark", nil)
		if err != nil || len(got.Rows) != 1 || string(got.Rows[0][0]) != strconv.Quote(title) {
			x.fail("the data of the Window %s are %v, %v, want %q", id, got.Rows, err, title)
		}
	}
}

// checkAddresses opens the addresses given so far: each opens a file of a
// Room of its person, or nothing any more.
func (x *life) checkAddresses() {
	x.t.Helper()
	for _, a := range x.opens {
		capability, name, _ := strings.Cut(strings.TrimPrefix(a.path, library.FilePrefix), "/")
		name, err := url.PathUnescape(name)
		if err != nil {
			x.t.Fatal(err)
		}
		f, err := x.c.Library.Open(x.ctx, x.c.DB, capability, name, time.Now())
		if err != nil {
			if !errors.Is(err, operation.ErrNotFound) {
				x.fail("open %s: %v", a.path, err)
			}
			continue
		}
		b, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			x.t.Fatal(err)
		}
		if !slices.ContainsFunc(x.texts(`SELECT c.uid FROM library_files f JOIN library_contents c ON c.id = f.content_id JOIN room_members m ON m.room_id = f.room_id
			WHERE m.user_id = ?`, a.who.UserID), func(uid string) bool { return x.holds[uid] == nil || bytes.Equal(b, x.holds[uid]) }) {
			x.fail("%s opens %d bytes, which no file in reach of %s holds", a.path, len(b), a.who.Handle)
		}
	}
}
