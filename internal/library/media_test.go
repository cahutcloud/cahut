package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"io"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// thumbOf returns what Cahut reads in b, and its thumbnail decoded.
func thumbOf(t *testing.T, b []byte) (media, image.Image) {
	t.Helper()
	m := read(t.Context(), onDisk(t, b), int64(len(b)))
	if m.Thumbnail == nil {
		t.Fatal("no thumbnail")
	}
	img, err := jpeg.Decode(bytes.NewReader(m.Thumbnail))
	if err != nil {
		t.Fatalf("the thumbnail is not a JPEG: %v", err)
	}
	return m, img
}

func section(b []byte) *io.SectionReader {
	return io.NewSectionReader(bytes.NewReader(b), 0, int64(len(b)))
}

func near(c color.Color, r, g, b uint32) bool {
	cr, cg, cb, _ := c.RGBA()
	off := func(a, b uint32) bool { return max(a>>8, b)-min(a>>8, b) > 32 }
	return !off(cr, r) && !off(cg, g) && !off(cb, b)
}

// corners is an image whose top is red, then green, and whose bottom is
// blue, then white.
func corners(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{255, 0, 0, 255}
			switch {
			case y >= h/2 && x >= w/2:
				c = color.RGBA{255, 255, 255, 255}
			case y >= h/2:
				c = color.RGBA{0, 0, 255, 255}
			case x >= w/2:
				c = color.RGBA{0, 255, 0, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func TestThumbnail(t *testing.T) {
	oriented := func(o uint16) []byte {
		return segment(0xe1, "Exif\x00\x00"+string(exif(binary.LittleEndian, o)))
	}
	photo := jpegOf(corners(4000, 3000))
	m, img := thumbOf(t, photo)
	if got := img.Bounds().Size(); got != image.Pt(640, 480) || m.Width != 4000 || m.Height != 3000 {
		t.Errorf("4000 × 3000 gives %d × %d and a thumbnail of %v, want 640 × 480", m.Width, m.Height, got)
	}
	m, img = thumbOf(t, withSegments(photo, oriented(6)))
	if got := img.Bounds().Size(); got != image.Pt(480, 640) || m.Width != 3000 || m.Height != 4000 {
		t.Errorf("turned, 4000 × 3000 gives %d × %d and a thumbnail of %v, want 480 × 640", m.Width, m.Height, got)
	}

	// Where the red, green, blue and white corners go, from the top left and
	// line by line, for each orientation.
	small := jpegOf(corners(160, 120))
	for o, want := range []string{1: "RGBW", 2: "GRWB", 3: "WBGR", 4: "BWRG", 5: "RBGW", 6: "BRWG", 7: "WGBR", 8: "GWRB"} {
		if o == 0 {
			continue
		}
		_, img := thumbOf(t, withSegments(small, oriented(uint16(o))))
		size := img.Bounds().Size()
		if o <= 4 && size != image.Pt(160, 120) || o > 4 && size != image.Pt(120, 160) {
			t.Errorf("orientation %d: the thumbnail has %v", o, size)
		}
		var got strings.Builder
		for _, y := range []int{size.Y / 4, size.Y * 3 / 4} {
			for _, x := range []int{size.X / 4, size.X * 3 / 4} {
				c := img.At(x, y)
				switch {
				case near(c, 255, 0, 0):
					got.WriteByte('R')
				case near(c, 0, 255, 0):
					got.WriteByte('G')
				case near(c, 0, 0, 255):
					got.WriteByte('B')
				case near(c, 255, 255, 255):
					got.WriteByte('W')
				default:
					got.WriteByte('?')
				}
			}
		}
		if got.String() != want {
			t.Errorf("orientation %d: the corners are %s, want %s", o, got.String(), want)
		}
	}
}

func TestThumbnailOfEachFormat(t *testing.T) {
	glass := image.NewNRGBA(image.Rect(0, 0, 900, 300)) // nothing but transparency
	line := image.NewGray(image.Rect(0, 0, 20_000, 3))
	palette := color.Palette{color.Black, color.RGBA{255, 0, 0, 255}}
	corner := image.NewPaletted(image.Rect(0, 0, 50, 40), palette)
	for i := range corner.Pix {
		corner.Pix[i] = 1
	}
	var loop bytes.Buffer
	err := gif.EncodeAll(&loop, &gif.GIF{
		Image: []*image.Paletted{corner}, Delay: []int{0},
		Config: image.Config{ColorModel: palette, Width: 100, Height: 80},
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		b        []byte
		w, h     int // of the image
		tw, th   int // of its thumbnail
		r, g, b8 uint32
		x, y     int // where this color is
	}{
		"a JPEG in grays":       {jpegOf(image.NewGray(image.Rect(0, 0, 700, 700))), 700, 700, 640, 640, 0, 0, 0, 5, 5},
		"a PNG over white":      {pngOf(glass), 900, 300, 640, 213, 255, 255, 255, 9, 9},
		"a PNG of 16 bits":      {pngOf(image.NewRGBA64(image.Rect(0, 0, 10, 20))), 10, 20, 10, 20, 255, 255, 255, 5, 5},
		"a long line":           {pngOf(line), 20_000, 3, 640, 1, 0, 0, 0, 320, 0},
		"a lossy WebP":          {readTestdata(t, "photo.webp"), 48, 32, 48, 32, 0, 0, 0, 0, 0},
		"a WebP with opacity":   {readTestdata(t, "drawing.webp"), 48, 32, 48, 32, 115, 0, 90, 23, 0},
		"a GIF on its canvas":   {loop.Bytes(), 100, 80, 100, 80, 255, 0, 0, 20, 20},
		"the canvas of the GIF": {loop.Bytes(), 100, 80, 100, 80, 255, 255, 255, 80, 70},
	} {
		m, img := thumbOf(t, tc.b)
		if m.Width != tc.w || m.Height != tc.h {
			t.Errorf("%s: it has %d × %d, want %d × %d", name, m.Width, m.Height, tc.w, tc.h)
		}
		if got := img.Bounds().Size(); got != image.Pt(tc.tw, tc.th) {
			t.Errorf("%s: the thumbnail has %v, want %d × %d", name, got, tc.tw, tc.th)
		}
		if c := img.At(tc.x, tc.y); !near(c, tc.r, tc.g, tc.b8) {
			t.Errorf("%s: the color at %d, %d is %v, want %d, %d, %d", name, tc.x, tc.y, c, tc.r, tc.g, tc.b8)
		}
	}
}

// bigPNG is a PNG that announces an image of w × h and holds none.
func bigPNG(w, h uint32, depth, colors, interlaced byte) []byte {
	head := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, w), h)
	head = append(head, depth, colors, 0, 0, interlaced)
	return slices.Concat([]byte(pngMagic), chunk("IHDR", string(head)), chunk("IDAT", "x\x9c\x03\x00"), chunk("IEND", ""))
}

// scans is a progressive JPEG that goes over a large image again and again.
func scans(n int) []byte {
	b := []byte("\xff\xd8")
	b = append(b, segment(0xc2, "\x08\x0f\xa0\x0f\xa0\x01\x01\x11\x00")...)
	return append(append(b, bytes.Repeat(append(segment(0xda, "\x01\x01\x00\x00\x00\x00"), 0, 0), n)...), 0xff, 0xd9)
}

// still is a progressive JPEG in grays, of side × side pixels, whose n scans
// say in a few bytes each that nothing changes in all of its blocks.
func still(side, n int) []byte {
	size := binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16(nil, u16(side)), u16(side))
	b := slices.Concat([]byte("\xff\xd8"),
		segment(0xc2, "\x08"+string(size)+"\x01\x01\x11\x00"),
		segment(0xdb, "\x00"+strings.Repeat("\x01", 64)),
		// One code of one bit, which announces 14 more: how many blocks stay
		// as they are.
		segment(0xc4, "\x10\x01"+string(make([]byte, 15))+"\xe0"))
	var bits, held int
	scan := segment(0xda, "\x01\x01\x00\x01\x3f\x00")
	put := func(v, width int) {
		for bits, held = bits<<width|v, held+width; held >= 8; held -= 8 {
			c := byte(bits >> (held - 8)) //nolint:gosec // the bits above are those of the bytes before
			if scan = append(scan, c); c == 0xff {
				scan = append(scan, 0)
			}
		}
	}
	for blocks := ((side + 7) / 8) * ((side + 7) / 8); blocks > 0; blocks -= 1<<15 - 1 {
		put(1<<14-1, 15)
	}
	put(0x7f, 7)
	return append(append(b, bytes.Repeat(scan, n)...), 0xff, 0xd9)
}

func TestBadImages(t *testing.T) {
	photo := jpegOf(sketch(2000, 1500))
	bad := map[string][]byte{
		"a JPEG cut short":                photo[:len(photo)/2],
		"a text":                          []byte("this is not a photo, whatever its name says"),
		"a PNG of 60,000 × 60,000":        bigPNG(60_000, 60_000, 8, 2, 0),
		"a PNG of 16 bits and 50 million": bigPNG(10_000, 5_000, 16, 6, 0),
		"a PNG in passes":                 bigPNG(10_000, 5_000, 8, 6, 1),
		"a PNG with no end of a side":     bigPNG(1<<20, 1, 8, 0, 0),
		"a PNG that holds nothing":        bigPNG(2_000, 2_000, 8, 2, 0)[:60],
		"a JPEG of a thousand scans":      scans(1000),
		"40 million pixels in 100 scans":  still(6320, 100),
		"a WebP of 16,384 × 16,384":       riff(part("VP8L", "\x2f\xff\xff\xff\x0f\x00")),
		"a GIF of 65,535 × 65,535":        []byte("GIF89a\xff\xff\xff\xff\x00\x00\x00,\x00\x00\x00\x00\xff\xff\xff\xff\x00\x08"),
		"a JPEG whose frame says nothing": append([]byte("\xff\xd8"), segment(0xc0, "")...),
	}
	files := map[string]media{}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for name, b := range bad {
		files[name] = read(t.Context(), onDisk(t, b), int64(len(b)))
	}
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; got >= 64<<20 {
		t.Errorf("reading them allocates %d MiB, want less than 64", got>>20)
	}
	for name, m := range files {
		if m.Thumbnail != nil {
			t.Errorf("%s has a thumbnail", name)
		}
	}
}

// The largest photos of a camera have a thumbnail, in as many scans as an
// encoder makes.
func TestFits(t *testing.T) {
	for _, tc := range []struct {
		width, height, scans int
		want                 bool
	}{
		{6000, 4000, 10, true},
		{4000, 3000, 41, true},
		{6320, 6320, 10, true},
		{6320, 6320, 13, false},
		{4000, 3000, 42, false},
		{100, 100, maxScans, true},
		{100, 100, maxScans + 1, false},
	} {
		c := image.Config{ColorModel: color.YCbCrModel, Width: tc.width, Height: tc.height}
		if got := (picture{perPixel: 1.5, scans: tc.scans}).fits(kindJPEG, c); got != tc.want {
			t.Errorf("%d × %d in %d scans fits: %t, want %t", tc.width, tc.height, tc.scans, got, tc.want)
		}
	}
}

// A WebP may hold the opacity of an image and the image, in any order:
// decoding it takes what the larger one does.
func TestReadWebP(t *testing.T) {
	opacity, exact := part("ALPH", "\x00"), part("VP8L", "\x2f\x00\x00\x00\x00")
	for _, b := range [][]byte{riff(opacity, exact), riff(exact, opacity), riff(opacity, exact, exact)} {
		p, err := readWebP(newSource(t.Context(), memory(b), int64(len(b)), bufferSize))
		if err != nil || p.perPixel != 10.5 {
			t.Errorf("a WebP takes %v bytes for each pixel, and %v, want 10.5", p.perPixel, err)
		}
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// A decoder stops when whoever waits for it goes, or when it takes too long.
func TestThumbnailStops(t *testing.T) {
	b := photoJPEG(1)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if m := read(ctx, onDisk(t, b), int64(len(b))); m.Thumbnail != nil {
		t.Error("a thumbnail is made for nobody")
	}
	for name, b := range map[string][]byte{"a photo": b, "a text": []byte("a text")} {
		if _, left, err := examine(ctx, onDisk(t, b), int64(len(b)), false, "", nil); !errors.Is(err, context.Canceled) || left != int64(len(b)) {
			t.Errorf("examine, for nobody, of %s = %d bytes, %v", name, left, err)
		}
	}

	// Whoever waits goes while an image is being decoded, one that takes few
	// bytes and a lot of time.
	slow := still(1600, 100)
	ctx, cancel = context.WithCancel(t.Context())
	given := 0
	_, err := decode(kindJPEG, &sipReader{BoundReader{ctx, readerFunc(func(p []byte) (int, error) {
		n := copy(p, slow[given:])
		if given += n; given > len(slow)/4 {
			cancel()
		}
		return n, nil
	})}})
	if !errors.Is(err, context.Canceled) || given > len(slow)/2 {
		t.Errorf("the decoder goes on for nobody: it read %d bytes of %d, and gives %v", given, len(slow), err)
	}

	// It takes too long.
	if _, _, thumb := thumbnail(t.Context(), bytes.NewReader(slow), int64(len(slow))); thumb == nil {
		t.Error("the image of the test has no thumbnail, however long it may take")
	}
	most := decodeTime
	decodeTime = time.Millisecond
	w, h, thumb := thumbnail(t.Context(), bytes.NewReader(slow), int64(len(slow)))
	decodeTime = most
	if w != 1600 || h != 1600 || thumb != nil {
		t.Errorf("an image that takes too long: %d × %d, a thumbnail of %d bytes", w, h, len(thumb))
	}

	// Another image is being decoded: this one waits for its turn.
	decoding <- struct{}{}
	made := make(chan []byte)
	go func() { made <- firstImage(t.Context(), section(b)) }()
	select {
	case <-made:
		t.Error("two images are decoded at a time")
	case <-time.After(50 * time.Millisecond):
	}
	<-decoding
	if thumb := <-made; thumb == nil {
		t.Error("the image that waited has no thumbnail")
	}

	// It does not wait for ever: its file comes in without a thumbnail.
	wait := decodeWait
	t.Cleanup(func() { decodeWait = wait })
	decodeWait = 10 * time.Millisecond
	decoding <- struct{}{}
	defer func() { <-decoding }()
	m, _, err := examine(t.Context(), onDisk(t, b), int64(len(b)), false, "", nil)
	if err != nil || m.Thumbnail != nil || m.Width != 48 || m.Height != 32 {
		t.Errorf("a photo that waited for too long: %d × %d, a thumbnail of %d bytes, %v", m.Width, m.Height, len(m.Thumbnail), err)
	}
}

func TestFirstImage(t *testing.T) {
	first := withSegments(jpegOf(sketch(1280, 720)), segment(0xfe, place))
	thumb := firstImage(t.Context(), section(first))
	config, err := jpeg.DecodeConfig(bytes.NewReader(thumb))
	if err != nil || config.Width != 640 || config.Height != 360 {
		t.Fatalf("the thumbnail has %d × %d, and %v, want 640 × 360", config.Width, config.Height, err)
	}
	if tells(thumb) {
		t.Error("the thumbnail tells where the video was taken")
	}
	for name, b := range map[string][]byte{
		"nothing": nil, "a text": []byte("no image"), "half an image": first[:len(first)/2],
		"more than 512 KiB": append(slices.Clone(first), make([]byte, maxThumbnail)...),
	} {
		if thumb := firstImage(t.Context(), section(b)); thumb != nil {
			t.Errorf("%s gives a thumbnail", name)
		}
	}
}

func TestWarnings(t *testing.T) {
	video := func(codec string) []byte {
		f := walk()
		f.clips[0].codec = codec
		return f.bytes()
	}
	for name, tc := range map[string]struct {
		b    []byte
		want string
	}{
		"a HEIC":                         {atom("ftyp", "heic", 0, "mif1heic"), "heic"},
		"a HEIC of ten bits":             {atom("ftyp", "heix", 0), "heic"},
		"a HEIC that names HEIF first":   {atom("ftyp", "mif1", 0, "mif1heic"), "heic"},
		"a HEIC with a brand of its own": {atom("ftyp", "MiHE", 0, "mif1heic"), "heic"},
		"an AVIF":                        {atom("ftyp", "avif", 0, "mif1miaf"), ""},
		"a JPEG":                         {photoJPEG(1), ""},
		"a video in hvc1":                {video("hvc1"), "hevc"},
		"a video in hev1":                {video("hev1"), "hevc"},
		"a video in fragments":           {append(video("hvc1"), atom("moof")...), "hevc"},
		"a video in H.264":               {video("avc1"), ""},
	} {
		if m := read(t.Context(), onDisk(t, tc.b), int64(len(tc.b))); m.Warning != tc.want {
			t.Errorf("%s: the warning is %q, want %q", name, m.Warning, tc.want)
		}
	}
}

func TestOriginalsKeepLocation(t *testing.T) {
	first := jpegOf(sketch(64, 48))
	for name, tc := range map[string]struct {
		b       []byte
		located bool
	}{
		"a photo":            {append(photoJPEG(6), place...), true},
		"a photo of nowhere": {jpegOf(sketch(48, 32)), true},
		"a video":            {walk().bytes(), true},
		"a text":             {[]byte(place), false},
	} {
		f := onDisk(t, tc.b)
		m, left, err := examine(t.Context(), f, int64(len(tc.b)), true, "", section(first))
		if err != nil || left != int64(len(tc.b)) || sha256.Sum256(held(t, f)) != sha256.Sum256(tc.b) {
			t.Errorf("%s: the original is not kept as it was sent: %d bytes, %v", name, left, err)
		}
		if m.Located != tc.located {
			t.Errorf("%s: Located is %t, want %t", name, m.Located, tc.located)
		}

		// Without the originals, the same file is cleaned.
		m, left, err = examine(t.Context(), f, int64(len(tc.b)), false, "", section(first))
		if err != nil || m.Located || tc.located && tells(held(t, f)) {
			t.Errorf("%s: cleaned, it gives %v, Located is %t", name, err, m.Located)
		}
		if name == "a photo" && left != int64(len(tc.b)-len(place)) {
			t.Errorf("%s: %d bytes are left, want what follows the image cut", name, left)
		}
		if want := name != "a text"; (m.Thumbnail != nil) != want {
			t.Errorf("%s: it has a thumbnail: %t, want %t", name, !want, want)
		}
	}
}

func TestErasedChunksKeepTheirChecksums(t *testing.T) {
	b := memory(photoPNG(6))
	if _, err := strip(t.Context(), b, int64(len(b))); err != nil {
		t.Fatal(err)
	}
	for at := len(pngMagic); at < len(b); {
		n := int(binary.BigEndian.Uint32(b[at:]))
		if got, want := binary.BigEndian.Uint32(b[at+8+n:]), crc32.ChecksumIEEE(b[at+4:at+8+n]); got != want {
			t.Errorf("the checksum of %s is %x, want %x", b[at+4:at+8], got, want)
		}
		at += 12 + n
	}
}
