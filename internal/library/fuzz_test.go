package library

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/gif"
	"slices"
	"strings"
	"testing"
)

// The files that these targets make come from anyone, and Cahut reads them
// in the process of its server. Run one for a minute with
//
//	go test ./internal/library -run '^$' -fuzz FuzzStripMovie -fuzztime 1m -parallel 4

func FuzzStripJPEG(f *testing.F) {
	f.Add(photoJPEG(6))
	f.Add(slices.Concat(photoJPEG(1), []byte(place)))
	f.Add(scans(3))
	f.Add(still(64, 100))
	f.Add(withSegments(jpegOf(sketch(8, 8)), segment(0xe0, "JFIF\x00\x01\x02\x01\x00\x48\x00\x48\x01\x01abc"+place)))
	f.Add(withSegments(jpegOf(sketch(8, 8)), segment(0xee, "Adobe\x00\x64\x00\x00\x00\x00\x01"+place)))
	f.Add(slices.Concat(jpegOf(sketch(8, 8))[:300], bytes.Repeat([]byte{0xff}, 300), []byte("\xd9"+place)))
	f.Fuzz(checkStrip)
}

func FuzzStripPNG(f *testing.F) {
	f.Add(photoPNG(6))
	f.Add(slices.Concat(photoPNG(1), []byte(place)))
	f.Fuzz(checkStrip)
}

func FuzzStripWebP(f *testing.F) {
	f.Add(photoWebP(f, 6))
	f.Add(readTestdata(f, "photo.webp"))
	f.Add(readTestdata(f, "drawing.webp"))
	f.Add(loopWebP(f))
	f.Fuzz(checkStrip)
}

// spoken is a video in H.264 or in H.265 whose pictures tell the place.
func spoken(h265 bool) []byte {
	if h265 {
		return filmed("hvc1", 4, hvcC(4, messages(sei265, message(5, maker+place))),
			[]string{messages(sei265, message(5, maker+place+"\x00\x00"), message(1, "\x01"))},
			[]string{messages(after265, message(132, "a sum"), message(5, maker+strings.Repeat(place, 12)))}).bytes()
	}
	return filmed("avc1", 4, avcC(4, "gsps", messages(sei264, message(5, maker+place))), []string{
		"\x09\xf0",
		messages(sei264, message(5, encoder+built)),
		messages(sei264, message(5, maker+string(slices.Concat(traces()...))+"\x00\x00\x00"), message(4, "\xb5words")),
	}, nil).bytes()
}

// inJPEG is a video whose pictures are in JPEG, two for each sample.
func inJPEG() []byte {
	gps := segment(0xe1, "Exif\x00\x00"+string(exif(binary.BigEndian, 1)))
	return coded("jpeg", framed(10, gps)+"\x00\x00"+framed(20, segment(0xfe, "CS=ITU601\x00"+place)), framed(30, segment(0xe5, place))).bytes()
}

func FuzzStripGIF(f *testing.F) {
	f.Add(loopGIF(f))
	f.Add(loopGIF(f, []byte(turns), extension(0xfe, place), xmpOfGIF()))
	f.Add(append(loopGIF(f, extension(0x01, "\x00\x00\x00\x00\x10\x00\x08\x00\x08\x08\x01\x00", place), extension(0xff, "PLACES", place)), place...))
	f.Fuzz(checkStrip)
}

func FuzzStripMovie(f *testing.F) {
	f.Add(inJPEG())
	f.Add(coded("mp4v", place, "a picture").bytes())
	f.Add(spoken(false))
	f.Add(spoken(true))
	for _, name := range []string{"uuid", "udta", "junk", "meta", "free"} {
		first := atom(name, place)
		f.Add(slices.Concat(first, movedBy(f, walk().bytes(), len(first))))
	}
	f.Add(slices.Concat(atom("styp", "msdh", 0), atom("moof", place), atom("mdat")))
	f.Add(walk().bytes())
	wide := walk()
	wide.wide, wide.between = true, "freeGPS "+place
	f.Add(wide.bytes())
	f.Add(readTestdata(f, "phone.mov"))
	f.Add(readTestdata(f, "phone.mp4"))
	f.Fuzz(checkStrip)
}

// FuzzStripNumbers changes numbers inside files that Cahut cleans, sizes,
// counts and addresses for the most part: bytes changed at random seldom
// make a file whose boxes still hold together. Each edit takes six bytes:
// where, how, and a value.
func FuzzStripNumbers(f *testing.F) {
	still := walk()
	still.between, still.clips = "freeGPS "+place, still.clips[:4]
	wide := walk()
	wide.wide = true
	sound := walk()
	sound.clips[1].codec, sound.clips[1].size, sound.clips[1].times = "sowt", 1, 1
	sound.clips[1].entry = string(make([]byte, 8)) + "\x00\x02\x00\x20" + string(make([]byte, 8))
	bases := [][]byte{
		still.bytes(), wide.bytes(), sound.bytes(), readTestdata(f, "phone.mov"),
		photoJPEG(6), photoPNG(6), photoWebP(f, 6), loopWebP(f), spoken(false), spoken(true),
		inJPEG(), coded("av01", place, "a picture").bytes(), loopGIF(f, []byte(turns), extension(0xfe, place), xmpOfGIF()),
	}
	for i := range bases {
		f.Add(byte(i), []byte{})
		f.Add(byte(i), []byte{0, 4, 2, 0, 1, 0, 1, 0, 6, 0, 0, 9})
	}
	f.Fuzz(func(t *testing.T, base byte, edits []byte) {
		b := slices.Clone(bases[int(base)%len(bases)])
		for ; len(edits) >= 6; edits = edits[6:] {
			at := int(binary.BigEndian.Uint16(edits)) % (len(b) - 8)
			how, value := edits[2], uint64(binary.BigEndian.Uint16(edits[4:]))
			width := 1 << (how & 3)
			was := make([]byte, 8)
			copy(was[8-width:], b[at:at+width])
			switch how >> 2 & 3 {
			case 0:
			case 1:
				value += binary.BigEndian.Uint64(was)
			case 2:
				value = binary.BigEndian.Uint64(was) - value
			case 3:
				value = ^value
			}
			copy(b[at:at+width], binary.BigEndian.AppendUint64(nil, value)[8-width:])
		}
		checkStrip(t, b)
	})
}

// checkStrip checks what holds for any bytes at all.
func checkStrip(t *testing.T, b []byte) {
	size := int64(len(b))
	f := &counted{memory: slices.Clone(b)}
	found, _, err := look(t.Context(), f, size)
	if err != nil {
		t.Fatalf("look fails: %v", err)
	}
	left, err := strip(t.Context(), f, size)
	if err != nil || left < 0 || left > size {
		t.Fatalf("strip gives %d of %d bytes and %v", left, size, err)
	}
	if limit := 40*size + 40*bufferSize; f.read > limit {
		t.Errorf("%d bytes are read of a file of %d", f.read, size)
	}
	if found != traceFound {
		if f.written > 0 || !bytes.Equal(f.memory, b) {
			t.Error("a file with nothing to erase has changed")
		}
		if found != traceClean && left != size {
			t.Errorf("a file that Cahut does not clean keeps %d of its %d bytes", left, size)
		}
		return
	}
	if len(f.memory) != len(b) {
		t.Fatal("the file has another length")
	}
	after := slices.Clone(f.memory)
	k, _ := kindOf(newSource(t.Context(), f, size, bufferSize))
	for _, n := range []int64{size, left} { // before the file is cut, and after
		now, still, err := look(t.Context(), f, n)
		if now != traceClean && (now != traceHidden || k != kindMovie) || still != left || err != nil {
			t.Errorf("once cleaned, the file is %d, with %d bytes of %d, and %v", now, still, left, err)
		}
	}
	if again, err := strip(t.Context(), f, size); again != left || err != nil || !bytes.Equal(f.memory, after) {
		t.Errorf("a second cleaning changes the file, or gives %d and %v, want %d", again, err, left)
	}

	if k == kindMovie {
		if got, want := playable(t, after), playable(t, b); !slices.Equal(got, want) {
			t.Errorf("the samples are %q, want %q", got, want)
		}
		return
	}
	if k == kindGIF {
		if c, err := gif.DecodeConfig(bytes.NewReader(b)); err == nil && c.Width*c.Height <= 1<<12 {
			was, err := gif.DecodeAll(bytes.NewReader(b))
			is, err2 := gif.DecodeAll(bytes.NewReader(after[:left]))
			if err == nil && (err2 != nil || !alike(was, is)) {
				t.Errorf("the images are not the same: %v", err2)
			}
		}
		return
	}
	if was := small(k, b); was != nil {
		if is := small(k, after[:left]); is == nil || !samePixels(was, is) {
			t.Error("the image is not the same")
		}
	}
}

// small decodes b unless it is large.
func small(k kind, b []byte) image.Image {
	c, err := decodeConfig(k, bytes.NewReader(b))
	if err != nil || c.Width*c.Height > 1<<14 {
		return nil
	}
	img, err := decode(k, bytes.NewReader(b))
	if err != nil {
		return nil
	}
	return img
}

// FuzzEraseMessages cleans the units that go with the pictures of a video,
// in H.264 and, when h265 is true, in H.265.
func FuzzEraseMessages(f *testing.F) {
	for _, m := range []string{
		message(5, maker+place), message(5, encoder+built), message(5, "short"),
		message(5, maker+place+"\x00\x00") + message(1, "\x01\x02"),
		message(5, maker[:14]+"\x00\x00\x00\x00\x01\x00\x00\x03") + message(4, "\xb5words"),
		message(300, strings.Repeat("a", 300)) + message(5, maker+strings.Repeat("\x00", 300)),
	} {
		f.Add([]byte(messages(sei264, m)), false)
		f.Add([]byte(messages(sei265, m)+"\x00\x00\x03\x00\x00\x03"), true)
	}
	f.Fuzz(func(t *testing.T, b []byte, h265 bool) {
		u := units{h265: h265, width: 4}
		if len(b) == 0 || u.head(b[0]) == 0 {
			return
		}
		was := slices.Clone(b)
		changed, ok := eraseMessages(b, u.head(b[0]))
		if !ok {
			return
		}
		if changed == bytes.Equal(b, was) {
			t.Errorf("% x became % x, and changed is %t", was, b, changed)
		}
		if got, want := quiet([]byte(unit(string(b))), &u), quiet([]byte(unit(string(was))), &u); got != want {
			t.Errorf("the messages are %q, want %q", got, want)
		}
		if _, fine := flat(was); fine {
			if _, fine = flat(b); !fine {
				t.Errorf("% x became % x, which looks like several units", was, b)
			}
		}
		once := slices.Clone(b)
		if changed, ok := eraseMessages(b, u.head(b[0])); changed || !ok || !bytes.Equal(b, once) {
			t.Errorf("a second time, % x became % x", once, b)
		}
	})
}

func FuzzCleanExif(f *testing.F) {
	f.Add(exif(binary.LittleEndian, 6))
	f.Add(exif(binary.BigEndian, 3))
	f.Add([]byte(exifPrefix + "\x00" + string(exif(binary.BigEndian, 8))))
	f.Fuzz(func(t *testing.T, b []byte) {
		was := slices.Clone(b)
		once, ok := cleanExif(b, false)
		if !bytes.Equal(b, was) {
			t.Fatal("cleanExif changes what it reads")
		}
		if !ok {
			return
		}
		if len(once) != len(b) {
			t.Fatalf("%d bytes become %d", len(b), len(once))
		}
		if got, want := orientation(once), orientation(b); got != want {
			t.Errorf("the orientation is %d, want %d", got, want)
		}
		half, ok := cleanExif(b, true)
		if whole, ok2 := cleanExif(half, false); !ok || !ok2 || !bytes.Equal(whole, once) {
			t.Errorf("cleaned in two times, it is %q, want %q", whole, once)
		}
		twice, ok := cleanExif(once, false)
		if !ok || !bytes.Equal(once, twice) {
			t.Error("cleaning it again changes it")
		}
	})
}

func FuzzThumbnail(f *testing.F) {
	for _, b := range [][]byte{
		photoJPEG(6), photoPNG(6), photoWebP(f, 6), readTestdata(f, "drawing.webp"), loopWebP(f), scans(3),
		jpegOf(sketch(700, 20)), pngOf(sketch(3, 900)), still(64, 100), still(1000, 20),
		[]byte("GIF89a\x02\x00\x02\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff,\x00\x00\x00\x00\x02\x00\x02\x00\x00\x02\x02\x84Q\x00;"),
	} {
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		w, h, thumb := thumbnail(t.Context(), bytes.NewReader(b), int64(len(b)))
		if thumb == nil {
			return
		}
		c, _, err := image.DecodeConfig(bytes.NewReader(thumb))
		if err != nil || c.Width > ThumbSide || c.Height > ThumbSide || c.Width > w || c.Height > h {
			t.Errorf("an image of %d × %d has a thumbnail of %d × %d, and %v", w, h, c.Width, c.Height, err)
		}
	})
}
