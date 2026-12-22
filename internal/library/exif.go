package library

import (
	"bytes"
	"encoding/binary"
	"slices"
)

// A camera writes what it knows of a photo in EXIF: a small TIFF file, made
// of directories of entries, which a JPEG, a PNG and a WebP carry each in
// its own way. Cahut makes it again in place with the entries that it keeps,
// each where it stood, and zeros around them: the GPS directory goes, with
// the notes of the maker, the texts that people or applications write, the
// thumbnail, and whatever no entry names.

// maxExif is the largest EXIF that Cahut reads, which it holds whole.
const maxExif = 1 << 20

// maxEntry is the largest value that Cahut keeps in one entry: the names of
// a camera and of its lens are far shorter.
const maxEntry = 4096

const (
	tagOrientation = 0x0112
	tagExif        = 0x8769 // where the second directory is
)

// photoTags are the entries that Cahut keeps in the first directory.
var photoTags = []uint16{
	0x010f, 0x0110, // the make and the model of the camera
	tagOrientation,
	0x011a, 0x011b, 0x0128, // the resolution
	0x0131,         // the software
	0x0132,         // the date
	0x013b, 0x8298, // the author and their rights
	0x013e, 0x013f, 0x0211, 0x0213, 0x0214, // the colors
	tagExif,
}

// shotTags are those that it keeps in the second one.
var shotTags = []uint16{
	0x829a, 0x829d, 0x8822, 0x8824, 0x8827, 0x8830, 0x8831, 0x8832, 0x8833, 0x8834, 0x8835, // the exposure
	0x9000, 0xa000, // the versions of the format
	0x9003, 0x9004, 0x9010, 0x9011, 0x9012, 0x9290, 0x9291, 0x9292, // the dates
	0x9101, 0x9102, 0xa001, 0xa002, 0xa003, // the image
	0x9201, 0x9202, 0x9203, 0x9204, 0x9205, 0x9206, 0x9207, 0x9208, 0x9209, 0x920a, 0x9214, // the settings of the shot
	0xa20e, 0xa20f, 0xa210, 0xa215, 0xa217, 0xa300, 0xa301, 0xa302,
	0xa401, 0xa402, 0xa403, 0xa404, 0xa405, 0xa406, 0xa407, 0xa408, 0xa409, 0xa40a, 0xa40c, 0xa460,
	0xa432, 0xa433, 0xa434, // the lens
}

// typeSizes are the sizes of the types of TIFF, by their number.
var typeSizes = [...]int64{1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 6: 1, 7: 1, 8: 2, 9: 4, 10: 8, 11: 4, 12: 8, 13: 4}

// exifPrefix comes before EXIF in a JPEG, and by mistake elsewhere.
const exifPrefix = "Exif\x00"

// tiff is a TIFF block and the order of its bytes.
type tiff struct {
	b     []byte
	order binary.ByteOrder
}

// withoutPrefix returns b after exifPrefix, and the byte that ends it, if
// it has them.
func withoutPrefix(b []byte) []byte {
	if len(b) > len(exifPrefix) && string(b[:len(exifPrefix)]) == exifPrefix {
		return b[len(exifPrefix)+1:]
	}
	return b
}

// openTIFF returns the TIFF block that b is.
func openTIFF(b []byte) (tiff, bool) {
	if len(b) < 8 {
		return tiff{}, false
	}
	switch string(b[:4]) {
	case "II*\x00":
		return tiff{b, binary.LittleEndian}, true
	case "MM\x00*":
		return tiff{b, binary.BigEndian}, true
	}
	return tiff{}, false
}

// directory is one of its directories, with the bytes that it takes.
type directory struct {
	at, end int64
	entries []byte // of 12 bytes each
}

// each calls visit with the entries of d, until it returns false.
func (d directory) each(visit func(entry []byte) bool) {
	for e := d.entries; len(e) >= 12; e = e[12:] {
		if !visit(e[:12]) {
			return
		}
	}
}

// directory reads the directory at at.
func (t tiff) directory(at uint32) (directory, bool) {
	size := int64(len(t.b))
	d := directory{at: int64(at)}
	if d.at < 8 || d.at > size-2 {
		return d, false
	}
	first := d.at + 2
	d.end = first + 12*int64(t.order.Uint16(t.b[d.at:]))
	if d.end > size {
		return d, false
	}
	d.entries = t.b[first:d.end]
	// The address of the next directory follows, but for a few cameras that
	// leave it out at the end.
	d.end = min(d.end+4, size)
	return d, true
}

// orientation returns how to turn the photo whose EXIF is b, from 1, as it
// is, to 8.
func orientation(b []byte) int {
	upright := 1
	t, ok := openTIFF(withoutPrefix(b))
	if !ok {
		return upright
	}
	d, _ := t.directory(t.order.Uint32(t.b[4:]))
	d.each(func(e []byte) bool {
		if o := t.orientation(e); o > 0 {
			upright = o
			return false
		}
		return true
	})
	return upright
}

// orientation returns the orientation that the entry e gives, or zero when
// it gives none that makes sense.
func (t tiff) orientation(e []byte) int {
	if t.order.Uint16(e) != tagOrientation || t.order.Uint32(e[4:]) != 1 {
		return 0
	}
	var v uint32
	switch t.order.Uint16(e[2:]) {
	case 3:
		v = uint32(t.order.Uint16(e[8:]))
	case 4: // by mistake
		v = t.order.Uint32(e[8:])
	}
	if v > 8 {
		return 0
	}
	return int(v)
}

// links reports whether the entry e gives the address of the second
// directory.
func (t tiff) links(e []byte) bool {
	typ := t.order.Uint16(e[2:])
	return t.order.Uint16(e) == tagExif && (typ == 4 || typ == 13) && t.order.Uint32(e[4:]) == 1
}

// cleanExif returns b with nothing left that may tell a place, and the same
// length. It reports false when it cannot read it: without its EXIF, a
// photo taken upright would lie on its side.
//
// When first is true, what it keeps stays where it is, with zeros in place
// of the rest: no reader expects these among the entries of a directory,
// which have an order. Half of that and half of b still tell apart what
// Cahut keeps, while an entry that is half moved could take the place for
// the name of the lens. Nothing is left to tell when the entries move.
func cleanExif(b []byte, first bool) ([]byte, bool) {
	out := make([]byte, len(b))
	block := withoutPrefix(b)
	if len(block) < 8 || len(bytes.Trim(block, "\x00")) == 0 {
		return out, true // it has no room for anything, or is erased already
	}
	t, ok := openTIFF(block)
	if !ok {
		return nil, false
	}
	start := len(b) - len(block)
	copy(out, b[:start+8])
	made := tiff{out[start:], t.order}

	photo, ok := t.directory(t.order.Uint32(t.b[4:]))
	if !ok {
		return nil, false
	}
	var shot directory
	photo.each(func(e []byte) bool {
		if !t.links(e) {
			return true
		}
		shot, ok = t.directory(t.order.Uint32(e[8:]))
		ok = ok && (shot.end <= photo.at || shot.at >= photo.end)
		return false
	})
	if !ok {
		return nil, false
	}
	t.keep(made, first, photo, photoTags, photo, shot)
	if shot.at > 0 {
		t.keep(made, first, shot, shotTags, photo, shot)
	}
	return out, true
}

// keep writes in made the entries of d whose tags are in tags, and their
// values, where they stood. The directories of the block are in taken: a
// value that lies over one makes no sense. See cleanExif for stay.
func (t tiff) keep(made tiff, stay bool, d directory, tags []uint16, taken ...directory) {
	seen := make(map[uint16]bool, len(tags))
	next := d.at + 2
	each := next // where e is
	d.each(func(e []byte) bool {
		at := next
		if stay {
			at = each
		}
		each += 12
		tag, typ, count := t.order.Uint16(e), int(t.order.Uint16(e[2:])), int64(t.order.Uint32(e[4:]))
		if seen[tag] || !slices.Contains(tags, tag) || typ < 1 || typ >= len(typeSizes) || count > maxEntry {
			return true
		}
		size := count * typeSizes[typ]
		if size > maxEntry || tag == tagOrientation && t.orientation(e) == 0 || tag == tagExif && !t.links(e) {
			return true
		}
		value := made.b[at+8 : at+8+min(size, 4)]
		if size <= 4 {
			copy(value, e[8:])
		} else {
			from := int64(t.order.Uint32(e[8:]))
			if from < 8 || from > int64(len(t.b))-size {
				return true
			}
			for _, o := range taken {
				if from < o.end && from+size > o.at {
					return true
				}
			}
			copy(made.b[from:from+size], t.b[from:])
			copy(value, e[8:])
		}
		seen[tag] = true
		copy(made.b[at:at+8], e)
		next += 12
		return true
	})
	if stay {
		copy(made.b[d.at:d.at+2], t.b[d.at:])
		return
	}
	made.order.PutUint16(made.b[d.at:], uint16(len(seen))) //nolint:gosec // no more than tags, a few dozen
}
