package library

import (
	"bytes"
	"slices"
	"strings"
)

// kind is what a file is by its first bytes, whatever its name says.
type kind int

const (
	kindOther   kind = iota // neither a photo nor a video, as far as Cahut knows
	kindGIF                 // a drawing or a loop, which no camera writes
	kindJPEG                // Cahut cleans it, as the three that follow
	kindPNG                 //
	kindWebP                //
	kindMovie               // an MP4 or a MOV, or a sound in the same format
	kindHEIC                // a photo that few browsers show
	kindForeign             // any other photo or video: Cahut does not clean it
)

// foreign are the first bytes of the photos and videos that Cahut does not
// clean, and at which byte they stand. What a camera writes in them may tell
// where it was.
var foreign = []struct {
	at    int
	magic string
}{
	{0, "II*\x00"}, {0, "MM\x00*"}, // TIFF, and the raw photos made of it: DNG, CR2, NEF, ARW
	{0, "II+\x00"}, {0, "MM\x00+"}, // BigTIFF
	{0, "IIRO\x08\x00"}, {0, "IIRS\x08\x00"}, {0, "MMOR\x00\x00"}, // ORF
	{0, "IIU\x00"},                         // RW2
	{0, "II\x1a\x00\x00\x00HEAP"},          // CRW
	{0, "FUJIFILMCCD-RAW"},                 // RAF
	{0, "FOVb"},                            // X3F
	{0, "\x00MRM"},                         // MRW
	{0, "II\xbc"},                          // JPEG XR
	{0, "\xff\x0a"}, {4, "JXL \r\n\x87\n"}, // JPEG XL
	{4, "jP  \r\n\x87\n"}, {0, "\xff\x4f\xff\x51"}, // JPEG 2000
	{0, "8BPS\x00"},                                  // Photoshop
	{0, "\x1a\x45\xdf\xa3"},                          // Matroska and WebM
	{0, "\x00\x00\x01\xba"}, {0, "\x00\x00\x01\xb3"}, // MPEG
	{0, "FLV\x01"},
	{0, "\x30\x26\xb2\x75\x8e\x66\xcf\x11"}, // WMV
	{0, ".RMF\x00"},
	{0, "\x06\x0e\x2b\x34"}, // MXF
	{28, "\x80theora"},
}

// The brands of a file made of boxes, as an MP4 is, that holds photos
// rather than a video.
var (
	heicBrands  = []string{"heic", "heix", "heim", "heis", "hevc", "hevx", "hevm", "hevs"}
	photoBrands = []string{"mif1", "mif2", "msf1", "avif", "avis", "avci", "avcs", "jpeg", "jpgs", "j2ki", "crx "}
	// What such a file calls itself when its first brand is a new one.
	commonBrands = []string{"mif1", "heic", "avif"}
	// Those of a sound, whose cover may be a track of pictures.
	soundBrands = []string{"M4A ", "M4B ", "M4P ", "F4A ", "F4B "}
)

// imageTypes holds the media types of the kinds of photos.
var imageTypes = map[kind]string{
	kindGIF:  "image/gif",
	kindJPEG: "image/jpeg",
	kindPNG:  "image/png",
	kindWebP: "image/webp",
	kindHEIC: "image/heic",
}

// movieType returns the media type of the video of src, by its first brand.
func movieType(src *source) string {
	b, err := src.bytes(0, min(src.size, 12))
	if err != nil || len(b) < 12 || string(b[4:8]) != "ftyp" {
		return "video/quicktime" // an old one, which has no brand
	}
	switch brand := string(b[8:12]); {
	case brand == "qt  ":
		return "video/quicktime"
	case strings.HasPrefix(brand, "3gp"):
		return "video/3gpp"
	case strings.HasPrefix(brand, "3g2"):
		return "video/3gpp2"
	}
	return "video/mp4"
}

// kindOf returns what the file of src is.
func kindOf(src *source) (kind, error) {
	b, err := src.bytes(0, min(src.size, 512))
	if err != nil {
		return kindOther, err
	}
	at := func(i int, magic string) bool {
		return len(b) >= i && bytes.HasPrefix(b[i:], []byte(magic))
	}
	switch {
	case at(0, "\xff\xd8\xff"):
		return kindJPEG, nil
	case at(0, pngMagic):
		return kindPNG, nil
	case at(0, "GIF87a"), at(0, "GIF89a"):
		return kindGIF, nil
	case at(0, "RIFF") && at(8, "WEBP"):
		return kindWebP, nil
	case at(0, "RIFF") && at(8, "AVI "):
		return kindForeign, nil
	case at(0, "BM") && at(6, "\x00\x00\x00\x00"): // BMP: two letters may begin any text
		return kindForeign, nil
	case (at(0, "G") && at(188, "G") && at(376, "G") || at(4, "G") && at(196, "G") && at(388, "G")) &&
		bytes.IndexByte(b, 0) >= 0: // MPEG-TS, as cameras write it, and not a text
		return kindForeign, nil
	}
	for _, f := range foreign {
		if at(f.at, f.magic) {
			return kindForeign, nil
		}
	}
	// The size of the first box comes before its name, and no text begins
	// with a character so low.
	if len(b) < 8 || b[0] >= ' ' {
		return kindOther, nil
	}
	switch string(b[4:8]) {
	case "ftyp":
		return kindOfBrands(b), nil
	case "moov", "mdat", "wide", "free", "skip", "pnot": // an old MOV has no brand
		return kindMovie, nil
	}
	return kindOther, nil
}

// kindOfBrands returns what the box of brands at the start of b says that
// its file is.
func kindOfBrands(b []byte) kind {
	end := min(len(b), int(b[2])<<8|int(b[3])) // no list of brands is longer
	var brands []string
	for i := 8; i+4 <= end; i += 4 {
		if i != 12 { // the version of the first brand
			brands = append(brands, string(b[i:i+4]))
		}
	}
	if len(brands) == 0 {
		return kindMovie
	}
	is := func(names []string) bool {
		return slices.ContainsFunc(brands, func(b string) bool { return slices.Contains(names, b) })
	}
	first := brands[0]
	switch {
	case slices.Contains(soundBrands, first):
		return kindOther
	case slices.Contains(heicBrands, first):
		return kindHEIC
	case !slices.Contains(photoBrands, first) && !is(commonBrands):
		return kindMovie
	case is(heicBrands) && first != "avif" && first != "avis":
		return kindHEIC
	}
	return kindForeign
}
