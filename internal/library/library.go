// Package library keeps the files that people send to the Rooms of a Cahut,
// their photos, videos and PDFs, for their AIs to place in Windows. Each
// Room has its library. What a file holds is kept once on the disk, as long
// as a file, an upload or a version of a Window keeps it. See
// docs/adr/0067-a-library-of-files-in-each-room.md.
package library

import (
	"context"
	"time"

	"cahut.cloud/internal/operation"
)

// Limits of a library.
const (
	MaxFile  = 500_000_000 // bytes of a file: 500 MB, in the decimal units that the console shows
	MaxFiles = 2000        // files of a library, those on their way included

	// UploadTTL is how long an upload may last: what it sent goes after
	// that, when it did not end.
	UploadTTL = 24 * time.Hour
	// StalledAfter is how long an upload may be silent before it gives its
	// place to another one of the same person.
	StalledAfter = 10 * time.Minute
	// PartSize is how much of a file its sender gives in one request, and
	// how much arrives between two looks at the free space of the disk.
	PartSize = 8 << 20
	// Recheck is how long a part goes on before it asks again whether its
	// upload is still under way, when fewer bytes than PartSize came.
	Recheck = time.Minute
)

// Service runs the operations of the library and knows where its files live.
type Service struct {
	dir      string
	base     string
	console  string
	key      []byte
	writers  writers
	recheck  time.Duration // Recheck; tests make it shorter
	shown    func(ctx context.Context, c *operation.Call, files []int64) (map[int64][]string, error)
	outdated func(ctx context.Context, c *operation.Call, file int64) ([]string, error)
}

// NewService returns a service that keeps the files of the library under
// dir, <cahut>/library, and gives addresses under base and console, those of
// the Cahut and of its console with their final slash, or none when they are
// empty. It signs with key those that open something.
func NewService(dir, base, console string, key []byte) *Service {
	return &Service{dir: dir, base: base, console: console, key: key, recheck: Recheck}
}

// SetShown gives the function that says where files are shown: for those
// given by id, the Windows whose current version shows what each holds now,
// as room/name, among those that the caller of c may open. The package of
// Windows, which imports this one, has it.
func (s *Service) SetShown(shown func(ctx context.Context, c *operation.Call, files []int64) (map[int64][]string, error)) {
	s.shown = shown
}

// SetOutdated gives the function that says which Windows a replacement leaves
// behind: those whose current version shows what the file given by id held
// before, as room/name, among those that the person c acts for may update.
func (s *Service) SetOutdated(outdated func(ctx context.Context, c *operation.Call, file int64) ([]string, error)) {
	s.outdated = outdated
}

// windowsOf returns the Windows that show each of the files given by id, as
// SetShown says.
func (s *Service) windowsOf(ctx context.Context, c *operation.Call, files ...int64) (map[int64][]string, error) {
	if s.shown == nil || len(files) == 0 {
		return nil, nil
	}
	return s.shown(ctx, c, files)
}

// Register adds the operations of the library to r.
func (s *Service) Register(r *operation.Registry) {
	s.registerFiles(r)
	s.registerUploads(r)
	s.registerLinks(r)
	s.registerAddresses(r)
}

// Dir returns the folder of the library.
func (s *Service) Dir() string {
	return s.dir
}
