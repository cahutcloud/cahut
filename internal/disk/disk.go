// Package disk watches the space left on the disk of the server, which all
// its Cahuts and their databases share.
package disk

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"path/filepath"
	"strconv"
	"syscall"

	"cahut.cloud/internal/operation"
)

// MinFreeSpace is the space that a publication, or a file of a library,
// leaves free on the disk of the server: below it, a Cahut refuses to add
// anything, rather than let a full disk stop them all. The limits of each
// Cahut come on top: see docs/adr/0030-kind-and-limits-of-each-cahut.md.
const MinFreeSpace = 1 << 30

// Free returns the bytes free for Cahut on the disk that holds dir, or on
// that of its nearest folder that exists. Tests replace it.
var Free = func(dir string) (int64, error) {
	for {
		var st syscall.Statfs_t
		err := syscall.Statfs(dir, &st)
		if err == nil {
			// The size of a block is an int64 on Linux and a uint32 on
			// macOS: its text reads the same on both.
			block, err := strconv.ParseUint(fmt.Sprint(st.Bsize), 10, 64)
			return int64(min(st.Bavail*block, math.MaxInt64)), err
		}
		if parent := filepath.Dir(dir); parent != dir && errors.Is(err, fs.ErrNotExist) {
			dir = parent
			continue
		}
		return 0, err
	}
}

// FreeSpace fills the refusal of a disk almost full.
type FreeSpace struct {
	Free int64 `json:"free" jsonschema:"what is left on the disk, in MiB"`
}

// almostFull refuses what the disk has no room for.
var almostFull = operation.NewRefusalOf[FreeSpace]("disk_almost_full", operation.ErrInvalid,
	"the disk of the server is almost full, with {free} MiB free: nothing was added. "+
		"Ask its administrator to make room, or purge Windows from the trash")

// Check refuses to add size bytes under dir when they would leave less than
// MinFreeSpace on its disk.
func Check(dir string, size int64) error {
	free, err := Free(dir)
	if err != nil {
		return err
	}
	if free-MinFreeSpace < size {
		return almostFull(FreeSpace{Free: free >> 20})
	}
	return nil
}
