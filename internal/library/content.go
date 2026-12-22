package library

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cahut.cloud/internal/address"
	"cahut.cloud/internal/operation"
	"cahut.cloud/internal/store"
)

// A content is what a file of the library holds. It has a row, and a file
// on the disk named by its uid, which no other content ever takes. Its file
// is there before its row is committed, and leaves after its row is gone: if
// Cahut stops between the two, a file stays without a row, which Forget
// erases.
//
// A power cut may do the reverse. SQLite then keeps a sound database, and
// may lose the last commits, for it does not sync each of them
// (synchronous=NORMAL): a row that was deleted comes back, and its file does
// not. What opens a content says then that it is not there.

// What lies next to the file of a content, under its uid and one of these.
const (
	// thumbSuffix is for its thumbnail, a JPEG, which the server alone
	// writes.
	thumbSuffix = ".thumb"
	thumbType   = "image/jpeg"
	// firstSuffix is for the first image of a video, as the browser that
	// sends it drew it: the end of the upload makes the thumbnail from it,
	// and nothing serves it.
	firstSuffix = ".first"
	// newSuffix is for a thumbnail that is being written.
	newSuffix = ".new"
)

// path returns where the file of the content uid lives.
func (s *Service) path(uid string) string {
	return filepath.Join(s.dir, uid)
}

// remove deletes the file of the content uid, then what lies next to it.
// What it cannot delete serves nothing, and Forget tries again.
func (s *Service) remove(uid string) {
	for _, suffix := range []string{"", thumbSuffix, newSuffix, firstSuffix} {
		_ = os.Remove(s.path(uid) + suffix)
	}
}

// Collect deletes the contents that nothing keeps any more, and their files
// once the call has succeeded. A call that takes away a file, an upload or
// a version of a Window calls it last.
func (s *Service) Collect(ctx context.Context, c *operation.Call) error {
	uids, err := collect(ctx, c.Tx)
	if err != nil {
		return err
	}
	c.AfterCommit(func() {
		for _, uid := range uids {
			s.remove(uid)
		}
	})
	return nil
}

// collect deletes, in tx, the contents that no file, no upload and no
// version of a Window keeps, and returns their uids.
func collect(ctx context.Context, tx *sql.Tx) ([]string, error) {
	return texts(tx.QueryContext(ctx, `
		DELETE FROM library_contents AS c
		WHERE NOT EXISTS (SELECT 1 FROM library_files WHERE content_id = c.id)
		  AND NOT EXISTS (SELECT 1 FROM library_uploads WHERE content_id = c.id)
		  AND NOT EXISTS (SELECT 1 FROM window_files WHERE content_id = c.id)
		RETURNING uid`))
}

// texts reads the rows of a query of one text column.
func texts(rows *sql.Rows, err error) ([]string, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Forget erases, as of now, the uploads that began more than UploadTTL ago,
// with what the unfinished ones sent, the contents that nothing keeps, and
// the files as old that a crash left on the disk without a row, or longer
// than their row says. It returns how many contents it erased. The server
// runs it every hour.
func (s *Service) Forget(ctx context.Context, db *store.DB, now time.Time) (int, error) {
	before := now.Add(-UploadTTL)
	uids, err := forgetUploads(ctx, db, before)
	if err != nil {
		return 0, err
	}
	for _, uid := range uids {
		s.remove(uid)
	}
	orphans, err := s.sweep(ctx, db, before)
	return len(uids) + orphans, err
}

// forgetUploads deletes the uploads that began before before, then the
// contents that nothing keeps any more, and returns their uids.
func forgetUploads(ctx context.Context, db *store.DB, before time.Time) ([]string, error) {
	tx, err := db.Write.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	if _, err := tx.ExecContext(ctx, "DELETE FROM library_uploads WHERE created_at < ?", store.FormatTime(before)); err != nil {
		return nil, err
	}
	uids, err := collect(ctx, tx)
	if err != nil {
		return nil, err
	}
	return uids, tx.Commit()
}

// sweep goes over the files of the library that were last changed before
// before. It erases those that no row names, and returns how many contents
// they were. Of the contents that no upload holds any more, it takes what a
// server that stopped at the end of their upload left: the bytes after the
// size that their row says, and what lies next to them but their thumbnail.
// See finish.go.
//
// The age matters: an upload that begins makes its file before its row
// shows, and one whose end is under way began less than UploadTTL ago.
func (s *Service) sweep(ctx context.Context, db *store.DB, before time.Time) (int, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil // no file ever came
	}
	if err != nil {
		return 0, err
	}
	kept, err := sizes(ctx, db)
	if err != nil {
		return 0, err
	}
	orphans := map[string]bool{}
	for _, e := range entries {
		uid, _, _ := strings.Cut(e.Name(), ".")
		size, known := kept[uid]
		if known && size == underWaySize || !address.ValidID(uid) {
			continue
		}
		info, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue // a call has just deleted it
		}
		if err != nil {
			return len(orphans), err
		}
		if !info.ModTime().Before(before) {
			continue
		}
		// What fails here serves nothing either, and the next sweep tries it
		// again.
		switch strings.TrimPrefix(e.Name(), uid) {
		case "":
			if known && info.Size() > size {
				_ = os.Truncate(s.path(uid), size)
			}
		case firstSuffix, newSuffix:
			_ = os.Remove(s.path(e.Name()))
		}
		if !known {
			s.remove(uid)
			orphans[uid] = true
		}
	}
	return len(orphans), nil
}

// underWaySize stands for the size of a content whose upload is under way.
const underWaySize = -1

// sizes returns the size of each content of the library, by its uid.
func sizes(ctx context.Context, db *store.DB) (map[string]int64, error) {
	rows, err := db.Read.QueryContext(ctx, `
		SELECT c.uid, iif(EXISTS (SELECT 1 FROM library_uploads WHERE content_id = c.id), ?, c.size) FROM library_contents c`, underWaySize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var uid string
		var size int64
		if err := rows.Scan(&uid, &size); err != nil {
			return nil, err
		}
		out[uid] = size
	}
	return out, rows.Err()
}
