package library

import (
	"bytes"
	"encoding/binary"
)

// Cahut searches the pictures of a video in H.264, in H.265 and in JPEG. It
// says of one in any other format that it may tell where it was taken.
//
// The pictures of H.264 and H.265 are made of units, each after its length:
// parts of a picture, what reading them takes, and messages that go with
// them, known as SEI. One kind of message is for whoever makes a camera to
// write what they like, after an identifier of their own: some drones and
// cameras write there where they are, at each picture.
//
// Cahut writes over these messages in place. The units keep their lengths,
// so that nothing else changes, and it goes from one to the next without
// reading the pictures.

// unitBuffer is how much of the pictures Cahut reads at once: they are far
// longer than what it looks at in them.
const unitBuffer = 4 << 10

// maxMessages is the longest unit of messages, or description of how the
// pictures are coded, that Cahut reads, which it holds whole.
const maxMessages = 1 << 20

// ownMessage is the kind of the messages that hold anything, after an
// identifier of 16 bytes.
const ownMessage = 5

// The message that x264 writes names its version, which decoders read to
// work around the mistakes of old ones. No other encoder has its own read.
const (
	x264ID   = "\xdc\x45\xe9\xbd\xe6\xd9\x48\xb7\x96\x2c\xd8\x20\xd9\x23\xee\xef"
	x264Text = "x264 - core "
)

// units is how the samples of a track are made of units.
type units struct {
	h265  bool
	width int64 // the bytes that the length of each takes
	jpeg  bool  // they are not: each is a JPEG, or several
}

// unitCodecs are the codecs whose samples are made of units, and whether
// they are those of H.265. The last ones are those of Dolby Vision.
var unitCodecs = map[string]bool{
	"avc1": false, "avc2": false, "avc3": false, "avc4": false,
	"hvc1": true, "hvc2": true, "hev1": true, "hev2": true,
	"dva1": false, "dvav": false, "dvh1": true, "dvhe": true,
}

// head returns how many bytes come before the messages of the unit that
// starts with first, or zero when it holds none.
func (u units) head(first byte) int {
	if u.h265 {
		if kind := first >> 1 & 0x3f; kind == 39 || kind == 40 { // before the picture, and after it
			return 2
		}
	} else if first&0x1f == 6 {
		return 1
	}
	return 0
}

// eraseParameters erases what the descriptions of the pictures of t tell,
// and returns how they are made of units, or nil when they are not. All the
// descriptions of a track must agree.
func (t *track) eraseParameters(src *source, e *eraser) (*units, error) {
	if t.handler != "vide" {
		return nil, nil
	}
	h, err := src.field(t.stsd, 4, 4)
	if err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(h)
	var all *units
	off := t.stsd.body + 8
	for i := range n {
		b, err := src.box(off, t.stsd.end)
		if err != nil {
			return nil, err
		}
		u, err := src.eraseDescription(b, e)
		if err != nil {
			return nil, err
		}
		if i > 0 && (u == nil) != (all == nil) || i > 0 && u != nil && *u != *all {
			return nil, errForeign
		}
		all, off = u, b.end
	}
	return all, nil
}

// eraseDescription erases what one description of pictures tells. It returns
// nil for a format that Cahut does not search.
func (s *source) eraseDescription(b box, e *eraser) (*units, error) {
	if b.name == "jpeg" {
		return &units{jpeg: true}, nil
	}
	h265, ok := unitCodecs[b.name]
	if !ok {
		return nil, nil
	}
	name := "avcC"
	if h265 {
		name = "hvcC"
	}
	var u *units
	const fields = 78 // which every description of pictures has, before its boxes
	for off := b.body + fields; b.end-off >= 8; {
		h, err := s.bytes(off, 4)
		if err != nil {
			return nil, err
		}
		if binary.BigEndian.Uint32(h) == 0 { // the end of a list, in a MOV
			break
		}
		in, err := s.box(off, b.end)
		if err != nil {
			return nil, err
		}
		off = in.end
		if in.name != name {
			continue
		}
		if u != nil {
			return nil, errForeign
		}
		u = &units{h265: h265}
		if err := s.eraseRecord(in, e, u); err != nil {
			return nil, err
		}
	}
	if u == nil {
		return nil, errForeign
	}
	return u, nil
}

// eraseRecord erases what the units of b tell, an avcC or an hvcC, and reads
// how those of the samples are written.
func (s *source) eraseRecord(b box, e *eraser, u *units) error {
	n := b.end - b.body
	if n > maxMessages {
		return errForeign
	}
	record, err := s.copied(b.body, n)
	if err != nil {
		return err
	}
	at := 0
	// next returns the next n bytes of the record.
	next := func(n int) []byte {
		if n > len(record)-at {
			err = errForeign
			return make([]byte, n)
		}
		at += n
		return record[at-n : at]
	}
	list := func(n int) {
		for ; n > 0 && err == nil; n-- {
			unit := next(int(binary.BigEndian.Uint16(next(2))))
			if err == nil && len(unit) > 0 {
				err = e.messages(b.body+int64(at-len(unit)), unit, u.head(unit[0]))
			}
		}
	}
	if u.h265 {
		h := next(23)
		u.width = int64(h[21]&3) + 1
		for lists := int(h[22]); lists > 0 && err == nil; lists-- {
			list(int(binary.BigEndian.Uint16(next(3)[1:])))
		}
		return err
	}
	h := next(6)
	u.width = int64(h[4]&3) + 1
	list(int(h[5] & 0x1f))
	list(int(next(1)[0]))
	return err
}

// erasePictures erases what the samples of this chunk tell. One that Cahut
// does not understand to its end is foreign.
func (s *samples) erasePictures(src *source, e *eraser) error {
	at := s.at
	for i := range s.each {
		size, err := s.sizeOf(s.first + i)
		if err != nil {
			return err
		}
		if s.units.jpeg {
			err = e.photos(src, at, at+size)
		} else {
			err = e.units(src, at, at+size, *s.units)
		}
		if err != nil {
			return err
		}
		at += size
	}
	return nil
}

// photos erases what the images of a sample tell, which is a JPEG, or two
// when its lines come in two halves. Bytes that fill may follow each.
//
// Each image may have an EXIF, that a power cut may break: the video is then
// said to tell the place for good, as erase says.
func (e *eraser) photos(src *source, at, end int64) error {
	// Each sample costs a read of the file, however small.
	if err := src.piece(); err != nil {
		return err
	}
	// What follows the sample may be of another track.
	defer func(size int64) { src.size = size }(src.size)
	src.size = end
	for at < end {
		b, err := src.bytes(at, min(2, end-at))
		if err != nil {
			return err
		}
		switch {
		case string(b) == "\xff\xd8":
			if at, err = eraseJPEG(src, at, e); err != nil {
				return err
			}
		case b[0] == 0 || b[0] == 0xff:
			at++
		default:
			return errForeign
		}
	}
	return nil
}

// units erases what the units of a sample tell, which u describes.
func (e *eraser) units(src *source, at, end int64, u units) error {
	for at < end {
		h, err := src.bytes(at, min(u.width+1, end-at))
		if err != nil {
			return err
		}
		if int64(len(h)) < u.width {
			return errForeign
		}
		var n int64
		for _, c := range h[:u.width] {
			n = n<<8 | int64(c)
		}
		at += u.width
		if n > end-at {
			return errForeign
		}
		head := 0
		if n > 0 {
			head = u.head(h[u.width])
		}
		if n == 0 || head > 0 { // no encoder writes an empty one
			if err := src.piece(); err != nil {
				return err
			}
		}
		if head > 0 {
			if n > maxMessages {
				return errForeign
			}
			unit, err := src.copied(at, n)
			if err != nil {
				return err
			}
			if err := e.messages(at, unit, head); err != nil {
				return err
			}
		}
		at += n
	}
	return nil
}

// messages erases what the messages of a unit tell, at off in the file. They
// come after head bytes of it, or there are none when head is zero.
func (e *eraser) messages(off int64, unit []byte, head int) error {
	if head == 0 {
		return nil
	}
	changed, ok := eraseMessages(unit, head)
	if !ok {
		return errForeign
	}
	if !changed {
		return nil
	}
	return e.put(off, unit)
}

// eraseMessages writes over what the messages of a unit hold that only their
// maker reads, after its identifier. It reports whether it changed the unit,
// and whether it understands it to its end.
//
// No three bytes of a unit may look like the start of another: a 3 that is
// not of the messages comes after two zeros, before anything up to 3. These
// zeros and this 3 stay as they are, since the messages would have another
// length without them.
func eraseMessages(unit []byte, head int) (changed, ok bool) {
	if len(unit) < head {
		return false, false
	}
	added := func(i int) bool {
		return i >= 2 && i < len(unit) && unit[i] == 3 && unit[i-1] == 0 && unit[i-2] == 0
	}
	for i := 2; i < len(unit); i++ {
		if unit[i-2] == 0 && unit[i-1] == 0 && (unit[i] == 1 || unit[i] == 2) {
			return false, false
		}
	}
	at := head
	next := func() (byte, bool) {
		if added(at) {
			at++
		}
		if at >= len(unit) {
			return 0, false
		}
		at++
		return unit[at-1], true
	}
	number := func() (n int, ok bool) {
		for {
			c, ok := next()
			if !ok {
				return 0, false
			}
			if n += int(c); c != 0xff {
				return n, true
			}
		}
	}
	for !ended(unit[at:]) {
		kind, known := number()
		size, sized := number()
		if !known || !sized {
			return false, false
		}
		start, from := at, at
		var id [16]byte
		for i := range size {
			c, ok := next()
			if !ok {
				return false, false
			}
			if i < len(id) {
				id[i], from = c, at
			}
		}
		if kind != ownMessage {
			continue
		}
		if size < len(id) { // it has none, so that all of it goes
			from = start
		}
		if string(id[:]) == x264ID && bytes.HasPrefix(unit[from:at], []byte(x264Text)) {
			continue
		}
		for i := from; i < at; i++ {
			by := byte(0xff)
			switch {
			case added(i), added(i + 1), added(i + 2):
				continue
			case added(i - 1):
				by = 1
			}
			changed = changed || unit[i] != by
			unit[i] = by
		}
	}
	return changed, true
}

// ended reports whether no message is left in b: a bit ends them, and zeros
// may fill what follows.
func ended(b []byte) bool {
	if len(b) == 0 {
		return true
	}
	if b[0] != 0x80 {
		return false
	}
	for i := 1; i < len(b); i++ {
		if b[i] != 0 && (b[i] != 3 || i < 3 || b[i-1] != 0 || b[i-2] != 0) {
			return false
		}
	}
	return true
}
