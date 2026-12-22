package window

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"time"

	"cahut.cloud/internal/store"
)

// A call writes the folder of a version before its commit, and removes what
// it deletes after it. If Cahut stops in between, a folder stays that no row
// names. Nothing serves it, but it holds its files on the disk, among them
// the video that a person thought deleted.
//
// The ids of Windows and the numbers of their versions only go up. What the
// database gave and names no more is gone for good. What it never gave is
// the next one, left by a call that never committed, unless the database is
// older than the folders, as after an update that failed and went back: they
// may then be all that is left of what people published since. As soon as
// the folders of the Cahut say so, all that the database never gave stays,
// for as long as they do: a publication takes the place of one of them, and
// may end it. One publication since says nothing: it looks as a crash does,
// and its folder goes a day after it was written.

// leftFor is how old the folder of a version that no row names is when Sweep
// erases it.
const leftFor = 24 * time.Hour

// Sweep erases, as of now, the folders that a crash left among those of the
// Windows: the whole of the Windows that are gone, their data with them, and
// the versions that no row names. It returns how many it erased. It keeps
// all that it does not know, follows no symbolic link, and goes on after a
// folder that it cannot erase. The server runs it every hour, and no other
// process does: it stops the workers of the databases that it erases.
func (s *Service) Sweep(ctx context.Context, db *store.DB, now time.Time) (int, error) {
	root, err := os.OpenRoot(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil // no Window was ever published
	}
	if err != nil {
		return 0, err
	}
	defer root.Close()
	// The rows are read after the folders: a Window published in between has
	// a row and no folder here, never the reverse.
	ids, err := numbered(root, ".")
	if err != nil {
		return 0, err
	}
	var errs []error
	folders := map[int64]map[int64]bool{} // the versions on the disk, by the id of their Window
	for id := range ids {
		numbers, err := numbered(root, strconv.FormatInt(id, 10))
		if err != nil && !errors.Is(err, fs.ErrNotExist) { // a call may have just deleted it
			errs = append(errs, fmt.Errorf("list the versions of a Window in %s: %w", s.dir, err))
		}
		folders[id] = numbers
	}
	rows, last, err := named(ctx, db)
	if err != nil {
		return 0, errors.Join(append(errs, err)...)
	}
	older := olderThan(folders, rows, last)

	erased := 0
	for id, numbers := range folders {
		if ctx.Err() != nil {
			return erased, errors.Join(append(errs, ctx.Err())...)
		}
		dir := strconv.FormatInt(id, 10)
		if _, exists := rows[id]; !exists && id <= last {
			s.data.Stop(s.dataDir(id))
			if err := root.RemoveAll(dir); err != nil {
				errs = append(errs, fmt.Errorf("erase the folder of a Window that is gone in %s: %w", s.dir, err))
				continue
			}
			erased++
			continue
		}
		next := nextOf(rows[id])
		for number := range numbers {
			if rows[id][number] || older && number >= next {
				continue
			}
			gone, err := eraseVersion(ctx, db, root, id, number, now.Add(-leftFor))
			if err != nil {
				errs = append(errs, fmt.Errorf("erase a version that a crash left in %s: %w", filepath.Join(s.dir, dir), err))
			}
			if gone {
				erased++
			}
		}
	}
	return erased, errors.Join(errs...)
}

// olderThan reports whether folders, those of the versions on the disk by the
// id of their Window, say that the database is older than them: rows, the
// versions that it names, lack a folder; or a folder is beyond the next
// version, or beyond the next Window after last; or several are the next
// one, for a crash leaves one at most, which goes a day later. It may say so
// for a while of what a call does between the reading of the one and of the
// other.
func olderThan(folders, rows map[int64]map[int64]bool, last int64) bool {
	for id, versions := range rows {
		for number := range versions {
			if !folders[id][number] {
				return true
			}
		}
	}
	never := 0 // the folders that the database never gave
	for id, numbers := range folders {
		if id > last+1 {
			return true
		}
		if _, exists := rows[id]; !exists && id <= last {
			continue // it is gone, whatever it holds
		}
		next := nextOf(rows[id])
		for number := range numbers {
			if number > next {
				return true
			}
			if number == next {
				never++
			}
		}
	}
	return never > 1
}

// nextOf returns the number that the next version of a Window takes, after
// versions, those that its rows name.
func nextOf(versions map[int64]bool) int64 {
	var last int64
	for number := range versions {
		last = max(last, number)
	}
	return last + 1
}

// eraseVersion erases the folder of the version number of the Window id, in
// root, and reports whether it did: it does not when the folder changed since
// before, nor when a row names it by now. It leaves the data of the Window.
func eraseVersion(ctx context.Context, db *store.DB, root *os.Root, id, number int64, before time.Time) (bool, error) {
	dir := path.Join(strconv.FormatInt(id, 10), strconv.FormatInt(number, 10))
	info, err := root.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil // a call has just deleted it
	}
	if err != nil || !info.ModTime().Before(before) {
		return false, err
	}
	// A publication holds the write lock of the database from before it
	// makes its folder until its commit: while this transaction lasts, none
	// is under way, in this process nor in another. It lasts until the
	// folder is gone, even when ctx is done before.
	conn, err := db.Write.Conn(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	ctx = context.WithoutCancel(ctx)
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck // it only read
	var named bool
	err = tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM ("+namedVersions+") WHERE window_id = ? AND number = ?)", id, number).Scan(&named)
	if err != nil || named {
		return false, err
	}
	err = root.RemoveAll(dir)
	return err == nil, err
}

// namedVersions selects every version that a row names.
const namedVersions = `
	SELECT id AS window_id, version AS number FROM windows
	UNION SELECT id, previous FROM windows WHERE previous IS NOT NULL
	UNION SELECT window_id, number FROM window_versions`

// named returns the versions that the rows name, by the id of their Window,
// and the last id that a Window got, as they stand together: a Window with
// an id up to that one and no row is gone, for no id is given twice.
func named(ctx context.Context, db *store.DB) (versions map[int64]map[int64]bool, last int64, err error) {
	tx, err := db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback() //nolint:errcheck // it only read
	if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(seq), 0) FROM sqlite_sequence WHERE name = 'windows'").Scan(&last); err != nil {
		return nil, 0, err
	}
	rows, err := tx.QueryContext(ctx, namedVersions)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	versions = map[int64]map[int64]bool{}
	for rows.Next() {
		var id, number int64
		if err := rows.Scan(&id, &number); err != nil {
			return nil, 0, err
		}
		if versions[id] == nil {
			versions[id] = map[int64]bool{}
		}
		versions[id][number] = true
	}
	return versions, last, rows.Err()
}

// numbered returns the numbers that name a folder of dir, in root, as Cahut
// writes them. It leaves out the rest: files, symbolic links, which lead
// anywhere, and other names, such as data or 007.
func numbered(root *os.Root, dir string) (map[int64]bool, error) {
	entries, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		return nil, err
	}
	numbers := map[int64]bool{}
	for _, e := range entries {
		n, err := strconv.ParseInt(e.Name(), 10, 64)
		if err == nil && n > 0 && strconv.FormatInt(n, 10) == e.Name() && e.IsDir() {
			numbers[n] = true
		}
	}
	return numbers, nil
}
