package library

import (
	"encoding/binary"
	"hash/crc32"
)

const pngMagic = "\x89PNG\r\n\x1a\n"

// erasedChunk is the name of a chunk that Cahut erased: one that no reader
// knows, so that all skip it.
const erasedChunk = "caHt"

// walkPNG calls visit for each chunk of a PNG, with its name and where its n
// bytes are, between its name and its checksum. It returns where the image
// ends.
func walkPNG(src *source, visit func(name string, off, n int64) error) (int64, error) {
	var headed, filled bool
	off := int64(len(pngMagic))
	for {
		if err := src.piece(); err != nil {
			return 0, err
		}
		b, err := src.bytes(off, 8)
		if err != nil {
			return 0, err
		}
		n, name := int64(binary.BigEndian.Uint32(b)), string(b[4:])
		off += 8
		if n > src.size-off-4 || headed == (name == "IHDR") || name == "IHDR" && n != 13 || name == "IEND" && n != 0 {
			return 0, errForeign
		}
		headed = true
		for _, c := range b[4:] {
			if c|0x20 < 'a' || c|0x20 > 'z' {
				return 0, errForeign
			}
		}
		if err := visit(name, off, n); err != nil {
			return 0, err
		}
		off += n + 4
		switch name {
		case "IDAT":
			filled = true
		case "IEND":
			if !filled {
				return 0, errForeign
			}
			return off, nil
		}
	}
}

// erasePNG erases from a PNG every chunk that holds something else than the
// image, its colors, its animation, its date and what cleanExif keeps. It
// returns where the image ends.
func erasePNG(src *source, e *eraser) (int64, error) {
	return walkPNG(src, func(name string, off, n int64) error {
		switch name {
		case "IHDR", "PLTE", "IDAT", "IEND", "tRNS",
			"cHRM", "cICP", "cLLI", "gAMA", "iCCP", "mDCV", "sBIT", "sRGB",
			"bKGD", "hIST", "pHYs", "sPLT", "tIME",
			"acTL", "fcTL", "fdAT":
			return nil
		case "eXIf":
			b, err := e.exif(src, off, n)
			if err != nil {
				return err
			}
			return e.checksum(off+n, crc32.Update(crc32.ChecksumIEEE([]byte(name)), crc32.IEEETable, b))
		}
		if err := e.put(off-4, []byte(erasedChunk)); err != nil {
			return err
		}
		if err := e.zero(off, n); err != nil || e.done() {
			return err
		}
		sum := crc32.ChecksumIEEE([]byte(erasedChunk))
		for left := n; left > 0; left -= bufferSize {
			sum = crc32.Update(sum, crc32.IEEETable, zeros[:min(left, bufferSize)])
		}
		return e.checksum(off+n, sum)
	})
}

// checksum writes at off the checksum of a chunk.
func (e *eraser) checksum(off int64, sum uint32) error {
	return e.put(off, binary.BigEndian.AppendUint32(nil, sum))
}

// readPNG reads what decoding a PNG takes. It fails on one that is not
// whole.
func readPNG(src *source) (picture, error) {
	p := picture{orientation: 1}
	_, err := walkPNG(src, func(name string, off, n int64) error {
		switch name {
		case "IHDR":
			b, err := src.bytes(off, 13)
			if err != nil {
				return err
			}
			depth, colors, interlaced := b[8], b[9], b[12] != 0
			p.perPixel = 4
			if colors == 3 { // of a palette
				p.perPixel = 1
			}
			if depth == 16 {
				p.perPixel *= 2
			}
			if interlaced {
				p.perPixel *= 2 // each of its passes is an image, beside the whole one
			}
		case "eXIf":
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
