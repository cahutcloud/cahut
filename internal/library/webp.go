package library

import "encoding/binary"

// erasedPart is the name of a chunk that Cahut erased from a WebP: the one
// that the format gives to what fills.
const erasedPart = "JUNK"

// hasXMP is the bit that says, at the start of a WebP, that it has XMP.
const hasXMP = 1 << 2

// walkWebP calls visit for each chunk of a WebP, with its name and where its
// n bytes are, and returns where the image ends.
func walkWebP(src *source, visit func(name string, off, n int64) error) (int64, error) {
	b, err := src.bytes(4, 4)
	if err != nil {
		return 0, err
	}
	end := 8 + int64(binary.LittleEndian.Uint32(b))
	if end > src.size {
		return 0, errForeign
	}
	var filled bool
	err = walkChunks(src, 12, end, func(name string, off, n int64) error {
		filled = filled || name == "VP8 " || name == "VP8L" || name == "ANMF"
		return visit(name, off, n)
	})
	if err == nil && !filled {
		err = errForeign
	}
	return end, err
}

// walkChunks calls visit for each chunk between off and end.
func walkChunks(src *source, off, end int64, visit func(name string, off, n int64) error) error {
	for off < end {
		if err := src.piece(); err != nil {
			return err
		}
		if end-off < 8 {
			return errForeign
		}
		b, err := src.bytes(off, 8)
		if err != nil {
			return err
		}
		name, n := string(b[:4]), int64(binary.LittleEndian.Uint32(b[4:]))
		off += 8
		if n > end-off {
			return errForeign
		}
		if err := visit(name, off, n); err != nil {
			return err
		}
		off += n + n&1 // a byte fills an odd one, which some leave out at the end
	}
	return nil
}

// eraseWebP erases from a WebP every chunk that holds something else than
// the image, its colors, its animation and what cleanExif keeps. It returns
// where the image ends.
func eraseWebP(src *source, e *eraser) (int64, error) {
	junk := func(off, n int64) error {
		if err := e.put(off-8, []byte(erasedPart)); err != nil {
			return err
		}
		return e.zero(off, n)
	}
	return walkWebP(src, func(name string, off, n int64) error {
		switch name {
		case "VP8 ", "VP8L", "ALPH", "ANIM", "ICCP":
			return nil
		case "VP8X":
			if n < 10 {
				return errForeign
			}
			b, err := src.bytes(off, 1)
			if err != nil {
				return err
			}
			return e.put(off, []byte{b[0] &^ hasXMP})
		case "ANMF":
			if n < 16 {
				return errForeign
			}
			return walkChunks(src, off+16, off+n, func(name string, off, n int64) error {
				if name == "VP8 " || name == "VP8L" || name == "ALPH" {
					return nil
				}
				return junk(off, n)
			})
		case "EXIF":
			_, err := e.exif(src, off, n)
			return err
		}
		return junk(off, n)
	})
}

// readWebP reads what decoding a WebP takes. It fails on one that is not
// whole.
func readWebP(src *source) (picture, error) {
	p := picture{orientation: 1, perPixel: 1.5}
	_, err := walkWebP(src, func(name string, off, n int64) error {
		switch name {
		case "VP8L":
			p.perPixel = max(p.perPixel, 8) // an image, and the one that it is made from
		case "ALPH":
			p.perPixel = max(p.perPixel, 10.5) // the opacity is an image like the one above
		case "EXIF":
			if n > maxExif {
				return errForeign
			}
			b, err := src.copied(off, n)
			if err != nil {
				return err
			}
			p.orientation = orientation(b)
		}
		return nil
	})
	return p, err
}
