package library

import (
	"bytes"
	"encoding/binary"
	"slices"
	"strings"
	"testing"
)

// flat returns the bytes of a unit without those that keep it from looking
// like the start of another, and whether nothing in it does.
func flat(unit []byte) (out []byte, ok bool) {
	ok = true
	zeros := 0
	for i, c := range unit {
		if zeros >= 2 && (c <= 2 || c == 3 && i+1 < len(unit) && unit[i+1] > 3) {
			ok = false
		}
		if zeros >= 2 && c == 3 {
			zeros = 0
			continue
		}
		if zeros++; c != 0 {
			zeros = 0
		}
		out = append(out, c)
	}
	return out, ok
}

// quiet returns the samples in b with stars for what their messages say to
// their maker alone. u says how they are made of units.
func quiet(b []byte, u *units) string {
	if u == nil {
		return string(b)
	}
	if u.jpeg {
		return images(b)
	}
	var out []byte
	for len(b) > 0 {
		size := binary.BigEndian.Uint32(append(make([]byte, 4-u.width), b[:u.width]...))
		unit := b[u.width:][:size]
		out, b = append(out, b[:u.width]...), b[u.width+int64(size):]
		head := 1
		switch {
		case size == 0 || !u.h265 && unit[0]&31 != 6 || u.h265 && unit[0]>>1&63 != 39 && unit[0]>>1&63 != 40:
			out = append(out, unit...)
			continue
		case u.h265:
			head = 2
		}
		unit, _ = flat(unit)
		at := head
		number := func() (n int) {
			for ; unit[at] == 0xff; at++ {
				n += 255
			}
			at++
			return n + int(unit[at-1])
		}
		for at < len(unit) && strings.TrimRight(string(unit[at:]), "\x00") != "\x80" {
			kind, size := number(), number()
			says := unit[at : at+size]
			if kind == 5 && !strings.HasPrefix(string(says), encoder+"x264 - core ") {
				for i := range says {
					if i >= 16 || size < 16 {
						says[i] = '*'
					}
				}
			}
			at += size
		}
		out = append(out, unit...)
	}
	return string(out)
}

// images returns the pictures in JPEG that b holds, with stars for what goes
// with them.
func images(b []byte) string {
	out := slices.Clone(b)
	for i := 0; i+4 <= len(b); {
		switch m := b[i+1]; {
		case b[i] != 0xff || m == 0 || m == 0xff || m >= 0xd0 && m <= 0xd9:
			i++
			if b[i-1] == 0xff && m != 0xff {
				i++
			}
		default:
			n := int(binary.BigEndian.Uint16(b[i+2:]))
			if m >= 0xe0 && m != 0xe2 {
				for j := i + 4; j < i+2+n; j++ {
					out[j] = '*'
				}
			}
			i += 2 + n
		}
	}
	return string(out)
}

// filmed is a video whose pictures are coded in H.264 or H.265, with the
// units given in the first sample, before its picture and after it.
func filmed(codec string, width int, record []byte, before, after []string) film {
	lengths := func(units ...string) string {
		var b []byte
		for _, u := range units {
			b = append(b, binary.BigEndian.AppendUint32(nil, u32(len(u)))[4-width:]...)
			b = append(b, u...)
		}
		return string(b)
	}
	picture := "\x65the picture"
	if strings.HasPrefix(codec, "h") {
		picture = "\x26\x01the picture"
	}
	f := walk()
	f.clips[0].codec, f.clips[0].entry = codec, visual(record)
	f.clips[0].chunks = [][]string{
		{lengths(slices.Concat(before, []string{picture}, after)...), lengths(picture + " two")},
		{lengths(picture+" three", ""), lengths(slices.Concat([]string{picture + " four"}, after)...)},
	}
	return f
}

// TestStripInsidePictures checks that what a camera writes among the
// pictures themselves goes, and that they stay.
func TestStripInsidePictures(t *testing.T) {
	long := strings.Repeat("at "+place+" ", 30)                // whose size takes several bytes
	numbers := string(slices.Concat(traces()...)) + "\x00\x00" // which are full of zeros
	for _, tc := range []struct {
		name   string
		codec  string
		width  int
		record []byte
		at     []string // units before the picture
		after  []string
		stay   []string // units that do not change
	}{
		{name: "H.264", codec: "avc1", width: 4, record: avcC(4, "gsps"), at: []string{
			"\x09\xf0",
			messages(sei264, message(5, maker+place)),
			messages(sei264, message(1, "\x01\x02"), message(5, maker+long), message(6, "\x01"), message(5, maker+place)),
			messages(sei264, message(5, maker+numbers), message(4, "\xb5\x00\x31GA94 words")),
			messages(sei264, message(5, maker+place+"\x00\x00"), message(1, "\x01\x02")), // a 3 comes between them
			messages(sei264, message(5, maker[:14]+"\x00\x00"+"\x00\x00\x01"+place), message(4, "\xb5")),
		}},
		{name: "H.264 with its parameters among the pictures", codec: "avc3", width: 2, record: avcC(2), at: []string{
			"gsps", messages(sei264, message(5, maker+place)),
		}},
		{name: "H.264 with a message among its parameters", codec: "avc1", width: 4,
			record: avcC(4, "gsps", messages(sei264, message(5, maker+place)))},
		{name: "H.264 of an encoder that readers know", codec: "avc1", width: 4, record: avcC(4, "gsps"), at: []string{
			messages(sei264, message(5, encoder+built)),
			messages(sei264, message(5, encoder+place)),
		}, stay: []string{messages(sei264, message(5, encoder+built))}},
		{name: "a message without its identifier", codec: "avc1", width: 1, record: avcC(1, "gsps"), at: []string{
			messages(sei264, message(5, "12.3456 N")),
		}},
		{name: "H.265", codec: "hvc1", width: 4, record: hvcC(4), at: []string{
			messages(sei265, message(5, maker+place), message(137, "the light of the scene")),
			messages(sei265, message(5, maker+numbers)),
		}, after: []string{messages(after265, message(132, "a sum"), message(5, maker+long))}},
		{name: "H.265 with its parameters among the pictures", codec: "hev1", width: 4, record: hvcC(4), at: []string{
			messages(sei265, message(5, maker+place)),
		}},
		{name: "H.265 with a message among its parameters", codec: "hvc1", width: 4,
			record: hvcC(4, messages(sei265, message(5, maker+place)))},
		{name: "H.265 of Dolby Vision", codec: "dvh1", width: 4, record: hvcC(4), at: []string{
			messages(sei265, message(5, maker+place)),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := filmed(tc.codec, tc.width, tc.record, tc.at, tc.after)
			f.clips = f.clips[:2] // and nothing else tells the place
			f.clips[0].extra, f.moov, f.after = nil, nil, nil
			b := f.bytes()
			after := stripped(t, b)
			if len(after) != len(b) {
				t.Fatalf("%d bytes are left of %d", len(after), len(b))
			}
			for _, u := range slices.Concat(tc.at, tc.after) {
				at := bytes.Index(b, []byte(u))
				was, _ := flat([]byte(u))
				is, ok := flat(after[at : at+len(u)])
				if !ok {
					t.Errorf("the unit % x looks like several", after[at:at+len(u)])
				}
				if len(was) != len(is) {
					t.Errorf("a unit of %d bytes has %d", len(was), len(is))
					continue
				}
				if slices.Contains(tc.stay, u) != bytes.Equal(was, is) && strings.Contains(u, "\x05") {
					t.Errorf("the unit % x became % x", was, is)
				}
				// Apart from what a maker says after its name, all is the same.
				for _, k := range []string{maker, "\xb5\x00\x31GA94 words", "the light of the scene", "a sum", built} {
					if bytes.Count(was, []byte(k)) != bytes.Count(is, []byte(k)) {
						t.Errorf("%q is gone", k)
					}
				}
			}
			for _, k := range []string{"the picture", "the picture two", "the picture three", "the picture four", "sound 1 sound 2 "} {
				if !bytes.Contains(after, []byte(k)) {
					t.Errorf("%q is gone", k)
				}
			}
			if !bytes.Contains(tc.record, []byte(maker)) && !bytes.Contains(after, tc.record) {
				t.Error("the parameters of the pictures have changed")
			}
		})
	}
}

// TestPicturesThatDoNotAddUp checks that a video whose pictures Cahut cannot
// follow stays as it is.
func TestPicturesThatDoNotAddUp(t *testing.T) {
	// More messages than any film has, made to keep the server busy.
	crumbs := strings.Repeat(unit("\x06\x05\x11"+strings.Repeat("i", 16)+"a\x80"), maxPieces/2+1)
	busy := coded("avc1", crumbs, crumbs)
	busy.clips[0].entry = visual(avcC(4, "gsps"))
	gps := messages(sei264, message(5, maker+place))
	short := func(units ...string) film { // whose samples end in the middle of a unit
		f := filmed("avc1", 4, avcC(4, "gsps"), units, nil)
		f.clips[0].chunks[1][1] += "\x00\x00\x00\x09\x65"
		return f
	}
	twice := filmed("avc1", 4, avcC(4, "gsps"), []string{gps}, nil)
	twice.clips[0].entry += string(avcC(2, "gsps"))
	bare := filmed("avc1", 4, nil, []string{gps}, nil)
	for name, f := range map[string]film{
		"a unit longer than its sample":      short(gps),
		"units with lengths of another size": filmed("avc1", 2, avcC(4, "gsps"), []string{gps}, nil),
		"units with lengths of two sizes":    twice,
		"units with lengths of no size":      bare,
		"a message longer than its unit":     filmed("avc1", 4, avcC(4, "gsps"), []string{"\x06\x05\x40" + maker + place}, nil),
		"a unit that looks like two":         filmed("avc1", 4, avcC(4, "gsps"), []string{sei264 + message(5, maker+"\x00\x00\x01"+place) + "\x80"}, nil),
		"a message without a size":           filmed("avc1", 4, avcC(4, "gsps"), []string{"\x06\x05\xff\xff"}, nil),
		"parameters longer than their box":   filmed("avc1", 4, atom("avcC", "\x01\x64\x00\x1f\xff\xe1\x00\x40gsps"), []string{gps}, nil),
		"messages in crumbs":                 busy,
		"parameters cut short":               filmed("hvc1", 4, atom("hvcC", "\x01"), []string{gps}, nil),
	} {
		untouched(t, name, f.bytes())
	}
}

// TestPicturesOverAnotherTrack checks a video whose two tracks share bytes:
// what goes from the one could be what the other needs.
func TestPicturesOverAnotherTrack(t *testing.T) {
	f := filmed("avc1", 4, avcC(4, "gsps"), []string{messages(sei264, message(5, maker+place))}, nil)
	f.clips = f.clips[:2] // which take turns
	for name, by := range map[string]int{
		"a sound that starts in a picture": -20,
		"a sound that ends in a picture":   8,
	} {
		b := f.bytes()
		sound := bytes.Index(b, []byte("mp4a"))
		table := b[sound+bytes.Index(b[sound:], []byte("stco"))+12:]
		binary.BigEndian.PutUint32(table, u32(int(binary.BigEndian.Uint32(table))+by))
		untouched(t, name, b)
	}
}

// TestSeveralDescriptions checks a track whose pictures are described more
// than once, as when a video is made of two.
func TestSeveralDescriptions(t *testing.T) {
	gps := messages(sei264, message(5, maker+place))
	other := func(codec string, record []byte) []byte { return atom(codec, 0, 1, visual(record)) }
	video := func(more []byte) []byte {
		f := filmed("avc1", 4, avcC(4, "gsps"), []string{gps}, nil)
		f.clips[0].more = [][]byte{more}
		return f.bytes()
	}
	b := video(other("avc1", avcC(4, "gother", gps)))
	want := playable(t, b)
	if after := stripped(t, b); !slices.Equal(playable(t, after), want) || !bytes.Contains(after, []byte("gother")) {
		t.Error("the pictures have changed")
	}
	untouched(t, "lengths of two sizes", video(other("avc1", avcC(2, "gsps"))))
	untouched(t, "pictures in H.264 and in H.265", video(other("hvc1", hvcC(4))))
	untouched(t, "pictures in H.264 and in another codec", video(other("jpeg", nil)))

	// A MOV may end the boxes of a description with zeros.
	for _, zeros := range []int{4, 8, 12} {
		f := filmed("avc1", 4, slices.Concat(avcC(4, "gsps"), make([]byte, zeros)), []string{gps}, nil)
		stripped(t, f.bytes())
	}
}
