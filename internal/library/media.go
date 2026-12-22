package library

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"image"
	"image/color"
	stddraw "image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"strings"
	"time"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

// Limits of the thumbnails.
const (
	ThumbSide = 640        // pixels of the longer side of a thumbnail
	MaxPixels = 50_000_000 // pixels of an image, beyond which it has no thumbnail

	// maxDecoded is how many bytes an image may take in memory while Cahut
	// reads it: a small server has 2 GB for everything.
	maxDecoded = 200_000_000
	// maxImageSide is the longest side of an image: that of a JPEG, and far
	// beyond any photo in the other formats.
	maxImageSide = 1 << 16
	// maxScans is how many times a progressive JPEG may go over its image.
	// Encoders make about ten scans; a hostile one takes a few bytes, and
	// as long to read as the whole image. maxScanned is how many pixels the
	// scans go over, all together: those of the largest photo in ten scans.
	maxScans   = 100
	maxScanned = 10 * MaxPixels

	thumbQuality = 80 // of its JPEG
)

// Warnings about a file that few browsers show.
const (
	warningHEIC = "heic"
	warningHEVC = "hevc"
)

// decodeTime is how long Cahut reads one image, while the others wait, and
// decodeWait how long one waits for its turn: when many of them come at once,
// those that would wait longer have no thumbnail. A test shortens them.
var (
	decodeTime = 20 * time.Second
	decodeWait = time.Minute
)

// media is what Cahut reads in a photo or a video.
type media struct {
	Type          string // its media type
	Width, Height int    // as it is shown, once turned
	Thumbnail     []byte // a JPEG
	Warning       string
	Located       bool // it may still say where it was taken

	unknown bool // its bytes say nothing that Cahut knows
}

// image reports whether it is an image, and not a drawing.
func (m media) image() bool {
	return strings.HasPrefix(m.Type, "image/") && m.Type != "image/svg+xml"
}

// video reports whether it is a video.
func (m media) video() bool {
	return strings.HasPrefix(m.Type, "video/")
}

// examine does what the end of an upload asks of a file that has arrived.
// It erases where a photo or a video was taken, unless its person keeps the
// originals, and returns what Cahut says of the file, with the size of what
// is left: the caller cuts the rest once its call has succeeded, as
// StripLocation says, and may ask again until then. named is the media type
// that the name of the file says, for what its bytes do not. first is the
// first image of a video, as the browser that sends it drew it, or nil.
//
// Its caller is the one writer of the upload. When ctx is done, it returns
// its error, and not a photo without a thumbnail: whoever sent the file may
// ask again.
func examine(ctx context.Context, f *os.File, size int64, originals bool, named string, first *io.SectionReader) (media, int64, error) {
	left := size
	if !originals {
		var err error
		if left, err = StripLocation(ctx, f, size); err != nil {
			return media{}, size, err
		}
	}
	m := read(ctx, f, left)
	m.Type = cmp.Or(m.Type, named)
	if originals && m.Type != imageTypes[kindGIF] {
		// Cahut did not clean it, whatever it holds. No camera writes a GIF,
		// and read has looked into it.
		t, _, err := look(ctx, f, size)
		m.Located = err != nil || t != traceNothing
	}
	if m.unknown && (m.video() || m.image()) { // by its name alone
		m.Located = true
	}
	if m.video() && first != nil {
		m.Thumbnail = firstImage(ctx, first)
	}
	if err := ctx.Err(); err != nil {
		return media{}, size, err
	}
	return m, left, nil
}

// read reads the first size bytes of f, the file of a photo, of a video, or
// of anything else. It never fails: what it cannot read stays empty.
func read(ctx context.Context, f *os.File, size int64) media {
	var m media
	t, _, err := look(ctx, f, size)
	m.Located = err != nil || t.located()

	src := newSource(ctx, f, size, bufferSize)
	k, _ := kindOf(src)
	m.Type, m.unknown = imageTypes[k], k == kindOther
	switch k {
	case kindJPEG, kindPNG, kindWebP, kindGIF:
		m.Width, m.Height, m.Thumbnail = thumbnail(ctx, f, size)
	case kindHEIC:
		m.Warning = warningHEIC
	case kindMovie:
		v, _ := readMovie(src)
		if v.has("vide") { // and not a sound alone, which its name tells better
			m.Type = movieType(src)
		}
		if v.hevc() {
			m.Warning = warningHEVC
		}
	}
	return m
}

// firstImage returns the thumbnail of a video from its first image, which
// the browser of whoever sends it drew. It is decoded and written again:
// Cahut serves no image that it did not make. It returns nothing when it
// cannot read it.
func firstImage(ctx context.Context, first *io.SectionReader) []byte {
	if first.Size() > maxThumbnail {
		return nil
	}
	_, _, thumb := thumbnail(ctx, first, first.Size())
	return thumb
}

// picture is what a file says of the image that it holds, before Cahut
// decodes it.
type picture struct {
	perPixel    float64 // bytes that the decoder holds for each pixel, at most
	orientation int     // how to turn it, from 1 to 8, as EXIF counts
	scans       int     // how many times it goes over a JPEG
}

// decoding is held by whoever decodes an image: one at a time, for all the
// Cahuts of the server, since each may take maxDecoded bytes.
var decoding = make(chan struct{}, 1)

// thumbnail returns the size of the image in r, as it is shown, and its
// thumbnail. It leaves empty what it cannot read, or what would take too
// much memory.
func thumbnail(ctx context.Context, r io.ReaderAt, size int64) (width, height int, thumb []byte) {
	src := newSource(ctx, r, size, bufferSize)
	k, err := kindOf(src)
	if err != nil {
		return 0, 0, nil
	}
	whole := func() io.Reader { return bufio.NewReaderSize(io.NewSectionReader(r, 0, size), bufferSize) }
	config, err := decodeConfig(k, whole())
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return 0, 0, nil
	}
	p, err := readPicture(k, src)
	width, height = config.Width, config.Height
	if p.orientation > 4 { // it lies on its side
		width, height = height, width
	}
	if err != nil || !p.fits(k, config) {
		return width, height, nil
	}

	late := time.NewTimer(decodeWait)
	defer late.Stop()
	select {
	case decoding <- struct{}{}:
	case <-late.C:
		return width, height, nil
	case <-ctx.Done():
		return width, height, nil
	}
	defer func() { <-decoding }()
	ctx, cancel := context.WithTimeout(ctx, decodeTime)
	defer cancel()
	img, err := decode(k, &sipReader{BoundReader{ctx, whole()}})
	if err != nil {
		return width, height, nil
	}
	small := turn(shrink(img, config.Width, config.Height), p.orientation)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, small, &jpeg.Options{Quality: thumbQuality}); err != nil {
		return width, height, nil
	}
	return width, height, out.Bytes()
}

// fits reports whether Cahut decodes the image: it is neither too large nor
// too long to read.
func (p picture) fits(k kind, c image.Config) bool {
	perPixel := p.perPixel
	if k == kindJPEG && c.ColorModel != color.YCbCrModel && c.ColorModel != color.GrayModel {
		perPixel += 4 // in the colors of a screen or of a printer, which the decoder writes apart at the end
	}
	pixels := float64(c.Width) * float64(c.Height)
	return c.Width <= maxImageSide && c.Height <= maxImageSide &&
		pixels <= MaxPixels && pixels*perPixel <= maxDecoded &&
		p.scans <= maxScans && pixels*float64(p.scans) <= maxScanned
}

// readPicture reads what decoding an image takes. It fails on one that is
// not whole.
func readPicture(k kind, src *source) (picture, error) {
	switch k {
	case kindJPEG:
		return readJPEG(src)
	case kindPNG:
		return readPNG(src)
	case kindWebP:
		return readWebP(src)
	}
	return picture{orientation: 1, perPixel: 2}, nil // a GIF, whose lines may come out of order
}

func decodeConfig(k kind, r io.Reader) (c image.Config, err error) {
	defer recovered(&err)
	switch k {
	case kindJPEG:
		return jpeg.DecodeConfig(r)
	case kindPNG:
		return png.DecodeConfig(r)
	case kindWebP:
		return webp.DecodeConfig(r)
	case kindGIF:
		return gif.DecodeConfig(r)
	}
	return c, errForeign
}

// decode decodes an image, or the first one of those that move.
func decode(k kind, r io.Reader) (img image.Image, err error) {
	defer recovered(&err)
	switch k {
	case kindJPEG:
		return jpeg.Decode(r)
	case kindPNG:
		return png.Decode(r)
	case kindWebP:
		return webp.Decode(r)
	case kindGIF:
		return gif.Decode(r)
	}
	return nil, errForeign
}

// recovered turns the panic of a decoder into an error: an image that finds
// a mistake in one has no thumbnail, and its file is kept all the same.
func recovered(err *error) {
	if p := recover(); p != nil {
		*err = errors.New("the decoder panicked")
	}
}

// BoundReader reads R until Ctx is done: it stops a decoder, or the copy of a
// large file.
type BoundReader struct {
	Ctx context.Context
	R   io.Reader
}

func (b *BoundReader) Read(p []byte) (int, error) {
	if err := b.Ctx.Err(); err != nil {
		return 0, err
	}
	return b.R.Read(p)
}

// sipReader is a BoundReader for a decoder. It gives a few bytes at a time,
// since a few may say a lot: a scan of a JPEG takes less than a hundred to go
// over an image where nothing changes.
type sipReader struct{ BoundReader }

func (s *sipReader) Read(p []byte) (int, error) {
	return s.BoundReader.Read(p[:min(len(p), 512)])
}

// shrink returns img, whose canvas has the given size, with ThumbSide pixels
// on its longer side at most, over white: a JPEG has no transparency.
//
// It first makes one pixel of each square of n, the average of them all,
// with n such that the longer side stays above ThumbSide, then goes to the
// exact size. Each step holds a few lines of the image, whatever its shape.
func shrink(img image.Image, width, height int) *image.RGBA {
	n := max(1, max(width, height)/ThumbSide)
	mean := image.NewRGBA(image.Rect(0, 0, max(1, width/n), max(1, height/n)))
	band := image.NewRGBA(image.Rect(0, 0, width, min(n, height)))
	origin := img.Bounds().Min
	if width != img.Bounds().Dx() || height != img.Bounds().Dy() {
		origin = image.Point{} // an image of a GIF, which has its place on the canvas
	}
	for y := range mean.Rect.Dy() {
		stddraw.Draw(band, band.Rect, image.White, image.Point{}, stddraw.Src)
		stddraw.Draw(band, band.Rect, img, origin.Add(image.Pt(0, y*n)), stddraw.Over)
		for x := range mean.Rect.Dx() {
			average(mean.Pix[mean.PixOffset(x, y):][:4], band, image.Rect(x*n, 0, (x+1)*n, n).Intersect(band.Rect))
		}
	}

	longer := float64(max(width, height))
	if longer <= ThumbSide {
		return mean
	}
	side := func(v int) int { return max(1, int(math.Round(float64(v)*ThumbSide/longer))) }
	thumb := image.NewRGBA(image.Rect(0, 0, side(width), side(height)))
	draw.ApproxBiLinear.Scale(thumb, thumb.Rect, mean, mean.Rect, draw.Src, nil)
	return thumb
}

// average writes in to the average of the pixels of r in img.
func average(to []byte, img *image.RGBA, r image.Rectangle) {
	var red, green, blue, count int
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := img.Pix[img.PixOffset(r.Min.X, y):img.PixOffset(r.Max.X, y)]
		for ; len(row) >= 4; row = row[4:] {
			red, green, blue, count = red+int(row[0]), green+int(row[1]), blue+int(row[2]), count+1
		}
	}
	count = max(count, 1)
	to[0], to[1], to[2], to[3] = byte(red/count), byte(green/count), byte(blue/count), 0xff //nolint:gosec // the average of bytes is one
}

// turn returns img as its orientation asks to show it.
func turn(img *image.RGBA, orientation int) *image.RGBA {
	if orientation <= 1 {
		return img
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if orientation > 4 {
		out = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := range h {
		for x := range w {
			var to image.Point
			switch orientation {
			case 2: // seen in a mirror
				to = image.Pt(w-1-x, y)
			case 3: // upside down
				to = image.Pt(w-1-x, h-1-y)
			case 4:
				to = image.Pt(x, h-1-y)
			case 5:
				to = image.Pt(y, x)
			case 6: // to turn clockwise
				to = image.Pt(h-1-y, x)
			case 7:
				to = image.Pt(h-1-y, w-1-x)
			default: // 8, to turn the other way
				to = image.Pt(y, w-1-x)
			}
			copy(out.Pix[out.PixOffset(to.X, to.Y):][:4], img.Pix[img.PixOffset(x, y):])
		}
	}
	return out
}
