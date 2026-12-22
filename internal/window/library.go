package window

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"cahut.cloud/internal/library"
	"cahut.cloud/internal/operation"
)

// A version of a Window shows files of the libraries of Rooms beside its
// own. Its folder holds a link to what the library keeps of each, and
// window_files a row, which keeps that content for as long as the version
// lasts, whatever becomes of the file in its library. See
// docs/adr/0067-a-library-of-files-in-each-room.md.

// fromLibraries finds the file of a library that a file of a publication
// names with from_file, for the person that the call c acts for.
//
// Whatever puts the file out of their reach, or out of the reach of their
// AI, the refusal is the same, so that it says nothing of the Rooms and of
// the files of others. The Logbook, which the administrators read whole,
// keeps it without the reference, which may name a file of a personal Room.
func fromLibraries(ctx context.Context, c *operation.Call) func(ref string) (library.Found, error) {
	return func(ref string) (library.Found, error) {
		f, err := library.Find(ctx, c, ref)
		if err == nil || !operation.Public(err) {
			return f, err
		}
		kind := operation.ErrInvalid
		if errors.Is(err, operation.ErrNotFound) || errors.Is(err, operation.ErrForbidden) {
			kind, err = operation.ErrNotFound, library.NotFound(ref)
		}
		return library.Found{}, operation.LogAs(err, kind.Error()+": from_file names no file that the person reads")
	}
}

// placed returns the files of a library that the version number of the
// Window with the given id shows, by path.
func placed(ctx context.Context, tx *sql.Tx, id int64, number int) (map[string]decoded, error) {
	rows, err := tx.QueryContext(ctx, "SELECT path, content_id, coalesce(file_id, 0) FROM window_files WHERE window_id = ? AND number = ?", id, number)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := map[string]decoded{}
	for rows.Next() {
		var f decoded
		if err := rows.Scan(&f.path, &f.content, &f.file); err != nil {
			return nil, err
		}
		files[f.path] = f
	}
	return files, rows.Err()
}

// insertPlaced records those of files, the files of the version number of
// the Window with the given id, that come from a library: the ones that the
// call places, and the ones that it keeps from the version before.
func insertPlaced(ctx context.Context, tx *sql.Tx, id int64, number int, files []decoded) error {
	for _, f := range files {
		if f.content == 0 {
			continue
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO window_files (window_id, number, path, content_id, file_id) VALUES (?, ?, ?, ?, nullif(?, 0))",
			id, number, f.path, f.content, f.file)
		if err != nil {
			return err
		}
	}
	return nil
}

// freedBy returns how many bytes the limits count no more once the version
// number of the Window with the given id goes: those of its own files, and
// those of the files of a library that nothing else keeps.
func freedBy(ctx context.Context, tx *sql.Tx, id int64, number int) (int64, error) {
	var size int64
	err := tx.QueryRowContext(ctx, `
		SELECT v.size + (SELECT coalesce(sum(c.size), 0) FROM library_contents c
			WHERE c.id IN (SELECT content_id FROM window_files WHERE window_id = v.window_id AND number = v.number)
			  AND NOT EXISTS (SELECT 1 FROM library_files WHERE content_id = c.id)
			  AND NOT EXISTS (SELECT 1 FROM library_uploads WHERE content_id = c.id)
			  AND NOT EXISTS (SELECT 1 FROM window_files o WHERE o.content_id = c.id AND (o.window_id != v.window_id OR o.number != v.number)))
		FROM window_versions v WHERE v.window_id = ? AND v.number = ?`, id, number).Scan(&size)
	return size, err
}

// describePlaced marks those of files, the files of the version number of
// the Window with the given id, that come from a library. It gives their
// reference to those alone who read that library: olivier/passport.jpg says
// something of a personal Room to the members of another. The same people
// learn when the library holds another content for it since.
func describePlaced(ctx context.Context, c *operation.Call, id int64, number int, files []FileInfo) error {
	rows, err := c.Tx.QueryContext(ctx, `
		SELECT s.path, coalesce(r.id, 0), coalesce(r.name || '/' || f.name, ''), coalesce(f.content_id != s.content_id, 0)
		FROM window_files s LEFT JOIN library_files f ON f.id = s.file_id
			LEFT JOIN rooms r ON r.id = f.room_id AND r.id IN (SELECT room_id FROM room_members WHERE user_id = ?)
		WHERE s.window_id = ? AND s.number = ?`, c.Actor.UserID, id, number)
	if err != nil {
		return err
	}
	defer rows.Close()
	placed := map[string]FileInfo{} // by path
	for rows.Next() {
		var path string
		var room int64
		f := FileInfo{Library: true}
		if err := rows.Scan(&path, &room, &f.FromFile, &f.Outdated); err != nil {
			return err
		}
		if f.FromFile == "" || !c.Actor.Reaches(room) {
			f.FromFile, f.Outdated = "", false
		}
		placed[path] = f
	}
	for i, f := range files {
		p := placed[f.Path]
		files[i].Library, files[i].FromFile, files[i].Outdated = p.Library, p.FromFile, p.Outdated
	}
	return rows.Err()
}

// placedDetail returns what the Logbook keeps of the files of a library
// among files: how many they are, and never which.
func placedDetail(files []decoded) string {
	n := 0
	for _, f := range files {
		if f.content != 0 {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(", %d from the library", n)
}

// shown returns, for each of the files of libraries given by id, the
// Windows out of the trash whose current version shows what the file holds
// now, as room/name, among those that query gives to the caller of c. The
// library asks it: see library.Service.SetShown.
func (s *Service) shown(ctx context.Context, c *operation.Call, files []int64) (map[int64][]string, error) {
	filesOf, err := showing(ctx, c.Tx, files)
	if err != nil || len(filesOf) == 0 {
		return nil, err
	}
	windows, err := json.Marshal(slices.Collect(maps.Keys(filesOf)))
	if err != nil {
		return nil, err
	}
	found, err := s.query(ctx, c, "w.trashed_at IS NULL AND w.id IN (SELECT value FROM json_each(?))", string(windows))
	if err != nil {
		return nil, err
	}
	names := map[int64][]string{}
	for _, w := range found {
		for _, f := range filesOf[w.id] {
			names[f] = append(names[f], w.Room+"/"+w.Name)
		}
	}
	return names, nil
}

// outdated returns the Windows whose current version shows what the file of a
// library given by id held before it was replaced, once or several times, as
// room/name, among those that the person c acts for may update: neither those
// of the trash, nor those that moderators withdrew. The library asks it: see
// library.Service.SetOutdated.
func (s *Service) outdated(ctx context.Context, c *operation.Call, file int64) ([]string, error) {
	found, err := s.query(ctx, c, `w.trashed_at IS NULL AND w.withdrawn_at IS NULL AND EXISTS (
		SELECT 1 FROM library_files f JOIN window_files s ON s.file_id = f.id AND s.content_id != f.content_id
		WHERE f.id = ? AND s.window_id = w.id AND s.number = w.version)`, file)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(found))
	for i, w := range found {
		names[i] = w.Room + "/" + w.Name
	}
	return names, nil
}

// showing returns which of the files of libraries given by id the current
// version of each Window shows, by the id of the Window.
func showing(ctx context.Context, tx *sql.Tx, files []int64) (map[int64][]int64, error) {
	ids, err := json.Marshal(files)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT w.id, f.id
		FROM library_files f JOIN window_files s ON s.file_id = f.id AND s.content_id = f.content_id
			JOIN windows w ON w.id = s.window_id AND w.version = s.number
		WHERE f.id IN (SELECT value FROM json_each(?))`, string(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	filesOf := map[int64][]int64{}
	for rows.Next() {
		var window, file int64
		if err := rows.Scan(&window, &file); err != nil {
			return nil, err
		}
		filesOf[window] = append(filesOf[window], file)
	}
	return filesOf, rows.Err()
}
