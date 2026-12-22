package library

// The first byte of a block of a GIF, and the labels of some extensions.
const (
	gifImage     = 0x2c
	gifExtension = 0x21
	gifEnd       = 0x3b
	gifText      = 0x01
	gifControl   = 0xf9 // how long the next image stays
	gifProgram   = 0xff // of a program, whose name comes first
)

// gifProfile is the program that writes the profile of the colors.
const gifProfile = "ICCRGBG1012"

// eraseGIF erases from a GIF every block that holds something else than its
// images, their colors, how long each stays and how many times they turn:
// its comments, its texts, and what programs write, such as XMP. It returns
// where the GIF ends. An erased block keeps its label and the lengths of its
// parts, over zeros, which every reader skips.
func eraseGIF(src *source, e *eraser) (int64, error) {
	b, err := src.bytes(0, 13)
	if err != nil {
		return 0, err
	}
	off, filled := 13+colorsOfGIF(b[10]), false
	for {
		if err := src.piece(); err != nil {
			return 0, err
		}
		if b, err = src.bytes(off, 1); err != nil {
			return 0, err
		}
		switch {
		case b[0] == gifEnd && filled:
			return off + 1, nil
		case b[0] == gifImage:
			if b, err = src.bytes(off, 10); err != nil {
				return 0, err
			}
			filled = true
			off += 10 + colorsOfGIF(b[9]) + 1 // the size of its codes
			off, err = partsOfGIF(src, off, func(int, int64, int64) error { return nil })
		case b[0] == gifExtension:
			if b, err = src.bytes(off, 3); err != nil {
				return 0, err
			}
			// Some readers take 12 bytes for a text and a name for a program,
			// whatever their sizes: they would not find what follows.
			if b[1] == gifText && b[2] != 12 || b[1] == gifProgram && b[2] == 0 {
				return 0, errForeign
			}
			off, err = partsOfGIF(src, off+2, eraseExtension(src, e, b[1]))
		default:
			err = errForeign
		}
		if err != nil {
			return 0, err
		}
	}
}

// eraseExtension returns what erases each part of a block that is not an
// image.
func eraseExtension(src *source, e *eraser, label byte) func(i int, off, n int64) error {
	var program string // the one that writes it, among those that Cahut keeps
	return func(i int, off, n int64) error {
		if err := src.piece(); err != nil {
			return err
		}
		var keep int64
		switch {
		case label == gifControl && i == 0:
			keep = min(n, 4)
		case label == gifProgram && i == 0:
			name, err := src.bytes(off, n)
			if err != nil {
				return err
			}
			switch string(name) {
			case "NETSCAPE2.0", "ANIMEXTS1.0", gifProfile:
				program, keep = string(name), n
			}
		case program == gifProfile:
			keep = n
		case program != "":
			b, err := src.bytes(off, 1)
			if err != nil {
				return err
			}
			// The number of turns, and how much to read before the first.
			if b[0] == 1 && n == 3 || b[0] == 2 && n == 5 {
				keep = n
			}
		}
		return e.zero(off+keep, n-keep)
	}
}

// colorsOfGIF returns how many bytes the colors take that come after a
// header or the description of an image, whose flags are given.
func colorsOfGIF(flags byte) int64 {
	if flags&0x80 == 0 {
		return 0
	}
	return 3 << (flags&7 + 1)
}

// partsOfGIF calls visit for each part of the block of a GIF whose first
// one starts at off, and returns where the block ends.
func partsOfGIF(src *source, off int64, visit func(i int, off, n int64) error) (int64, error) {
	for i := 0; ; i++ {
		b, err := src.bytes(off, 1)
		if err != nil {
			return 0, err
		}
		n := int64(b[0])
		off++
		if n == 0 {
			return off, nil
		}
		if n > src.size-off {
			return 0, errForeign
		}
		if err := visit(i, off, n); err != nil {
			return 0, err
		}
		off += n
	}
}
