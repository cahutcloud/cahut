package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cahut.cloud/internal/disk"
	"cahut.cloud/internal/operation"
)

// TestPlace places a content in the folder of a Window: as a link to it, or
// as a copy where the disk has no hard links, or where the content was not
// cut yet to the size that its row gives.
func TestPlace(t *testing.T) {
	f := setup(t)
	f.add(t, f.olivier, "", "team.jpg", "a photo")
	file, err := f.found(f.olivier, "olivier/team.jpg")
	if err != nil {
		t.Fatal(err)
	}
	content := f.s.path(file.UID)
	for name, tt := range map[string]struct {
		size   int64
		link   error
		want   string
		shared bool
	}{
		"a link":                      {size: file.Size, want: "a photo", shared: true},
		"without hard links":          {size: file.Size, link: errors.ErrUnsupported, want: "a photo"},
		"a content still to be cut":   {size: 1, want: "a"},
		"both, as a disk may have it": {size: 1, link: errors.ErrUnsupported, want: "a"},
	} {
		t.Run(name, func(t *testing.T) {
			if tt.link != nil {
				defer func(old func(string, string) error) { hardLink = old }(hardLink)
				hardLink = func(string, string) error { return tt.link }
			}
			dst := filepath.Join(t.TempDir(), "a.jpg")
			if err := f.s.Place(context.Background(), file.UID, tt.size, dst); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(dst)
			if err != nil || string(got) != tt.want {
				t.Errorf("the Window holds %q, %v, want %q", got, err, tt.want)
			}
			one, _ := os.Stat(content)
			two, _ := os.Stat(dst)
			if os.SameFile(one, two) != tt.shared {
				t.Errorf("shared with the library: %t, want %t", !tt.shared, tt.shared)
			}
			// Another file of the version is never written over, nor the
			// content that it shares.
			if err := f.s.Place(context.Background(), file.UID, tt.size, dst); err == nil {
				t.Error("a file was placed over another")
			}
			if string(f.read(t, file.UID)) != "a photo" {
				t.Errorf("the library holds %q", f.read(t, file.UID))
			}
		})
	}
}

// TestPlaceNeedsRoomForACopy refuses the copy of a content that would fill
// the disk, and one that the disk lost, or holds a part of.
func TestPlaceNeedsRoomForACopy(t *testing.T) {
	f := setup(t)
	f.add(t, f.olivier, "", "team.jpg", "a photo")
	file, err := f.found(f.olivier, "olivier/team.jpg")
	if err != nil {
		t.Fatal(err)
	}
	link, free := hardLink, disk.Free
	defer func() { hardLink, disk.Free = link, free }()
	hardLink = func(string, string) error { return errors.ErrUnsupported }
	disk.Free = func(string) (int64, error) { return disk.MinFreeSpace + file.Size - 1, nil }
	dst := filepath.Join(t.TempDir(), "a.jpg")
	if err := f.s.Place(context.Background(), file.UID, file.Size, dst); !errors.Is(err, operation.ErrInvalid) || !strings.Contains(err.Error(), "almost full") {
		t.Errorf("Place on a full disk = %v", err)
	}
	disk.Free = free
	for name, change := range map[string]func(content string) error{
		"cut short": func(content string) error { return os.Truncate(content, 3) },
		"lost":      os.Remove,
	} {
		f.add(t, f.olivier, "", name+".jpg", "a photo")
		file, err := f.found(f.olivier, "olivier/"+name+".jpg")
		if err != nil {
			t.Fatal(err)
		}
		if err := change(f.s.path(file.UID)); err != nil {
			t.Fatal(err)
		}
		err = f.s.Place(context.Background(), file.UID, file.Size, dst)
		refused(t, err, "content_lost")
		if !errors.Is(err, operation.ErrNotFound) || !strings.Contains(err.Error(), "replace it") {
			t.Errorf("%s: Place = %v", name, err)
		}
		if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: a file was placed", name)
		}
	}
}

// TestPlaceStopsWithItsCall stops the copy of a content, which may be a
// video of 500 MB, once nobody waits for its call.
func TestPlaceStopsWithItsCall(t *testing.T) {
	f := setup(t)
	f.add(t, f.olivier, "", "team.jpg", "a photo")
	file, err := f.found(f.olivier, "olivier/team.jpg")
	if err != nil {
		t.Fatal(err)
	}
	defer func(old func(string, string) error) { hardLink = old }(hardLink)
	hardLink = func(string, string) error { return errors.ErrUnsupported }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := f.s.Place(ctx, file.UID, file.Size, filepath.Join(t.TempDir(), "a.jpg")); !errors.Is(err, context.Canceled) {
		t.Errorf("Place in a call that ended = %v", err)
	}
}
