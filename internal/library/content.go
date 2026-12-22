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
)

// path returns where the file of the content uid lives.
func (s *Service) path(uid string) string {
	return filepath.Join(s.dir, uid)
}

// remove deletes the file of the content uid, and what lies next to it.
// What it cannot delete serves nothing, and Forget tries again.
func (s *Service) remove(uid string) {
	for _, suffix := range []string{"", thumbSuffix, firstSuffix} {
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
// the files as old that a crash left on the disk without a row. It returns
// how many contents it erased. The server runs it every hour.
func (s *Service) Forget(ctx context.Context, db *store.DB, now time.Time) (int, error) {
	before := now.Add(-UploadTTL)
	uids, err := forgetUploads(ctx, db, before)
	if err != nil {
		return 0, err
	}
	for _, uid := range uids {
		s.remove(uid)
	}
	orphans, err := s.orphans(ctx, db, before)
	if err != nil {
		return len(uids), err
	}
	for uid := range orphans {
		s.remove(uid)
	}
	return len(uids) + len(orphans), nil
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

// orphans returns the uids of the files of the library that no row names,
// last changed before before. The age matters: an upload that begins makes
// its file before its row shows.
func (s *Service) orphans(ctx context.Context, db *store.DB, before time.Time) (map[string]bool, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil // no file ever came
	}
	if err != nil {
		return nil, err
	}
	uids, err := texts(db.Read.QueryContext(ctx, "SELECT uid FROM library_contents"))
	if err != nil {
		return nil, err
	}
	known := make(map[string]bool, len(uids))
	for _, uid := range uids {
		known[uid] = true
	}
	orphans := map[string]bool{}
	for _, e := range entries {
		uid := strings.TrimSuffix(strings.TrimSuffix(e.Name(), thumbSuffix), firstSuffix)
		if known[uid] || !address.ValidID(uid) {
			continue
		}
		info, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue // a call has just deleted it
		}
		if err != nil {
			return nil, err
		}
		if info.ModTime().Before(before) {
			orphans[uid] = true
		}
	}
	return orphans, nil
}
