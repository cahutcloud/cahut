package library

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"slices"
	"sort"
	"time"

	"cahut.cloud/internal/disk"
	"cahut.cloud/internal/operation"
	"cahut.cloud/internal/settings"
)

// An upload under way holds a place for its file: one of those of the
// library, and the bytes that it announced. A phone that lost its connection
// may come back to it for UploadTTL. Until then, it gives its place only to
// another upload of its person, once it has been silent for StalledAfter,
// and when there is no other place. See
// docs/adr/0067-a-library-of-files-in-each-room.md.

// stalled is an upload that has been silent for StalledAfter.
type stalled struct {
	hash     []byte
	room     int64
	size     int64 // announced, which the limits count
	received int64 // which the disk holds
	last     time.Time
}

// makePlace checks that a file of size bytes that the person userID sends to
// the Room roomID has its place: in the library, whose files on their way
// count, those that replace another included, under the limits of the Cahut,
// and on the disk of the server. When it has none, it takes that of as few
// stalled uploads of the person as it needs, from the one that has been
// silent for the longest. When all of them would not do, it takes none.
func (s *Service) makePlace(ctx context.Context, c *operation.Call, roomID, userID, size int64) error {
	var files int
	err := c.Tx.QueryRowContext(ctx, `
		SELECT (SELECT count(*) FROM library_files WHERE room_id = ?1) +
			(SELECT count(*) FROM library_uploads WHERE room_id = ?1 AND content_id IS NOT NULL)`, roomID).Scan(&files)
	if err != nil {
		return err
	}
	// fits checks the bytes of the file, once some uploads are gone.
	fits := func(gone []stalled) error {
		var announced, received int64
		for _, u := range gone {
			announced, received = announced+u.size, received+u.received
		}
		if err := settings.CheckFileDisk(ctx, c, roomID, size-announced); err != nil {
			return err
		}
		return disk.Check(s.dir, size-received)
	}
	tooMany, refusal := files+1-MaxFiles, fits(nil)
	if tooMany <= 0 && refusal == nil {
		return nil
	}

	others, err := s.silent(ctx, c.Tx, userID, c.Now.Add(-StalledAfter))
	if err != nil {
		return err
	}
	var gone []stalled
	for ; tooMany > 0; tooMany-- {
		// An upload to another Room holds no place in this library.
		i := slices.IndexFunc(others, func(u stalled) bool { return u.room == roomID })
		if i < 0 {
			return errLibraryFull
		}
		gone = append(gone, others[i])
		others = slices.Delete(others, i, i+1)
	}
	// A search, since a person may have thousands of them, and each look at
	// the limits adds up what the whole Cahut keeps.
	all := slices.Concat(gone, others)
	more := sort.Search(len(others)+1, func(n int) bool {
		err := fits(all[:len(gone)+n])
		if err != nil && refusal == nil {
			refusal = err // the file fitted above, before the disk filled
		}
		return err == nil
	})
	if more > len(others) {
		return refusal
	}
	for _, u := range all[:len(gone)+more] {
		if _, err := c.Tx.ExecContext(ctx, "DELETE FROM library_uploads WHERE hash = ?", u.hash); err != nil {
			return err
		}
	}
	return s.Collect(ctx, c)
}

// silent returns the uploads under way of the person userID that received
// nothing since before, from the one that has been silent for the longest.
func (s *Service) silent(ctx context.Context, tx *sql.Tx, userID int64, before time.Time) ([]stalled, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT u.hash, u.room_id, c.uid, c.size
		FROM library_uploads u JOIN library_contents c ON c.id = u.content_id WHERE u.user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []stalled
	for rows.Next() {
		var u stalled
		var uid string
		if err := rows.Scan(&u.hash, &u.room, &uid, &u.size); err != nil {
			return nil, err
		}
		// Its file changes with each byte that arrives. Without a file,
		// which a power cut may take, no byte can arrive any more: it goes
		// before the others.
		info, err := os.Stat(s.path(uid))
		if err == nil {
			u.received, u.last = info.Size(), info.ModTime()
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if u.last.Before(before) {
			out = append(out, u)
		}
	}
	slices.SortStableFunc(out, func(a, b stalled) int { return a.last.Compare(b.last) })
	return out, rows.Err()
}
