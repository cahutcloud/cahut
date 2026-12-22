package library

import (
	"bytes"
	"encoding/binary"
	"image"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
)

// decoded returns the image that b holds, for a test to compare.
func decoded(t testing.TB, b []byte) image.Image {
	t.Helper()
	k, err := kindOf(newSource(memory(b), int64(len(b)), bufferSize))
	if err != nil {
		t.Fatal(err)
	}
	img, err := decode(k, bytes.NewReader(b))
	if err != nil {
		t.Fatalf("the image does not decode: %v", err)
	}
	return img
}

func samePixels(a, b image.Image) bool {
	if a.Bounds() != b.Bounds() {
		return false
	}
	for y := a.Bounds().Min.Y; y < a.Bounds().Max.Y; y++ {
		for x := a.Bounds().Min.X; x < a.Bounds().Max.X; x++ {
			if a.At(x, y) != b.At(x, y) {
				return false
			}
		}
	}
	return true
}

// stripped strips the file b on the disk, checks what holds for every file
// that Cahut cleans, and returns what is left.
func stripped(t *testing.T, b []byte) []byte {
	t.Helper()
	if !tells(b) {
		t.Fatal("the file of the test tells no place")
	}
	f := onDisk(t, b)
	if m := read(t.Context(), f, int64(len(b))); !m.Located {
		t.Error("Cahut does not say that the file tells where it was taken")
	}
	left, err := StripLocation(f, int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	after := held(t, f)
	if len(after) != len(b) {
		t.Errorf("the file has %d bytes, want the %d that its upload announced, until the call succeeds", len(after), len(b))
	}
	for _, p := range traces() {
		if i := bytes.Index(after, p); i >= 0 {
			t.Errorf("%q is still at byte %d", p, i)
		}
	}
	if m := read(t.Context(), f, left); m.Located {
		t.Error("Cahut says that a file that it cleaned may tell where it was taken")
	}
	// The end of an upload that is refused may be asked again.
	again, err := StripLocation(f, int64(len(b)))
	if err != nil || again != left || !bytes.Equal(held(t, f), after) {
		t.Errorf("a second cleaning gives %d bytes and %v, want %d, and the same file", again, err, left)
	}
	return after[:left]
}

func TestStripLocation(t *testing.T) {
	photos := []struct {
		name string
		b    []byte
		keep []string
	}{
		{"JPEG", photoJPEG(6), []string{"JFIF", "ICC_PROFILE\x00\x01\x01the colors"}},
		{"PNG", photoPNG(6), []string{string(chunk("sRGB", "\x00")), string(chunk("tIME", "\x07\xef\x02\x03\x04\x05\x06"))}},
		{"WebP", photoWebP(t, 6), []string{
			string(part("ICCP", "the colors")),
			string(part("VP8X", "\x28\x00\x00\x00\x2f\x00\x00\x1f\x00\x00")), // which says that it has no XMP any more
		}},
	}
	for _, p := range photos {
		t.Run(p.name, func(t *testing.T) {
			after := stripped(t, p.b)
			if len(after) != len(p.b) {
				t.Errorf("%d bytes are left of %d, and nothing followed the image", len(after), len(p.b))
			}
			if !samePixels(decoded(t, p.b), decoded(t, after)) {
				t.Error("the image is not the same")
			}
			for _, k := range append(p.keep, taken, written, "+01:00", "Nulle Cam 7", "Nulle 50 mm", "Nobody 2031") {
				if !bytes.Contains(after, []byte(k)) {
					t.Errorf("%q is gone", k)
				}
			}
			for _, k := range []string{"notes of the maker", "a thumbnail", "GPS", "Photoshop", "xmp", "c2pa"} {
				if bytes.Contains(after, []byte(k)) {
					t.Errorf("%q is still there", k)
				}
			}
			m := read(t.Context(), onDisk(t, after), int64(len(after)))
			if m.Width != 32 || m.Height != 48 {
				t.Errorf("the photo is shown at %d × %d, want 32 × 48: its orientation is lost", m.Width, m.Height)
			}
		})
	}

	t.Run("a WebP that moves", func(t *testing.T) {
		b := loopWebP(t)
		after := stripped(t, b)
		if n := bytes.Count(after, readTestdata(t, "photo.webp")[12:]); n != 2 || len(after) != len(b) {
			t.Errorf("%d of its two images are left, in %d bytes of %d", n, len(after), len(b))
		}
	})

	videos := []struct {
		name string
		b    []byte
	}{
		{"MP4", walk().bytes()},
		{"MP4 with addresses of 8 bytes", func() []byte { f := walk(); f.wide = true; return f.bytes() }()},
		{"MOV without a brand", walk().bytes()[24:]},
		{"MP4 of AVFoundation", readTestdata(t, "phone.mp4")},
		{"MOV of AVFoundation", readTestdata(t, "phone.mov")},
	}
	videos[2].b = movedBy(t, videos[2].b, -24)
	for _, v := range videos {
		t.Run(v.name, func(t *testing.T) {
			b := v.b
			if strings.HasPrefix(v.name, "MP4 of") {
				// Its writer spells the place in numbers, in loci.
				b = append(slices.Clone(b), atom("udta", place)...)
			}
			before := playable(t, b)
			after := stripped(t, b)
			if len(after) != len(b) {
				t.Errorf("%d bytes are left of %d", len(after), len(b))
			}
			if got := playable(t, after); !slices.Equal(got, before) {
				t.Errorf("the tracks that stay have %q, want %q", got, before)
			}
			for _, name := range []string{"udta", "loci", "\xa9xyz", "meta", "uuid", "gps ", "mebx", "gpmd", "tx3g", "chap", "cdsc"} {
				if bytes.Contains(after, []byte(name)) {
					t.Errorf("%q is still there", name)
				}
			}
			at, was := bytes.Index(after, []byte("mvhd")), bytes.Index(b, []byte("mvhd"))
			if at != was || !bytes.Equal(after[at:at+104], b[was:was+104]) {
				t.Error("the header of the video, with its date, has changed")
			}
		})
	}
}

// movedBy returns the video b with the addresses of its samples moved.
func movedBy(t *testing.T, b []byte, by int) []byte {
	t.Helper()
	b = slices.Clone(b)
	for at := 0; ; {
		i := bytes.Index(b[at:], []byte("stco\x00\x00\x00\x00"))
		if i < 0 {
			return b
		}
		at += i + 8
		n := int(binary.BigEndian.Uint32(b[at:]))
		for j := range n {
			e := b[at+4+4*j:]
			binary.BigEndian.PutUint32(e, u32(int(binary.BigEndian.Uint32(e))+by))
		}
	}
}

// playable returns the samples of the tracks of picture, sound and timecode
// of b, in chunks, after the name of each.
func playable(t testing.TB, b []byte) []string {
	t.Helper()
	src := newSource(memory(b), int64(len(b)), bufferSize)
	m, err := readMovie(src)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range m.tracks {
		if !c.kept() {
			continue
		}
		out = append(out, c.handler)
		s, err := c.samples(src)
		if err != nil {
			t.Fatal(err)
		}
		for {
			if err := s.next(); err != nil {
				t.Fatal(err)
			}
			if s.over {
				break
			}
			out = append(out, string(b[s.at:s.end]))
		}
	}
	return out
}

func TestStripTimedMetadata(t *testing.T) {
	f := walk()
	b := f.bytes()
	after := stripped(t, b)
	// The tables of the test say where each track has its samples.
	for _, c := range f.clips {
		kept := c.handler == "vide" || c.handler == "soun" || c.handler == "tmcd"
		for _, samples := range c.chunks {
			run := []byte(strings.Join(samples, ""))
			if len(run) == 0 {
				continue
			}
			at := bytes.Index(b, run)
			for i := 0; i < bytes.Count(b, run); i++ {
				got := after[at : at+len(run)]
				if kept && !bytes.Equal(got, run) {
					t.Errorf("a sample of %s became %q, want %q", c.codec, got, run)
				}
				if !kept && !bytes.Equal(got, make([]byte, len(run))) {
					t.Errorf("a sample of %s is still %q, want zeros", c.codec, got)
				}
				at += len(run) + bytes.Index(b[at+len(run):], run)
			}
		}
	}
	if n := bytes.Count(after, []byte("trak")); n != 3 {
		t.Errorf("%d tracks are left, want 3: picture, sound and timecode", n)
	}
	if !bytes.Contains(after, atom("tmcd", 3)) {
		t.Error("the picture does not name its timecode any more")
	}
}

// Some dashboard cameras write the place between the samples, where no
// track names it, and its addresses in a box of their own.
func TestStripBetweenSamples(t *testing.T) {
	f := walk()
	f.between = "freeGPS " + place
	after := stripped(t, f.bytes())
	want := []string{"vide"}
	for _, c := range pictures {
		want = append(want, strings.Join(c, ""))
	}
	if got := playable(t, after)[:4]; !slices.Equal(got, want) {
		t.Errorf("the picture is %q, want %q", got, want)
	}
}

// A MOV may say that each sample of a sound that is not compressed takes one
// byte, whatever its description says.
func TestSoundThatIsNotCompressed(t *testing.T) {
	stereo := string(make([]byte, 8)) + "\x00\x02\x00\x10" + string(make([]byte, 8)) // 2 channels of 16 bits
	moments := [][]string{{"abcd", "efgh", "ijkl"}, {"mnop"}}
	for _, tc := range []struct {
		name, codec, entry string
		size               int
		ok                 bool
	}{
		{"one byte said", "sowt", stereo, 1, true},
		{"its size said", "sowt", stereo, 4, true},
		{"another size said", "sowt", stereo, 3, false},
		{"by a codec that Cahut does not know", "ima4", stereo, 1, false},
	} {
		f := walk()
		f.clips[1] = clip{id: 2, handler: "soun", codec: tc.codec, chunks: moments, size: tc.size, entry: tc.entry}
		b := f.bytes()
		if tc.ok {
			if after := stripped(t, b); !bytes.Contains(after, []byte("abcdefghijkl")) || !bytes.Contains(after, []byte("mnop")) {
				t.Errorf("%s: the sound is damaged", tc.name)
			}
			continue
		}
		untouched(t, tc.name, b)
	}
}

// untouched checks that Cahut leaves b as it is, and says that it may tell
// where it was taken.
func untouched(t *testing.T, name string, b []byte) {
	t.Helper()
	f := onDisk(t, b)
	left, err := StripLocation(f, int64(len(b)))
	if err != nil || left != int64(len(b)) {
		t.Errorf("%s: StripLocation gives %d and %v, want %d", name, left, err, len(b))
	}
	if !bytes.Equal(held(t, f), b) {
		t.Errorf("%s: the file has changed", name)
	}
	if m := read(t.Context(), f, int64(len(b))); !m.Located {
		t.Errorf("%s: Cahut does not say that it may tell where it was taken", name)
	}
}

// cutBox returns the video b with its first box of a name cut to size bytes,
// and a box that fills after it: what the cut one said there is in another
// box now.
func cutBox(t *testing.T, b []byte, name string, size int) []byte {
	t.Helper()
	b = slices.Clone(b)
	at := bytes.Index(b, []byte(name)) - 4
	if at < 0 {
		t.Fatalf("no %s in the video of the test", name)
	}
	rest := int(binary.BigEndian.Uint32(b[at:])) - size
	binary.BigEndian.PutUint32(b[at:], u32(size))
	copy(b[at+size:], atom("none", make([]byte, rest-8)))
	return b
}

func TestLocated(t *testing.T) {
	// changed returns b with the first old replaced.
	changed := func(b []byte, old, by string) []byte {
		if !bytes.Contains(b, []byte(old)) {
			t.Fatalf("no %q in the file of the test", old)
		}
		return bytes.Replace(b, []byte(old), []byte(by), 1)
	}
	photo, video := photoJPEG(1), walk().bytes()
	audio := walk()
	audio.clips = []clip{audio.clips[1], audio.clips[4]} // with its words

	for name, b := range map[string][]byte{
		"a HEIC":                                      slices.Concat(atom("ftyp", "heic", 0, "mif1heic"), atom("meta", place)),
		"an AVIF":                                     slices.Concat(atom("ftyp", "avif", 0, "mif1avif"), atom("meta", place)),
		"a CR3":                                       slices.Concat(atom("ftyp", "crx ", 1, "crx isom"), atom("moov", place)),
		"a TIFF":                                      exif(binary.LittleEndian, 1),
		"a DNG":                                       exif(binary.BigEndian, 1),
		"a WebM":                                      []byte("\x1a\x45\xdf\xa3 " + place),
		"an AVI":                                      []byte("RIFF\x40\x00\x00\x00AVI LIST" + place),
		"a JPEG cut short":                            photo[:len(photo)-20],
		"a JPEG cut in its EXIF":                      photo[:100],
		"a JPEG of three bytes":                       photo[:3],
		"a JPEG whose EXIF is not one":                changed(photo, "MM\x00*", "MM\x00!"),
		"a JPEG whose EXIF points outside":            changed(photo, "MM\x00*\x00\x00\x00\x08", "MM\x00*\x00\xff\x00\x08"),
		"a JPEG with a marker of no format":           changed(photo, "\xff\xfe", "\xff\x4f"),
		"a PNG cut short":                             photoPNG(1)[:300],
		"a PNG whose chunk is too long":               changed(photoPNG(1), "caBX", "ca\x00X"),
		"a WebP cut short":                            photoWebP(t, 1)[:300],
		"a WebP whose header is empty":                riff(part("VP8X", ""), part("\x04\x04\x04\x04", place), readTestdata(t, "photo.webp")[12:]),
		"a WebP without an image":                     riff(part("EXIF", "none")),
		"a video in fragments":                        append(slices.Clone(video), atom("moof", place)...),
		"a video that announces fragments":            changed(video, "gps ", "mvex"),
		"a video cut short":                           video[:len(video)-30],
		"a video cut in its samples":                  video[:100],
		"a video whose boxes overlap":                 changed(video, "\x00\x00\x00\x6cmvhd", "\x00\x00\x10\x6cmvhd"),
		"a video with an empty box":                   changed(video, "\x00\x00\x00\x6cmvhd", "\x00\x00\x00\x07mvhd"),
		"a video with samples elsewhere":              movedBy(t, video, 1<<20),
		"a video with samples in a header":            movedBy(t, video, -20),
		"a video in another file":                     changed(video, "url \x00\x00\x00\x01", "url \x00\x00\x00\x00"),
		"an encrypted video":                          changed(video, "avc1", "encv"),
		"a video with fewer samples than its chunks":  changed(video, "\x00\x00\x00\x01\x00\x00\x00\x02\x00\x00\x00\x01", "\x00\x00\x00\x01\x00\x00\x00\x03\x00\x00\x00\x01"),
		"a video with more samples than its chunks":   changed(video, "\x00\x00\x00\x01\x00\x00\x00\x02\x00\x00\x00\x01", "\x00\x00\x00\x01\x00\x00\x00\x01\x00\x00\x00\x01"),
		"a video with a run of chunks after the last": changed(video, "\x00\x00\x00\x03\x00\x00\x00\x01\x00\x00\x00\x01", "\x00\x00\x00\x04\x00\x00\x00\x01\x00\x00\x00\x01"),
		"a video whose picture is not described":      changed(video, "mdia", "m0ia"),
		"a video whose picture is of no kind":         changed(video, "vide", "v1de"),
		"a video without its tables":                  changed(video, "stsz", "stzz"),
		"a video whose table of sizes is cut":         cutBox(t, video, "stsz", 12),
		"a video whose table of chunks is cut":        cutBox(t, video, "stco", 8),
		"a video whose track has no number":           cutBox(t, video, "tkhd", 16),
		"a video whose track has half a kind":         cutBox(t, video, "hdlr", 16),
		"a video whose description is cut":            cutBox(t, video, "stsd", 16),
		"a video whose source is cut":                 cutBox(t, video, "dref", 12),
		"a video without tracks":                      append(atom("ftyp", "mp42", 0), atom("moov", atom("udta", place))...),
	} {
		untouched(t, name, b)
	}

	for name, b := range map[string][]byte{
		"a GIF":            append([]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00!\xfe"), place...),
		"an SVG":           []byte(`<svg xmlns="http://www.w3.org/2000/svg"><desc>` + place + `</desc></svg>`),
		"a text":           []byte("At " + place),
		"a text about BMW": []byte("BMW and MMs of " + place),
		"a PDF":            []byte("%PDF-1.7 " + place),
		"a sound":          audio.bytes(),
		"an M4A":           changed(video, "mp42", "M4A "),
		"an empty file":    nil,
		"a byte":           {0},
	} {
		f := onDisk(t, b)
		left, err := StripLocation(f, int64(len(b)))
		if err != nil || left != int64(len(b)) || !bytes.Equal(held(t, f), b) {
			t.Errorf("%s: StripLocation changes it, or gives %d and %v", name, left, err)
		}
		if m := read(t.Context(), f, int64(len(b))); m.Located {
			t.Errorf("%s: Cahut says that it may tell where it was taken", name)
		}
	}
}

func TestStripLocationAfterTheImage(t *testing.T) {
	video := walk().bytes()
	for name, photo := range map[string][]byte{"JPEG": photoJPEG(1), "PNG": photoPNG(1), "WebP": photoWebP(t, 1)} {
		b := slices.Concat(photo, video)
		f := onDisk(t, b)
		left, err := StripLocation(f, int64(len(b)))
		if err != nil || left != int64(len(photo)) {
			t.Fatalf("%s: %d bytes are left, and %v, want the %d of the image", name, left, err, len(photo))
		}
		// The caller cuts the file later: until then, nothing is left there.
		after := held(t, f)
		if len(after) != len(b) || !bytes.Equal(after[left:], make([]byte, len(video))) {
			t.Errorf("%s: what follows the image is still there", name)
		}
		if m := read(t.Context(), f, left); m.Located || m.Thumbnail == nil {
			t.Errorf("%s: once cut, the photo has %d bytes of thumbnail, and Located is %t", name, len(m.Thumbnail), m.Located)
		}
		if again, err := StripLocation(f, int64(len(b))); err != nil || again != left {
			t.Errorf("%s: asked again, StripLocation gives %d and %v, want %d", name, again, err, left)
		}
		if err := f.Truncate(left); err != nil {
			t.Fatal(err)
		}
		if again, err := StripLocation(f, left); err != nil || again != left {
			t.Errorf("%s: asked after the cut, StripLocation gives %d and %v, want %d", name, again, err, left)
		}
	}
}

// halted is a file whose server stops after some writes.
type halted struct {
	memory
	left int
}

func (h *halted) WriteAt(p []byte, off int64) (int, error) {
	if h.left == 0 {
		return 0, io.ErrShortWrite
	}
	h.left--
	return h.memory.WriteAt(p, off)
}

// The server may stop at any moment of a cleaning: the end of the upload,
// asked again, finishes it.
func TestStripLocationResumes(t *testing.T) {
	for name, b := range map[string][]byte{
		"JPEG": append(photoJPEG(6), place...), "PNG": photoPNG(6), "WebP": photoWebP(t, 6), "MP4": walk().bytes(),
	} {
		whole := memory(slices.Clone(b))
		left, err := strip(whole, int64(len(b)))
		if err != nil {
			t.Fatal(err)
		}
		stops := 0
		for ; ; stops++ {
			f := &halted{memory(slices.Clone(b)), stops}
			if _, err := strip(f, int64(len(b))); err == nil {
				break
			}
			if again, err := strip(f.memory, int64(len(b))); err != nil || again != left || !bytes.Equal(f.memory, whole) {
				t.Errorf("%s: stopped after %d writes, then asked again, it gives %d and %v, want %d; the same file: %t",
					name, stops, again, err, left, bytes.Equal(f.memory, whole))
			}
		}
		if stops < 4 {
			t.Errorf("%s: it takes %d writes, and the test stops none of them", name, stops)
		}
	}
}

// brokenDisk cannot be read.
type brokenDisk struct{ memory }

func (brokenDisk) ReadAt([]byte, int64) (int, error) { return 0, os.ErrPermission }

func TestStripLocationOfABrokenDisk(t *testing.T) {
	b := photoJPEG(1)
	if _, err := strip(brokenDisk{b}, int64(len(b))); err == nil {
		t.Error("a file that cannot be read is taken for one that Cahut does not understand")
	}
}

// A file made of millions of pieces keeps the server busy no longer than
// another, and none has it read far more than its size.
func TestStripLocationIsBounded(t *testing.T) {
	const pieces = 3 << 20
	header := pngOf(sketch(1, 1))[:33]
	video := walk()
	video.clips = video.clips[:1]
	many := video.bytes()
	for name, b := range map[string][]byte{
		"a JPEG of empty segments": append([]byte("\xff\xd8"), bytes.Repeat([]byte("\xff\xfe\x00\x02"), pieces)...),
		"a JPEG of fill bytes":     append([]byte("\xff\xd8"), bytes.Repeat([]byte("\xff"), pieces)...),
		"a PNG of empty chunks":    slices.Concat(header, bytes.Repeat(chunk("tEXt", ""), pieces)),
		"a WebP of empty chunks":   riff(readTestdata(t, "photo.webp")[12:], bytes.Repeat([]byte("XMP \x00\x00\x00\x00"), pieces)),
		"a video of empty boxes":   append(slices.Clone(many), bytes.Repeat(atom("free"), pieces)...),
	} {
		c := &counted{memory: b}
		if left, err := strip(c, int64(len(b))); err != nil || left != int64(len(b)) {
			t.Errorf("%s: strip gives %d and %v, want it untouched", name, left, err)
		}
		if c.written > 0 || c.read > 4*int64(len(b)) {
			t.Errorf("%s: %d bytes read and %d written, for a file of %d", name, c.read, c.written, len(b))
		}
	}
}

type counted struct {
	memory
	read, written int64
}

func (c *counted) ReadAt(p []byte, off int64) (int, error) {
	n, err := c.memory.ReadAt(p, off)
	c.read += int64(n)
	return n, err
}

func (c *counted) WriteAt(p []byte, off int64) (int, error) {
	c.written += int64(len(p))
	return c.memory.WriteAt(p, off)
}

// A list of tracks that names one more often than the video has tracks makes
// no sense, and would be long to follow.
func TestEraseLongReferences(t *testing.T) {
	video := walk()
	long := bytes.Repeat(binary.BigEndian.AppendUint32(nil, 3), len(video.clips)+1)
	video.clips[0].extra = [][]byte{atom("tref", atom("tmcd", 3), atom("sync", long))}
	f := memory(video.bytes())
	if _, err := strip(f, int64(len(f))); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(f, []byte("sync")) {
		t.Error("a list longer than the video has tracks is still there")
	}
	if !bytes.Contains(f, atom("tmcd", 3)) {
		t.Error("the track that the picture goes with is lost")
	}
}

// An entry of EXIF whose value lies over the directory that holds it would
// write over the entries that stay.
func TestCleanExifOverItself(t *testing.T) {
	b := exif(binary.LittleEndian, 6)
	model := b[8+2+2*12:] // the third entry
	if binary.LittleEndian.Uint16(model) != 0x0110 {
		t.Fatal("the third entry is not the model of the camera")
	}
	binary.LittleEndian.PutUint32(model[8:], 8+2) // where the make of the camera goes
	clean, ok := cleanExif(b)
	if !ok || orientation(clean) != 6 {
		t.Fatalf("cleaned: %t, the orientation is %d, want 6", ok, orientation(clean))
	}
	if first := binary.LittleEndian.Uint16(clean[8+2:]); first != 0x010f {
		t.Errorf("the first entry is %#x, want the make of the camera", first)
	}
	if again, ok := cleanExif(clean); !ok || !bytes.Equal(again, clean) {
		t.Error("cleaning it again changes it")
	}
}
