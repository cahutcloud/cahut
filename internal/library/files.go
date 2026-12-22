package library

import (
	"context"
	"time"

	"cahut.cloud/internal/account"
	"cahut.cloud/internal/store"
)

// File describes a file of a library.
type File struct {
	File     string    `json:"file" jsonschema:"its Room and its name, as from_file takes it"`
	Type     string    `json:"type"`
	Size     int64     `json:"size"`
	Width    int       `json:"width,omitempty"`
	Height   int       `json:"height,omitempty"`
	Duration float64   `json:"duration,omitempty" jsonschema:"seconds"`
	Warning  string    `json:"warning,omitempty" jsonschema:"heic or hevc: most browsers do not show it"`
	Located  bool      `json:"located,omitempty" jsonschema:"it may still say where it was taken"`
	Changed  time.Time `json:"changed_at"`
	Windows  []string  `json:"windows,omitempty" jsonschema:"the Windows that show it"`
}

// describe returns the file id as the operations of the library give it.
func describe(ctx context.Context, q account.RowQuerier, id int64) (File, error) {
	var f File
	var ms int64
	var changed string
	err := q.QueryRowContext(ctx, `
		SELECT r.name || '/' || f.name, c.type, c.size, coalesce(c.width, 0), coalesce(c.height, 0), coalesce(c.duration_ms, 0),
			c.warning, c.located, f.changed_at
		FROM library_files f JOIN rooms r ON r.id = f.room_id JOIN library_contents c ON c.id = f.content_id
		WHERE f.id = ?`, id).Scan(&f.File, &f.Type, &f.Size, &f.Width, &f.Height, &ms, &f.Warning, &f.Located, &changed)
	if err != nil {
		return File{}, err
	}
	f.Duration = float64(ms) / 1000
	f.Changed, err = store.ParseTime(changed)
	return f, err
}
