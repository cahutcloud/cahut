package disk

import (
	"errors"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"cahut.cloud/internal/operation"
)

func TestCheck(t *testing.T) {
	free := int64(MinFreeSpace + 5<<20)
	defer func(old func(string) (int64, error)) { Free = old }(Free)
	Free = func(string) (int64, error) { return free, nil }
	if err := Check(t.TempDir(), 5<<20); err != nil {
		t.Errorf("what fits: %v", err)
	}
	err := Check(t.TempDir(), 5<<20+1)
	var r *operation.Refusal
	if !errors.Is(err, operation.ErrInvalid) || !errors.As(err, &r) || r.Code != "disk_almost_full" || !strings.Contains(err.Error(), "1029 MiB free") {
		t.Errorf("a byte too many: %v", err)
	}
	if err := Check(t.TempDir(), math.MaxInt64); err == nil {
		t.Error("the largest size fits")
	}
}

// TestFree checks that the space of a folder that does not exist yet is
// that of the disk where it will be.
func TestFree(t *testing.T) {
	dir := t.TempDir()
	here, err := Free(dir)
	if err != nil || here <= 0 {
		t.Fatalf("Free = %d, %v", here, err)
	}
	if later, err := Free(filepath.Join(dir, "library", "later")); err != nil || later <= 0 {
		t.Errorf("Free of a folder to come = %d, %v", later, err)
	}
}
