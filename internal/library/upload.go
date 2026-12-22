package library

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"sync"
	"time"

	"cahut.cloud/internal/account"
	"cahut.cloud/internal/address"
	"cahut.cloud/internal/credential"
	"cahut.cloud/internal/disk"
	"cahut.cloud/internal/mediatype"
	"cahut.cloud/internal/operation"
	"cahut.cloud/internal/room"
	"cahut.cloud/internal/settings"
	"cahut.cloud/internal/store"
)

// An upload brings a file. start_upload announces its name and its size,
// and gives a secret; whoever holds the secret sends the bytes in parts,
// then finish_upload puts the file in the library.
//
// What the Cahut received is the size of the file on the disk: a part
// writes nothing in the database, holds no connection to it while its bytes
// arrive, and what was sent before a cut, or before the server stopped, is
// still there. A part is synced to the disk before the Cahut answers it, so
// a power cut does not take back what its sender was told. In the middle of
// a part, a power cut may leave a file system with the size of the file
// ahead of its data, which nothing here notices.
//
// An upload under way is a row that has a content. Once it ended, it keeps
// the file that it became, until Forget, so that its end may be asked again.

// maxThumbnail is the size of the first image that comes with a video.
const maxThumbnail = 512 << 10

// askTimeout is how long the Cahut takes at most to say whether an upload is
// under way, which its database answers at once.
const askTimeout = 5 * time.Second

// Errors of a part that the Cahut does not take where it says, and that its
// sender sends again from where the Cahut stands.
var (
	ErrOffset = errors.New("the upload does not stand at this offset: go on from received")
	ErrBusy   = errors.New("another part of this upload is arriving: wait for its end, then go on from received")
)

// StartInput is the input of start_upload.
type StartInput struct {
	Room      string `json:"room,omitempty" jsonschema:"the Room whose library gets the file: the personal Room when it is empty"`
	Name      string `json:"name" jsonschema:"the name of the file, such as team.jpg: a name that is taken becomes team-2.jpg"`
	Size      int64  `json:"size" jsonschema:"its size in bytes, 500 MB at most"`
	Replace   string `json:"replace,omitempty" jsonschema:"the file whose place it takes, as room/name: that file keeps its name, and the Windows that show it stay as they are"`
	Originals bool   `json:"originals,omitempty" jsonschema:"keep the file as it is, with where it was taken"`
}

// Started is the output of start_upload.
type Started struct {
	Upload string `json:"upload" jsonschema:"the secret of the upload, which sends its parts and ends it"`
	Part   int64  `json:"part_size" jsonschema:"how many bytes to send in one part"`
}

// FinishInput is the input of finish_upload.
type FinishInput struct {
	Upload   string  `json:"upload" jsonschema:"the secret of the upload"`
	Width    int     `json:"width,omitempty" jsonschema:"the width of a video in pixels, as the browser reads it"`
	Height   int     `json:"height,omitempty" jsonschema:"its height"`
	Duration float64 `json:"duration,omitempty" jsonschema:"its duration in seconds"`
}

// Added is the output of finish_upload.
type Added struct {
	File
	Outdated []string `json:"outdated,omitempty" jsonschema:"for a replacement, the Windows that still show what the file held before, among those that the person of the upload may update"`
}

// CancelInput is the input of cancel_upload.
type CancelInput struct {
	Upload string `json:"upload" jsonschema:"the secret of the upload"`
}

// Canceled is the output of cancel_upload.
type Canceled struct{}

func (s *Service) registerUploads(r *operation.Registry) {
	operation.Register(r, &operation.Op[StartInput, Started]{
		Name:  "start_upload",
		Title: "Start sending a file",
		Description: "Start sending a file to the library of a Room. Send its bytes in parts to the address of the upload, " +
			"then call finish_upload: the file enters the library, or replaces another, only then. An upload left unfinished is erased after 24 hours, or once silent for 10 minutes when its person needs its place for another.",
		PeopleOnly: true,
		Run:        s.start,
	})
	operation.Register(r, &operation.Op[FinishInput, Added]{
		Name:  "finish_upload",
		Title: "Finish sending a file",
		Description: "Put in the library of its Room a file whose bytes have all arrived, and return it. " +
			"Called again for the same upload, it returns that file as it is now, which someone may have renamed or replaced since.",
		PeopleOnly: true,
		Visitors:   true,
		Secret:     "the upload",
		Prepare:    s.prepareFinish,
		Run:        s.finish,
	})
	operation.Register(r, &operation.Op[CancelInput, Canceled]{
		Name:        "cancel_upload",
		Title:       "Stop sending a file",
		Description: "Stop an upload that has not ended, and erase what it sent.",
		PeopleOnly:  true,
		Visitors:    true,
		Secret:      "the upload",
		Prepare:     s.prepareCancel,
		Run:         s.cancel,
	})
}

func (s *Service) start(ctx context.Context, c *operation.Call, in StartInput) (Started, error) {
	if c.Actor.UserID == 0 {
		return Started{}, operation.Invalidf("start_upload acts for a person, and the administrator is not one")
	}
	file := announced{name: in.Name, size: in.Size, originals: in.Originals}
	var to room.Access
	var err error
	if in.Replace == "" {
		c.Log(roomOf(c, in.Room), "")
		to, err = room.Require(ctx, c, roomOf(c, in.Room), room.Member)
	} else {
		to, file.replaces, err = change(ctx, c, in.Replace)
		if err == nil && in.Room != "" && in.Room != to.Name {
			err = operation.Invalidf("room %q: the file to replace is in the Room %s, where the new one goes", in.Room, to.Name)
		}
	}
	if err != nil {
		return Started{}, err
	}
	return s.begin(ctx, c, to, sender{user: c.Actor.UserID}, file)
}

// sender is who sends a file: a person, by themselves or through the upload
// link of an AI that acts for them.
type sender struct {
	user        int64
	handle      string
	token, conn int64  // what the AI of the link acts with
	client      string // the AI of the link
	link        string // the number of the link, or nothing
}

// actsIn has a call that carries no session act for its sender: the Logbook
// names the person, with the AI whose link they sent through, and not the
// address of whoever holds the link or the secret of the upload.
func (f sender) actsIn(c *operation.Call) {
	c.Anonymize()
	if f.link == "" {
		c.Identify(operation.Person, f.user, f.handle)
		return
	}
	c.Identify(operation.AI, f.user, f.handle)
	c.Actor.TokenID, c.Actor.Conn = f.token, f.conn
	c.Actor.Client = cmp.Or(f.client, "An AI") + " (upload link)"
}

// announced is a file that is about to come.
type announced struct {
	name      string // of a replacement, it gives the type only, and may be empty
	size      int64
	originals bool
	replaces  Found // the file whose place it takes, if any
}

// begin starts the upload of a file to the library of the Room to, which
// the caller checked that from may fill.
func (s *Service) begin(ctx context.Context, c *operation.Call, to room.Access, from sender, file announced) (Started, error) {
	old := file.replaces
	name := cleanName(cmp.Or(file.name, old.Name))
	c.InRoom(to.ID)
	if old.ID == 0 {
		c.Log(to.Name+"/"+name, settings.Bytes(file.size))
	} else {
		c.Log(to.Name+"/"+old.Name, inPlace(file.size, old.Size))
	}
	switch {
	case file.size <= 0:
		return Started{}, errFileEmpty
	case file.size > MaxFile:
		return Started{}, errFileTooLarge
	}
	if from.link != "" {
		if err := checkLink(ctx, c.Tx, to.ID, from.link, file.size); err != nil {
			return Started{}, err
		}
	}
	if err := s.makePlace(ctx, c, to.ID, from.user, file.size); err != nil {
		return Started{}, noRoom(from.link, err)
	}

	// The file is there before its row. The parts open it, and never make
	// it: a part that comes after the end of its upload finds nothing.
	uid := address.NewID()
	c.OnFailure(func() { s.remove(uid) })
	if err := s.create(uid); err != nil {
		return Started{}, err
	}
	var content int64
	err := c.Tx.QueryRowContext(ctx, "INSERT INTO library_contents (uid, size, type, created_at) VALUES (?, ?, ?, ?) RETURNING id",
		uid, file.size, mediatype.Of(name), store.FormatTime(c.Now)).Scan(&content)
	if err != nil {
		return Started{}, err
	}
	secret := credential.Token("")
	_, err = c.Tx.ExecContext(ctx, `
		INSERT INTO library_uploads (hash, content_id, room_id, user_id, name, replaces, originals, token_id, connection_id, client, link, created_at)
		VALUES (?, ?, ?, ?, ?, nullif(?, 0), ?, nullif(?, 0), nullif(?, 0), ?, ?, ?)`,
		credential.Hash(secret), content, to.ID, from.user, name, old.ID, file.originals, from.token, from.conn, from.client, from.link, store.FormatTime(c.Now))
	if err != nil {
		return Started{}, err
	}
	return Started{Upload: secret, Part: PartSize}, nil
}

// inPlace is what the Logbook says of a file of size bytes that takes the
// place of one of former bytes.
func inPlace(size, former int64) string {
	return settings.Bytes(size) + ", in place of " + settings.Bytes(former)
}

// create makes the file of the content uid, empty.
func (s *Service) create(uid string) error {
	if err := os.MkdirAll(s.dir, 0o750); err != nil {
		return err
	}
	f, err := os.OpenFile(s.path(uid), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}

// upload is an upload as its row says.
type upload struct {
	hash     []byte
	room     int64
	roomName string
	sender
	name     string // which its file takes if it is free, or that of the file that it replaces; then the one that it took
	replaces int64  // the file whose place it takes, which is there: without it, the upload is not
	file     int64  // what it became, once it ended
	content  int64  // zero once it ended
	uid      string // of its content
	size     int64  // of its content, as announced
	named    string // the media type that its name says
	// originals is true when the file stays as it was sent.
	originals bool
}

// ended reports whether the upload became a file.
func (u upload) ended() bool {
	return u.content == 0
}

// unchanged refuses an upload that ended to whoever sent it through a link,
// once someone of the Room renamed the file that it became, or put another
// in its place: they learn neither.
func (u upload) unchanged(ctx context.Context, tx *sql.Tx) error {
	if u.link == "" {
		return nil
	}
	var same bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM library_files WHERE id = ? AND name = ? AND link = ?)", u.file, u.name, u.link).Scan(&same)
	if err == nil && !same {
		err = errUploadEnded
	}
	return err
}

// find returns the upload whose secret is secret, or errUploadEnded.
func find(ctx context.Context, q account.RowQuerier, secret string) (upload, error) {
	u := upload{hash: credential.Hash(secret)}
	err := q.QueryRowContext(ctx, `
		SELECT u.room_id, r.name, u.user_id, p.handle, coalesce(o.name, u.name), coalesce(u.replaces, 0),
			coalesce(u.file_id, 0), coalesce(u.content_id, 0), coalesce(c.uid, ''), coalesce(c.size, 0),
			coalesce(c.type, ''), u.originals, coalesce(u.token_id, 0), coalesce(u.connection_id, 0), u.client, u.link
		FROM library_uploads u JOIN rooms r ON r.id = u.room_id JOIN users p ON p.id = u.user_id
		LEFT JOIN library_files o ON o.id = u.replaces LEFT JOIN library_contents c ON c.id = u.content_id
		WHERE u.hash = ?`, u.hash).
		Scan(&u.room, &u.roomName, &u.user, &u.handle, &u.name, &u.replaces, &u.file, &u.content, &u.uid, &u.size, &u.named, &u.originals,
			&u.token, &u.conn, &u.client, &u.link)
	if errors.Is(err, sql.ErrNoRows) {
		return upload{}, errUploadEnded
	}
	return u, err
}

// identify finds the upload whose secret the call gives, and has the call
// act for its sender.
func identify(ctx context.Context, c *operation.Call, q account.RowQuerier, secret string) (upload, error) {
	u, err := find(ctx, q, secret)
	if err != nil {
		return upload{}, err
	}
	u.actsIn(c)
	c.InRoom(u.room)
	c.Log(u.roomName+"/"+u.name, "")
	return u, nil
}

// check refuses an upload whose person may not fill the library of its Room
// any more: who was disabled, or left the Room, adds nothing to it, neither
// a file nor one more byte. Nor does an upload through a link whose AI could
// not do it any more.
func (u upload) check(ctx context.Context, tx *sql.Tx) error {
	if u.link != "" {
		l := Link{User: u.user, Kind: LinkOfConnection, AI: u.conn, Room: u.room}
		if u.token != 0 {
			l.Kind, l.AI = LinkOfToken, u.token
		}
		_, err := l.holds(ctx, tx)
		return err
	}
	if _, err := account.Check(ctx, tx, u.user); err != nil {
		return err
	}
	var member bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM room_members WHERE room_id = ? AND user_id = ?)", u.room, u.user).Scan(&member)
	if err == nil && !member {
		err = room.NotMember(room.OtherRoom{Room: u.roomName})
	}
	return err
}

// underWay returns the upload whose secret is secret, for a part of it: it
// must not have ended, its person must pass check, and the Cahut must not be
// suspended. It gives its connection to the database back when it returns.
//
// It asks even when ctx is canceled: over HTTP/1.1, the context of a request
// ends once its client closes its side of the connection, which it may do
// after the last byte of a part that arrived whole.
func underWay(ctx context.Context, db *store.DB, secret string) (upload, error) {
	ctx, done := context.WithTimeout(context.WithoutCancel(ctx), askTimeout)
	defer done()
	tx, err := db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return upload{}, err
	}
	defer tx.Rollback() //nolint:errcheck // it only read
	if err := settings.CheckActive(ctx, tx); err != nil {
		return upload{}, err
	}
	u, err := find(ctx, tx, secret)
	if err != nil {
		return upload{}, err
	}
	if u.ended() {
		return upload{}, errUploadEnded
	}
	return u, u.check(ctx, tx)
}

// open opens what the upload under way u sent, and returns its size.
func (s *Service) open(u upload) (*os.File, int64, error) {
	if u.ended() {
		return nil, 0, errUploadEnded
	}
	f, err := os.OpenFile(s.path(u.uid), os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) {
		// Canceled or forgotten a moment ago, or lost in a power cut.
		return nil, 0, errUploadEnded
	}
	if err != nil {
		return nil, 0, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, info.Size(), nil
}

// Received returns how many bytes of the upload the Cahut holds: where its
// next part starts.
func (s *Service) Received(ctx context.Context, db *store.DB, upload string) (int64, error) {
	u, err := underWay(ctx, db, upload)
	if err != nil {
		return 0, err
	}
	f, received, err := s.open(u)
	if err != nil {
		return 0, err
	}
	return received, f.Close()
}

// Receive adds the bytes of body to the upload, which must hold offset
// bytes, and returns how many it holds then, whatever stops the part: what
// arrived before a cut stays. It returns ErrOffset when the upload stands
// elsewhere, and ErrBusy during another part. A part whose upload ends, or
// whose person leaves, stops before PartSize bytes more, and with the first
// byte that comes after Recheck.
func (s *Service) Receive(ctx context.Context, db *store.DB, upload string, offset int64, body io.Reader) (received int64, err error) {
	received, whole, err := s.receive(ctx, db, upload, offset, body)
	if err != nil || !whole {
		return received, err
	}
	// The upload has every byte that it announced, and nothing writes in it
	// any more: it may end while this connection says that it is over, or
	// hangs.
	more, err := goesOn(body)
	if more {
		err = larger(received)
	}
	return received, err
}

// larger refuses a file that holds more than the size bytes that its upload
// announced.
func larger(size int64) error {
	return operation.Invalidf("the file is larger than the %d bytes announced: cancel this upload, then start again with its size", size)
}

// receive writes a part for Receive, as the one writer of the upload, and
// reports whether the upload is whole.
func (s *Service) receive(ctx context.Context, db *store.DB, upload string, offset int64, body io.Reader) (received int64, whole bool, err error) {
	release, _ := s.writers.try(credential.Hash(upload))
	if release == nil {
		if received, err = s.Received(ctx, db, upload); err == nil {
			err = ErrBusy
		}
		return received, false, err
	}
	defer release()
	u, err := underWay(ctx, db, upload)
	if err != nil {
		return 0, false, err
	}
	f, received, err := s.open(u)
	if err != nil {
		return 0, false, err
	}
	defer f.Close()
	if offset != received {
		return received, false, ErrOffset
	}
	if received > u.size {
		return received, false, larger(u.size)
	}
	received, err = s.fill(f, received, u.size, body, u.link, stillUnderWay(ctx, db, upload))
	if received > offset {
		// A disk that fails matters more than what stopped the part, and is
		// not told to the sender along with it.
		if failed := f.Sync(); failed != nil {
			err = failed
		}
	}
	return received, received == u.size, err
}

// stillUnderWay returns what fill asks as the bytes of a part arrive.
func stillUnderWay(ctx context.Context, db *store.DB, upload string) func() error {
	return func() error {
		_, err := underWay(ctx, db, upload)
		return err
	}
}

// ReceiveThumbnail takes the first image of a video, which its browser
// drew, for an upload under way: a JPEG of 512 KiB at most. Another one
// replaces it.
func (s *Service) ReceiveThumbnail(ctx context.Context, db *store.DB, upload string, body io.Reader) error {
	release, _ := s.writers.try(credential.Hash(upload))
	if release == nil {
		return ErrBusy
	}
	defer release()
	u, err := underWay(ctx, db, upload)
	if err != nil {
		return err
	}
	video, _, err := s.open(u)
	if err != nil {
		return err
	}
	defer video.Close()
	// A crash may leave half of it: the end of the upload keeps only what
	// it can read.
	name := s.path(u.uid) + firstSuffix
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = s.fill(f, 0, maxThumbnail, body, u.link, stillUnderWay(ctx, db, upload))
	if err == nil {
		var more bool
		if more, err = goesOn(body); more {
			err = operation.Invalidf("this thumbnail is larger than 512 KiB")
		}
	}
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(name)
	}
	return err
}

// fill writes body in f from the offset at until it holds size bytes, or
// until body ends, and returns how many bytes f holds then. It asks still
// whether to go on, every PartSize bytes at most and once Recheck has passed,
// for a slow body may last for days, and at the end whether what it wrote
// still serves. It keeps no more than its buffer in memory. link is that of
// the upload, if any.
func (s *Service) fill(f *os.File, at, size int64, body io.Reader, link string, still func() error) (int64, error) {
	buf := make([]byte, 64<<10)
	asked, last := at, time.Now()
	for at < size {
		n, err := body.Read(buf[:min(int64(len(buf)), size-at)])
		if n > 0 {
			if at+int64(n) > asked+PartSize || time.Since(last) >= s.recheck {
				if err := still(); err != nil {
					return at, err
				}
				asked, last = at, time.Now()
			}
			if err := spend(s.dir, int64(n)); err != nil {
				return at, noRoom(link, err)
			}
			// At its offset, and not at the end of the file: whoever else
			// would write there writes the same bytes at the same place.
			written, err := f.WriteAt(buf[:n], at)
			at += int64(written)
			if err != nil {
				return at, err
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return at, err
		}
	}
	return at, still()
}

// goesOn reports whether body holds one more byte.
func goesOn(body io.Reader) (bool, error) {
	n, err := io.ReadFull(body, make([]byte, 1))
	if n == 1 || errors.Is(err, io.EOF) {
		return n == 1, nil
	}
	return false, err
}

// allowance is how many bytes the uploads of the server, whose Cahuts share
// its disk, may write before the next look at its free space.
var allowance struct {
	mu   sync.Mutex
	left int64
}

// spend counts n bytes about to be written under dir. It looks at the disk
// each time PartSize bytes arrived, whatever the uploads and the Cahuts that
// they came to, and refuses them when the disk has no room for as many
// again.
func spend(dir string, n int64) error {
	allowance.mu.Lock()
	defer allowance.mu.Unlock()
	if allowance.left < n {
		if err := disk.Check(dir, PartSize); err != nil {
			return err
		}
		allowance.left = PartSize
	}
	allowance.left -= n
	return nil
}

// prepareFinish checks that the bytes of the upload are all there, cleans
// their file, draws its thumbnail, and syncs both to the disk, with their
// names: a part that a crash cut may not have been synced. A power cut may
// still take back the commit that puts the file in the library, as any of
// the last ones: the upload is then under way again, until its sender ends
// it or Forget erases it. If the file was cut by then, its sender sends again
// what was cut, which goes as it went. All this comes before the transaction,
// which holds the one write connection of the Cahut.
//
// It gives the upload back before the transaction: a registry that cannot
// open one calls nothing more. Nothing changes in between, for an upload
// that has all its bytes takes no other; only its first image may.
func (s *Service) prepareFinish(ctx context.Context, c *operation.Call, in FinishInput) error {
	release, err := s.writers.wait(ctx, credential.Hash(in.Upload))
	if err != nil {
		return err
	}
	defer release()
	var u upload
	err = c.Read(ctx, func(tx *sql.Tx) error {
		var err error
		if u, err = prepare(ctx, c, tx, in.Upload); err != nil {
			return err
		}
		return u.check(ctx, tx)
	})
	if err != nil || u.ended() {
		return err // finish gives again the file of an upload that ended
	}
	f, received, err := s.open(u)
	if err != nil {
		return err
	}
	defer f.Close()
	switch {
	case received > u.size:
		return larger(u.size)
	case received < u.size:
		return operation.Invalidf("%d of %d bytes received: send the rest, then finish again", received, u.size)
	}
	x, gone, err := s.examine(ctx, u, f)
	if err == nil && !gone { // finish says what became of an upload that went
		c.Keep(x)
	}
	return err
}

// prepare identifies the upload whose secret the call gives, before its
// transaction: a secret that someone made up never holds the write
// connection of the Cahut. It refuses the calls of a suspended Cahut, as the
// registry does in the transaction, before anything else is said of the
// upload.
func prepare(ctx context.Context, c *operation.Call, tx *sql.Tx, secret string) (upload, error) {
	suspended := settings.CheckActive(ctx, tx)
	u, err := identify(ctx, c, tx, secret) // for the Logbook, in any case
	if suspended != nil {
		return upload{}, suspended
	}
	return u, err
}

// syncDir has the disk keep the names of the files of dir.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

func (s *Service) finish(ctx context.Context, c *operation.Call, in FinishInput) (Added, error) {
	// Everything is read again: the upload may have been canceled, or
	// ended, since prepareFinish, and its person may have left.
	u, err := identify(ctx, c, c.Tx, in.Upload)
	if err != nil {
		return Added{}, err
	}
	if err := u.check(ctx, c.Tx); err != nil {
		return Added{}, err
	}
	if u.ended() {
		if err := u.unchanged(ctx, c.Tx); err != nil {
			return Added{}, err
		}
		f, err := describe(ctx, c.Tx, u.file)
		if err != nil {
			return Added{}, err
		}
		c.Log(f.File, "already finished")
		return s.added(ctx, c, u, f)
	}

	x, ok := c.Kept().(examined)
	if !ok {
		return Added{}, errUploadEnded // its file left the disk under prepareFinish
	}

	id, former, err := enter(ctx, c, u)
	if err != nil {
		return Added{}, err
	}
	if _, err := c.Tx.ExecContext(ctx, `
		UPDATE library_uploads SET content_id = NULL, file_id = f.id, name = f.name FROM library_files f
		WHERE f.id = ? AND library_uploads.hash = ?`, id, u.hash); err != nil {
		return Added{}, err
	}
	width, height, duration := int64(x.Width), int64(x.Height), int64(0)
	if x.video() {
		// The Cahut does not read them itself.
		width, height = within(float64(in.Width), maxSide), within(float64(in.Height), maxSide)
		duration = within(in.Duration*1000, maxDuration)
	}
	_, err = c.Tx.ExecContext(ctx, `
		UPDATE library_contents SET size = ?, type = ?, width = nullif(?, 0), height = nullif(?, 0), duration_ms = nullif(?, 0),
			thumbnail = ?, warning = ?, located = ? WHERE id = ?`,
		x.size, x.Type, width, height, duration, x.thumbnail, x.Warning, x.Located, u.content)
	if err != nil {
		return Added{}, err
	}
	c.AfterCommit(func() { s.cut(u, x.size) })
	f, err := describe(ctx, c.Tx, id)
	if err != nil {
		return Added{}, err
	}
	c.Log(f.File, settings.Bytes(f.Size))
	if u.replaces != 0 {
		c.Log(f.File, inPlace(f.Size, former))
		if err := s.Collect(ctx, c); err != nil { // the former content, unless a Window shows it
			return Added{}, err
		}
	}
	// The limits may be lower than when the upload began.
	if err := settings.CheckFileAdded(ctx, c, u.room, f.Size); err != nil {
		return Added{}, noRoom(u.link, err)
	}
	return s.added(ctx, c, u, f)
}

// added returns the output of finish_upload for the file f, which the upload
// u became: with the Windows to update when it replaced another, which an
// upload through a link never does. An end that is asked again says them
// too, for its first answer may not have been heard.
func (s *Service) added(ctx context.Context, c *operation.Call, u upload, f File) (Added, error) {
	out := Added{File: f}
	if u.replaces == 0 || s.outdated == nil {
		return out, nil
	}
	var err error
	out.Outdated, err = s.outdated(ctx, c, u.replaces)
	return out, err
}

// enter puts in the library of its Room what the upload u sent, and returns
// the file that it became: a new one, or the one that it replaces, with the
// size that this one had. A replacement leaves the file its name, which may
// be another than when the upload began, and takes the place of what the
// file holds now: of two at once, the last to end stays.
func enter(ctx context.Context, c *operation.Call, u upload) (id, former int64, err error) {
	if u.replaces != 0 {
		err = c.Tx.QueryRowContext(ctx, "SELECT size FROM library_contents WHERE id = (SELECT content_id FROM library_files WHERE id = ?)", u.replaces).Scan(&former)
		if err != nil {
			return 0, 0, err
		}
		_, err = c.Tx.ExecContext(ctx, `
			UPDATE library_files SET content_id = u.content_id, added_by = u.user_id, client = u.client, link = u.link, changed_at = ?
			FROM library_uploads u WHERE u.hash = ? AND library_files.id = u.replaces`, store.FormatTime(c.Now), u.hash)
		return u.replaces, former, err
	}
	name, err := freeName(ctx, c.Tx, u.room, u.name)
	if err != nil {
		return 0, 0, err
	}
	err = c.Tx.QueryRowContext(ctx, `
		INSERT INTO library_files (room_id, name, name_key, content_id, added_by, client, link, changed_at)
		SELECT room_id, ?, ?, content_id, user_id, client, link, ? FROM library_uploads WHERE hash = ? RETURNING id`,
		name, nameKey(name), store.FormatTime(c.Now), u.hash).Scan(&id)
	return id, 0, err
}

// What a browser may say of a video, beyond which it makes no sense.
const (
	maxSide     = 1 << 16              // pixels
	maxDuration = 7 * 24 * 3600 * 1000 // milliseconds: a week
)

// within returns v rounded, or zero when it is not between zero and most.
func within(v, most float64) int64 {
	if v < 0 || v > most {
		return 0
	}
	return int64(math.Round(v))
}

func (s *Service) prepareCancel(ctx context.Context, c *operation.Call, in CancelInput) error {
	return c.Read(ctx, func(tx *sql.Tx) error {
		_, err := prepare(ctx, c, tx, in.Upload)
		return err
	})
}

func (s *Service) cancel(ctx context.Context, c *operation.Call, in CancelInput) (Canceled, error) {
	return s.drop(ctx, c, in.Upload, "")
}

// GiveUp cancels an upload whose bytes stopped for the reason that why gives,
// and has the Logbook keep it. The bytes come outside of the registry: the
// Logbook would only say that the file was canceled, and never that its link
// had ended or that the disk was full. The cancel_upload that is registered
// takes no reason: whoever holds an upload would write there what they want.
func (s *Service) GiveUp(ctx context.Context, r *operation.Registry, actor operation.Actor, upload string, why error) error {
	_, err := operation.Do(ctx, r, &operation.Op[string, Canceled]{
		Name:       "cancel_upload",
		PeopleOnly: true,
		Visitors:   true,
		Secret:     "the upload",
		// It names the upload before the registry refuses the call of a Cahut
		// that was suspended meanwhile, which would leave no entry.
		Prepare: func(ctx context.Context, c *operation.Call, upload string) error {
			return s.prepareCancel(ctx, c, CancelInput{Upload: upload})
		},
		Run: func(ctx context.Context, c *operation.Call, upload string) (Canceled, error) {
			return s.drop(ctx, c, upload, operation.Logged(why))
		},
	}, actor, upload)
	return err
}

// drop deletes an upload that has not ended, with what it sent. why is what
// the Logbook says of it, if anything.
func (s *Service) drop(ctx context.Context, c *operation.Call, secret, why string) (Canceled, error) {
	u, err := identify(ctx, c, c.Tx, secret)
	if err != nil {
		return Canceled{}, err
	}
	c.Log(u.roomName+"/"+u.name, why)
	if u.ended() {
		return Canceled{}, errUploadEnded
	}
	// A part that is arriving writes on for a while in a file that has no
	// name any more, until it asks whether to go on.
	if _, err := c.Tx.ExecContext(ctx, "DELETE FROM library_uploads WHERE hash = ?", u.hash); err != nil {
		return Canceled{}, err
	}
	return Canceled{}, s.Collect(ctx, c)
}
