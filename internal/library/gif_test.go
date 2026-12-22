package library

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"slices"
	"strings"
	"testing"
)

// extension is a block of a GIF beside its images: what it is, then its
// parts, each after its length.
func extension(label byte, parts ...string) []byte {
	b := []byte{0x21, label}
	for _, p := range parts {
		b = append(append(b, u8(len(p))), p...)
	}
	return append(b, 0)
}

// xmpOfGIF is how a GIF holds XMP: as it is, and not in parts. What follows
// it leads whoever takes its letters for lengths to its end.
func xmpOfGIF() []byte {
	b := slices.Concat([]byte("\x21\xff\x0bXMP DataXMP"+xmp), []byte{1})
	for i := 0xff; i >= 0; i-- {
		b = append(b, u8(i))
	}
	return append(b, 0)
}

const (
	turns  = "\x21\xff\x0bNETSCAPE2.0\x03\x01\x07\x00\x00" // seven times
	buffer = "\x21\xff\x0bANIMEXTS1.0\x05\x02\x00\x00\x10\x00\x03\x01\x00\x00\x00"
)

// loopGIF is a GIF of three images, each with colors of its own, with blocks
// before each of them and before its end.
func loopGIF(t testing.TB, blocks ...[]byte) []byte {
	t.Helper()
	var g gif.GIF
	for i := range 3 {
		img := image.NewPaletted(image.Rect(i, i, 20+i, 10+i), color.Palette{color.Black, color.Gray{Y: u8(50 * (i + 1))}, color.White})
		for j := range img.Pix {
			img.Pix[j] = u8((i + j) % 3)
		}
		g.Image, g.Delay, g.Disposal = append(g.Image, img), append(g.Delay, 10*(i+1)), append(g.Disposal, gif.DisposalBackground)
	}
	g.Config = image.Config{Width: 24, Height: 14}
	var out bytes.Buffer
	if err := gif.EncodeAll(&out, &g); err != nil {
		t.Fatal(err)
	}
	b := out.Bytes()
	more := bytes.Join(blocks, nil)
	// What says how long an image stays comes before it, and no other block
	// of four bytes does.
	b = bytes.ReplaceAll(b, []byte("\x21\xf9\x04"), slices.Concat(more, []byte("\x21\xf9\x04")))
	return slices.Concat(b[:len(b)-1], more, b[len(b)-1:])
}

// sameGIF compares all the images of two GIFs, how long each stays and how
// many times they turn.
func sameGIF(t testing.TB, a, b []byte) bool {
	t.Helper()
	was, err := gif.DecodeAll(bytes.NewReader(a))
	if err != nil {
		t.Fatal(err)
	}
	is, err := gif.DecodeAll(bytes.NewReader(b))
	if err != nil {
		t.Errorf("the GIF does not decode any more: %v", err)
		return false
	}
	return alike(was, is)
}

func alike(was, is *gif.GIF) bool {
	return len(was.Image) == len(is.Image) && was.LoopCount == is.LoopCount &&
		slices.Equal(was.Delay, is.Delay) && slices.Equal(was.Disposal, is.Disposal) &&
		slices.EqualFunc(was.Image, is.Image, func(a, b *image.Paletted) bool { return samePixels(a, b) })
}

func TestStripGIF(t *testing.T) {
	text := "\x00\x00\x00\x00\x10\x00\x08\x00\x08\x08\x01\x00"
	long := strings.Repeat("at "+place+" ", 9)[:255]
	for name, blocks := range map[string][][]byte{
		"a comment":                   {extension(0xfe, place)},
		"a long comment":              {extension(0xfe, long, long, "at "+place)},
		"a text":                      {extension(0x01, text, place)},
		"XMP":                         {xmpOfGIF()},
		"a block of another program":  {extension(0xff, "PLACES  1.0", place, place)},
		"a program of another length": {extension(0xff, "PLACES", place)},
		"a comment and an empty one":  {extension(0xfe, place), extension(0xfe)},
		"more than how it turns":      {extension(0xff, "NETSCAPE2.0", "\x01\x07\x00", place)},
		"all of them":                 {[]byte(turns), []byte(buffer), extension(0xfe, place), xmpOfGIF(), extension(0x01, text, place)},
	} {
		b := loopGIF(t, blocks...)
		after := stripped(t, b)
		if len(after) != len(b) {
			t.Errorf("%s: %d bytes are left of %d", name, len(after), len(b))
		}
		if !sameGIF(t, b, after) {
			t.Errorf("%s: the images are not the same", name)
		}
		for _, k := range []string{turns, buffer} {
			if bytes.Count(b, []byte(k)) != bytes.Count(after, []byte(k)) {
				t.Errorf("%s: %q is gone", name, k)
			}
		}
		for _, k := range []string{"XMP", "PLACES", "xmp", "at "} {
			if bytes.Contains(after, []byte(k)) {
				t.Errorf("%s: %q is still there", name, k)
			}
		}
	}

	// What follows the last image goes, as it does from a photo.
	b := loopGIF(t)
	if after := stripped(t, append(slices.Clone(b), place...)); !bytes.Equal(after, b) {
		t.Error("the GIF is not the one before what follows it")
	}
	// What says how long an image stays takes four bytes, and nothing more.
	at := bytes.Index(b, []byte("\x21\xf9\x04")) + 7
	b = slices.Concat(b[:at], []byte{u8(len(place))}, []byte(place), b[at:])
	want := slices.Clone(b)
	clear(want[at+1:][:len(place)])
	if after := stripped(t, b); !bytes.Equal(after, want) {
		t.Error("the place after the time of an image is not all there is to go")
	}
	// Nor does the first of its parts, when it is longer.
	b = slices.Concat([]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00"), extension(0xf9, "\x08\x0a\x00\x00"+place), []byte(",\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;"))
	if after := stripped(t, b); !bytes.Contains(after, extension(0xf9, "\x08\x0a\x00\x00"+string(make([]byte, len(place))))) {
		t.Error("the place in the time of an image is not all there is to go")
	}
}

// TestColorsOfGIF checks that a GIF keeps the profile of its colors, without
// which they are others on a screen that shows more of them.
func TestColorsOfGIF(t *testing.T) {
	profile := extension(0xff, "ICCRGBG1012", strings.Repeat("a profile", 28), "of colors")
	clean := loopGIF(t, []byte(turns), profile)
	f := onDisk(t, clean)
	if m, left, err := examine(t.Context(), f, int64(len(clean)), false, "", nil); err != nil || m.Located || left != int64(len(clean)) || !bytes.Equal(held(t, f), clean) {
		t.Errorf("located is %t, and %v, or the GIF has changed", m.Located, err)
	}
	after := stripped(t, loopGIF(t, extension(0xfe, place), profile, extension(0xff, "ICCRGBG1013", place)))
	if n := bytes.Count(after, profile); n != 4 {
		t.Errorf("%d profiles are left of 4", n)
	}
}

// TestTurnsOfGIF checks that a block which says how many times a GIF turns
// says nothing else.
func TestTurnsOfGIF(t *testing.T) {
	for _, more := range []string{"12.", "12.34", "\x01\x07", "\x02\x07\x00", "\x01\x07\x00\x00\x00"} {
		b := loopGIF(t, extension(0xff, "NETSCAPE2.0", "\x01\x07\x00", more))
		f := onDisk(t, b)
		if _, err := StripLocation(t.Context(), f, int64(len(b))); err != nil {
			t.Fatal(err)
		}
		want := bytes.ReplaceAll(b, extension(0xff, "NETSCAPE2.0", "\x01\x07\x00", more),
			extension(0xff, "NETSCAPE2.0", "\x01\x07\x00", string(make([]byte, len(more)))))
		if got := held(t, f); !bytes.Equal(got, want) || !sameGIF(t, b, got) {
			t.Errorf("%q after the number of turns is not erased, or something else is", more)
		}
	}
}

// TestGIFInCrumbs checks that a GIF made to keep the server busy, each part
// of whose comment is a byte, stays as it is.
func TestGIFInCrumbs(t *testing.T) {
	crumbs := slices.Concat([]byte{0x21, 0xfe}, bytes.Repeat([]byte("\x01a"), maxPieces+1), []byte{0})
	b := loopGIF(t)
	untouched(t, "a comment in crumbs", slices.Concat(b[:len(b)-1], crumbs, b[len(b)-1:]))
}

func TestLocatedGIF(t *testing.T) {
	for name, b := range map[string][]byte{
		"a GIF":                          loopGIF(t),
		"a GIF that turns":               loopGIF(t, []byte(turns), []byte(buffer)),
		"a GIF whose comment says zeros": loopGIF(t, extension(0xfe, "\x00\x00\x00")),
		"a GIF without a color of its own": append([]byte("GIF89a\x02\x00\x02\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff"),
			",\x00\x00\x00\x00\x02\x00\x02\x00\x00\x02\x02\x84Q\x00;"...),
	} {
		f := onDisk(t, b)
		m, left, err := examine(t.Context(), f, int64(len(b)), false, "", nil)
		if err != nil || m.Located || left != int64(len(b)) || !bytes.Equal(held(t, f), b) {
			t.Errorf("%s: located is %t, with %d bytes of %d, and %v, or the file has changed", name, m.Located, left, len(b), err)
		}
	}
	whole := loopGIF(t, extension(0xfe, place))
	image := bytes.IndexByte(whole, 0x2c)
	for name, b := range map[string][]byte{
		"a GIF cut in its colors":         whole[:9],
		"a GIF cut in an image":           whole[:image+30],
		"a GIF cut in a comment":          whole[:bytes.Index(whole, []byte(place))+4],
		"a GIF cut between two blocks":    whole[:bytes.Index(whole, []byte(place))+len(place)+1],
		"a GIF without its last byte":     whole[:len(whole)-1],
		"a GIF with a block of no format": slices.Concat(whole[:len(whole)-1], []byte{0}, whole[len(whole)-1:]),
		"a GIF without an image":          []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00!\xfe\x01a\x00;"),
		// Readers do not agree on where these end.
		"a text of another size":   loopGIF(t, extension(0x01, "\x00\x00", place)),
		"a text without its size":  loopGIF(t, extension(0x01), extension(0xfe, place)),
		"a program without a name": loopGIF(t, extension(0xff), extension(0xfe, place)),
	} {
		untouched(t, name, b)
	}
	// Cahut looks into an original too, for no camera writes a GIF.
	for _, tc := range []struct {
		b    []byte
		want bool
	}{{loopGIF(t, []byte(turns)), false}, {whole, true}, {whole[:len(whole)-1], true}} {
		f := onDisk(t, tc.b)
		m, _, err := examine(t.Context(), f, int64(len(tc.b)), true, "", nil)
		if err != nil || m.Located != tc.want || !bytes.Equal(held(t, f), tc.b) {
			t.Errorf("a GIF kept as it was sent: located is %t, want %t, and %v, or it has changed", m.Located, tc.want, err)
		}
	}
}
