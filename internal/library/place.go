package library

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"cahut.cloud/internal/disk"
)

// hardLink makes newname a hard link to oldname. Tests replace it.
var hardLink = os.Link

// Place puts what the content uid holds at dst, where nothing is yet, for a
// version of a Window. It is a hard link, which costs the disk nothing, or
// a copy where the disk has none, as long as there is room for it, and
// until ctx is done. size is what the content weighs, as its row says.
//
// The end of an upload cuts the file of a content to its size after its call
// has succeeded, or never when Cahut stops in between. A file still longer
// than size is copied up to there, so that no Window serves what was to go.
func (s *Service) Place(ctx context.Context, uid string, size int64, dst string) error {
	from, err := os.Open(s.path(uid))
	if errors.Is(err, fs.ErrNotExist) {
		return errContentLost
	}
	if err != nil {
		return err
	}
	defer from.Close()
	info, err := from.Stat()
	if err != nil {
		return err
	}
	if info.Size() < size {
		return errContentLost
	}
	if info.Size() == size && hardLink(s.path(uid), dst) == nil {
		return nil
	}
	if err := disk.Check(filepath.Dir(dst), size); err != nil {
		return err
	}
	to, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.CopyN(to, &boundReader{ctx: ctx, r: from}, size); err != nil {
		to.Close()
		return err
	}
	return to.Close()
}

// Head returns the first n bytes of what the content uid holds, or all of it
// when it holds fewer: the search of Windows reads the pages of a library so,
// for a content may weigh far more than the memory of a server.
func (s *Service) Head(uid string, n int64) ([]byte, error) {
	f, err := os.Open(s.path(uid))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errContentLost
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, n))
}
