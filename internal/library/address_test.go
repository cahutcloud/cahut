package library

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"cahut.cloud/internal/operation"
)

func TestAddressIsSigned(t *testing.T) {
	key, now := []byte("a key"), time.Now()
	a := Address{Content: 7, Thumbnail: true, Session: 3, Expires: now.Add(time.Hour).Unix()}
	signed := a.Sign(key, "photo.jpg")
	if got, ok := VerifyAddress(key, signed, "photo.jpg", now); !ok || got != a {
		t.Fatalf("VerifyAddress = %+v, %t, want %+v", got, ok, a)
	}
	for i := range signed {
		for _, other := range []byte("Ab-9") {
			if signed[i] == other {
				continue
			}
			changed := signed[:i] + string(other) + signed[i+1:]
			if _, ok := VerifyAddress(key, changed, "photo.jpg", now); ok {
				t.Errorf("the address opens with its character %d changed to %c", i, other)
			}
		}
	}
	// The key signs the upload links too: what it signs for anything else
	// opens no file, were its bytes the same.
	unnamed, err := base64.RawURLEncoding.DecodeString(signed)
	if err != nil {
		t.Fatal(err)
	}
	h := hmac.New(sha256.New, key)
	h.Write(unnamed[:addressSize])
	h.Write([]byte("photo.jpg"))
	copy(unnamed[addressSize:], h.Sum(nil))
	for name, open := range map[string]func() (Address, bool){
		"another purpose": func() (Address, bool) {
			return VerifyAddress(key, base64.RawURLEncoding.EncodeToString(unnamed), "photo.jpg", now)
		},
		"another key":    func() (Address, bool) { return VerifyAddress([]byte("another"), signed, "photo.jpg", now) },
		"another name":   func() (Address, bool) { return VerifyAddress(key, signed, "photo.png", now) },
		"after its end":  func() (Address, bool) { return VerifyAddress(key, signed, "photo.jpg", now.Add(time.Hour)) },
		"a cut one":      func() (Address, bool) { return VerifyAddress(key, signed[:20], "photo.jpg", now) },
		"no address":     func() (Address, bool) { return VerifyAddress(key, "", "photo.jpg", now) },
		"with a newline": func() (Address, bool) { return VerifyAddress(key, signed+"\n", "photo.jpg", now) },
	} {
		if _, ok := open(); ok {
			t.Errorf("the address opens with %s", name)
		}
	}
}

func TestPreviewFiles(t *testing.T) {
	f := setup(t)
	photo := f.add(t, f.olivier, "", "équipe & co.jpg", "a photo").File.File
	notes := f.add(t, f.olivier, "", "notes.txt", "notes").File.File
	f.add(t, f.camille, "", "secret.jpg", "a photo")
	f.exec(t, "UPDATE library_contents SET thumbnail = 1 WHERE type = 'image/jpeg'")

	// The files that are not there, or in a Room where the person is not,
	// are left out: they may have gone since the list.
	out, err := invoke[FilePreviews](f, f.olivier, "preview_files", PreviewFilesInput{
		Files: []string{notes, "camille/secret.jpg", "olivier/gone.jpg", "nowhere/a.jpg", photo}})
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, p := range out.Previews {
		files = append(files, p.File)
		if !strings.HasPrefix(p.Open, "/-/file/") {
			t.Errorf("open = %q", p.Open)
		}
	}
	if !slices.Equal(files, []string{notes, photo}) {
		t.Fatalf("previews of %v, want those of %s and %s, in the order asked", files, notes, photo)
	}
	if p := out.Previews[0]; p.Thumbnail != "" {
		t.Errorf("a text has the thumbnail %q", p.Thumbnail)
	}
	if p := out.Previews[1]; !strings.HasSuffix(p.Open, "/%C3%A9quipe%20&%20co.jpg") || !strings.HasPrefix(p.Thumbnail, "/-/file/") || p.Thumbnail == p.Open {
		t.Errorf("the preview of a photo = %+v", p)
	}

	// An administrator of the Cahut out of the Room gets nothing of it.
	f.exec(t, "UPDATE users SET role = 'admin' WHERE handle = 'olivier'")
	if out, err := invoke[FilePreviews](f, f.olivier, "preview_files", PreviewFilesInput{Files: []string{"camille/secret.jpg"}}); err != nil || len(out.Previews) != 0 {
		t.Errorf("previews for an administrator out of the Room = %+v, %v", out, err)
	}

	noSession := f.olivier
	noSession.Session = 0
	for name, call := range map[string]struct {
		who   operation.Actor
		files []string
	}{
		"101 files":         {f.olivier, slices.Repeat([]string{photo}, 101)},
		"no Room":           {f.olivier, []string{"photo.jpg"}},
		"without a session": {noSession, []string{photo}},
	} {
		if _, err := invoke[FilePreviews](f, call.who, "preview_files", PreviewFilesInput{Files: call.files}); !errors.Is(err, operation.ErrInvalid) {
			t.Errorf("%s: %v, want invalid", name, err)
		}
	}
	if _, err := invoke[FilePreviews](f, f.olivier, "preview_files", PreviewFilesInput{Files: slices.Repeat([]string{photo}, 100)}); err != nil {
		t.Errorf("100 files: %v", err)
	}
	if info, _ := f.r.Lookup("preview_files"); info.ForAIs(true, false) {
		t.Error("preview_files is offered to AIs")
	}
}
