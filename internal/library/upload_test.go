package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"cahut.cloud/internal/address"
	"cahut.cloud/internal/disk"
	"cahut.cloud/internal/logbook"
	"cahut.cloud/internal/operation"
	"cahut.cloud/internal/store"
)

const mib = 1 << 20

// holder is whoever holds the secret of an upload, without a session.
var holder = operation.Actor{Kind: operation.Visitor, Via: "api", Address: "192.0.2.7"}

// data returns n bytes that look like a photo to no one, and always the
// same for a seed.
func data(seed uint64, n int) []byte {
	b := make([]byte, n)
	rand.NewChaCha8([32]byte{byte(seed)}).Read(b) //nolint:errcheck,gosec // it never fails, and hides nothing
	return b
}

// start starts an upload for who, as the console does, and returns its
// secret.
func (f *fixture) start(t *testing.T, who operation.Actor, room, name string, size int64) string {
	t.Helper()
	out, err := f.tryStart(who, room, name, size)
	if err != nil {
		t.Fatal(err)
	}
	return out.Upload
}

func (f *fixture) tryStart(who operation.Actor, room, name string, size int64) (Started, error) {
	args, _ := json.Marshal(StartInput{Room: room, Name: name, Size: size})
	out, err := f.r.Invoke(context.Background(), "start_upload", who, args)
	if err != nil {
		return Started{}, err
	}
	return out.(Started), nil
}

func (f *fixture) finish(in FinishInput) (Added, error) {
	args, _ := json.Marshal(in)
	out, err := f.r.Invoke(context.Background(), "finish_upload", holder, args)
	if err != nil {
		return Added{}, err
	}
	return out.(Added), nil
}

func (f *fixture) cancel(upload string) error {
	args, _ := json.Marshal(CancelInput{Upload: upload})
	_, err := f.r.Invoke(context.Background(), "cancel_upload", holder, args)
	return err
}

// send sends a part, which must arrive whole.
func (f *fixture) send(t *testing.T, upload string, offset int64, part []byte) {
	t.Helper()
	got, err := f.s.Receive(context.Background(), f.db, upload, offset, bytes.NewReader(part))
	if err != nil || got != offset+int64(len(part)) {
		t.Fatalf("Receive %d bytes at %d = %d, %v", len(part), offset, got, err)
	}
}

// sent returns what the Cahut received of an upload.
func (f *fixture) sent(t *testing.T, upload string) int64 {
	t.Helper()
	n, err := f.s.Received(context.Background(), f.db, upload)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// where returns the path of what an upload under way sent.
func (f *fixture) where(t *testing.T, upload string) string {
	t.Helper()
	u, err := find(context.Background(), f.db.Read, upload)
	if err != nil {
		t.Fatal(err)
	}
	return f.s.path(u.uid)
}

// sum returns the SHA-256 of the file of the library called name, in the
// personal Room of olivier, as the disk holds it.
func (f *fixture) sum(t *testing.T, name string) [32]byte {
	t.Helper()
	file, err := f.found(f.olivier, "olivier/"+name)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(f.read(t, file.UID))
}

// read returns what the disk holds of the content uid.
func (f *fixture) read(t *testing.T, uid string) []byte {
	t.Helper()
	b, err := os.ReadFile(f.s.path(uid))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// refused checks that err is the refusal code.
func refused(t *testing.T, err error, code string) {
	t.Helper()
	var r *operation.Refusal
	if !errors.As(err, &r) || r.Code != code {
		t.Errorf("err = %v, want the refusal %s", err, code)
	}
}

func TestUploadInParts(t *testing.T) {
	f := setup(t)
	photo := data(1, 20*mib)
	upload := f.start(t, f.olivier, "", "photo.jpg", int64(len(photo)))
	for at := 0; at < len(photo); at += PartSize {
		f.send(t, upload, int64(at), photo[at:min(at+PartSize, len(photo))])
	}
	if n := f.count(t, "SELECT count(*) FROM library_files"); n != 0 {
		t.Errorf("%d files in the library before the end of the upload", n)
	}
	added, err := f.finish(FinishInput{Upload: upload})
	if err != nil {
		t.Fatal(err)
	}
	if added.File.File != "olivier/photo.jpg" || added.Type != "image/jpeg" || added.Size != 20*mib || time.Since(added.Changed) > time.Minute {
		t.Errorf("finish_upload = %+v", added)
	}
	if f.sum(t, "photo.jpg") != sha256.Sum256(photo) {
		t.Error("the file of the library is not the one that was sent")
	}

	// The Logbook names the person whose upload it was, the file and its
	// size, and neither the secret nor the address of who held it.
	entries, err := logbook.List(context.Background(), f.db.Read, 10)
	if err != nil {
		t.Fatal(err)
	}
	e := entries[0]
	if e.Operation != "finish_upload" || e.Outcome != logbook.OK || e.UserHandle != "olivier" || e.Actor != "person" ||
		e.Target != "olivier/photo.jpg" || e.Detail != "21 MB" || e.Address != "" {
		t.Errorf("the entry of the file: %+v", e)
	}
	if all, _ := json.Marshal(entries); strings.Contains(string(all), upload) {
		t.Error("the Logbook holds the secret of the upload")
	}
}

func TestUploadResumes(t *testing.T) {
	f := setup(t)
	photo := data(2, 5*mib)
	upload := f.start(t, f.olivier, "", "photo.jpg", int64(len(photo)))
	cut := io.MultiReader(bytes.NewReader(photo[:3*mib]), iotest.ErrReader(io.ErrUnexpectedEOF))
	if got, err := f.s.Receive(context.Background(), f.db, upload, 0, cut); got != 3*mib || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("a body cut after 3 MiB = %d, %v", got, err)
	}
	if got := f.sent(t, upload); got != 3145728 {
		t.Errorf("received = %d, want 3145728", got)
	}
	f.send(t, upload, 3*mib, photo[3*mib:])
	if _, err := f.finish(FinishInput{Upload: upload}); err != nil {
		t.Fatal(err)
	}
	if f.sum(t, "photo.jpg") != sha256.Sum256(photo) {
		t.Error("the file that resumed is not the one that was sent")
	}
}

func TestUploadRefusesAnotherOffset(t *testing.T) {
	f := setup(t)
	photo := data(3, 5*mib)
	upload := f.start(t, f.olivier, "", "photo.jpg", int64(len(photo)))
	f.send(t, upload, 0, photo[:3*mib])
	for _, offset := range []int64{0, 4 * mib, -1} {
		if got, err := f.s.Receive(context.Background(), f.db, upload, offset, bytes.NewReader(photo)); got != 3145728 || !errors.Is(err, ErrOffset) {
			t.Errorf("a part at %d = %d, %v, want 3145728 and ErrOffset", offset, got, err)
		}
	}
	f.send(t, upload, 3*mib, photo[3*mib:])
}

// TestUploadHasOneWriter sends a part while another one arrives, as a phone
// does that lost its connection, and ends the upload meanwhile.
func TestUploadHasOneWriter(t *testing.T) {
	f := setup(t)
	photo := data(4, 2*mib)
	upload := f.start(t, f.olivier, "", "photo.jpg", int64(len(photo)))
	body, phone := io.Pipe()
	first := make(chan error, 1)
	go func() {
		_, err := f.s.Receive(context.Background(), f.db, upload, 0, body)
		first <- err
	}()
	if _, err := phone.Write(photo[:mib]); err != nil {
		t.Fatal(err)
	}
	// The last bytes that phone wrote may still be on their way to the disk.
	if got, err := f.s.Receive(context.Background(), f.db, upload, mib, bytes.NewReader(photo[mib:])); got > mib || !errors.Is(err, ErrBusy) {
		t.Errorf("a second part during the first = %d, %v, want ErrBusy", got, err)
	}
	if err := f.s.ReceiveThumbnail(context.Background(), f.db, upload, strings.NewReader("jpeg")); !errors.Is(err, ErrBusy) {
		t.Errorf("a thumbnail during a part: %v, want ErrBusy", err)
	}

	// The end of the upload waits for the part.
	ended := make(chan error, 1)
	go func() {
		_, err := f.finish(FinishInput{Upload: upload})
		ended <- err
	}()
	select {
	case err := <-ended:
		t.Fatalf("finish_upload did not wait for the part: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	if _, err := phone.Write(photo[mib:]); err != nil {
		t.Fatal(err)
	}
	// All the bytes are there: the upload ends, even if the connection of
	// the part hangs and never says that it is over.
	select {
	case err := <-ended:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("finish_upload waits for a connection that hangs, though every byte is there")
	}
	phone.Close()
	if err := <-first; err != nil {
		t.Errorf("the first part: %v", err)
	}
	if f.sum(t, "photo.jpg") != sha256.Sum256(photo) {
		t.Error("the file is not the one that was sent")
	}
}

// TestFinishStopsWaiting checks that a person who leaves does not leave
// their call behind.
func TestFinishStopsWaiting(t *testing.T) {
	f := setup(t)
	upload := f.start(t, f.olivier, "", "photo.jpg", 10)
	body, phone := io.Pipe()
	part := make(chan struct{})
	go func() {
		defer close(part)
		_, _ = f.s.Receive(context.Background(), f.db, upload, 0, body)
	}()
	if _, err := phone.Write([]byte("half")); err != nil {
		t.Fatal(err)
	}
	ctx, leave := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer leave()
	args, _ := json.Marshal(FinishInput{Upload: upload})
	if _, err := f.r.Invoke(ctx, "finish_upload", holder, args); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("finish_upload whose caller left: %v", err)
	}
	phone.Close()
	<-part
}

func TestUploadStopsAtItsSize(t *testing.T) {
	f := setup(t)
	photo := data(5, mib)
	upload := f.start(t, f.olivier, "", "photo.jpg", int64(len(photo)))
	got, err := f.s.Receive(context.Background(), f.db, upload, 0, bytes.NewReader(append(bytes.Clone(photo), 'x')))
	if got != mib || !errors.Is(err, operation.ErrInvalid) {
		t.Errorf("a byte too many = %d, %v", got, err)
	}
	if info, err := os.Stat(f.where(t, upload)); err != nil || info.Size() != mib {
		t.Errorf("on the disk: %v, %v, want 1 MiB", info, err)
	}
	if got, err := f.s.Receive(context.Background(), f.db, upload, mib, strings.NewReader("x")); got != mib || !errors.Is(err, operation.ErrInvalid) {
		t.Errorf("a byte after the end = %d, %v", got, err)
	}
	if _, err := f.finish(FinishInput{Upload: upload}); err != nil || f.sum(t, "photo.jpg") != sha256.Sum256(photo) {
		t.Errorf("the file announced: %v", err)
	}
}

func TestFinishTooEarly(t *testing.T) {
	f := setup(t)
	photo := data(6, 3*mib)
	upload := f.start(t, f.olivier, "", "photo.jpg", int64(len(photo)))
	f.send(t, upload, 0, photo[:mib])
	_, err := f.finish(FinishInput{Upload: upload})
	if !errors.Is(err, operation.ErrInvalid) || !strings.Contains(err.Error(), "1048576 of 3145728 bytes received: send the rest, then finish again") {
		t.Errorf("finish_upload too early: %v", err)
	}
	refused(t, err, "upload_incomplete")
	f.send(t, upload, mib, photo[mib:])
	if _, err := f.finish(FinishInput{Upload: upload}); err != nil {
		t.Errorf("finish_upload after the rest: %v", err)
	}
}

// TestFinishTwice ends an upload several times, at once and later, as a
// phone does that did not hear the answer.
func TestFinishTwice(t *testing.T) {
	f := setup(t)
	upload := f.start(t, f.olivier, "", "photo.jpg", 5)
	f.send(t, upload, 0, []byte("photo"))
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if added, err := f.finish(FinishInput{Upload: upload}); err != nil || added.File.File != "olivier/photo.jpg" {
				t.Errorf("finish_upload = %+v, %v", added, err)
			}
		})
	}
	wg.Wait()
	if added, err := f.finish(FinishInput{Upload: upload}); err != nil || added.File.File != "olivier/photo.jpg" || added.Size != 5 {
		t.Errorf("finish_upload again = %+v, %v", added, err)
	}
	if n := f.count(t, "SELECT count(*) FROM library_files"); n != 1 {
		t.Errorf("%d files in the library, want one", n)
	}
	if n := f.count(t, "SELECT count(*) FROM library_uploads WHERE content_id IS NOT NULL"); n != 0 {
		t.Errorf("%d uploads still under way", n)
	}
	// The file is given as it is now, and not as this upload left it.
	f.replace(t, f.olivier, "olivier/photo.jpg", "newer.jpg", "a newer photo")
	if added, err := f.finish(FinishInput{Upload: upload}); err != nil || added.File.File != "olivier/photo.jpg" || added.Size != 13 {
		t.Errorf("finish_upload once the file was replaced = %+v, %v", added, err)
	}

	// It takes no byte any more, and has nothing to say of its size.
	if _, err := f.s.Receive(context.Background(), f.db, upload, 5, strings.NewReader("s")); err == nil {
		t.Error("an upload that ended took one more byte")
	} else {
		refused(t, err, "upload_ended")
	}
	_, err := f.s.Received(context.Background(), f.db, upload)
	refused(t, err, "upload_ended")
	refused(t, f.cancel(upload), "upload_ended")
	if n := f.count(t, "SELECT count(*) FROM library_files"); n != 1 {
		t.Error("canceling an upload that ended took its file away")
	}
	// The console follows the file with it, under any name, until it is gone.
	if _, err := invoke[File](f, f.olivier, "rename_file", RenameFileInput{File: "olivier/photo.jpg", Name: "team.jpg"}); err != nil {
		t.Fatal(err)
	}
	if added, err := f.finish(FinishInput{Upload: upload}); err != nil || added.File.File != "olivier/team.jpg" {
		t.Errorf("finish_upload once the file was renamed = %+v, %v", added, err)
	}
	if _, err := invoke[DeletedFile](f, f.olivier, "delete_file", DeleteFileInput{File: "olivier/team.jpg"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.finish(FinishInput{Upload: upload}); !errors.Is(err, errUploadEnded) {
		t.Errorf("finish_upload once the file was deleted: %v, want %v", err, errUploadEnded)
	}
}

// leaving is what ends the uploads of camille to the Room marketing, with
// the code of the refusal that they then get.
var leaving = map[string]struct {
	leave string // in SQL, with the id of camille
	code  string
}{
	"out of the Room": {"DELETE FROM room_members WHERE user_id = ? AND room_id = (SELECT id FROM rooms WHERE name = 'marketing')", "not_in_room"},
	"disabled":        {"UPDATE users SET disabled_at = '2026-12-22T00:00:00.000Z' WHERE id = ?", "account_disabled"},
	"suspended":       {"UPDATE settings SET suspended_at = '2026-12-22T00:00:00.000Z', suspension_reason = 'Unpaid' WHERE ? > 0", "cahut_suspended"},
	"canceled":        {"DELETE FROM library_uploads WHERE user_id = ?", "upload_ended"},
}

// marketing makes the Room marketing, which olivier owns and camille is in.
func (f *fixture) marketing(t *testing.T) {
	t.Helper()
	for _, call := range [][2]string{{"create_room", `{"title": "Marketing"}`}, {"add_room_member", `{"room": "marketing", "user": "camille"}`}} {
		if _, err := f.r.Invoke(context.Background(), call[0], f.olivier, []byte(call[1])); err != nil {
			t.Fatal(err)
		}
	}
}

// inMarketing makes the Room marketing, and starts an upload of camille to
// it.
func (f *fixture) inMarketing(t *testing.T, size int64) string {
	t.Helper()
	f.marketing(t)
	return f.start(t, f.camille, "marketing", "photo.jpg", size)
}

// TestUploadEndsWithItsPerson checks that whoever left the Room, or was
// disabled, during an upload adds nothing to it and replaces nothing in it,
// and sends not one more byte.
func TestUploadEndsWithItsPerson(t *testing.T) {
	for name, tt := range leaving {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			f.marketing(t)
			f.add(t, f.olivier, "marketing", "equipe.jpg", "former")
			before, err := f.found(f.olivier, "marketing/equipe.jpg")
			if err != nil {
				t.Fatal(err)
			}
			uploads := map[string]StartInput{
				"a new file":    {Room: "marketing", Name: "photo.jpg", Size: 5},
				"a replacement": {Replace: "marketing/equipe.jpg", Name: "photo.jpg", Size: 5},
			}
			part, whole := map[string]string{}, map[string]string{} // a part of each, and all of it
			for what, in := range uploads {
				for sent, to := range map[string]map[string]string{"phot": part, "photo": whole} {
					out, err := invoke[Started](f, f.camille, "start_upload", in)
					if err != nil {
						t.Fatal(err)
					}
					f.send(t, out.Upload, 0, []byte(sent))
					to[what] = out.Upload
				}
			}
			f.exec(t, tt.leave, f.camille.UserID)
			for what := range uploads {
				_, err := f.finish(FinishInput{Upload: whole[what]})
				refused(t, err, tt.code)
				// Why it is refused comes before what is missing.
				_, err = f.finish(FinishInput{Upload: part[what]})
				refused(t, err, tt.code)
				_, err = f.s.Receive(context.Background(), f.db, part[what], 4, strings.NewReader("o"))
				refused(t, err, tt.code)
				_, err = f.s.Received(context.Background(), f.db, part[what])
				refused(t, err, tt.code)
				refused(t, f.s.ReceiveThumbnail(context.Background(), f.db, part[what], strings.NewReader("jpeg")), tt.code)
			}
			if n := f.count(t, "SELECT count(*) FROM library_files"); n != 1 {
				t.Errorf("%d files in the library, want the one that was there", n)
			}
			if n := f.count(t, "SELECT content_id FROM library_files"); int64(n) != before.Content || string(f.read(t, before.UID)) != "former" {
				t.Error("the file was replaced")
			}
		})
	}
}

// TestFinishLooksAgainInItsTransaction has the person of an upload leave
// once prepareFinish let it pass, and before the file enters the library.
func TestFinishLooksAgainInItsTransaction(t *testing.T) {
	for name, tt := range leaving {
		if name == "suspended" {
			continue // the registry looks again at it for every operation
		}
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			upload := f.inMarketing(t, 5)
			f.send(t, upload, 0, []byte("photo"))
			added, err := operation.Do(context.Background(), f.r, &operation.Op[FinishInput, Added]{
				Name:     "finish_upload",
				Visitors: true,
				Secret:   "the upload",
				Prepare:  f.s.prepareFinish,
				Run: func(ctx context.Context, c *operation.Call, in FinishInput) (Added, error) {
					if _, err := c.Tx.ExecContext(ctx, tt.leave, f.camille.UserID); err != nil {
						return Added{}, err
					}
					return f.s.finish(ctx, c, in)
				},
			}, holder, FinishInput{Upload: upload})
			if err == nil {
				t.Fatalf("finish_upload = %+v", added)
			}
			refused(t, err, tt.code)
		})
	}
}

// TestPartStopsWithItsUpload ends an upload while a part arrives: the part
// stops before PartSize bytes more, and is not said to have arrived.
func TestPartStopsWithItsUpload(t *testing.T) {
	for name, tt := range leaving {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			for _, more := range []int{1, 2 * PartSize} {
				f.exec(t, "DELETE FROM library_uploads")
				f.exec(t, "DELETE FROM rooms WHERE name = 'marketing'")
				upload := f.inMarketing(t, MaxFile)
				body, phone := io.Pipe()
				type answer struct {
					received int64
					err      error
				}
				part := make(chan answer, 1)
				go func() {
					received, err := f.s.Receive(context.Background(), f.db, upload, 0, body)
					body.Close()
					part <- answer{received, err}
				}()
				if _, err := phone.Write(make([]byte, 64<<10)); err != nil {
					t.Fatal(err)
				}
				f.exec(t, tt.leave, f.camille.UserID)
				_, _ = phone.Write(make([]byte, more)) // which the part may refuse to read
				phone.Close()
				got := <-part
				refused(t, got.err, tt.code)
				if got.received > PartSize {
					t.Errorf("a part that went on for %d bytes = %d, %v", more, got.received, got.err)
				}
				f.exec(t, "UPDATE users SET disabled_at = NULL")
				f.exec(t, "UPDATE settings SET suspended_at = NULL, suspension_reason = NULL")
			}
		})
	}
}

// TestSlowPartStopsWithItsUpload ends an upload whose part arrives byte by
// byte: it stops after a while, however few bytes came, and does not hold
// for days a file that nothing counts any more.
func TestSlowPartStopsWithItsUpload(t *testing.T) {
	f := setup(t)
	f.s.recheck = 20 * time.Millisecond
	upload := f.start(t, f.olivier, "", "film.mov", MaxFile)
	body, phone := io.Pipe()
	part := make(chan error, 1)
	go func() {
		_, err := f.s.Receive(context.Background(), f.db, upload, 0, body)
		body.Close() // the next byte of the phone fails
		part <- err
	}()
	send := func(d time.Duration) (err error) {
		for end := time.Now().Add(d); err == nil && time.Now().Before(end); time.Sleep(time.Millisecond) {
			_, err = phone.Write([]byte("x"))
		}
		return err
	}
	if err := send(100 * time.Millisecond); err != nil {
		t.Fatalf("a slow part of an upload under way stopped: %v, %v", err, <-part)
	}
	if err := f.cancel(upload); err != nil {
		t.Fatal(err)
	}
	if err := send(10 * time.Second); err == nil {
		t.Error("a part goes on 10 seconds after its upload was canceled")
	}
	phone.Close()
	refused(t, <-part, "upload_ended")
}

// TestFinishRefusesALargerFile checks a file that holds more than its upload
// announced, which no part writes.
func TestFinishRefusesALargerFile(t *testing.T) {
	f := setup(t)
	upload := f.start(t, f.olivier, "", "photo.jpg", 5)
	if err := os.WriteFile(f.where(t, upload), []byte("photos"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := f.finish(FinishInput{Upload: upload})
	if !errors.Is(err, operation.ErrInvalid) || !strings.Contains(err.Error(), "larger than the 5 bytes announced: cancel this upload, then start again with its size") {
		t.Errorf("finish_upload = %v", err)
	}
	refused(t, err, "upload_larger_than_announced")
	got, err := f.s.Receive(context.Background(), f.db, upload, 6, strings.NewReader(""))
	if got != 6 {
		t.Errorf("a part = %d, %v", got, err)
	}
	refused(t, err, "upload_larger_than_announced")
}

func TestCancelUpload(t *testing.T) {
	f := setup(t)
	upload := f.start(t, f.olivier, "", "photo.jpg", 10)
	f.send(t, upload, 0, []byte("half"))
	if err := f.s.ReceiveThumbnail(context.Background(), f.db, upload, strings.NewReader("jpeg")); err != nil {
		t.Fatal(err)
	}
	if len(f.onDisk(t)) != 2 {
		t.Fatalf("on the disk: %q", f.onDisk(t))
	}
	if err := f.cancel(upload); err != nil {
		t.Fatal(err)
	}
	if left := f.onDisk(t); len(left) != 0 {
		t.Errorf("left on the disk: %q", left)
	}
	if n := f.count(t, "SELECT (SELECT count(*) FROM library_uploads) + (SELECT count(*) FROM library_contents)"); n != 0 {
		t.Errorf("%d rows left", n)
	}
	_, err := f.finish(FinishInput{Upload: upload})
	refused(t, err, "upload_ended")
	refused(t, f.cancel(upload), "upload_ended")
}

// TestPartOfALostFile sends a part of an upload whose file left the disk, as
// Forget does while a part arrives: the part must not make it again, for
// nothing would erase it.
func TestPartOfALostFile(t *testing.T) {
	f := setup(t)
	upload := f.start(t, f.olivier, "", "photo.jpg", 10)
	if err := os.Remove(f.where(t, upload)); err != nil {
		t.Fatal(err)
	}
	_, err := f.s.Receive(context.Background(), f.db, upload, 0, strings.NewReader("half"))
	refused(t, err, "upload_ended")
	_, err = f.s.Received(context.Background(), f.db, upload)
	refused(t, err, "upload_ended")
	refused(t, f.s.ReceiveThumbnail(context.Background(), f.db, upload, strings.NewReader("jpeg")), "upload_ended")
	_, err = f.finish(FinishInput{Upload: upload})
	refused(t, err, "upload_ended")
	if left := f.onDisk(t); len(left) != 0 {
		t.Errorf("on the disk: %q", left)
	}
	if err := f.cancel(upload); err != nil {
		t.Errorf("cancel_upload: %v", err)
	}
}

func TestReceiveThumbnail(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	upload := f.start(t, f.olivier, "", "clip.mov", 5)
	thumb := f.where(t, upload) + firstSuffix
	if err := f.s.ReceiveThumbnail(ctx, f.db, upload, bytes.NewReader(data(7, 512<<10))); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(thumb); err != nil || info.Size() != 512<<10 {
		t.Errorf("a thumbnail of 512 KiB: %v, %v", info, err)
	}
	// Another one replaces it, whole or not at all.
	if err := f.s.ReceiveThumbnail(ctx, f.db, upload, strings.NewReader("jpeg")); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(thumb); err != nil || string(b) != "jpeg" {
		t.Errorf("the second thumbnail: %q, %v", b, err)
	}
	for name, body := range map[string]io.Reader{
		"a byte too many": bytes.NewReader(data(7, 512<<10+1)),
		"a body cut":      io.MultiReader(strings.NewReader("jp"), iotest.ErrReader(io.ErrUnexpectedEOF)),
	} {
		if err := f.s.ReceiveThumbnail(ctx, f.db, upload, body); err == nil {
			t.Errorf("%s: a thumbnail was kept", name)
		}
		if _, err := os.Stat(thumb); err == nil {
			t.Errorf("%s: it left something on the disk", name)
		}
	}
	refused(t, f.s.ReceiveThumbnail(ctx, f.db, "made-up", strings.NewReader("jpeg")), "upload_ended")
}

// TestVideoAsTheBrowserReadIt keeps the dimensions and the duration that a
// browser gives of a video, when they make sense, and of nothing else.
func TestVideoAsTheBrowserReadIt(t *testing.T) {
	f := setup(t)
	for _, tt := range []struct {
		name string
		in   FinishInput
		want File
	}{
		{"clip.mov", FinishInput{Width: 1920, Height: 1080, Duration: 12.3456}, File{Type: "video/quicktime", Width: 1920, Height: 1080, Duration: 12.346}},
		{"odd.mp4", FinishInput{Width: -1, Height: 1 << 30, Duration: 1e18}, File{Type: "video/mp4"}},
		{"tarifs.pdf", FinishInput{Width: 1920, Height: 1080, Duration: 12}, File{Type: "application/pdf"}},
	} {
		tt.in.Upload = f.start(t, f.olivier, "", tt.name, 5)
		f.send(t, tt.in.Upload, 0, []byte("bytes"))
		got, err := f.finish(tt.in)
		if err != nil {
			t.Fatal(err)
		}
		if got.Type != tt.want.Type || got.Width != tt.want.Width || got.Height != tt.want.Height || got.Duration != tt.want.Duration {
			t.Errorf("%s = %+v, want %+v", tt.name, got.File, tt.want)
		}
	}
}

func TestStartUploadRefuses(t *testing.T) {
	f := setup(t)
	_, err := f.tryStart(f.olivier, "", "photo.jpg", 0)
	refused(t, err, "file_empty")
	_, err = f.tryStart(f.olivier, "", "photo.jpg", -1)
	refused(t, err, "file_empty")
	_, err = f.tryStart(f.olivier, "", "film.mov", MaxFile+1)
	refused(t, err, "file_too_large")
	if _, err := f.tryStart(f.camille, "olivier", "photo.jpg", 5); !errors.Is(err, operation.ErrNotFound) {
		t.Errorf("an upload to the Room of someone else: %v", err)
	}
	if _, err := f.tryStart(admin, "olivier", "photo.jpg", 5); !errors.Is(err, operation.ErrInvalid) {
		t.Errorf("an upload of nobody: %v", err)
	}
	free := int64(disk.MinFreeSpace)
	defer func(old func(string) (int64, error)) { disk.Free = old }(disk.Free)
	disk.Free = func(string) (int64, error) { return free, nil }
	_, err = f.tryStart(f.olivier, "", "photo.jpg", 5)
	refused(t, err, "disk_almost_full")
	if n := f.count(t, "SELECT (SELECT count(*) FROM library_uploads) + (SELECT count(*) FROM library_contents)"); n != 0 || len(f.onDisk(t)) != 0 {
		t.Errorf("%d rows and %q left by uploads that did not start", n, f.onDisk(t))
	}
	free += MaxFile
	f.start(t, f.olivier, "", "film.mov", MaxFile)
}

// TestFailedStartLeavesNoFile fails a call after it began an upload, as a
// commit that fails does.
func TestFailedStartLeavesNoFile(t *testing.T) {
	f := setup(t)
	_, err := operation.Do(context.Background(), f.r, &operation.Op[StartInput, Started]{
		Name: "start_then_fail",
		Run: func(ctx context.Context, c *operation.Call, in StartInput) (Started, error) {
			if _, err := f.s.start(ctx, c, in); err != nil {
				t.Errorf("start: %v", err)
			}
			if len(f.onDisk(t)) != 1 {
				t.Errorf("on the disk during the call: %q", f.onDisk(t))
			}
			return Started{}, operation.Invalidf("the call fails after it")
		},
	}, f.olivier, StartInput{Name: "photo.jpg", Size: 5})
	if err == nil || len(f.onDisk(t)) != 0 {
		t.Errorf("err = %v, and %q left on the disk", err, f.onDisk(t))
	}
}

func TestLibraryIsFull(t *testing.T) {
	f := setup(t)
	id, _ := f.content(t, time.Now())
	personal := f.count(t, "SELECT id FROM rooms WHERE name = 'olivier'")
	f.exec(t, `WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO library_files (room_id, name, name_key, content_id, changed_at) SELECT ?, i || '.jpg', i || '.jpg', ?, ? FROM n`,
		MaxFiles-1, personal, id, store.FormatTime(time.Now()))
	last := f.start(t, f.olivier, "", "photo.jpg", 5)
	_, err := f.tryStart(f.olivier, "", "photo.jpg", 5)
	refused(t, err, "library_full")
	f.start(t, f.camille, "", "photo.jpg", 5) // another library
	// A replacement is a file on its way too.
	replace := func() (string, error) {
		out, err := invoke[Started](f, f.olivier, "start_upload", StartInput{Replace: "olivier/1.jpg", Size: 5})
		return out.Upload, err
	}
	_, err = replace()
	refused(t, err, "library_full")

	// An upload that ends keeps its place, and one that is canceled gives it.
	f.send(t, last, 0, []byte("photo"))
	if _, err := f.finish(FinishInput{Upload: last}); err != nil {
		t.Fatal(err)
	}
	_, err = f.tryStart(f.olivier, "", "photo.jpg", 5)
	refused(t, err, "library_full")
	f.exec(t, "DELETE FROM library_files WHERE name = '2.jpg'")
	if err := f.cancel(f.start(t, f.olivier, "", "photo.jpg", 5)); err != nil {
		t.Fatal(err)
	}
	last, err = replace()
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.tryStart(f.olivier, "", "photo.jpg", 5)
	refused(t, err, "library_full")
	// Once it ended, it takes no place beside the file that it replaced.
	f.send(t, last, 0, []byte("newer"))
	if _, err := f.finish(FinishInput{Upload: last}); err != nil {
		t.Fatal(err)
	}
	f.start(t, f.olivier, "", "photo.jpg", 5)
}

// silent has the last bytes of an upload come d ago.
func (f *fixture) silent(t *testing.T, upload string, d time.Duration) {
	t.Helper()
	at := time.Now().Add(-d)
	if err := os.Chtimes(f.where(t, upload), at, at); err != nil {
		t.Fatal(err)
	}
}

// TestStalledUploadGivesItsPlace checks that an upload gives its place among
// the 2,000 files of a Room, once it has been silent for StalledAfter, to
// another one of its person in the same Room, and to no other.
func TestStalledUploadGivesItsPlace(t *testing.T) {
	f := setup(t)
	f.marketing(t)
	id, _ := f.content(t, time.Now())
	f.exec(t, `WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO library_files (room_id, name, name_key, content_id, changed_at) SELECT r.id, i || '.jpg', i || '.jpg', ?, ? FROM n, rooms r WHERE r.name = 'marketing'`,
		MaxFiles-2, id, store.FormatTime(time.Now()))
	elsewhere, theirs := f.start(t, f.olivier, "", "photo.jpg", 5), f.start(t, f.camille, "marketing", "photo.jpg", 5)
	mine := f.start(t, f.olivier, "marketing", "photo.jpg", 5)
	f.silent(t, elsewhere, 3*StalledAfter)
	f.silent(t, theirs, 2*StalledAfter)
	f.silent(t, mine, StalledAfter-time.Minute)
	_, err := f.tryStart(f.olivier, "marketing", "photo.jpg", 5)
	refused(t, err, "library_full")

	f.silent(t, mine, StalledAfter+time.Minute)
	f.start(t, f.olivier, "marketing", "photo.jpg", 5)
	for upload, stays := range map[string]bool{elsewhere: true, theirs: true, mine: false} {
		if _, err := f.s.Received(context.Background(), f.db, upload); (err == nil) != stays {
			t.Errorf("Received = %v, want an upload that stays: %t", err, stays)
		}
	}
	_, err = f.tryStart(f.olivier, "marketing", "photo.jpg", 5)
	refused(t, err, "library_full")
}

// TestFullLibraryOnADiskThatFills has the disk lose its room between the
// two looks at it, the second of which counts a silent upload out: the new
// one is refused, and nothing gives way.
func TestFullLibraryOnADiskThatFills(t *testing.T) {
	f := setup(t)
	id, _ := f.content(t, time.Now())
	f.exec(t, `WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO library_files (room_id, name, name_key, content_id, changed_at) SELECT r.id, i || '.jpg', i || '.jpg', ?, ? FROM n, rooms r WHERE r.name = 'olivier'`,
		MaxFiles-1, id, store.FormatTime(time.Now()))
	upload := f.start(t, f.olivier, "", "photo.jpg", 5)
	f.silent(t, upload, StalledAfter+time.Minute)

	defer func(old func(string) (int64, error)) { disk.Free = old }(disk.Free)
	looks := 0
	disk.Free = func(string) (int64, error) {
		if looks++; looks == 1 {
			return disk.MinFreeSpace + mib, nil
		}
		return disk.MinFreeSpace - mib, nil
	}
	_, err := f.tryStart(f.olivier, "", "another.jpg", 5)
	refused(t, err, "disk_almost_full")
	if _, err := f.s.Received(context.Background(), f.db, upload); err != nil {
		t.Errorf("the silent upload gave way to one that was refused: %v", err)
	}
}

// TestStalledUploadGivesItsDisk checks that what a silent upload sent makes
// room for another one on a disk almost full.
func TestStalledUploadGivesItsDisk(t *testing.T) {
	f := setup(t)
	defer func(old func(string) (int64, error)) { disk.Free = old }(disk.Free)
	disk.Free = func(string) (int64, error) { return disk.MinFreeSpace + 300*mib, nil }
	upload := f.start(t, f.olivier, "", "one.mov", 300*mib)
	disk.Free = func(string) (int64, error) { return disk.MinFreeSpace + 100*mib, nil }
	if err := os.Truncate(f.where(t, upload), 200*mib); err != nil {
		t.Fatal(err)
	}
	_, err := f.tryStart(f.olivier, "", "two.mov", 300*mib)
	refused(t, err, "disk_almost_full")
	f.silent(t, upload, StalledAfter+time.Minute)
	_, err = f.tryStart(f.olivier, "", "two.mov", 300*mib+1)
	refused(t, err, "disk_almost_full")
	f.start(t, f.olivier, "", "two.mov", 300*mib)
	if n := len(f.onDisk(t)); n != 1 {
		t.Errorf("%d files on the disk, want the new one", n)
	}
}

// TestUploadsLeaveTheDiskItsSpace announces together two uploads that fit
// alone, and not both: what they send never takes the last GiB of the disk.
func TestUploadsLeaveTheDiskItsSpace(t *testing.T) {
	f := setup(t)
	defer func(old func(string) (int64, error)) { disk.Free = old }(disk.Free)
	disk.Free = func(dir string) (int64, error) {
		free := int64(disk.MinFreeSpace + 300*mib)
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			info, err := e.Info()
			if err != nil {
				return 0, err
			}
			free -= info.Size()
		}
		return free, nil
	}
	free := func() int64 { n, _ := disk.Free(f.s.dir); return n }
	uploads := []string{f.start(t, f.olivier, "", "one.mov", 200_000_000), f.start(t, f.camille, "", "two.mov", 200_000_000)}
	// Most of both arrived, which a sparse file stands for.
	for _, upload := range uploads {
		if err := os.Truncate(f.where(t, upload), 135*mib); err != nil {
			t.Fatal(err)
		}
	}
	at, part := int64(135*mib), data(8, 3*mib)
	var err error
	for err == nil && at < 190*mib {
		for _, upload := range uploads {
			var got int64
			if got, err = f.s.Receive(context.Background(), f.db, upload, at, bytes.NewReader(part)); err != nil {
				refused(t, err, "disk_almost_full")
				if got != f.sent(t, upload) {
					t.Errorf("received = %d, and the Cahut holds %d", got, f.sent(t, upload))
				}
				break
			}
		}
		at += int64(len(part))
	}
	if err == nil || free() < disk.MinFreeSpace || free() > disk.MinFreeSpace+2*PartSize {
		t.Fatalf("%d MiB free, err = %v, want the part too many refused just above 1 GiB", free()>>20, err)
	}

	// The other one goes on once there is room.
	if err := f.cancel(uploads[1]); err != nil {
		t.Fatal(err)
	}
	f.send(t, uploads[0], f.sent(t, uploads[0]), part)
}

// TestForgetDuringAnUpload runs Forget while uploads begin and send, and
// checks that it takes nothing from them.
func TestForgetDuringAnUpload(t *testing.T) {
	f := setup(t)
	done := make(chan struct{})
	forgot := make(chan struct{})
	go func() {
		defer close(forgot)
		for {
			select {
			case <-done:
				return
			default:
				if n, err := f.s.Forget(context.Background(), f.db, time.Now()); err != nil || n != 0 {
					t.Errorf("Forget = %d, %v", n, err)
				}
			}
		}
	}()
	for range 20 {
		upload := f.start(t, f.olivier, "", "photo.jpg", 5)
		f.send(t, upload, 0, []byte("photo"))
		if _, err := f.finish(FinishInput{Upload: upload}); err != nil {
			t.Error(err)
		}
	}
	close(done)
	<-forgot
	if n := len(f.onDisk(t)); n != 20 {
		t.Errorf("%d files on the disk, want 20", n)
	}
	if entries, _ := filepath.Glob(filepath.Join(f.s.dir, "*")); len(entries) > 0 && !address.ValidID(filepath.Base(entries[0])) {
		t.Errorf("a file of the library is called %s, which Forget leaves alone", entries[0])
	}
}
