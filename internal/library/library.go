// Package library keeps the files that people send to the Rooms of a Cahut,
// their photos, videos and PDFs, for their AIs to place in Windows. Each
// Room has its library. What a file holds is kept once on the disk, as long
// as a file, an upload or a version of a Window keeps it. See
// docs/adr/0067-a-library-of-files-in-each-room.md.
package library

import "time"

// UploadTTL is how long an upload may last: what it sent goes after that,
// when it did not end.
const UploadTTL = 24 * time.Hour

// Service runs the operations of the library and knows where its files live.
type Service struct {
	dir     string
	base    string
	console string
	key     []byte
}

// NewService returns a service that keeps the files of the library under
// dir, <cahut>/library, and gives addresses under base and console, those of
// the Cahut and of its console with their final slash, or none when they are
// empty. It signs with key those that open something.
func NewService(dir, base, console string, key []byte) *Service {
	return &Service{dir: dir, base: base, console: console, key: key}
}

// Dir returns the folder of the library.
func (s *Service) Dir() string {
	return s.dir
}
