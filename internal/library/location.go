package library

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
)

// Cahut erases where a photo or a video was taken from the bytes of its
// file, in place: nothing moves, so that a file as large as a video needs
// neither memory nor a second copy on the disk. See
// docs/adr/0067-a-library-of-files-in-each-room.md.
//
// It keeps what it knows to say nothing of a place, and erases the rest: a
// block that a new phone invents goes with the others. A file that it does
// not understand to its end stays as it was, byte for byte, and is said to
// tell where it was taken: half a cleaning would only look like one.
//
// These files come from anyone. Every length that one gives is checked
// against what is left of it, nothing of it is read whole, and what is read
// of it is counted.

// maxPieces is how many segments, chunks, boxes and runs of samples Cahut
// follows in a file. Real ones have thousands; one made of millions would
// only keep the server busy.
const maxPieces = 1 << 20

// errForeign is for a file that Cahut does not understand whole.
var errForeign = errors.New("this is not a file that Cahut understands whole")

// StripLocation erases where a photo or a video was taken, in place, and
// returns the size of what is left. It changes nothing in a file that it
// does not understand whole, nor in one that is neither: read says then
// whether it may still tell.
//
// What follows the image of a photo, such as the video of a motion photo,
// is set to zero, and is not in the size returned: the caller cuts the file
// there once its call has succeeded. Until then the file has the length
// that its upload announced, and StripLocation, called again, gives the
// same answer. So it does after an error, or once ctx has stopped it.
func StripLocation(ctx context.Context, f *os.File, size int64) (int64, error) {
	return strip(ctx, f, size)
}

// file is what Cahut cleans: a file of the disk, or the bytes of a test.
type file interface {
	io.ReaderAt
	io.WriterAt
	Sync() error
}

func strip(ctx context.Context, f file, size int64) (int64, error) {
	// The file is read to its end before anything is written in it.
	t, left, err := look(ctx, f, size)
	if err != nil {
		return 0, err
	}
	if t == traceFound {
		left, _, err = erase(ctx, f, size, false)
	}
	return left, err
}

// trace is what Cahut knows of the place in a file.
type trace int

const (
	traceNothing trace = iota // the file is neither a photo nor a video
	traceClean                // a photo or a video that holds nothing to erase
	traceHidden               // one whose pictures Cahut does not search, and nothing to erase beside
	traceFound                // one that holds something, which Cahut can erase
	traceUnknown              // one that Cahut does not understand whole
)

// located reports whether the file may tell where it was taken. Cahut never
// says that a file is clean when it did not look at all of it.
func (t trace) located() bool {
	return t == traceHidden || t == traceFound || t == traceUnknown
}

// look reads a file without changing it, and says what it holds of the
// place where it was taken, and how many of its bytes a cleaning leaves.
func look(ctx context.Context, f file, size int64) (trace, int64, error) {
	src := newSource(ctx, f, size, bufferSize)
	k, err := kindOf(src)
	if err != nil {
		return traceUnknown, size, err
	}
	switch k {
	case kindOther:
		return traceNothing, size, nil
	case kindMovie:
		m, err := readMovie(src)
		if err != nil && !errors.Is(err, errForeign) {
			return traceUnknown, size, err
		}
		if err == nil && m.sound() {
			return traceNothing, size, nil
		}
	}
	left, t, err := erase(ctx, f, size, true)
	if errors.Is(err, errForeign) {
		err = nil
	}
	return t, left, err
}

// erase erases what tells the place in a file, or only reads the file when
// dry is true. It returns how many bytes are left, and what a dry one found.
//
// It goes through the file from its start to its end, and reads each piece
// before it changes it. Whatever stops it, what it did leaves a file that
// it understands, and finishes the next time.
//
// A power cut may keep any part of what was written since the last Sync, and
// lose the rest. So Cahut goes through the file twice, and waits for the
// disk in between: the first time, it writes the names of what goes, and
// erases from each EXIF without moving anything in it. A power cut may still
// break an EXIF, the second time, but it tells no place by then. It may have
// lost some of what Cahut keeps. When Cahut cannot read it any more, the
// file stays half cleaned, and is said to tell the place for good: it errs
// on the safe side.
func erase(ctx context.Context, f file, size int64, dry bool) (left int64, found trace, err error) {
	k, err := kindOf(newSource(ctx, f, size, bufferSize))
	if err != nil {
		return size, traceUnknown, err
	}
	e := &eraser{f: f, src: newSource(ctx, f, size, bufferSize), dry: dry}
	if !dry {
		first := &eraser{f: f, src: e.src, first: true}
		if _, err := first.file(ctx, k, size); err != nil {
			return size, traceUnknown, err
		}
		if first.dirty {
			if err := f.Sync(); err != nil {
				return size, traceUnknown, err
			}
		}
	}
	left, err = e.file(ctx, k, size)
	switch {
	case err != nil:
		return size, traceUnknown, err
	case e.dirty:
		return left, traceFound, nil
	case e.hidden:
		return left, traceHidden, nil
	}
	return left, traceClean, nil
}

// file goes through a file of the kind k, and returns how many of its bytes
// are left. It counts the pieces of the file from none.
func (e *eraser) file(ctx context.Context, k kind, size int64) (left int64, err error) {
	src := newSource(ctx, e.f, size, bufferSize)
	switch k {
	case kindJPEG:
		left, err = eraseJPEG(src, 0, e)
	case kindPNG:
		left, err = erasePNG(src, e)
	case kindWebP:
		left, err = eraseWebP(src, e)
	case kindGIF:
		left, err = eraseGIF(src, e)
	case kindMovie:
		left, err = size, eraseMovie(src, e)
	default:
		err = errForeign
	}
	if err == nil {
		err = e.zero(left, size-left)
	}
	return left, err
}

// bufferSize is how much of a file Cahut holds at a time to follow it.
const bufferSize = 64 << 10

// A source reads a file through a buffer, until its context is done. Its
// reader goes forward, and may step back a little: a file never has it read
// much more than its size.
type source struct {
	ctx    context.Context
	r      io.ReaderAt
	size   int64
	buf    []byte // of the file, from at
	at     int64
	space  []byte
	pieces int
}

func newSource(ctx context.Context, r io.ReaderAt, size int64, buffer int) *source {
	return &source{ctx: ctx, r: r, size: size, space: make([]byte, buffer)}
}

// piece counts one more piece of the file.
func (s *source) piece() error {
	if s.pieces++; s.pieces > maxPieces {
		return errForeign
	}
	return nil
}

// bytes returns the n bytes at off, which are good until the next call: no
// more than the buffer holds. A file that ends before is foreign.
func (s *source) bytes(off, n int64) ([]byte, error) {
	if off < 0 || n < 0 || n > int64(len(s.space)) || off > s.size || n > s.size-off {
		return nil, errForeign
	}
	if off < s.at || off+n > s.at+int64(len(s.buf)) {
		if err := s.ctx.Err(); err != nil {
			return nil, err
		}
		b := s.space[:min(int64(len(s.space)), s.size-off)]
		s.buf, s.at = nil, off
		if read, err := s.r.ReadAt(b, off); read < len(b) {
			if errors.Is(err, io.EOF) {
				return nil, errForeign
			}
			return nil, err
		}
		s.buf = b
	}
	return s.buf[off-s.at:][:n], nil
}

// some returns between one and n of the bytes at off, as many as the buffer
// holds. A file that ends there is foreign.
func (s *source) some(off, n int64) ([]byte, error) {
	if n < 1 {
		return nil, errForeign
	}
	if off < s.at || off >= s.at+int64(len(s.buf)) {
		return s.bytes(off, min(n, int64(len(s.space))))
	}
	return s.bytes(off, min(n, s.at+int64(len(s.buf))-off))
}

// copied returns the n bytes at off, for the caller to keep. The caller
// bounds n.
func (s *source) copied(off, n int64) ([]byte, error) {
	b := make([]byte, 0, n)
	for int64(len(b)) < n {
		part, err := s.some(off+int64(len(b)), n-int64(len(b)))
		if err != nil {
			return nil, err
		}
		b = append(b, part...)
	}
	return b, nil
}

// zeros is only read.
var zeros [bufferSize]byte

// An eraser changes a file in place. It writes only what differs: a file
// that is clean already is not touched. When it is dry it writes nothing,
// and says whether it would.
type eraser struct {
	f     file
	src   *source // apart from the one that follows the file, which reads elsewhere
	dry   bool
	first bool // it only writes what the rest needs, and sets nothing to zero yet: see erase
	dirty bool

	hidden bool // some pictures are in a format that Cahut does not search
}

// done reports whether a dry eraser knows all that it is asked.
func (e *eraser) done() bool {
	return e.dry && e.dirty
}

// zero sets n bytes at off to zero.
func (e *eraser) zero(off, n int64) error {
	for n > 0 && !e.done() && !e.first {
		b, err := e.src.some(off, n)
		if err != nil {
			return err
		}
		if !bytes.Equal(b, zeros[:len(b)]) {
			e.dirty = true
			if err := e.write(off, zeros[:len(b)]); err != nil {
				return err
			}
			clear(b) // the buffer says what the file holds now
		}
		off, n = off+int64(len(b)), n-int64(len(b))
	}
	return nil
}

// put writes p at off.
func (e *eraser) put(off int64, p []byte) error {
	for len(p) > 0 && !e.done() {
		b, err := e.src.some(off, int64(len(p)))
		if err != nil {
			return err
		}
		if !bytes.Equal(b, p[:len(b)]) {
			e.dirty = true
			if err := e.write(off, p[:len(b)]); err != nil {
				return err
			}
			copy(b, p)
		}
		off, p = off+int64(len(b)), p[len(b):]
	}
	return nil
}

func (e *eraser) write(off int64, p []byte) error {
	if e.dry {
		return nil
	}
	_, err := e.f.WriteAt(p, off)
	return err
}

// exif cleans the n bytes at off, in which a camera wrote what it knows of
// a photo, and returns what they hold then.
func (e *eraser) exif(src *source, off, n int64) ([]byte, error) {
	if n > maxExif {
		return nil, errForeign
	}
	b, err := src.copied(off, n)
	if err != nil {
		return nil, err
	}
	b, ok := cleanExif(b, e.first)
	if !ok {
		return nil, errForeign
	}
	return b, e.put(off, b)
}
