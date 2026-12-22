package library

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"io"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
)

// decoded returns the image that b holds, for a test to compare.
func decoded(t testing.TB, b []byte) image.Image {
	t.Helper()
	k, err := kindOf(newSource(t.Context(), memory(b), int64(len(b)), bufferSize))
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
	left, err := StripLocation(t.Context(), f, int64(len(b)))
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
	again, err := StripLocation(t.Context(), f, int64(len(b)))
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
func movedBy(t testing.TB, b []byte, by int) []byte {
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
// of b, in chunks, after the name of each. It leaves out what the messages
// that go with the pictures say to their maker alone.
func playable(t testing.TB, b []byte) []string {
	t.Helper()
	src := newSource(t.Context(), memory(b), int64(len(b)), bufferSize)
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
		u, err := c.eraseParameters(src, &eraser{f: memory(b), src: newSource(t.Context(), memory(b), int64(len(b)), bufferSize), dry: true})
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
			out = append(out, quiet(b[s.at:s.end], u))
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
	// The version 2 says the bytes of a packet, which may be more than its
	// values take: here, 2 channels of 24 bits, each of them in 4 bytes.
	version2 := func(bits, packet, frames int) string {
		return "\x00\x02" + string(make([]byte, 6)) + "\x00\x03\x00\x10\xff\xfe\x00\x00\x00\x01\x00\x00" +
			string(atom("", 72, 0, 0, 2, 0x7f000000, bits, 12, packet, frames)[4:])
	}
	wide := [][]string{{"abcdefgh", "ijklmnop"}}
	for _, tc := range []struct {
		name, codec, entry string
		size               int
		ok                 bool
		chunks             [][]string
	}{
		{"one byte said", "sowt", stereo, 1, true, moments},
		{"its size said", "sowt", stereo, 4, true, moments},
		{"another size said", "sowt", stereo, 3, false, moments},
		{"by a codec that Cahut does not know", "ima4", stereo, 1, false, moments},
		{"version 2, one byte said", "lpcm", version2(24, 8, 1), 1, true, wide},
		{"version 2, its size said", "lpcm", version2(24, 8, 1), 8, true, wide},
		{"version 2, another size said", "lpcm", version2(24, 8, 1), 6, false, wide},
		{"version 2, without a size", "lpcm", version2(24, 0, 1), 1, false, wide},
		{"version 2, with less than its values take", "lpcm", version2(24, 4, 1), 1, false, wide},
		{"version 2, several moments in a packet", "lpcm", version2(24, 8, 2), 1, false, wide},
	} {
		f := walk()
		f.clips[1] = clip{id: 2, handler: "soun", codec: tc.codec, chunks: tc.chunks, size: tc.size, entry: tc.entry}
		b := f.bytes()
		if tc.ok {
			after := stripped(t, b)
			for _, chunk := range tc.chunks {
				if run := strings.Join(chunk, ""); !bytes.Contains(after, []byte(run)) {
					t.Errorf("%s: %q is gone from the sound", tc.name, run)
				}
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
	left, err := StripLocation(t.Context(), f, int64(len(b)))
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
		"an FLV":                                      []byte("FLV\x01\x05\x00\x00\x00\x09" + place),
		"a WMV":                                       []byte("\x30\x26\xb2\x75\x8e\x66\xcf\x11" + place),
		"an MPEG":                                     []byte("\x00\x00\x01\xba" + place),
		"an MPEG without its packets":                 []byte("\x00\x00\x01\xb3" + place),
		"an MPEG-4 without a container":               []byte("\x00\x00\x01\xb0\x01\x00\x00\x01\xb5" + place),
		"an H.264 without a container":                []byte("\x00\x00\x00\x01\x67\x64\x00\x0a" + place),
		"an H.264 that starts with a mark":            []byte("\x00\x00\x00\x01\x09\xf0\x00\x00\x00\x01\x67" + place),
		"an H.264 with a short mark":                  []byte("\x00\x00\x01\x67\x64\x00\x0a" + place),
		"an H.264 of another importance":              []byte("\x00\x00\x00\x01\x27\x64\x00\x0a" + place),
		"an H.265 without a container":                []byte("\x00\x00\x00\x01\x40\x01\x0c\x01" + place),
		"an H.265 that starts with a mark":            []byte("\x00\x00\x00\x01\x46\x01\x50" + place),
		"an IVF":                                      []byte("DKIF\x00\x00\x20\x00VP80" + place),
		"a NUT":                                       []byte("nut/multimedia container\x00" + place),
		"a DV":                                        []byte("\x1f\x07\x00\xbf\xf8\x78\x78\x78" + place),
		"an Ogg of Theora":                            append([]byte("OggS\x00\x02"+string(make([]byte, 22))+"\x80theora"), place...),
		"an Ogg of VP8":                               append([]byte("OggS\x00\x02"+string(make([]byte, 22))+"OVP80\x01"), place...),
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
		"an SVG":            []byte(`<svg xmlns="http://www.w3.org/2000/svg"><desc>` + place + `</desc></svg>`),
		"a text":            []byte("At " + place),
		"a text about BMW":  []byte("BMW and MMs of " + place),
		"a text of boxes":   []byte("the free world, at " + place),
		"a PDF":             []byte("%PDF-1.7 " + place),
		"a sound":           audio.bytes(),
		"an M4A":            changed(audio.bytes(), "mp42", "M4A "),
		"boxes of another":  slices.Concat(atom("\x00\x01\x02\x03", place), atom("junk"), atom("more", place)),
		"half a box":        atom("junk", place)[:20],
		"an empty file":     nil,
		"a byte":            {0},
		"an icon":           []byte("\x00\x00\x01\x00\x01\x00\x10\x10" + place),
		"an Ogg of sound":   append([]byte("OggS\x00\x02"+string(make([]byte, 22))+"\x01vorbis"), place...),
		"a folder of a Mac": []byte("\x00\x00\x00\x01Bud1" + place),
	} {
		f := onDisk(t, b)
		left, err := StripLocation(t.Context(), f, int64(len(b)))
		if err != nil || left != int64(len(b)) || !bytes.Equal(held(t, f), b) {
			t.Errorf("%s: StripLocation changes it, or gives %d and %v", name, left, err)
		}
		if m := read(t.Context(), f, int64(len(b))); m.Located {
			t.Errorf("%s: Cahut says that it may tell where it was taken", name)
		}
	}
}

// TestFirstBox checks that a video, or a photo made of boxes, is one
// whatever box comes first in its file, as it is for those who read it.
func TestFirstBox(t *testing.T) {
	video, hevc := walk().bytes(), filmed("hvc1", 4, hvcC(4), nil, nil).bytes()
	boxes := func(names ...string) (b []byte) {
		for _, n := range names {
			b = append(b, atom(n, place)...)
		}
		return b
	}
	for _, names := range [][]string{{"uuid"}, {"udta"}, {"PICT"}, {"junk"}, {"meta"}, {"junk", "free", "more"}, {"free"}} {
		first := boxes(names...)
		for _, b := range [][]byte{video, hevc, movedBy(t, video[24:], -24)} { // the last one has no brand
			b = movedBy(t, slices.Concat(first, b), len(first))
			want := playable(t, b)
			after := stripped(t, b)
			if got := playable(t, after); !slices.Equal(got, want) {
				t.Errorf("after %q, the tracks that stay have %q, want %q", names, got, want)
			}
		}
		b := movedBy(t, slices.Concat(first, hevc), len(first))
		if m := read(t.Context(), onDisk(t, b), int64(len(b))); m.Warning != warningHEVC || m.Type != "video/mp4" {
			t.Errorf("after %q, a video in H.265 = %+v", names, m)
		}
		b = slices.Concat(first, atom("ftyp", "heic", 0, "mif1heic"), atom("meta", place))
		untouched(t, "a HEIC after "+strings.Join(names, ", "), b)
		if m := read(t.Context(), onDisk(t, b), int64(len(b))); m.Warning != warningHEIC || m.Type != "image/heic" {
			t.Errorf("after %q, a HEIC = %+v", names, m)
		}
	}
	untouched(t, "a video cut short after a box of its own", append(boxes("uuid"), atom("moov", place)[:30]...))
	untouched(t, "a fragment", slices.Concat(atom("styp", "msdh", 0, "msdhmsix"), atom("sidx"), atom("moof", place), atom("mdat")))
	untouched(t, "a fragment that starts with its description", atom("moof", place))
}

// TestSoundWithAPicture checks a file that says that it is a sound, and
// holds a video.
func TestSoundWithAPicture(t *testing.T) {
	for _, brand := range []string{"M4A ", "M4B "} {
		b := bytes.Replace(walk().bytes(), []byte("mp42"), []byte(brand), 1)
		want := playable(t, b)
		if after := stripped(t, b); !slices.Equal(playable(t, after), want) {
			t.Errorf("%s: the tracks that stay have changed", brand)
		}
		if m := read(t.Context(), onDisk(t, b), int64(len(b))); m.Type != "video/mp4" {
			t.Errorf("%s: its type is %s", brand, m.Type)
		}
	}
}

func TestStripLocationAfterTheImage(t *testing.T) {
	video := walk().bytes()
	for name, photo := range map[string][]byte{"JPEG": photoJPEG(1), "PNG": photoPNG(1), "WebP": photoWebP(t, 1)} {
		b := slices.Concat(photo, video)
		f := onDisk(t, b)
		left, err := StripLocation(t.Context(), f, int64(len(b)))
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
		if again, err := StripLocation(t.Context(), f, int64(len(b))); err != nil || again != left {
			t.Errorf("%s: asked again, StripLocation gives %d and %v, want %d", name, again, err, left)
		}
		if err := f.Truncate(left); err != nil {
			t.Fatal(err)
		}
		if again, err := StripLocation(t.Context(), f, left); err != nil || again != left {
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
		"GIF": loopGIF(t, extension(0xfe, place), xmpOfGIF()),
	} {
		whole := memory(slices.Clone(b))
		left, err := strip(t.Context(), whole, int64(len(b)))
		if err != nil {
			t.Fatal(err)
		}
		stops := 0
		for ; ; stops++ {
			f := &halted{memory(slices.Clone(b)), stops}
			if _, err := strip(t.Context(), f, int64(len(b))); err == nil {
				break
			}
			if again, err := strip(t.Context(), f.memory, int64(len(b))); err != nil || again != left || !bytes.Equal(f.memory, whole) {
				t.Errorf("%s: stopped after %d writes, then asked again, it gives %d and %v, want %d; the same file: %t",
					name, stops, again, err, left, bytes.Equal(f.memory, whole))
			}
		}
		if stops < 4 {
			t.Errorf("%s: it takes %d writes, and the test stops none of them", name, stops)
		}
	}
}

// The power may go at any moment of a cleaning, too: then the disk holds
// some of what was written since the last time that Cahut waited for it, and
// not the rest. The end of the upload, asked again, finishes it.
func TestStripLocationAfterAPowerCut(t *testing.T) {
	inside := filmed("avc1", 4, avcC(4, "gsps"), []string{messages(sei264, message(5, maker+strings.Repeat(place, 50)))}, nil)
	for name, b := range map[string][]byte{
		"JPEG": append(photoJPEG(6), place...), "PNG": photoPNG(6), "WebP": photoWebP(t, 6),
		"MP4": walk().bytes(), "MP4 with messages": inside.bytes(), "GIF": loopGIF(t, extension(0xfe, place), xmpOfGIF()),
		"MOV in JPEG": coded("jpeg", framed(10, segment(0xfe, strings.Repeat(place, 40))), framed(20, segment(0xfe, place))).bytes(),
	} {
		whole := memory(slices.Clone(b))
		left, err := strip(t.Context(), whole, int64(len(b)))
		if err != nil {
			t.Fatal(err)
		}
		cuts, wrong := 0, 0
		f := &lost{memory: slices.Clone(b), safe: slices.Clone(b), cut: func(safe memory, writes []func(memory)) {
			powerCuts(safe, writes, 200, func(m memory) {
				cuts++
				if again, err := strip(t.Context(), m, int64(len(b))); err != nil || again != left || !bytes.Equal(m, whole) {
					wrong++
				}
			})
		}}
		if _, err := strip(t.Context(), f, int64(len(b))); err != nil {
			t.Fatal(err)
		}
		if err := f.Sync(); err != nil { // as the end of the upload does
			t.Fatal(err)
		}
		if wrong > 0 || cuts < 200 {
			t.Errorf("%s: %d power cuts of %d leave a file that is not cleaned the next time", name, wrong, cuts)
		}
	}
}

// TestExifWithoutHoles checks that the entries of a cleaned EXIF follow each
// other, in order: a reader may stop at one that says nothing.
func TestExifWithoutHoles(t *testing.T) {
	b := stripped(t, photoJPEG(6))
	at := bytes.Index(b, []byte("Exif\x00\x00")) + 6
	n := int(binary.BigEndian.Uint16(b[at-8:])) - 8
	block, ok := openTIFF(b[at : at+n])
	if !ok {
		t.Fatal("the photo has no EXIF")
	}
	read := func(from uint32) (tags []uint16, shot uint32) {
		d, ok := block.directory(from)
		if !ok {
			t.Fatal("the EXIF has no directory")
		}
		d.each(func(e []byte) bool {
			tags = append(tags, block.order.Uint16(e))
			if block.links(e) {
				shot = block.order.Uint32(e[8:])
			}
			return true
		})
		return tags, shot
	}
	photo, shot := read(block.order.Uint32(block.b[4:]))
	if want := []uint16{0x010f, 0x0110, tagOrientation, 0x011a, 0x0132, 0x8298, tagExif}; !slices.Equal(photo, want) {
		t.Errorf("the entries are %x, want %x", photo, want)
	}
	if got, _ := read(shot); !slices.Equal(got, []uint16{0x829a, 0x8827, 0x9003, 0x9011, 0xa434}) {
		t.Errorf("the entries of the shot are %x", got)
	}
}

// powerCuts calls check with what the disk may hold when the power goes: one
// write alone, all but one, then any of them, as many times as more says.
func powerCuts(safe memory, writes []func(memory), more int, check func(m memory)) {
	luck := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // the same cuts at each run
	for i := range more + 2*len(writes) {
		m := slices.Clone(safe)
		for j, write := range writes {
			switch {
			case i < len(writes) && i != j, i-len(writes) == j, i >= 2*len(writes) && luck.IntN(2) == 0:
				continue
			}
			write(m)
		}
		check(m)
	}
}

// A power cut may leave half of an EXIF, wherever a sector of the disk ends
// in it: what Cahut says to be clean the next time tells nothing.
func TestExifAfterAPowerCut(t *testing.T) {
	block := func(order binary.AppendByteOrder) string { return "Exif\x00\x00" + string(exif(order, 6)) }
	for name, file := range map[string]func(fill string) []byte{ // fill moves the EXIF along the sectors
		"JPEG": func(fill string) []byte {
			return withSegments(jpegOf(sketch(8, 8)), segment(0xe2, "ICC_PROFILE\x00"+fill), segment(0xe1, block(binary.BigEndian)))
		},
		"PNG": func(fill string) []byte {
			return withChunks(pngOf(sketch(8, 8)), chunk("iCCP", fill), chunk("eXIf", block(binary.LittleEndian)))
		},
		"WebP": func(fill string) []byte {
			return riff(part("ICCP", fill), readTestdata(t, "photo.webp")[12:], part("EXIF", block(binary.LittleEndian)))
		},
		"MOV in JPEG": func(fill string) []byte {
			return coded("jpeg", framed(10, segment(0xe2, "ICC_PROFILE\x00"+fill), segment(0xe1, block(binary.LittleEndian)))).bytes()
		},
	} {
		cuts, tell, foreign := 0, 0, 0
		for n := 0; n < 512; n += 6 {
			b := file(strings.Repeat("i", n))
			f := &lost{memory: slices.Clone(b), safe: slices.Clone(b), cut: func(safe memory, writes []func(memory)) {
				powerCuts(safe, writes, 4, func(m memory) {
					cuts++
					left, err := strip(t.Context(), m, int64(len(b)))
					if err != nil {
						t.Fatal(err)
					}
					switch found, _, err := look(t.Context(), m, left); {
					case err != nil:
						t.Fatal(err)
					case found.located():
						foreign++
					case tells(m[:left]):
						tell++
					}
				})
			}}
			if _, err := strip(t.Context(), f, int64(len(b))); err != nil || tells(f.memory) {
				t.Fatalf("%s: the file still tells, or strip gives %v", name, err)
			}
			if err := f.Sync(); err != nil {
				t.Fatal(err)
			}
		}
		if tell > 0 || cuts < 500 {
			t.Errorf("%s: %d power cuts of %d leave a file that tells the place, and is said to be clean", name, tell, cuts)
		}
		if foreign > cuts/20 {
			t.Errorf("%s: %d power cuts of %d leave a file that Cahut cannot clean", name, foreign, cuts)
		}
	}
}

// Whoever waits for a cleaning may go: it stops there, however long the file.
func TestStripLocationStops(t *testing.T) {
	photo := photoJPEG(1)
	long := slices.Concat(photo[:len(photo)-2], bytes.Repeat([]byte{0xff}, 1<<20), []byte{0xd9})
	for name, b := range map[string][]byte{"a JPEG": long, "a video": append(walk().bytes(), atom("free", make([]byte, 1<<20))...)} {
		for reads := range 12 {
			ctx, cancel := context.WithCancel(t.Context())
			f := &impatient{memory: slices.Clone(b), left: 1 + reads, cancel: cancel}
			_, err := strip(ctx, f, int64(len(b)))
			if !errors.Is(err, context.Canceled) || f.left < 0 {
				t.Errorf("%s: whoever waits goes after %d reads, and strip gives %v after %d more", name, 1+reads, err, -f.left)
			}
		}
	}
}

// impatient is a file whose person goes after some reads.
type impatient struct {
	memory
	left   int
	cancel func()
}

func (l *impatient) ReadAt(p []byte, off int64) (int, error) {
	if l.left--; l.left <= 0 {
		l.cancel()
	}
	return l.memory.ReadAt(p, off)
}

// What follows the version of a JFIF and its density is a small image, which
// nobody shows, or anything. So is what follows the colors that Adobe says.
func TestStripJFIF(t *testing.T) {
	const kept = "JFIF\x00\x01\x02\x01\x00\x48\x00\x48"
	for name, rest := range map[string]string{
		"a small image":         "\x01\x02" + "\x10\x20\x30\x40\x50\x60" + place,
		"no small image":        "\x00\x00" + place,
		"one that is too large": "\xff\xff" + place,
	} {
		b := withSegments(jpegOf(sketch(48, 32)), segment(0xe0, kept+rest))
		after := stripped(t, b)
		if want := segment(0xe0, kept+string(make([]byte, len(rest)))); !bytes.Contains(after, want) {
			t.Errorf("%s: the segment is not %q", name, want)
		}
		if !samePixels(decoded(t, b), decoded(t, after)) {
			t.Errorf("%s: the image is not the same", name)
		}
	}
	const adobe = "Adobe\x00\x64\x00\x00\x00\x00\x01"
	b := withSegments(jpegOf(sketch(48, 32)), segment(0xee, adobe+place))
	if after := stripped(t, b); !bytes.Contains(after, segment(0xee, adobe+string(make([]byte, len(place))))) {
		t.Error("what Adobe says of the colors is gone")
	}
	short := withSegments(jpegOf(sketch(48, 32)), segment(0xe0, kept[:7]), segment(0xfe, place))
	if after := stripped(t, short); !bytes.Contains(after, segment(0xe0, kept[:7])) {
		t.Error("a short segment has changed")
	}
}

// TestEndOfScan compares where the data of an image ends with a reading of
// one byte after the other, wherever the buffer stops.
func TestEndOfScan(t *testing.T) {
	slow := func(b []byte) int64 {
		for i := 0; i+1 < len(b); i++ {
			if c := b[i+1]; b[i] != 0xff || c == 0xff {
				continue
			} else if c != 0 && (c < 0xd0 || c > 0xd7) {
				return int64(i)
			}
			i++
		}
		return -1
	}
	luck := rand.New(rand.NewPCG(3, 4)) //nolint:gosec // the same data at each run
	for range 20_000 {
		b := make([]byte, 1+luck.IntN(60))
		for i := range b {
			b[i] = "\xff\xff\xff\x00\x00\xd0\xd7\x12\x34\xd9"[luck.IntN(9+luck.IntN(20)/19)]
		}
		got, err := endOfScan(newSource(t.Context(), memory(b), int64(len(b)), 8), 0)
		if err != nil {
			got = -1
		}
		if want := slow(b); got != want {
			t.Fatalf("the data % x ends at %d, want %d", b, got, want)
		}
	}
}

// brokenDisk cannot be read.
type brokenDisk struct{ memory }

func (brokenDisk) ReadAt([]byte, int64) (int, error) { return 0, os.ErrPermission }

func TestStripLocationOfABrokenDisk(t *testing.T) {
	b := photoJPEG(1)
	if _, err := strip(t.Context(), brokenDisk{b}, int64(len(b))); err == nil {
		t.Error("a file that cannot be read is taken for one that Cahut does not understand")
	}
}

// A file made of millions of pieces keeps the server busy no longer than
// another, and none has it read far more than its size.
func TestStripLocationIsBounded(t *testing.T) {
	const pieces = 3 << 20
	header, photo := pngOf(sketch(1, 1))[:33], photoJPEG(1)
	video := walk()
	video.clips = video.clips[:1]
	many := video.bytes()
	for name, b := range map[string][]byte{
		"a JPEG of empty segments": append([]byte("\xff\xd8"), bytes.Repeat([]byte("\xff\xfe\x00\x02"), pieces)...),
		"a JPEG of fill bytes":     append([]byte("\xff\xd8"), bytes.Repeat([]byte("\xff"), pieces)...),
		"a JPEG whose image fills": slices.Concat(photo[:len(photo)-2], bytes.Repeat([]byte("\xff"), pieces)),
		"a PNG of empty chunks":    slices.Concat(header, bytes.Repeat(chunk("tEXt", ""), pieces)),
		"a WebP of empty chunks":   riff(readTestdata(t, "photo.webp")[12:], bytes.Repeat([]byte("XMP \x00\x00\x00\x00"), pieces)),
		"a video of empty boxes":   append(slices.Clone(many), bytes.Repeat(atom("free"), pieces)...),
	} {
		c := &counted{memory: b}
		if left, err := strip(t.Context(), c, int64(len(b))); err != nil || left != int64(len(b)) {
			t.Errorf("%s: strip gives %d and %v, want it untouched", name, left, err)
		}
		if c.written > 0 || c.read > 4*int64(len(b)) {
			t.Errorf("%s: %d bytes read and %d written, for a file of %d", name, c.read, c.written, len(b))
		}
	}
}

// What a cleaning refuses, it refuses before it writes: it follows no more
// pieces of a file when it changes it than when it reads it first.
func TestStripLocationOfManyPieces(t *testing.T) {
	video := walk().bytes()
	for _, pieces := range []int{300_000, 400_000, 520_000, 600_000} {
		b := append(slices.Clone(video), bytes.Repeat(atom("udta"), pieces)...)
		f := memory(slices.Clone(b))
		left, err := strip(t.Context(), f, int64(len(b)))
		if err != nil || left != int64(len(b)) {
			t.Fatalf("%d boxes: strip gives %d of %d bytes, and %v", pieces, left, len(b), err)
		}
		if tells(f) && !bytes.Equal(f, b) {
			t.Errorf("%d boxes: the file is half clean", pieces)
		}
	}
}

type counted struct {
	memory
	read, written int64 // bytes
	reads         int
}

func (c *counted) ReadAt(p []byte, off int64) (int, error) {
	n, err := c.memory.ReadAt(p, off)
	c.read += int64(n)
	c.reads++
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
	if _, err := strip(t.Context(), f, int64(len(f))); err != nil {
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
	clean, ok := cleanExif(b, false)
	if !ok || orientation(clean) != 6 {
		t.Fatalf("cleaned: %t, the orientation is %d, want 6", ok, orientation(clean))
	}
	if first := binary.LittleEndian.Uint16(clean[8+2:]); first != 0x010f {
		t.Errorf("the first entry is %#x, want the make of the camera", first)
	}
	if again, ok := cleanExif(clean, false); !ok || !bytes.Equal(again, clean) {
		t.Error("cleaning it again changes it")
	}
}
