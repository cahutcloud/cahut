package library

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"time"

	"cahut.cloud/internal/account"
	"cahut.cloud/internal/credential"
	"cahut.cloud/internal/operation"
	"cahut.cloud/internal/store"
)

// The console shows the files of a library, and their thumbnails, at signed
// addresses. An image or a video of a page asks for its address without the
// session of the console, which is not a cookie: the address itself is the
// capability, as that of the frame of a Window. It opens one file, for one
// session, while the person of this session is in the Room of the file.
// Nothing else serves a file of a library. See
// docs/adr/0067-a-library-of-files-in-each-room.md.

// FilePrefix starts the path of every file that the console shows,
// /-/file/<capability>/<name>.
const FilePrefix = "/-/file/"

const (
	// AddressTTL is how long the address of a file lasts.
	AddressTTL = 4 * time.Hour
	// MaxPreviews is how many files one call of preview_files takes.
	MaxPreviews = 100
)

// Address is the capability in the address of a file: it names what the
// file holds, or its thumbnail, the session of the console that it was given
// to, and when it expires. A file whose content is replaced gets another
// address.
type Address struct {
	Content   int64
	Thumbnail bool
	Session   int64
	Expires   int64 // Unix time
}

const (
	addressSize = 8 + 1 + 8 + 8
	// addressPurpose keeps what the key of the library signs for anything
	// else, such as an upload link, from opening a file.
	addressPurpose = "file"
)

// Sign returns the capability and its signature, in base64url. The
// signature covers the name that ends the address too: whoever holds an
// address does not make one that names another file.
func (a Address) Sign(key []byte, name string) string {
	b := make([]byte, 0, addressSize)
	b = binary.BigEndian.AppendUint64(b, uint64(a.Content)) //nolint:gosec // ids and times are positive
	if a.Thumbnail {
		b = append(b, 1)
	} else {
		b = append(b, 0)
	}
	b = binary.BigEndian.AppendUint64(b, uint64(a.Session)) //nolint:gosec // ids and times are positive
	b = binary.BigEndian.AppendUint64(b, uint64(a.Expires)) //nolint:gosec // ids and times are positive
	return credential.SignCapability(key, addressPurpose, b, name)
}

// VerifyAddress returns the capability that s signs with key for an address
// that ends with name, when the signature holds and it has not expired.
func VerifyAddress(key []byte, s, name string, now time.Time) (Address, bool) {
	data, ok := credential.VerifyCapability(key, addressPurpose, s, addressSize, name)
	if !ok {
		return Address{}, false
	}
	a := Address{
		Content:   int64(binary.BigEndian.Uint64(data[0:8])), //nolint:gosec // signed by this Cahut
		Thumbnail: data[8] == 1,
		Session:   int64(binary.BigEndian.Uint64(data[9:17])),  //nolint:gosec // signed by this Cahut
		Expires:   int64(binary.BigEndian.Uint64(data[17:25])), //nolint:gosec // signed by this Cahut
	}
	return a, now.Unix() < a.Expires
}

// Opened is a file that an address opens. The caller closes it.
type Opened struct {
	io.ReadSeeker        // of what is served
	Name          string // of the file of the library, today
	Type          string // of what is served
	// Tag tells what is served from anything else that a Cahut serves, and
	// says nothing of where it lies.
	Tag string

	file *os.File
}

// Close closes the file.
func (o *Opened) Close() error { return o.file.Close() }

// errAddressEnded refuses every address that opens nothing, whatever the
// reason: the one who holds it learns nothing more.
var errAddressEnded = operation.NotFoundf("this address no longer opens its file: open the file from the console again")

// Open opens the file of the address FilePrefix<signed>/<name>, as of now.
// It returns an error wrapping operation.ErrNotFound when the address opens
// nothing: it is not one of this Cahut, it expired, its session ended, its
// person was disabled or left the Room, or the file was deleted or
// replaced, or lost by the disk.
func (s *Service) Open(ctx context.Context, db *store.DB, signed, name string, now time.Time) (*Opened, error) {
	a, ok := VerifyAddress(s.key, signed, name, now)
	if !ok {
		return nil, errAddressEnded
	}
	o, err := account.Console(ctx, db, a.Session, now)
	if errors.Is(err, account.ErrInvalidSession) {
		return nil, errAddressEnded
	}
	if err != nil {
		return nil, err
	}
	var out Opened
	var uid string
	var size int64
	err = db.Read.QueryRowContext(ctx, `
		SELECT f.name, c.type, c.uid, c.size FROM library_files f JOIN library_contents c ON c.id = f.content_id
		JOIN room_members m ON m.room_id = f.room_id
		WHERE c.id = ? AND m.user_id = ?`, a.Content, o.UserID).Scan(&out.Name, &out.Type, &uid, &size)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errAddressEnded
	}
	if err != nil {
		return nil, err
	}
	at := s.path(uid)
	if a.Thumbnail {
		at, out.Type = at+thumbSuffix, thumbType
	}
	out.file, err = os.Open(at)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errAddressEnded // lost in a power cut: see content.go
	}
	if err != nil {
		return nil, err
	}
	info, err := out.file.Stat()
	if err != nil {
		out.Close()
		return nil, err
	}
	// The file may be longer than what the library keeps of it, for a while:
	// see finish.go.
	served := info.Size()
	if !a.Thumbnail {
		served = min(served, size)
	}
	out.ReadSeeker = io.NewSectionReader(out.file, 0, served)
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\n%t\n%s", uid, a.Thumbnail, out.Type))
	out.Tag = hex.EncodeToString(sum[:16])
	return &out, nil
}

// PreviewFilesInput is the input of preview_files.
type PreviewFilesInput struct {
	Files []string `json:"files" jsonschema:"the files to show, as room/name, at most 100"`
}

// FilePreviews is the output of preview_files.
type FilePreviews struct {
	Previews []FilePreview `json:"previews" jsonschema:"the addresses of the files asked for that are in your Rooms, in the same order"`
}

// FilePreview holds the addresses of a file in the console.
type FilePreview struct {
	File      string `json:"file" jsonschema:"the file, as room/name"`
	Thumbnail string `json:"thumbnail,omitempty" jsonschema:"the path of its thumbnail, a JPEG, on the domain of the Cahut; absent when it has none"`
	Open      string `json:"open" jsonschema:"the path of the file itself, such as /-/file/<capability>/team.jpg"`
}

func (s *Service) registerAddresses(r *operation.Registry) {
	operation.Register(r, &operation.Op[PreviewFilesInput, FilePreviews]{
		Name:  "preview_files",
		Title: "Preview files",
		Description: "Get the addresses that show files of your Rooms in the console, and their thumbnails: " +
			"each opens one file, while your session lasts and you are in its Room, and four hours at most.",
		ReadOnly:   true,
		PeopleOnly: true,
		Run:        s.preview,
	})
}

// preview gives the console the addresses of the files that it lists, bound
// to its session.
func (s *Service) preview(ctx context.Context, c *operation.Call, in PreviewFilesInput) (FilePreviews, error) {
	c.Log(fmt.Sprintf("%d files", len(in.Files)), "")
	if c.Actor.Kind != operation.Person || c.Actor.Session == 0 {
		return FilePreviews{}, operation.Invalidf("previews show files in the console: sign in to it as a person of this Cahut")
	}
	if len(in.Files) > MaxPreviews {
		return FilePreviews{}, operation.Invalidf("%d files: ask for %d at most in one call", len(in.Files), MaxPreviews)
	}
	expires := c.Now.Add(AddressTTL).Unix()
	out := FilePreviews{Previews: []FilePreview{}}
	for _, ref := range in.Files {
		a, f, err := locate(ctx, c, ref)
		if errors.Is(err, operation.ErrNotFound) || errors.Is(err, operation.ErrForbidden) {
			continue // it went, or its person left the Room, since the console listed it
		}
		if err != nil {
			return FilePreviews{}, err
		}
		to := Address{Content: f.Content, Session: c.Actor.Session, Expires: expires}
		p := FilePreview{File: a.Name + "/" + f.Name, Open: s.address(to, f.Name)}
		if f.Thumbnail {
			to.Thumbnail = true
			p.Thumbnail = s.address(to, f.Name)
		}
		out.Previews = append(out.Previews, p)
	}
	return out, nil
}

// address returns the path of the address of a, which ends with name.
func (s *Service) address(a Address, name string) string {
	return FilePrefix + a.Sign(s.key, name) + "/" + url.PathEscape(name)
}
