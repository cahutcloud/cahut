package library

import (
	"bytes"
	"encoding/binary"
)

// The markers of a JPEG that Cahut looks at.
const (
	markerSOF0 = 0xc0 // of the frame of a baseline image
	markerSOF2 = 0xc2 // of that of a progressive one
	markerDHT  = 0xc4
	markerJPG  = 0xc8 // reserved
	markerDAC  = 0xcc
	markerRST0 = 0xd0
	markerRST7 = 0xd7
	markerEOI  = 0xd9
	markerSOS  = 0xda
	markerDRI  = 0xdd
	markerAPP0 = 0xe0
	markerCOM  = 0xfe
)

// colorsOfVideo is the comment that says that the colors of a JPEG have the
// range of those of a video, which decoders read.
const colorsOfVideo = "CS=ITU601"

// walkJPEG calls visit for each segment of the JPEG that starts at off, with
// its marker and where its n bytes are, and returns where the image ends.
func walkJPEG(src *source, off int64, visit func(marker byte, off, n int64) error) (int64, error) {
	var framed, scanned bool
	off += 2 // the marker of the start
	for {
		if err := src.piece(); err != nil {
			return 0, err
		}
		b, err := src.bytes(off, 2)
		if err != nil {
			return 0, err
		}
		marker := b[1]
		switch {
		case b[0] != 0xff:
			return 0, errForeign
		case marker == 0xff: // one that fills
			off++
			continue
		case marker == markerEOI && scanned:
			return off + 2, nil
		case marker >= markerSOF0 && marker < markerRST0 && marker != markerJPG:
			if marker != markerDHT && marker != markerDAC {
				if framed {
					return 0, errForeign // an image in several sizes
				}
				framed = true
			}
		case marker == markerSOS && framed:
			scanned = true
		case marker > markerSOS && marker <= markerDRI, marker >= markerAPP0 && marker < markerAPP0+16, marker == markerCOM:
		default:
			return 0, errForeign
		}
		if b, err = src.bytes(off+2, 2); err != nil {
			return 0, err
		}
		n := int64(binary.BigEndian.Uint16(b)) - 2
		off += 4
		if n < 0 || n > src.size-off {
			return 0, errForeign
		}
		if err := visit(marker, off, n); err != nil {
			return 0, err
		}
		off += n
		if marker == markerSOS {
			if off, err = endOfScan(src, off); err != nil {
				return 0, err
			}
		}
	}
}

// endOfScan returns where the coded data at off ends, at the next marker
// that is not one of its own.
func endOfScan(src *source, off int64) (int64, error) {
	for {
		if _, err := src.bytes(off, 2); err != nil { // the marker takes two
			return 0, err
		}
		b, err := src.some(off, src.size-off)
		if err != nil {
			return 0, err
		}
		i := 0
		for i+1 < len(b) {
			if b[i] != 0xff {
				next := bytes.IndexByte(b[i:], 0xff)
				if next < 0 {
					next = len(b) - i
				}
				i += next
				continue
			}
			switch next := b[i+1]; {
			case next == 0, next >= markerRST0 && next <= markerRST7:
				i += 2
			case next == 0xff: // one that fills
				i++
			default:
				return off + int64(i), nil
			}
		}
		off += int64(i)
	}
}

// eraseJPEG erases from the JPEG that starts at off every segment that holds
// something else than the image, its colors and what cleanExif keeps, and
// returns where the image ends. An erased segment keeps its marker and its
// length, over zeros, which no reader takes for anything.
func eraseJPEG(src *source, off int64, e *eraser) (int64, error) {
	return walkJPEG(src, off, func(marker byte, off, n int64) error {
		if marker < markerAPP0 {
			return nil
		}
		b, err := src.bytes(off, min(n, 12))
		if err != nil {
			return err
		}
		is := func(m byte, name string) bool {
			return marker == m && bytes.HasPrefix(b, []byte(name))
		}
		var keep int64
		switch {
		case is(markerAPP0+2, "ICC_PROFILE\x00"):
			keep = n
		case is(markerAPP0, "JFIF\x00"), is(markerAPP0+14, "Adobe"):
			// The version and the density of the one, and how the other says
			// the colors, take 12 bytes. After them, a JFIF has the size of a
			// small image, in two bytes, and the image. Then comes anything.
			keep = 12
		case is(markerCOM, colorsOfVideo):
			keep = int64(len(colorsOfVideo))
		case is(markerAPP0+1, exifPrefix):
			_, err := e.exif(src, off, n)
			return err
		}
		keep = min(keep, n)
		return e.zero(off+keep, n-keep)
	})
}

// readJPEG reads what decoding a JPEG takes. It fails on one that is not
// whole.
func readJPEG(src *source) (picture, error) {
	p := picture{orientation: 1}
	var turned bool
	_, err := walkJPEG(src, 0, func(marker byte, off, n int64) error {
		switch {
		case marker == markerSOS:
			p.scans++
		case marker == markerAPP0+1 && !turned:
			b, err := src.copied(off, n)
			if err != nil {
				return err
			}
			if turned = bytes.HasPrefix(b, []byte(exifPrefix)); turned {
				p.orientation = orientation(b)
			}
		case marker >= markerSOF0 && marker < markerRST0 && marker != markerDHT && marker != markerDAC:
			b, err := src.bytes(off, n)
			if err != nil {
				return err
			}
			p.perPixel, err = sampling(b, marker == markerSOF2)
			return err
		}
		return nil
	})
	return p, err
}

// sampling returns how many bytes the decoder holds for each pixel of the
// JPEG whose frame is b.
func sampling(b []byte, progressive bool) (float64, error) {
	if len(b) < 6 || len(b) != 6+3*int(b[5]) || b[5] == 0 {
		return 0, errForeign
	}
	colors := b[6:]
	var values, h, v int
	for c := colors; len(c) > 0; c = c[3:] {
		ch, cv := int(c[1]>>4), int(c[1]&15)
		if ch == 0 || cv == 0 {
			return 0, errForeign
		}
		values, h, v = values+ch*cv, max(h, ch), max(v, cv)
	}
	// The colors of a photo mostly have fewer values than its light. The
	// decoder keeps them so in the usual cases, and spreads them in others.
	coded := float64(values) / float64(h*v)
	held := float64(b[5])
	if b[5] == 3 && int(colors[1]) == h<<4|v && colors[4] == colors[7] && v <= 2*int(colors[4]&15) {
		held = coded
	}
	if progressive {
		held += 4 * coded // the coefficients of every scan, until the last
	}
	return held, nil
}
