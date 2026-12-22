package library

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
)

// The end of an upload cleans its file, and draws its thumbnail. That is
// slow, and comes in prepareFinish, before the transaction. What the
// database says of the file changes in the transaction, all at once, and
// the file is cut to its final size only after it. So an end that is
// refused, or that stops at any point, leaves an upload with every byte that
// it announced, which may be ended again: a file that is cleaned twice is
// the same as once. Only a power cut may leave another one, which never
// passes for clean while it tells the place: see erase.
//
// A server that stops between the transaction and the cut leaves a file
// longer than its row says, with nothing but zeros after what the library
// keeps. The size of a file is that of its row: the limits count it, and
// Open serves no more. Forget cuts the file a day later.

// examined is what the end of an upload found in its file, for its
// transaction.
type examined struct {
	media           // without its thumbnail, which is on the disk by then
	thumbnail bool  // it has one
	size      int64 // of what the library keeps of the file
}

// examine cleans f, the file of the upload u, which has all its bytes, and
// writes its thumbnail next to it. The disk holds both once it returns. The
// caller is the one writer of the upload. gone is true when the upload went
// in the meantime, with its files.
//
// It holds no connection to the database: it may wait for its turn to decode
// an image. When ctx is done, it fails, and the upload stays as it was.
func (s *Service) examine(ctx context.Context, u upload, f *os.File) (x examined, gone bool, err error) {
	image, first, err := s.first(u.uid)
	if err != nil {
		return examined{}, false, err
	}
	defer image.Close() // which may be nil: it then does nothing
	m, size, err := examine(ctx, f, u.size, u.originals, u.named, first)
	if err != nil {
		return examined{}, false, err
	}
	x = examined{media: m, thumbnail: m.Thumbnail != nil, size: size}
	if x.thumbnail {
		err = s.writeThumbnail(u.uid, m.Thumbnail)
		x.Thumbnail = nil
	}
	// What cancels an upload deletes its file, then its thumbnail, even one
	// that is being written: either the file is gone by now, or that one
	// still finds this thumbnail.
	if _, err := os.Stat(s.path(u.uid)); errors.Is(err, fs.ErrNotExist) {
		s.remove(u.uid)
		return examined{}, true, nil
	}
	if err != nil {
		return examined{}, false, err
	}
	return x, false, errors.Join(f.Sync(), syncDir(s.dir))
}

// first opens the first image of the video uid, which is not read in memory:
// many of them may wait for their turn. It returns nil when there is none.
func (s *Service) first(uid string) (*os.File, *io.SectionReader, error) {
	f, err := os.Open(s.path(uid) + firstSuffix)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, io.NewSectionReader(f, 0, info.Size()), nil
}

// writeThumbnail writes the thumbnail of the content uid, whole or not at
// all: a second end of the same upload writes it again while the console
// may show it.
func (s *Service) writeThumbnail(uid string, jpeg []byte) error {
	at := s.path(uid) + newSuffix
	f, err := os.OpenFile(at, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(jpeg)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(at, s.path(uid)+thumbSuffix)
}

// cut takes from the disk what the library does not keep of the upload u,
// which has just ended: what follows the first size bytes of its file, and
// the first image of a video. It does so as the one writer of the upload:
// another end of it, which began before this one was committed, may still be
// reading both, and one that begins after the cut reads that the upload
// ended before it looks at the file.
//
// It does not wait for that other end, which may take long: the file is cut
// once it is done. The limits count what the library keeps, so that what a
// cut forgets would be more than they allow.
func (s *Service) cut(u upload, size int64) {
	s.writers.after(u.hash, func() {
		if size < u.size {
			_ = os.Truncate(s.path(u.uid), size)
		}
		_ = os.Remove(s.path(u.uid) + firstSuffix)
	})
}
