package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image/gif"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"cahut.cloud/internal/address"
	"cahut.cloud/internal/operation"
	"cahut.cloud/internal/store"
)

// whole sends b, as olivier, and returns its upload, which may finish.
// first is the first image of a video, or nothing.
func (f *fixture) whole(t *testing.T, in StartInput, b, first []byte) string {
	t.Helper()
	in.Size = int64(len(b))
	args, _ := json.Marshal(in)
	out, err := f.r.Invoke(context.Background(), "start_upload", f.olivier, args)
	if err != nil {
		t.Fatal(err)
	}
	upload := out.(Started).Upload
	f.send(t, upload, 0, b)
	if first != nil {
		if err := f.s.ReceiveThumbnail(context.Background(), f.db, upload, bytes.NewReader(first)); err != nil {
			t.Fatal(err)
		}
	}
	return upload
}

// finished finishes an upload, and returns the file with its thumbnail, which
// is empty when it has none.
func (f *fixture) finished(t *testing.T, in FinishInput) (Added, []byte) {
	t.Helper()
	added, err := f.finish(in)
	if err != nil {
		t.Fatal(err)
	}
	return added, f.thumb(t, added.File.File)
}

// thumb returns the thumbnail of a file of olivier, empty when it has none.
func (f *fixture) thumb(t *testing.T, file string) []byte {
	t.Helper()
	found, err := f.found(f.olivier, file)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(f.s.path(found.UID) + thumbSuffix)
	if found.Thumbnail != (err == nil) {
		t.Errorf("%s: thumbnail = %t, and on the disk: %v", file, found.Thumbnail, err)
	}
	return b
}

// holds returns what the disk holds of a file of olivier.
func (f *fixture) holds(t *testing.T, file string) []byte {
	t.Helper()
	found, err := f.found(f.olivier, file)
	if err != nil {
		t.Fatal(err)
	}
	return f.read(t, found.UID)
}

// served returns what the console gets of a file of olivier, or of its
// thumbnail.
func (f *fixture) served(t *testing.T, file string, thumbnail bool) []byte {
	t.Helper()
	found, err := f.found(f.olivier, file)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	f.exec(t, "INSERT OR IGNORE INTO sessions (id, hash, user_id, created_at, last_used_at, expires_at) VALUES (1, x'01', ?, ?, ?, ?)",
		f.olivier.UserID, store.FormatTime(now), store.FormatTime(now), store.FormatTime(now.Add(time.Hour)))
	a := Address{Content: found.Content, Thumbnail: thumbnail, Session: 1, Expires: now.Add(time.Hour).Unix()}
	o, err := f.s.Open(context.Background(), f.db, a.Sign(f.s.key, found.Name), found.Name, now)
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	b, err := io.ReadAll(o)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// sides returns the size of a JPEG.
func sides(t *testing.T, b []byte) [2]int {
	t.Helper()
	config, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		t.Errorf("a JPEG of %d bytes: %v", len(b), err)
	}
	return [2]int{config.Width, config.Height}
}

// motion is the photo of a phone, with the video that it hides after its
// image: 64 KiB that the Cahut does not keep.
func motion() []byte {
	return append(photoJPEG(6), bytes.Repeat([]byte(place), 64<<10/len(place))...)
}

func TestFinishCleansAPhoto(t *testing.T) {
	f := setup(t)
	photo := motion()
	upload := f.whole(t, StartInput{Name: "plage.JPG"}, photo, nil)
	// What a browser says of a photo is not needed.
	added, thumb := f.finished(t, FinishInput{Upload: upload, Width: 9999, Height: 9999, Duration: 12})

	if added.Type != "image/jpeg" || added.Width != 32 || added.Height != 48 || added.Duration != 0 || added.Located || added.Warning != "" {
		t.Errorf("the photo = %+v", added.File)
	}
	kept := f.holds(t, added.File.File)
	if tells(kept) || tells(thumb) {
		t.Error("it still tells where it was taken")
	}
	if int64(len(kept)) != added.Size || len(photo)-len(kept) < 60<<10 {
		t.Errorf("the disk holds %d bytes of the %d sent, and the library says %d", len(kept), len(photo), added.Size)
	}
	if got := sides(t, kept); got != [2]int{48, 32} {
		t.Errorf("the photo is %v pixels large, before it is turned", got)
	}
	if got := sides(t, thumb); got != [2]int{32, 48} {
		t.Errorf("its thumbnail is %v pixels large", got)
	}
	// The Cahut counts what it keeps, not what was announced.
	if n := f.count(t, "SELECT size FROM library_contents"); int64(n) != added.Size {
		t.Errorf("the Cahut counts %d bytes, want %d", n, added.Size)
	}
	if n := len(f.onDisk(t)); n != 2 {
		t.Errorf("on the disk: %q, want the photo and its thumbnail", f.onDisk(t))
	}
}

func TestFinishKeepsOriginals(t *testing.T) {
	f := setup(t)
	photo := motion()
	added, thumb := f.finished(t, FinishInput{Upload: f.whole(t, StartInput{Name: "plage.jpg", Originals: true}, photo, nil)})
	if sha256.Sum256(f.holds(t, added.File.File)) != sha256.Sum256(photo) || added.Size != int64(len(photo)) {
		t.Errorf("the original of %d bytes is not kept as it was sent: %+v", len(photo), added.File)
	}
	if !added.Located || added.Width != 32 || added.Height != 48 {
		t.Errorf("the original = %+v", added.File)
	}
	if sides(t, thumb) != [2]int{32, 48} || tells(thumb) {
		t.Error("its thumbnail is not one, or tells where it was taken")
	}
}

func TestFinishOfAVideo(t *testing.T) {
	f := setup(t)
	video := walk()
	video.clips[0].codec, video.clips[0].entry = "hvc1", visual(hvcC(4))
	b := video.bytes()
	first := withSegments(jpegOf(sketch(1280, 720)), segment(0xfe, place))
	upload := f.whole(t, StartInput{Name: "marche.mp4"}, b, first)
	added, thumb := f.finished(t, FinishInput{Upload: upload, Width: 1920, Height: 1080, Duration: 12.3456})
	if added.Type != "video/mp4" || added.Width != 1920 || added.Height != 1080 || added.Duration != 12.346 || added.Warning != "hevc" || added.Located {
		t.Errorf("the video = %+v", added.File)
	}
	if kept := f.holds(t, added.File.File); tells(kept) || len(kept) != len(b) || added.Size != int64(len(b)) {
		t.Errorf("%d bytes are kept of %d, which tell the place: %t", len(kept), len(b), tells(kept))
	}
	if sides(t, thumb) != [2]int{640, 360} || tells(thumb) {
		t.Error("its thumbnail is not its first image, written again")
	}
	if !bytes.Equal(f.served(t, added.File.File, true), thumb) { // though it weighs more than the video
		t.Error("its thumbnail is not served whole")
	}
	if n := len(f.onDisk(t)); n != 2 {
		t.Errorf("on the disk: %q, want the video and its thumbnail", f.onDisk(t))
	}
}

// TestFirstImageOfAVideoOnly sends a first image that says nothing, and one
// for a file that is not a video.
func TestFirstImageOfAVideoOnly(t *testing.T) {
	f := setup(t)
	for name, first := range map[string][]byte{
		"clip.mov":   []byte("no image"),
		"tarifs.pdf": jpegOf(sketch(64, 48)),
	} {
		added, thumb := f.finished(t, FinishInput{Upload: f.whole(t, StartInput{Name: name}, []byte("bytes"), first)})
		if thumb != nil {
			t.Errorf("%s = %+v, with a thumbnail of %d bytes", name, added.File, len(thumb))
		}
	}
	if n := len(f.onDisk(t)); n != 2 {
		t.Errorf("on the disk: %q, want the two files alone", f.onDisk(t))
	}
}

// TestTypeOfTheBytes checks that a file is what its bytes say, and what its
// name says when they say nothing.
func TestTypeOfTheBytes(t *testing.T) {
	f := setup(t)
	movie := func(brand string) []byte {
		b := walk().bytes()
		copy(b[8:12], brand)
		return b
	}
	noBrand := append(atom("wide"), walk().bytes()[24:]...)
	voice := walk()
	voice.clips = voice.clips[1:2]
	var loop bytes.Buffer
	if err := gif.Encode(&loop, sketch(48, 32), nil); err != nil {
		t.Fatal(err)
	}
	for i, tt := range []struct {
		name string
		b    []byte
		want string
	}{
		{"photo.png", photoJPEG(1), "image/jpeg"},
		{"photo", photoJPEG(1), "image/jpeg"},
		{"photo.jpg", photoPNG(1), "image/png"},
		{"page.html", photoWebP(t, 1), "image/webp"},
		{"loop.mp4", loop.Bytes(), "image/gif"},
		{"IMG_1.JPG", atom("ftyp", "heic", 0, "mif1heic"), "image/heic"},
		{"clip.mov", movie("mp42"), "video/mp4"},
		{"clip.mp4", movie("qt  "), "video/quicktime"},
		{"clip", noBrand, "video/quicktime"},
		{"clip.mp4", movie("3gp4"), "video/3gpp"},
		{"voice.m4a", voice.bytes(), "audio/mp4"},
		{"voice.m4a", bytes.Replace(voice.bytes(), []byte("mp42"), []byte("M4A "), 1), "audio/mp4"},
		{"clip.m4a", movie("M4A "), "video/mp4"},
		{"clip.webm", []byte("\x1a\x45\xdf\xa3 a video that Cahut does not read"), "video/webm"},
		{"photo.jpg", []byte("a text"), "image/jpeg"},
		{"notes.txt", []byte("a text"), "text/plain; charset=utf-8"},
	} {
		added, _ := f.finished(t, FinishInput{Upload: f.whole(t, StartInput{Name: tt.name}, tt.b, nil)})
		if added.Type != tt.want {
			t.Errorf("%d: %s is a %s, want %s", i, tt.name, added.Type, tt.want)
		}
	}
}

// TestFinishSaysWhatItDidNotSearch checks that Cahut says of a file that it
// may tell where it was taken when it did not look at all of it.
func TestFinishSaysWhatItDidNotSearch(t *testing.T) {
	f := setup(t)
	for _, tt := range []struct {
		name          string
		b             []byte
		located, told bool // the last one is whether a place is left
	}{
		{"h264.mp4", spoken(false), false, false},
		{"jpeg.mov", inJPEG(), false, false},
		{"old.mp4", coded("mp4v", "a picture").bytes(), true, false},
		{"new.mp4", coded("av01", "a picture at "+place).bytes(), true, true},
		{"loop.gif", loopGIF(t, extension(0xfe, place), xmpOfGIF()), false, false},
		{"cut.gif", loopGIF(t, extension(0xfe, place))[:200], true, true},
		{"clip.ogv", []byte("no format that Cahut knows, " + place), true, true},
		{"drone.mp4", []byte("no format that Cahut knows, " + place), true, true},
		{"plage.jpg", []byte("no format that Cahut knows, " + place), true, true},
		{"plan.svg", []byte("<svg><!-- " + place + " --></svg>"), false, true},
		{"notes.txt", []byte("at " + place), false, true},
	} {
		added, _ := f.finished(t, FinishInput{Upload: f.whole(t, StartInput{Name: tt.name}, tt.b, nil)})
		if added.Located != tt.located {
			t.Errorf("%s: located is %t, want %t", tt.name, added.Located, tt.located)
		}
		if got := f.holds(t, added.File.File); tells(got) != tt.told {
			t.Errorf("%s: a place is left: %t, want %t", tt.name, !tt.told, tt.told)
		}
	}
}

// refusing is finish_upload, refused at the end of its transaction, as when
// the Cahut has no place for the file.
func (f *fixture) refusing(upload string) error {
	_, err := operation.Do(context.Background(), f.r, &operation.Op[FinishInput, Added]{
		Name: "finish_upload", Visitors: true, Secret: "the upload", Prepare: f.s.prepareFinish,
		Run: func(ctx context.Context, c *operation.Call, in FinishInput) (Added, error) {
			if _, err := f.s.finish(ctx, c, in); err != nil {
				return Added{}, err
			}
			return Added{}, errLibraryFull
		},
	}, holder, FinishInput{Upload: upload})
	return err
}

// TestFinishRefusedThenAgain checks that an upload whose end is refused
// stays under way with every byte that it announced, and ends when it is
// asked again.
func TestFinishRefusedThenAgain(t *testing.T) {
	f := setup(t)
	photo := motion()
	video := walk().bytes()
	for name, tt := range map[string]struct{ b, first []byte }{
		"plage.jpg":  {photo, nil},
		"marche.mp4": {video, jpegOf(sketch(64, 48))},
	} {
		upload := f.whole(t, StartInput{Name: name}, tt.b, tt.first)
		for range 2 {
			refused(t, f.refusing(upload), "library_full")
			if n := f.sent(t, upload); n != int64(len(tt.b)) {
				t.Fatalf("%s: once refused, the upload holds %d bytes, want %d", name, n, len(tt.b))
			}
			if n := f.count(t, "SELECT c.size FROM library_contents c JOIN library_uploads u ON u.content_id = c.id"); n != len(tt.b) {
				t.Errorf("%s: once refused, the upload counts %d bytes, want %d", name, n, len(tt.b))
			}
		}
		added, thumb := f.finished(t, FinishInput{Upload: upload})
		if kept := f.holds(t, added.File.File); tells(kept) || int64(len(kept)) != added.Size || added.Located {
			t.Errorf("%s = %+v, and %d bytes on the disk", name, added.File, len(kept))
		}
		if thumb == nil {
			t.Errorf("%s has no thumbnail", name)
		}
	}
	if n := len(f.onDisk(t)); n != 4 {
		t.Errorf("on the disk: %q, want two files and their thumbnails", f.onDisk(t))
	}
}

// TestFinishTogether finishes one upload several times at once, as a phone
// that asks again before it is answered: each gives the same file, whole.
func TestFinishTogether(t *testing.T) {
	f := setup(t)
	photo := motion()
	for i := range 5 {
		upload := f.whole(t, StartInput{Name: fmt.Sprintf("plage-%d.jpg", i)}, photo, nil)
		var wg sync.WaitGroup
		answers := make([]Added, 6)
		for j := range answers {
			wg.Go(func() {
				var err error
				if answers[j], err = f.finish(FinishInput{Upload: upload}); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		for _, a := range answers {
			if a.File.File != answers[0].File.File || a.Size != answers[0].Size {
				t.Errorf("two ends of an upload give %+v and %+v", a.File, answers[0].File)
			}
		}
		kept, thumb := f.holds(t, answers[0].File.File), f.thumb(t, answers[0].File.File)
		if int64(len(kept)) != answers[0].Size || tells(kept) || sides(t, thumb) != [2]int{32, 48} {
			t.Errorf("%d bytes are kept, want %d", len(kept), answers[0].Size)
		}
	}
	if n := len(f.onDisk(t)); n != 10 {
		t.Errorf("on the disk: %q, want five photos and their thumbnails", f.onDisk(t))
	}
}

// TestCutWaitsForTheOtherEnd commits an end of an upload while another one
// still reads its file, and waits for the decoder. The first does not wait
// for it, and the file is cut once the other is done with it, even when its
// phone leaves.
func TestCutWaitsForTheOtherEnd(t *testing.T) {
	t.Run("which ends", func(t *testing.T) { cutAfterTheOther(t, false) })
	t.Run("which leaves", func(t *testing.T) { cutAfterTheOther(t, true) })
}

func cutAfterTheOther(t *testing.T, leaves bool) {
	f := setup(t)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	photo := motion()
	upload := f.whole(t, StartInput{Name: "plage.jpg"}, photo, nil)
	path := f.where(t, upload)
	examined, goOn := make(chan struct{}), make(chan struct{})
	first, second := make(chan Added, 1), make(chan Added, 1)
	go func() {
		added, err := operation.Do(context.Background(), f.r, &operation.Op[FinishInput, Added]{
			Name: "finish_upload", Visitors: true, Secret: "the upload", Prepare: f.s.prepareFinish,
			Run: func(ctx context.Context, c *operation.Call, in FinishInput) (Added, error) {
				close(examined)
				<-goOn
				return f.s.finish(ctx, c, in)
			},
		}, holder, FinishInput{Upload: upload})
		if err != nil {
			t.Error(err)
		}
		first <- added
	}()
	<-examined
	free := busy(t)
	go func() {
		args, _ := json.Marshal(FinishInput{Upload: upload})
		out, err := f.r.Invoke(ctx, "finish_upload", holder, args)
		if leaves != errors.Is(err, context.Canceled) || !leaves && err != nil {
			t.Errorf("the other end gives %v", err)
		}
		added, _ := out.(Added)
		second <- added
	}()
	f.waits(t, 1)
	began := time.Now()
	close(goOn)
	a := <-first
	if d := time.Since(began); d > 2*time.Second {
		t.Errorf("the first end is answered after %v", d)
	}
	if info, err := os.Stat(path); err != nil || info.Size() != int64(len(photo)) {
		t.Errorf("under the other end, the file = %v, %v, want its %d bytes", info, err, len(photo))
	}
	if leaves {
		leave()
	} else {
		free()
	}
	if b := <-second; !leaves && (a.File.File != b.File.File || a.Size != b.Size) {
		t.Errorf("the two ends give %+v and %+v", a.File, b.File)
	}
	if kept := f.holds(t, a.File.File); int64(len(kept)) != a.Size || len(kept) >= len(photo) || f.thumb(t, a.File.File) == nil {
		t.Errorf("%d bytes are kept, want %d", len(kept), a.Size)
	}
}

// TestTwentyPhotosTogether finishes twenty photos at once, as a phone that
// sends an album.
func TestTwentyPhotosTogether(t *testing.T) {
	f := setup(t)
	photo := withSegments(jpegOf(sketch(800, 600)), segment(0xe1, "http://ns.adobe.com/xap/1.0/\x00"+xmp))
	uploads := make([]string, 20)
	for i := range uploads {
		uploads[i] = f.whole(t, StartInput{Name: "IMG.jpg"}, photo, nil)
	}
	var wg sync.WaitGroup
	for _, upload := range uploads {
		wg.Go(func() {
			if _, err := f.finish(FinishInput{Upload: upload}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	list, err := invoke[List](f, f.olivier, "list_files", ListInput{})
	if err != nil || len(list.Files) != 20 {
		t.Fatalf("list_files = %d files, %v", len(list.Files), err)
	}
	for _, file := range list.Files {
		if file.Width != 800 || file.Height != 600 || file.Located || sides(t, f.thumb(t, file.File)) != [2]int{640, 480} || tells(f.holds(t, file.File)) {
			t.Errorf("a photo = %+v", file)
		}
	}
	if n := len(f.onDisk(t)); n != 40 {
		t.Errorf("%d files on the disk, want twenty photos and their thumbnails", n)
	}
}

// busy has the decoder read another image, until the test calls free.
func busy(t *testing.T) (free func()) {
	decoding <- struct{}{}
	free = sync.OnceFunc(func() { <-decoding })
	t.Cleanup(free)
	return free
}

// waits waits until n calls of finish_upload hold their upload, and gives
// them the time to come to the decoder.
func (f *fixture) waits(t *testing.T, n int) {
	t.Helper()
	held := func() int {
		f.s.writers.mu.Lock()
		defer f.s.writers.mu.Unlock()
		return len(f.s.writers.writes)
	}
	for deadline := time.Now().Add(10 * time.Second); held() != n; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d uploads have a writer, want %d", held(), n)
		}
	}
	time.Sleep(50 * time.Millisecond)
}

// TestFinishesWaitForTheDecoder checks that the ends of uploads that wait
// for the one decoder leave the database to the rest of the Cahut, and that
// one whose phone leaves may be asked again.
func TestFinishesWaitForTheDecoder(t *testing.T) {
	f := setup(t)
	photo := motion()
	uploads := make([]string, 12) // more than there are connections
	for i := range uploads {
		uploads[i] = f.whole(t, StartInput{Name: fmt.Sprintf("plage-%02d.jpg", i)}, photo, nil)
	}
	free := busy(t)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	var wg sync.WaitGroup
	for i, upload := range uploads {
		ctx := ctx
		if i%2 == 1 {
			ctx = context.Background()
		}
		wg.Go(func() {
			args, _ := json.Marshal(FinishInput{Upload: upload})
			_, err := f.r.Invoke(ctx, "finish_upload", holder, args)
			if i%2 == 0 && !errors.Is(err, context.Canceled) || i%2 == 1 && err != nil {
				t.Errorf("finish_upload %d = %v", i, err)
			}
		})
	}
	f.waits(t, len(uploads))

	began := time.Now()
	f.start(t, f.camille, "", "other.jpg", 5)
	if n := f.sent(t, uploads[0]); n != int64(len(photo)) {
		t.Errorf("an upload that ends holds %d bytes, want %d", n, len(photo))
	}
	if d := time.Since(began); d > 2*time.Second {
		t.Errorf("the rest of the Cahut waited for %v", d)
	}
	leave()
	f.waits(t, len(uploads)/2)
	free()
	wg.Wait()

	for i, upload := range uploads {
		if added, thumb := f.finished(t, FinishInput{Upload: upload}); thumb == nil || added.Located || added.Width != 32 {
			t.Errorf("photo %d = %+v, with a thumbnail of %d bytes", i, added.File, len(thumb))
		}
	}
}

// TestUploadGoesDuringItsEnd cancels an upload whose end waits for the
// decoder: nothing of it stays.
func TestUploadGoesDuringItsEnd(t *testing.T) {
	f := setup(t)
	upload := f.whole(t, StartInput{Name: "plage.jpg"}, motion(), nil)
	free := busy(t)
	ended := make(chan error, 1)
	go func() {
		_, err := f.finish(FinishInput{Upload: upload})
		ended <- err
	}()
	f.waits(t, 1)
	err := f.cancel(upload)
	free()
	if err != nil {
		t.Fatal(err)
	}
	refused(t, <-ended, "upload_ended")
	if left := f.onDisk(t); len(left) != 0 {
		t.Errorf("left on the disk: %q", left)
	}
}

// TestUploadGoesUnderItsThumbnail cancels an upload just as its end writes
// its thumbnail: the end says that the upload is over, and nothing stays.
func TestUploadGoesUnderItsThumbnail(t *testing.T) {
	f := setup(t)
	for range 20 {
		upload := f.whole(t, StartInput{Name: "plage.jpg"}, motion(), nil)
		path := f.where(t, upload)
		ended := make(chan error, 1)
		go func() {
			_, err := f.finish(FinishInput{Upload: upload})
			ended <- err
		}()
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
			if _, err := os.Stat(path + newSuffix); err == nil {
				break
			}
		}
		canceled := f.cancel(upload)
		err := <-ended
		if canceled != nil { // it came after the end
			refused(t, canceled, "upload_ended")
			if err != nil {
				t.Errorf("finish_upload = %v", err)
			}
			continue
		}
		refused(t, err, "upload_ended")
		if left, _ := filepath.Glob(path + "*"); len(left) != 0 {
			t.Errorf("left on the disk: %q", left)
		}
	}
}

// TestThumbnailThatCannotBeWritten checks that an upload whose thumbnail the
// disk refuses stays under way, and ends when it is asked again.
func TestThumbnailThatCannotBeWritten(t *testing.T) {
	f := setup(t)
	upload := f.whole(t, StartInput{Name: "plage.jpg"}, motion(), nil)
	inTheWay := f.where(t, upload) + newSuffix
	if err := os.Mkdir(inTheWay, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := f.finish(FinishInput{Upload: upload}); err == nil {
		t.Error("finish_upload says nothing of a thumbnail that it could not write")
	}
	if err := os.Remove(inTheWay); err != nil {
		t.Fatal(err)
	}
	if added, thumb := f.finished(t, FinishInput{Upload: upload}); thumb == nil {
		t.Errorf("the photo = %+v, without a thumbnail", added.File)
	}
}

// TestServerStopsBeforeTheCut leaves on the disk what a server that stops
// between the end of an upload and what follows it leaves: a file longer
// than what the library says, and the first image of a video. Neither is
// served, and Forget takes them away.
func TestServerStopsBeforeTheCut(t *testing.T) {
	f := setup(t)
	added, thumb := f.finished(t, FinishInput{Upload: f.whole(t, StartInput{Name: "plage.jpg"}, motion(), nil)})
	found, err := f.found(f.olivier, added.File.File)
	if err != nil {
		t.Fatal(err)
	}
	photo, path := f.read(t, found.UID), f.s.path(found.UID)
	leave := func(at time.Time) {
		for suffix, b := range map[string][]byte{"": append(slices.Clone(photo), place...), firstSuffix: []byte("jpeg")} {
			if err := errors.Join(os.WriteFile(path+suffix, b, 0o600), os.Chtimes(path+suffix, at, at)); err != nil {
				t.Fatal(err)
			}
		}
	}
	now := time.Now()
	leave(now)

	if !bytes.Equal(f.served(t, added.File.File, false), photo) {
		t.Error("what lies after the file is served with it")
	}
	if !bytes.Equal(f.served(t, added.File.File, true), thumb) {
		t.Error("the thumbnail is not the one that was made")
	}

	// An upload under way keeps its first image, whatever its age.
	other := f.whole(t, StartInput{Name: "clip.mov"}, []byte("bytes"), []byte("jpeg"))
	old := now.Add(-25 * time.Hour)
	for _, suffix := range []string{"", firstSuffix} {
		if err := os.Chtimes(f.where(t, other)+suffix, old, old); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		age  time.Duration
		left int // files on the disk
		size int
	}{{0, 5, len(photo) + len(place)}, {25 * time.Hour, 4, len(photo)}} {
		leave(now.Add(-tt.age))
		if n, err := f.s.Forget(context.Background(), f.db, now); err != nil || n != 0 {
			t.Errorf("Forget = %d, %v", n, err)
		}
		if got := f.onDisk(t); len(got) != tt.left || len(f.read(t, found.UID)) != tt.size {
			t.Errorf("after %v, on the disk: %q, and %d bytes of the photo, want %d", tt.age, got, len(f.read(t, found.UID)), tt.size)
		}
	}
	if !bytes.Equal(f.read(t, found.UID), photo) || !bytes.Equal(f.thumb(t, added.File.File), thumb) {
		t.Error("the photo and its thumbnail are not as they were")
	}
}

// TestPowerCutTakesBackTheEnd puts the database back to what it said before
// the end of an upload, whose file was cut: its sender goes on from there,
// and gets the same photo.
func TestPowerCutTakesBackTheEnd(t *testing.T) {
	f := setup(t)
	sent := motion()
	upload := f.whole(t, StartInput{Name: "plage.jpg"}, sent, nil)
	added, _ := f.finished(t, FinishInput{Upload: upload})
	photo := f.holds(t, added.File.File)

	f.exec(t, "UPDATE library_uploads SET content_id = (SELECT id FROM library_contents), file_id = NULL")
	f.exec(t, "DELETE FROM library_files")
	f.exec(t, "UPDATE library_contents SET size = ?, thumbnail = 0, width = NULL, height = NULL", len(sent))

	received := f.sent(t, upload)
	if received != int64(len(photo)) {
		t.Fatalf("the upload holds %d bytes, want %d", received, len(photo))
	}
	if _, err := f.finish(FinishInput{Upload: upload}); err == nil || !strings.Contains(err.Error(), "send the rest") {
		t.Errorf("finish_upload = %v", err)
	}
	f.send(t, upload, received, sent[received:])
	again, thumb := f.finished(t, FinishInput{Upload: upload})
	if again.Size != added.Size || !bytes.Equal(f.holds(t, again.File.File), photo) || thumb == nil {
		t.Errorf("sent again, the photo = %+v, want %+v", again.File, added.File)
	}
}

// TestForgetTakesTheThumbnail checks that nothing stays of an upload that
// was refused, once a day has passed.
func TestForgetTakesTheThumbnail(t *testing.T) {
	f := setup(t)
	upload := f.whole(t, StartInput{Name: "marche.mp4"}, walk().bytes(), jpegOf(sketch(64, 48)))
	refused(t, f.refusing(upload), "library_full")
	if n := len(f.onDisk(t)); n != 3 {
		t.Errorf("on the disk: %q, want the video, its first image and its thumbnail", f.onDisk(t))
	}
	if n, err := f.s.Forget(context.Background(), f.db, time.Now().Add(UploadTTL+time.Minute)); err != nil || n != 1 {
		t.Errorf("Forget = %d, %v", n, err)
	}
	if left := f.onDisk(t); len(left) != 0 {
		t.Errorf("left on the disk: %q", left)
	}
}

// TestReplaceByAPhoto replaces a file by a photo that weighs less once it
// is clean, and has a thumbnail of its own.
func TestReplaceByAPhoto(t *testing.T) {
	f := setup(t)
	added, _ := f.finished(t, FinishInput{Upload: f.whole(t, StartInput{Name: "equipe.png"}, photoPNG(1), nil)})
	again, thumb := f.finished(t, FinishInput{Upload: f.whole(t, StartInput{Name: "new.jpg", Replace: added.File.File}, motion(), nil)})
	if again.File.File != added.File.File || again.Type != "image/jpeg" || again.Width != 32 || thumb == nil {
		t.Errorf("the file replaced = %+v", again.File)
	}
	if kept := f.holds(t, again.File.File); int64(len(kept)) != again.Size || tells(kept) {
		t.Errorf("%d bytes are kept, want %d", len(kept), again.Size)
	}
	names := f.onDisk(t)
	if len(names) != 2 || !address.ValidID(names[0]) {
		t.Errorf("on the disk: %q, want the new photo and its thumbnail", names)
	}
	var detail string
	err := f.db.Read.QueryRowContext(context.Background(), "SELECT detail FROM logbook WHERE operation = 'finish_upload' ORDER BY id DESC").Scan(&detail)
	if want := inPlace(again.Size, added.Size); err != nil || detail != want {
		t.Errorf("the Logbook says %q, %v, want %q", detail, err, want)
	}
}
