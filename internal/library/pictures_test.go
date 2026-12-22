package library

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"image"
	"image/jpeg"
	"slices"
	"strings"
	"testing"
)

// coded is a video whose pictures are in a codec, which holds what the
// samples say. Every box and every track beside tells the place.
func coded(codec string, samples ...string) film {
	f := walk()
	f.clips[0].codec, f.clips[0].entry = codec, visual(nil)
	f.clips[0].chunks = nil
	for _, s := range samples {
		f.clips[0].chunks = append(f.clips[0].chunks, []string{s})
	}
	return f
}

// TestPicturesThatAreNotSearched checks a video whose pictures are in a
// format where Cahut does not look: it cleans the rest, and says that the
// video may still tell where it was taken.
func TestPicturesThatAreNotSearched(t *testing.T) {
	inside := "a picture taken at " + place
	both := coded("avc1", unit("\x65the picture"))
	both.clips[0].entry = visual(avcC(4, "gsps"))
	both.clips = append(both.clips, clip{id: 7, handler: "vide", codec: "mp4v", entry: visual(nil), chunks: [][]string{{inside}}})
	twice := coded("mp4v", inside)
	twice.clips[0].more = [][]byte{atom("apch", 0, 1, visual(nil))}
	clean := coded("mp4v", inside)
	clean.clips, clean.moov, clean.after = clean.clips[:2], nil, nil
	clean.clips[0].extra = nil

	files := map[string]film{
		"two tracks, one of which is searched": both,
		"two formats that are not searched":    twice,
		"nothing to erase":                     clean,
	}
	for _, codec := range []string{"mp4v", "s263", "mjpa", "mjpb", "av01", "vp08", "vp09", "vvc1", "apch", "ap4h", "png ", "dvcp", "new1"} {
		files[codec] = coded(codec, inside, inside)
	}
	for name, film := range files {
		b := film.bytes()
		want := playable(t, b)
		f := onDisk(t, b)
		for i := range 2 { // the second time, there is nothing left to erase
			m, left, err := examine(t.Context(), f, int64(len(b)), false, "", nil)
			if err != nil || left != int64(len(b)) {
				t.Fatalf("%s: examine gives %d bytes of %d and %v", name, left, len(b), err)
			}
			if !m.Located {
				t.Errorf("%s: read %d times, Cahut does not say that it may tell where it was taken", name, 1+i)
			}
		}
		after := held(t, f)
		if got := playable(t, after); !slices.Equal(got, want) {
			t.Errorf("%s: the tracks that stay have %q, want %q", name, got, want)
		}
		// Nothing is left but in the pictures.
		rest := bytes.ReplaceAll(after, []byte(inside), nil)
		if tells(rest) {
			t.Errorf("%s: a box or another track still tells the place", name)
		}
		if name == "nothing to erase" && !bytes.Equal(after, b) {
			t.Errorf("%s: the file has changed", name)
		}
	}
}

// framed is a picture of a video in JPEG, with what a camera adds.
func framed(shade uint8, more ...[]byte) string {
	img := image.NewGray(image.Rect(0, 0, 16, 16))
	for i := range img.Pix {
		img.Pix[i] = shade + u8(i%16)
	}
	return string(withSegments(jpegOf(img), more...))
}

// TestPicturesInJPEG checks a video each picture of which is a JPEG, or two
// when its lines come in two halves.
func TestPicturesInJPEG(t *testing.T) {
	tell := [][]byte{
		segment(0xe0, "AVI1\x01\x00\x00\x00\x02\x00\x00\x00\x01\xf0"+place),
		segment(0xe1, "Exif\x00\x00"+string(exif(binary.BigEndian, 1))),
		segment(0xe5, place), segment(0xfe, place), segment(0xfe, "CS=ITU601\x00"+place),
	}
	for name, samples := range map[string][]string{
		"one image":             {framed(10, tell...), framed(20), framed(30, tell[2])},
		"two images":            {framed(10, tell[2]) + framed(20, tell...), framed(30) + framed(40, tell[3])},
		"two images, and fills": {framed(10, tell[2]) + "\x00\x00\x00" + framed(20, tell[1]) + "\xff\xff\x00\xff", "", framed(30) + "\xff\xff" + framed(40, tell[3])},
	} {
		film := coded("jpeg", samples...)
		b := film.bytes()
		want := playable(t, b)
		after := stripped(t, b)
		if len(after) != len(b) {
			t.Fatalf("%s: %d bytes are left of %d", name, len(after), len(b))
		}
		if got := playable(t, after); !slices.Equal(got, want) {
			t.Errorf("%s: the tracks that stay have %q, want %q", name, got, want)
		}
		for _, s := range samples {
			at := bytes.Index(b, []byte(s))
			for i := 0; i < len(s); {
				if !strings.HasPrefix(s[i:], "\xff\xd8") {
					i++
					continue
				}
				was, err := jpeg.Decode(strings.NewReader(s[i:]))
				is, err2 := jpeg.Decode(bytes.NewReader(after[at+i:]))
				if err := cmp.Or(err, err2); err != nil || !samePixels(was, is) {
					t.Errorf("%s: a picture is not the same: %v", name, err)
				}
				i += strings.Index(s[i:], "\xff\xd9") + 2
			}
		}
		// The range of the colors, without which a reader shows others.
		if bytes.Count(b, []byte("CS=ITU601")) != bytes.Count(after, []byte("CS=ITU601\x00")) {
			t.Errorf("%s: the range of its colors is gone", name)
		}
	}

	good := framed(10, tell[2])
	// The image goes on in the sound that follows it, with a comment that
	// starts in the one and ends in the other.
	both := framed(10, segment(0xfe, place+place))
	i := strings.Index(both, place) + len(place)
	over := coded("jpeg", both[:i])
	over.clips = over.clips[:2]
	over.clips[1].chunks = [][]string{{both[i:]}}
	if b := over.bytes(); !bytes.Contains(b, []byte(both)) {
		t.Fatal("the sound does not follow the picture")
	}
	crumbs := bytes.Repeat(segment(0xfe, "a"), maxPieces/2)
	other := coded("jpeg", good)
	other.clips[0].more = [][]byte{atom("mp4v", 0, 1, visual(nil))}
	for name, f := range map[string]film{
		"a picture that is no JPEG":              coded("jpeg", good, "a picture"),
		"a picture cut short":                    coded("jpeg", good, good[:len(good)-10]),
		"a picture that ends in the next":        coded("jpeg", good[:len(good)-2], good),
		"bytes after a picture":                  coded("jpeg", good+"GPS "+place),
		"a byte after a picture":                 coded("jpeg", good+"\xd8"),
		"half a segment at the end":              coded("jpeg", "\xff\xd8\xff"),
		"a picture that goes on in the sound":    over,
		"pictures in crumbs":                     coded("jpeg", framed(10, crumbs), framed(20, crumbs)),
		"JPEG and a format that is not searched": other,
	} {
		untouched(t, name, f.bytes())
	}
}

// TestPicturesOfTwoKinds checks a video with a track in H.264 and another in
// JPEG, whose samples follow each other.
func TestPicturesOfTwoKinds(t *testing.T) {
	message := "\x06\x05" + string(u8(16+len(place))) + strings.Repeat("i", 16) + place + "\x80"
	film := coded("avc1", unit(message)+unit("\x65the first"), unit(message)+unit("\x65the second"), unit("\x65the third")+unit(message))
	film.clips[0].entry = visual(avcC(4, "gsps"))
	film.clips = append(film.clips, clip{id: 7, handler: "vide", codec: "jpeg", entry: visual(nil), chunks: [][]string{
		{framed(10, segment(0xfe, place))}, {framed(20)}, {framed(30, segment(0xe5, place))},
	}})
	b := film.bytes()
	want := playable(t, b)
	if got := playable(t, stripped(t, b)); !slices.Equal(got, want) {
		t.Errorf("the tracks that stay have %q, want %q", got, want)
	}
}

// TestLocatedByItsName checks that a file whose name says that it is a video
// may tell where it was taken when its bytes say nothing that Cahut knows.
func TestLocatedByItsName(t *testing.T) {
	sound := walk()
	sound.clips = sound.clips[1:2]
	for _, tc := range []struct {
		name  string
		b     []byte
		named string
		want  bool
	}{
		{"unknown bytes, named as a video", []byte("no format that Cahut knows"), "video/x-new", true},
		{"unknown bytes, named as a photo", []byte("no format that Cahut knows"), "image/jpeg", true},
		{"a drawing", []byte("<svg></svg>"), "image/svg+xml", false},
		{"unknown bytes, named as a sound", []byte("no format that Cahut knows"), "audio/mpeg", false},
		{"unknown bytes, named as a text", []byte("no format that Cahut knows"), "text/plain", false},
		{"unknown bytes, without a name", []byte("no format that Cahut knows"), "", false},
		{"a sound, named as a video", sound.bytes(), "video/mp4", false},
		{"a clean photo, named as a video", jpegOf(sketch(8, 8)), "video/mp4", false},
	} {
		for _, originals := range []bool{false, true} {
			m, _, err := examine(t.Context(), onDisk(t, tc.b), int64(len(tc.b)), originals, tc.named, nil)
			want := tc.want || originals && tc.name == "a clean photo, named as a video"
			if err != nil || m.Located != want {
				t.Errorf("%s, originals %t: located is %t, and %v, want %t", tc.name, originals, m.Located, err, want)
			}
		}
	}
}
