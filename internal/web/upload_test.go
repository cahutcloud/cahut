package web

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cahut.cloud/internal/address"
	"cahut.cloud/internal/library"
)

// The service erases, in every Cahut, the files that a crash left in its
// library without a row, a day after they came.
func TestForgetUploadsOfEveryCahut(t *testing.T) {
	f := setup(t)
	now := time.Now()
	left := map[string]string{}
	for _, domain := range []string{"localhost", "beta.localhost"} {
		dir := f.open(t, domain).Library.Dir()
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		left[domain] = filepath.Join(dir, address.NewID())
		if err := os.WriteFile(left[domain], []byte("half a photo"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.web.ForgetUploads(context.Background(), now.Add(library.UploadTTL-time.Hour))
	for domain, p := range left {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("a file of 23 hours in %s: %v", domain, err)
		}
	}
	f.web.ForgetUploads(context.Background(), now.Add(library.UploadTTL+time.Hour))
	for domain, p := range left {
		if _, err := os.Stat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("a file of 25 hours in %s is still there: %v", domain, err)
		}
	}
}
