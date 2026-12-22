package library

import (
	"encoding/binary"
	"math"
	"slices"
)

// An MP4 and a MOV are made of boxes, some of which hold others. moov
// describes the video, with a trak for each of its tracks, and mdat holds
// their samples, one after the other, where the tables of the tracks say.
//
// Cahut keeps the tracks of picture, of sound and of timecode, and the boxes
// that play them. Every other box becomes one that fills, over zeros. In
// mdat, it keeps the bytes that the tables of these tracks name, and sets
// the rest to zero: the samples of the tracks that go, and what some
// dashboard cameras write between them, which no track names.

// maxTracks is how many tracks of a video Cahut follows at once.
const maxTracks = 100

// tableBuffer is how much of each table of a track it holds.
const tableBuffer = 8 << 10

// keptBoxes are the boxes that Cahut keeps, by the one that holds them. It
// looks into those that have a line here, and into no other.
var keptBoxes = map[string]map[string]bool{
	"moov": set("mvhd", "iods", "trak"),
	"trak": set("tkhd", "tapt", "edts", "tref", "load", "mdia"),
	"edts": set("elst"),
	"mdia": set("mdhd", "hdlr", "elng", "minf"),
	"minf": set("vmhd", "smhd", "gmhd", "nmhd", "hdlr", "dinf", "stbl"),
	"dinf": set("dref"),
	"stbl": set("stsd", "stts", "ctts", "cslg", "stsc", "stsz", "stco", "co64",
		"stss", "stps", "sdtp", "sbgp", "sgpd", "subs", "stsh", "padb", "stdp"),
}

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// box is a box of a file, from at to end, whose content starts at body.
type box struct {
	name          string
	at, body, end int64
}

// boxes calls visit for each box between off and end, one after the other.
func (s *source) boxes(off, end int64, visit func(box) error) error {
	for off < end {
		b, err := s.box(off, end)
		if err != nil {
			return err
		}
		if err := visit(b); err != nil {
			return err
		}
		off = b.end
	}
	return nil
}

// box reads the box at off, which ends at end at most.
func (s *source) box(off, end int64) (box, error) {
	if err := s.piece(); err != nil {
		return box{}, err
	}
	h, err := s.bytes(off, 8)
	if err != nil {
		return box{}, err
	}
	b := box{name: string(h[4:]), at: off, body: off + 8}
	size := uint64(binary.BigEndian.Uint32(h))
	switch size {
	case 0: // the last one of the file, which had no end when it was written
		if end != s.size {
			return box{}, errForeign
		}
		b.end = end
		return b, nil
	case 1:
		if h, err = s.bytes(off+8, 8); err != nil {
			return box{}, err
		}
		size = binary.BigEndian.Uint64(h)
		b.body += 8
	}
	if size > math.MaxInt64 || int64(size) > end-off || off+int64(size) < b.body {
		return box{}, errForeign
	}
	b.end = off + int64(size)
	return b, nil
}

// field returns the n bytes at off in the content of b. A box that ends
// before is foreign: what follows is of another, which may go.
func (s *source) field(b box, off, n int64) ([]byte, error) {
	if off > b.end-b.body-n {
		return nil, errForeign
	}
	return s.bytes(b.body+off, n)
}

// movie is what Cahut reads of a video to clean it.
type movie struct {
	moov       box
	tracks     []*track
	fragmented bool // its samples are described elsewhere than in moov
}

// track is a track of a video.
type track struct {
	box     box
	id      uint32
	handler string // what it holds
	codec   string // of its first samples
	outside bool   // its samples are in another file
	aside   bool   // some of what they need is elsewhere, as when they are encrypted

	stsd, stts, stsc, stsz, stco box
	wide                         bool // stco holds addresses of 8 bytes
}

// kept reports whether Cahut keeps the track.
func (t *track) kept() bool {
	return t.handler == "vide" || t.handler == "soun" || t.handler == "tmcd"
}

// readMovie reads the boxes that describe a video. When it fails, it
// returns what it read before.
func readMovie(src *source) (movie, error) {
	var m movie
	err := src.boxes(0, src.size, func(b box) error {
		switch b.name {
		case "moof":
			m.fragmented = true
		case "moov":
			if m.moov.end > 0 {
				return errForeign
			}
			m.moov = b
			return m.readTracks(src)
		}
		return nil
	})
	if err == nil && len(m.tracks) == 0 {
		err = errForeign
	}
	return m, err
}

func (m *movie) readTracks(src *source) error {
	return src.boxes(m.moov.body, m.moov.end, func(b box) error {
		switch b.name {
		case "mvex":
			m.fragmented = true
		case "cmov": // the boxes are compressed
			return errForeign
		case "trak":
			if len(m.tracks) == maxTracks {
				return errForeign
			}
			t := &track{box: b}
			m.tracks = append(m.tracks, t)
			return t.read(src, b)
		}
		return nil
	})
}

// read reads the boxes of the track that in holds. It goes as deep as
// keptBoxes does.
func (t *track) read(src *source, in box) error {
	once := func(to *box, b box) error {
		if to.end > 0 {
			return errForeign
		}
		*to = b
		return nil
	}
	return src.boxes(in.body, in.end, func(b box) error {
		if b.name == "saiz" || b.name == "saio" {
			t.aside = true
		}
		if !keptBoxes[in.name][b.name] {
			return nil // Cahut erases it
		}
		switch b.name {
		case "mdia", "minf", "dinf", "stbl":
			return t.read(src, b)
		case "tkhd":
			at := int64(12)
			if v, err := src.field(b, 0, 1); err != nil {
				return err
			} else if v[0] == 1 { // its dates take twice as much
				at += 8
			}
			id, err := src.field(b, at, 4)
			if err != nil {
				return err
			}
			t.id = binary.BigEndian.Uint32(id)
		case "hdlr":
			if in.name != "mdia" {
				return nil
			}
			h, err := src.field(b, 0, 12)
			if err != nil {
				return err
			}
			if t.handler != "" {
				return errForeign
			}
			t.handler = string(h[8:])
		case "dref":
			if _, err := src.field(b, 0, 8); err != nil {
				return err
			}
			return src.boxes(b.body+8, b.end, func(b box) error {
				h, err := src.field(b, 0, 4)
				if err != nil {
					return err
				}
				t.outside = t.outside || h[3]&1 == 0
				return nil
			})
		case "stsd":
			h, err := src.field(b, 0, 16)
			if err != nil {
				return err
			}
			t.codec = string(h[12:])
			return once(&t.stsd, b)
		case "stts":
			return once(&t.stts, b)
		case "stsc":
			return once(&t.stsc, b)
		case "stsz":
			return once(&t.stsz, b)
		case "stco":
			return once(&t.stco, b)
		case "co64":
			t.wide = true
			return once(&t.stco, b)
		}
		return nil
	})
}

// has reports whether a track of the video holds what handler says, which
// is empty for a track that does not say what it holds.
func (m movie) has(handler string) bool {
	return slices.ContainsFunc(m.tracks, func(t *track) bool { return t.handler == handler })
}

// sound reports whether the file holds sound, with its chapters or its
// words, and nothing else.
func (m movie) sound() bool {
	return m.has("soun") && !slices.ContainsFunc(m.tracks, func(t *track) bool { return t.handler != "soun" && t.handler != "text" })
}

// hevc reports whether the video is in HEVC, or H.265, which few browsers
// show.
func (m movie) hevc() bool {
	return slices.ContainsFunc(m.tracks, func(t *track) bool { return t.handler == "vide" && unitCodecs[t.codec] })
}

// eraseMovie erases from an MP4 or a MOV all that does not play it.
func eraseMovie(src *source, e *eraser) error {
	m, err := readMovie(src)
	if err != nil {
		return err
	}
	// Without a picture that stays, there would be nothing left to see.
	if m.fragmented || !m.has("vide") || m.has("") {
		return errForeign
	}
	if !e.dry {
		if err := m.rename(src, e); err != nil {
			return err
		}
	}
	if err := m.eraseSamples(src, e); err != nil {
		return err
	}
	return m.eraseBoxes(src, e, m.moov)
}

// rename gives every box that goes its new name, and waits until the disk
// holds it. A server that loses its power while the zeros are written then
// finds a video that it understands: without its name, a track of zeros
// would be one that it does not.
//
// It counts the pieces of the file apart: one that Cahut could read to its
// end has no more of them now.
func (m movie) rename(src *source, e *eraser) error {
	src = newSource(src.ctx, src.r, src.size, bufferSize)
	names := &eraser{f: e.f, src: e.src, names: true}
	err := src.boxes(0, src.size, func(b box) error {
		switch b.name {
		case "ftyp", "mdat":
			return nil
		case "moov":
			return m.eraseBoxes(src, names, b)
		}
		return names.box(b)
	})
	if err != nil || !names.dirty {
		return err
	}
	e.dirty = true
	return e.f.Sync()
}

// eraseSamples erases what no track that stays names, what the pictures
// themselves tell, and every box beside moov.
func (m movie) eraseSamples(src *source, e *eraser) error {
	inside := newSource(src.ctx, src.r, src.size, unitBuffer)
	var runs []*samples
	for _, t := range m.tracks {
		if !t.kept() {
			continue
		}
		s, err := t.samples(src)
		if err == nil {
			s.units, err = t.eraseParameters(src, e)
			e.hidden = e.hidden || t.handler == "vide" && s.units == nil
		}
		if err == nil {
			err = s.next()
		}
		if err != nil {
			return err
		}
		runs = append(runs, s)
	}
	// first returns the run of samples that comes first in the file, of all
	// those that are left.
	first := func() *samples {
		var f *samples
		for _, s := range runs {
			if !s.over && (f == nil || s.at < f.at) {
				f = s
			}
		}
		return f
	}

	err := src.boxes(0, src.size, func(b box) error {
		switch b.name {
		case "ftyp", "moov":
			return nil
		case "mdat":
		default:
			return e.box(b)
		}
		at := b.body
		looked := b.body // where the last samples end that Cahut looks into
		s := first()
		for ; s != nil && s.at < b.end; s = first() {
			if s.at < b.body || s.end > b.end {
				return errForeign
			}
			// What goes from a picture could be what another track needs,
			// and no picture is looked at twice.
			if s.at < looked || s.units != nil && s.at < at {
				return errForeign
			}
			if s.at > at {
				if err := e.zero(at, s.at-at); err != nil {
					return err
				}
			}
			at = max(at, s.end)
			if s.units != nil {
				if err := s.erasePictures(inside, e); err != nil {
					return err
				}
				looked = s.end
			}
			if err := s.next(); err != nil {
				return err
			}
		}
		return e.zero(at, b.end-at)
	})
	if err == nil && first() != nil {
		err = errForeign // some samples are nowhere
	}
	return err
}

// eraseBoxes erases what in holds and Cahut does not keep. It goes as deep
// as keptBoxes does.
func (m movie) eraseBoxes(src *source, e *eraser, in box) error {
	return src.boxes(in.body, in.end, func(b box) error {
		switch {
		case !keptBoxes[in.name][b.name], b.name == "trak" && !m.keeps(b):
			return e.box(b)
		case b.name == "tref":
			return m.eraseReferences(src, e, b)
		case keptBoxes[b.name] != nil:
			return m.eraseBoxes(src, e, b)
		}
		return nil
	})
}

// keeps reports whether the track in b stays.
func (m movie) keeps(b box) bool {
	for _, t := range m.tracks {
		if t.box == b {
			return t.kept()
		}
	}
	return false
}

// eraseReferences erases from tref, which names the tracks that a track
// goes with, the lists that name one that went. A list longer than the
// video has tracks makes no sense, and goes too.
func (m movie) eraseReferences(src *source, e *eraser, tref box) error {
	stays := make(map[uint32]bool, len(m.tracks))
	for _, t := range m.tracks {
		if t.kept() {
			stays[t.id] = true
		}
	}
	return src.boxes(tref.body, tref.end, func(b box) error {
		n := b.end - b.body
		if n%4 != 0 || n/4 > int64(len(m.tracks)) {
			return e.box(b)
		}
		for off := b.body; off < b.end; off += 4 {
			id, err := src.bytes(off, 4)
			if err != nil {
				return err
			}
			if !stays[binary.BigEndian.Uint32(id)] {
				return e.box(b)
			}
		}
		return nil
	})
}

// box erases b: it becomes a box that fills, over zeros.
func (e *eraser) box(b box) error {
	if b.name != "free" && b.name != "skip" && b.name != "wide" {
		if err := e.put(b.at+4, []byte("free")); err != nil {
			return err
		}
	}
	return e.zero(b.body, b.end-b.body)
}

// samples gives where the samples of a track are in the file, a chunk of
// them at a time, from the first to the last.
type samples struct {
	at, end int64 // of this chunk
	over    bool  // there are no more

	file   *source // which counts the chunks
	chunks table
	runs   table  // how many samples the chunks have, for each run of them
	sizes  table  // of each sample, unless they have one size
	size   int64  // of every sample, or zero
	units  *units // what the samples are made of, or nil when Cahut does not look into them

	chunk, run int64 // how many were read
	first      int64 // the number of the first sample of this chunk
	each       int64 // samples in a chunk of this run
	until      int64 // the chunk after which the next run starts
	count      int64 // samples of the track
	left       int64 // those that no chunk had yet
}

// table is a table of a track: count entries of width bytes, from at.
type table struct {
	src              *source
	at, count, width int64
}

// entry returns the entry i of the table.
func (t table) entry(i int64) ([]byte, error) {
	if i >= t.count {
		return nil, errForeign
	}
	return t.src.bytes(t.at+i*t.width, t.width)
}

// table opens the table that b holds, whose number of entries comes at skip
// and is followed by them.
func (s *source) table(b box, skip, width int64) (table, error) {
	h, err := s.field(b, skip, 4)
	if err != nil {
		return table{}, err
	}
	t := table{
		src:   newSource(s.ctx, s.r, s.size, tableBuffer),
		at:    b.body + skip + 4,
		count: int64(binary.BigEndian.Uint32(h)),
		width: width,
	}
	if t.count*width > b.end-t.at {
		return table{}, errForeign
	}
	return t, nil
}

// samples opens the tables of a track that stays.
func (t *track) samples(src *source) (*samples, error) {
	if t.outside || t.aside || t.codec == "encv" || t.codec == "enca" ||
		t.stsd.end == 0 || t.stts.end == 0 || t.stsc.end == 0 || t.stsz.end == 0 || t.stco.end == 0 {
		return nil, errForeign
	}
	s := &samples{file: src}
	width := int64(4)
	if t.wide {
		width = 8
	}
	var err error
	if s.chunks, err = src.table(t.stco, 4, width); err != nil {
		return nil, err
	}
	if s.runs, err = src.table(t.stsc, 4, 12); err != nil {
		return nil, err
	}
	h, err := src.field(t.stsz, 4, 8)
	if err != nil {
		return nil, err
	}
	s.size, s.count = int64(binary.BigEndian.Uint32(h)), int64(binary.BigEndian.Uint32(h[4:]))
	s.left = s.count
	if s.size == 0 {
		s.sizes, err = src.table(t.stsz, 8, 4)
	} else if t.handler == "soun" {
		s.size, err = t.frame(src, s.size)
	}
	return s, err
}

// next goes on to the next chunk that has samples.
func (s *samples) next() error {
	from := s.at
	for {
		if s.chunk == s.chunks.count {
			if s.left != 0 || s.run != s.runs.count {
				return errForeign // the tables do not agree
			}
			s.over = true
			return nil
		}
		if err := s.file.piece(); err != nil {
			return err
		}
		if s.chunk == s.until {
			if err := s.nextRun(); err != nil {
				return err
			}
		}
		b, err := s.chunks.entry(s.chunk)
		if err != nil {
			return err
		}
		at := uint64(binary.BigEndian.Uint32(b))
		if len(b) == 8 {
			at = binary.BigEndian.Uint64(b)
		}
		if at > math.MaxInt64 {
			return errForeign
		}
		s.first = s.count - s.left
		size, err := s.sum()
		if err != nil {
			return err
		}
		s.chunk++
		if size == 0 {
			continue
		}
		// The chunks of a track follow each other in every file that a
		// camera writes, so that Cahut goes through the file once.
		if int64(at) < from || int64(at) > s.file.size-size {
			return errForeign
		}
		s.at, s.end = int64(at), int64(at)+size
		return nil
	}
}

// nextRun reads how many samples have the chunks from this one on.
func (s *samples) nextRun() error {
	b, err := s.runs.entry(s.run)
	if err != nil {
		return err
	}
	if int64(binary.BigEndian.Uint32(b)) != s.chunk+1 {
		return errForeign
	}
	s.each = int64(binary.BigEndian.Uint32(b[4:]))
	s.run++
	s.until = s.chunks.count
	if s.run < s.runs.count {
		if b, err = s.runs.entry(s.run); err != nil {
			return err
		}
		s.until = int64(binary.BigEndian.Uint32(b)) - 1
		if s.until <= s.chunk {
			return errForeign
		}
	}
	return nil
}

// sum returns the size of the next chunk, whose samples it counts.
func (s *samples) sum() (int64, error) {
	if s.each > s.left {
		return 0, errForeign
	}
	if s.size > 0 {
		s.left -= s.each
		if s.each > s.file.size/s.size {
			return 0, errForeign
		}
		return s.each * s.size, nil
	}
	var sum int64
	for range s.each {
		n, err := s.sizeOf(s.count - s.left)
		if err != nil {
			return 0, err
		}
		sum += n
		s.left--
	}
	return sum, nil
}

// sizeOf returns the size of the sample i.
func (s *samples) sizeOf(i int64) (int64, error) {
	if s.size > 0 {
		return s.size, nil
	}
	b, err := s.sizes.entry(i)
	if err != nil {
		return 0, err
	}
	return int64(binary.BigEndian.Uint32(b)), nil
}

// pcm are the kinds of sound that are not compressed, with the bytes that
// one value takes, or zero when the track says it.
var pcm = map[string]int64{
	"twos": 0, "sowt": 0, "raw ": 0, "NONE": 0, "lpcm": 0, "ipcm": 0, "fpcm": 0,
	"in24": 3, "in32": 4, "fl32": 4, "fl64": 8, "ulaw": 1, "alaw": 1,
}

// frame returns how many bytes a sample of the sound of t takes, when its
// table says size for them all.
//
// A MOV counts as a sample each moment of a sound that is not compressed,
// and often says one byte for it, whatever it takes: its description tells
// the size then. Cahut would erase most of the sound if it took that byte
// for the size.
func (t *track) frame(src *source, size int64) (int64, error) {
	times, err := src.table(t.stts, 4, 8)
	if err != nil {
		return 0, err
	}
	b, err := times.entry(0)
	if err != nil {
		return 0, err
	}
	if binary.BigEndian.Uint32(b[4:]) > 1 && size > 1 {
		return size, nil // several moments in a sample, as when it is compressed
	}
	width, ok := pcm[t.codec]
	if b, err = src.field(t.stsd, 4, 4); err != nil {
		return 0, err
	}
	if !ok || binary.BigEndian.Uint32(b) != 1 {
		return 0, errForeign
	}
	// The description of a sound: 16 bytes that every one has, then its
	// version, its channels and its bits at 8, 16 and 18, or, in the
	// version 2, further on.
	const d = 8 + 16
	if b, err = src.field(t.stsd, d, 20); err != nil {
		return 0, err
	}
	channels, bits := int64(binary.BigEndian.Uint16(b[8:])), int64(binary.BigEndian.Uint16(b[10:]))
	var packet, moments int64 // what a packet takes, and how many moments it has
	version2 := binary.BigEndian.Uint16(b) == 2
	if version2 {
		if b, err = src.field(t.stsd, d+20, 36); err != nil {
			return 0, err
		}
		channels, bits = int64(binary.BigEndian.Uint32(b[12:])), int64(binary.BigEndian.Uint32(b[20:]))
		packet, moments = int64(binary.BigEndian.Uint32(b[28:])), int64(binary.BigEndian.Uint32(b[32:]))
	}
	if width == 0 {
		width = (bits + 7) / 8
	}
	if channels < 1 || channels > 256 || width < 1 || width > 8 {
		return 0, errForeign
	}
	frame := channels * width
	if version2 {
		// Its values may take more than their bits, as 24 of them in 4 bytes.
		if moments != 1 || packet < frame || packet > channels*8 {
			return 0, errForeign
		}
		frame = packet
	}
	if size != 1 && size != frame {
		return 0, errForeign
	}
	return frame, nil
}
