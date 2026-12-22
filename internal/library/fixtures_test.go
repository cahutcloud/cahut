package library

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The photos and the videos of these tests are made here, or were made for
// them in testdata, at a place that nobody chose: 12.3456 N, 65.4321 W, out
// at sea.
const (
	place     = "+12.3456-065.4321+010.000/" // as ISO 6709 writes it
	placeText = "12.3456"
	town      = "Port-Imaginaire"
	taken     = "2031:02:03 04:05:05"
	written   = "2031:02:03 04:05:06" // the date of the file, a second later
)

// placeDMS is the latitude as EXIF writes it, 12° 20' 44.16", in the order
// of the bytes of order.
func placeDMS(order binary.AppendByteOrder) []byte {
	var b []byte
	for _, v := range []uint32{12, 1, 20, 1, 4416, 100} {
		b = order.AppendUint32(b, v)
	}
	return b
}

// traces returns what would tell the place in a file.
func traces() [][]byte {
	return [][]byte{
		[]byte(placeText), []byte("65.4321"), []byte("123456"), []byte(town),
		placeDMS(binary.LittleEndian), placeDMS(binary.BigEndian),
	}
}

func tells(b []byte) bool {
	return slices.ContainsFunc(traces(), func(p []byte) bool { return bytes.Contains(b, p) })
}

// tag is an entry of EXIF, whose value is in bytes, or is a directory.
type tag struct {
	id, typ uint16
	value   []byte
	dir     []tag
}

// u8, u16 and u32 write a number of the files of these tests, which are small.
func u16(n int) uint16 { return uint16(n) } //nolint:gosec // see above
func u32(n int) uint32 { return uint32(n) } //nolint:gosec // see above
func u8(n int) byte    { return byte(n) }   //nolint:gosec // see above

func text(id uint16, s string) tag { return tag{id: id, typ: 2, value: append([]byte(s), 0)} }

// exif returns the EXIF of a photo that says everything: where it was taken
// in its GPS directory, in the notes of its maker, in its texts, and in the
// thumbnail that it holds.
func exif(order binary.AppendByteOrder, orientation uint16) []byte {
	short := func(id, v uint16) tag { return tag{id: id, typ: 3, value: order.AppendUint16(nil, v)} }
	ratio := func(id uint16, a, b uint32) tag {
		return tag{id: id, typ: 5, value: order.AppendUint32(order.AppendUint32(nil, a), b)}
	}
	photo := []tag{
		text(0x010e, "At "+placeText+", in "+town),
		text(0x010f, "Nulle"), text(0x0110, "Nulle Cam 7"),
		short(tagOrientation, orientation),
		ratio(0x011a, 72, 1),
		text(0x0132, written), text(0x8298, "Nobody 2031"),
		{id: tagExif, dir: []tag{
			ratio(0x829a, 1, 250), short(0x8827, 400),
			text(0x9003, taken), text(0x9011, "+01:00"),
			{id: 0x927c, typ: 7, value: []byte("NULLE\x00notes of the maker at " + place)},
			{id: 0x9286, typ: 7, value: []byte("ASCII\x00\x00\x00" + place)},
			text(0xa434, "Nulle 50 mm"),
		}},
		{id: 0x8825, dir: []tag{
			text(1, "N"), {id: 2, typ: 5, value: placeDMS(order)},
			text(3, "W"), {id: 4, typ: 5, value: placeDMS(order)},
			text(0x1c, "ASCII\x00\x00\x00"+town),
		}},
	}
	thumb := []tag{short(0x0103, 6), {id: 0x0201, typ: 7, value: []byte("\xff\xd8 a thumbnail of " + town)}}
	return tiffBlock(order, photo, thumb)
}

// tiffBlock writes directories one after the other, and their values after
// each.
func tiffBlock(order binary.AppendByteOrder, dirs ...[]tag) []byte {
	b := []byte("II*\x00")
	if order.String() == binary.BigEndian.String() {
		b = []byte("MM\x00*")
	}
	b = append(b, 0, 0, 0, 0)
	put32 := order.(binary.ByteOrder).PutUint32
	put16 := order.(binary.ByteOrder).PutUint16
	var write func(link int, dir []tag) int
	write = func(link int, dir []tag) int {
		if len(b)%2 == 1 {
			b = append(b, 0)
		}
		at := len(b)
		put32(b[link:], u32(at))
		b = append(b, make([]byte, 2+12*len(dir)+4)...)
		put16(b[at:], u16(len(dir)))
		for i, t := range dir {
			e := at + 2 + 12*i
			put16(b[e:], t.id)
			if t.dir != nil {
				put16(b[e+2:], 4)
				put32(b[e+4:], 1)
				write(e+8, t.dir)
				continue
			}
			put16(b[e+2:], t.typ)
			put32(b[e+4:], u32(len(t.value)/int(typeSizes[t.typ])))
			if len(t.value) <= 4 {
				copy(b[e+8:], t.value)
				continue
			}
			put32(b[e+8:], u32(len(b)))
			b = append(b, t.value...)
		}
		return at + 2 + 12*len(dir)
	}
	link := 4
	for _, d := range dirs {
		link = write(link, d)
	}
	return b
}

const xmp = `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF exif:GPSLatitude="12,20.736N" photoshop:City="` + town +
	`" note="` + place + `"/></x:xmpmeta>`

// iptc is a block of Photoshop that holds the IPTC of a photo.
const iptc = "Photoshop 3.0\x008BIM\x04\x04\x00\x00\x00\x00\x00\x14\x1c\x02\x5a\x00\x0f" + town

func sketch(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{byte(x * 255 / w), byte(y * 255 / h), byte(x ^ y), 255}) //nolint:gosec // colors, whatever they are
		}
	}
	return img
}

func jpegOf(img image.Image) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		panic(err)
	}
	return b.Bytes()
}

func pngOf(img image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// segment is a segment of a JPEG.
func segment(marker byte, data string) []byte {
	return append(binary.BigEndian.AppendUint16([]byte{0xff, marker}, u16(len(data)+2)), data...)
}

// withSegments returns the JPEG b with segments after its start.
func withSegments(b []byte, segments ...[]byte) []byte {
	return slices.Concat(b[:2], bytes.Join(segments, nil), b[2:])
}

// photoJPEG is a JPEG that tells where it was taken in every way that
// cameras and applications have.
func photoJPEG(orientation uint16) []byte {
	return withSegments(jpegOf(sketch(48, 32)),
		segment(0xe0, "JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00"),
		segment(0xe1, "Exif\x00\x00"+string(exif(binary.BigEndian, orientation))),
		segment(0xe1, "http://ns.adobe.com/xap/1.0/\x00"+xmp),
		segment(0xe1, "http://ns.adobe.com/xmp/extension/\x00"+xmp),
		segment(0xe2, "ICC_PROFILE\x00\x01\x01the colors"),
		segment(0xe2, "MPF\x00"+place),
		segment(0xe6, "GoPro\x00GPS5"+place),
		segment(0xeb, "JP\x00\x01c2pa"+place),
		segment(0xed, iptc),
		segment(0xfe, "Seen from "+place),
	)
}

func chunk(name, data string) []byte {
	b := binary.BigEndian.AppendUint32(nil, u32(len(data)))
	b = append(append(b, name...), data...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[4:]))
}

// withChunks returns the PNG b with chunks after its header.
func withChunks(b []byte, chunks ...[]byte) []byte {
	const header = 8 + 12 + 13
	return slices.Concat(b[:header], bytes.Join(chunks, nil), b[header:])
}

func photoPNG(orientation uint16) []byte {
	return withChunks(pngOf(sketch(48, 32)),
		chunk("sRGB", "\x00"),
		chunk("eXIf", string(exif(binary.LittleEndian, orientation))),
		chunk("iTXt", "XML:com.adobe.xmp\x00\x00\x00\x00\x00"+xmp),
		chunk("tEXt", "Comment\x00"+place),
		chunk("zTXt", "Raw profile type iptc\x00\x00"+iptc),
		chunk("tIME", "\x07\xef\x02\x03\x04\x05\x06"),
		chunk("caBX", place),
		chunk("tEXt", ""),
	)
}

func part(name, data string) []byte {
	b := binary.LittleEndian.AppendUint32([]byte(name), u32(len(data)))
	b = append(b, data...)
	if len(data)%2 == 1 {
		b = append(b, 0)
	}
	return b
}

func riff(parts ...[]byte) []byte {
	b := bytes.Join(parts, nil)
	return append(binary.LittleEndian.AppendUint32([]byte("RIFF"), u32(len(b)+4)), append([]byte("WEBP"), b...)...)
}

func readTestdata(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// photoWebP is photo.webp, of 48 × 32 pixels, with what a phone adds.
func photoWebP(t testing.TB, orientation uint16) []byte {
	return riff(
		part("VP8X", "\x2c\x00\x00\x00\x2f\x00\x00\x1f\x00\x00"), // ICC, EXIF and XMP
		part("ICCP", "the colors"),
		readTestdata(t, "photo.webp")[12:],
		part("EXIF", "Exif\x00\x00"+string(exif(binary.LittleEndian, orientation))),
		part("XMP ", xmp),
		part("C2PA", place),
	)
}

// loopWebP is a WebP that moves, whose two images hold more than an image.
func loopWebP(t testing.TB) []byte {
	frame := "\x00\x00\x00\x00\x00\x00\x2f\x00\x00\x1f\x00\x00\x64\x00\x00\x00" // its place, its size and how long it stays
	image := string(readTestdata(t, "photo.webp")[12:])
	return riff(
		part("VP8X", "\x06\x00\x00\x00\x2f\x00\x00\x1f\x00\x00"),
		part("ANIM", "\xff\xff\xff\xff\x00\x00"),
		part("ANMF", frame+image+string(part("note", place))),
		part("ANMF", frame+image),
		part("XMP ", xmp),
	)
}

// atom is a box of an MP4 or a MOV.
func atom(name string, parts ...any) []byte {
	b := append(make([]byte, 4), name...)
	for _, p := range parts {
		switch p := p.(type) {
		case string:
			b = append(b, p...)
		case []byte:
			b = append(b, p...)
		case int:
			b = binary.BigEndian.AppendUint32(b, u32(p))
		}
	}
	binary.BigEndian.PutUint32(b, u32(len(b)))
	return b
}

// clip is a track of a video that a test makes. Its samples come in chunks.
type clip struct {
	id             int
	handler, codec string
	chunks         [][]string
	size           int      // what its table says for every sample, or 0 for each its size
	times          int      // how long a sample lasts
	entry          string   // the end of its description
	more           [][]byte // more descriptions
	extra          [][]byte // more boxes of its trak
}

// film is a video that a test makes: its boxes in the order in which they
// come, moov at its place and mdat at its own.
type film struct {
	clips   []clip
	between string   // what lies in mdat between two chunks
	moov    [][]byte // more boxes in moov
	before  [][]byte // boxes before mdat
	after   [][]byte // boxes after it, and before moov
	wide    bool     // addresses and sizes of 8 bytes
}

const filmDate = 0xe6000000 // in the seconds of MP4

func (f film) bytes() []byte {
	out := slices.Concat(atom("ftyp", "mp42", 0, "isommp42"), bytes.Join(f.before, nil))
	start := len(out) + 8
	if f.wide {
		start += 8
	}
	// The chunks of the tracks take turns, as in a real file.
	var data []byte
	offsets := make([][]int, len(f.clips))
	most := slices.MaxFunc(f.clips, func(a, b clip) int { return cmp.Compare(len(a.chunks), len(b.chunks)) })
	for i := range most.chunks {
		for j, c := range f.clips {
			if i < len(c.chunks) {
				offsets[j] = append(offsets[j], start+len(data))
				for _, s := range c.chunks[i] {
					data = append(data, s...)
				}
				data = append(data, f.between...)
			}
		}
	}
	if f.wide {
		b := append([]byte{0, 0, 0, 1}, "mdat"...)
		out = append(binary.BigEndian.AppendUint64(append(out, b...), uint64(u32(16+len(data)))), data...)
	} else {
		out = append(out, atom("mdat", data)...)
	}
	out = append(out, bytes.Join(f.after, nil)...)

	in := []any{atom("mvhd", 0, filmDate, filmDate, 1000, 2000, make([]byte, 80))}
	for j, c := range f.clips {
		in = append(in, c.trak(offsets[j], f.wide))
	}
	for _, b := range f.moov {
		in = append(in, b)
	}
	return append(out, atom("moov", in...)...)
}

func (c clip) trak(offsets []int, wide bool) []byte {
	var sizes, runs, chunks []byte
	n := 0
	for i, samples := range c.chunks {
		runs = append(runs, atom("", i+1, len(samples), 1)[4:]...)
		for _, s := range samples {
			sizes = binary.BigEndian.AppendUint32(sizes, u32(len(s)))
			n++
		}
	}
	if c.size > 0 {
		sizes = nil
	}
	table := "stco"
	for _, o := range offsets {
		if wide {
			table = "co64"
			chunks = binary.BigEndian.AppendUint32(chunks, 0)
		}
		chunks = binary.BigEndian.AppendUint32(chunks, u32(o))
	}
	media := atom("mdia",
		atom("mdhd", 0, filmDate, filmDate, 1000, 2000, 0),
		atom("hdlr", 0, "mhlr", c.handler, make([]byte, 13)),
		atom("minf",
			atom("dinf", atom("dref", 0, 1, atom("url ", 1))),
			atom("stbl",
				atom("stsd", 0, 1+len(c.more), atom(c.codec, 0, 1, c.entry), bytes.Join(c.more, nil)),
				atom("stts", 0, 1, n, max(c.times, 1)),
				atom("stsc", 0, len(c.chunks), runs),
				atom("stsz", 0, c.size, n, sizes),
				atom(table, 0, len(offsets), chunks),
			),
		))
	in := []any{atom("tkhd", 7, filmDate, filmDate, c.id, make([]byte, 68)), media}
	for _, b := range c.extra {
		in = append(in, b)
	}
	return atom("trak", in...)
}

// unit is a unit of H.264 or H.265 as a sample holds it: its length, then
// its bytes, the first of which say what it is.
func unit(data string) string {
	return string(binary.BigEndian.AppendUint32(nil, u32(len(data)))) + data
}

// visual is the description of the pictures of a track, after its first
// bytes: what every one has, then the box that says how to read them.
func visual(record []byte) string { return string(make([]byte, 70)) + string(record) }

// avcC and hvcC say how the pictures of a track are coded, whose units have
// lengths of width bytes. They hold units themselves.
func avcC(width int, units ...string) []byte {
	b := []byte{1, 100, 0, 31, 0xfc | u8(width-1), 0xe0 | u8(len(units))}
	for _, u := range units {
		b = append(binary.BigEndian.AppendUint16(b, u16(len(u))), u...)
	}
	return atom("avcC", b, "\x01\x00\x03hpp")
}

func hvcC(width int, units ...string) []byte {
	b := append(make([]byte, 21), 0xfc|u8(width-1), u8(1+len(units)))
	b[0] = 1
	b = append(b, "\xa1\x00\x02\x00\x04\x42\x01sp\x00\x04\x42\x01s2"...)
	for _, u := range units {
		b = append(b, u[0]>>1, 0, 1)
		b = append(binary.BigEndian.AppendUint16(b, u16(len(u))), u...)
	}
	return atom("hvcC", b)
}

// The samples of the video that a test makes, which it finds again after.
var (
	pictures = [][]string{{unit("\x65picture 1 "), unit("\x41picture two ")}, {unit("\x41picture 3")}, {unit("\x41a fourth picture")}}
	sounds   = [][]string{{"sound 1 ", "sound 2 "}, {"sound 3 "}, {"sound 4 "}}
)

// walk is a video as an action camera and a phone make them: a picture, a
// sound, a timecode, and tracks and boxes that tell the place.
func walk() film {
	return film{
		clips: []clip{
			{id: 1, handler: "vide", codec: "avc1", entry: visual(avcC(4, "gsps")), chunks: pictures, times: 40, extra: [][]byte{
				atom("tref", atom("tmcd", 3), atom("chap", 5)),
				atom("udta", atom("name", place)),
				atom("meta", place),
			}},
			{id: 2, handler: "soun", codec: "mp4a", chunks: sounds, times: 1024, size: 8},
			{id: 3, handler: "tmcd", codec: "tmcd", chunks: [][]string{{"\x00\x00\x12\x34"}}},
			{id: 4, handler: "meta", codec: "gpmd", chunks: [][]string{{"GPS5" + place, "GPS9" + town}, {}, {"GPS5" + place}}},
			{id: 5, handler: "text", codec: "tx3g", chunks: [][]string{{"[GPS " + placeText + ", 65.4321]"}, {"HOME " + town}}},
			{id: 6, handler: "meta", codec: "mebx", chunks: [][]string{{place}, {place}}, extra: [][]byte{atom("tref", atom("cdsc", 1))}},
		},
		moov: [][]byte{
			atom("udta", atom("\xa9xyz", "\x00\x1a\x15\xc7"+place), atom("loci", 0, "\x15\xc7"+town+"\x00")),
			atom("meta", 0, atom("ilst", "com.apple.quicktime.location.ISO6709"+place)),
			atom("gps ", place),
		},
		before: [][]byte{atom("wide")},
		after: [][]byte{
			atom("uuid", "\xbe\x7a\xcf\xcb\x97\xa9\x42\xe8\x9c\x71\x99\x94\x91\xe3\xaf\xac"+xmp),
			atom("free", "left behind: "+place),
			atom("udta", place),
			atom("PICT", town),
		},
	}
}

// message is a message of the units that go with the pictures: its kind,
// its size and what it says.
func message(kind int, says string) string {
	var b []byte
	for _, n := range []int{kind, len(says)} {
		for ; n >= 255; n -= 255 {
			b = append(b, 0xff)
		}
		b = append(b, u8(n))
	}
	return string(b) + says
}

// lost is a file of a disk that may lose its power: until Sync, it holds
// each part of what was written to it or not, whatever the order.
type lost struct {
	memory
	safe   memory // what the disk held at the last Sync
	writes []func(memory)
	cut    func(safe memory, writes []func(memory)) // called at each moment that ends with a Sync
}

func (l *lost) WriteAt(p []byte, off int64) (int, error) {
	for at := off; at < off+int64(len(p)); { // a disk writes by sectors
		end := min(at-at%512+512, off+int64(len(p)))
		part := slices.Clone(p[at-off : end-off])
		from := at
		l.writes = append(l.writes, func(m memory) { copy(m[from:], part) })
		at = end
	}
	return l.memory.WriteAt(p, off)
}

func (l *lost) Sync() error {
	l.cut(l.safe, l.writes)
	l.safe, l.writes = slices.Clone(l.memory), nil
	return nil
}

// messages is the unit that holds them, after the bytes that say what it is.
// No three bytes of it may look like the start of another unit: a 3 comes
// between them.
func messages(head string, all ...string) string {
	b, zeros := []byte(head), 0
	for _, c := range []byte(strings.Join(all, "") + "\x80") {
		if zeros == 2 && c <= 3 {
			b, zeros = append(b, 3), 0
		}
		b = append(b, c)
		if zeros++; c != 0 {
			zeros = 0
		}
	}
	return string(b)
}

const (
	sei264   = "\x06"     // the unit of messages of H.264
	sei265   = "\x4e\x01" // that of H.265, before its picture
	after265 = "\x50\x01" // and after it

	maker   = "a maker unknown." // the identifier of a message, of 16 bytes
	encoder = "\xdc\x45\xe9\xbd\xe6\xd9\x48\xb7\x96\x2c\xd8\x20\xd9\x23\xee\xef"
	built   = "x264 - core 164 - H.264/MPEG-4 AVC codec"
)

// memory is a file in memory.
type memory []byte

func (m memory) Sync() error { return nil }

func (m memory) ReadAt(p []byte, off int64) (int, error) { return bytes.NewReader(m).ReadAt(p, off) }

func (m memory) WriteAt(p []byte, off int64) (int, error) {
	if n := copy(m[off:], p); n < len(p) {
		return n, io.ErrShortWrite
	}
	return len(p), nil
}

// onDisk returns b as a file of the disk, open as finish_upload opens it.
func onDisk(t testing.TB, b []byte) *os.File {
	t.Helper()
	name := filepath.Join(t.TempDir(), "upload")
	if err := os.WriteFile(name, b, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

// held returns what f holds.
func held(t testing.TB, f *os.File) []byte {
	t.Helper()
	b, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return b
}
