package library

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"

	"cahut.cloud/internal/account"
	"cahut.cloud/internal/credential"
	"cahut.cloud/internal/oauth"
	"cahut.cloud/internal/operation"
	"cahut.cloud/internal/room"
	"cahut.cloud/internal/settings"
)

// An AI cannot send a photo of its person through MCP. It asks for an upload
// link instead, and gives it to them, who opens it on any device, or sends
// the file with it when it has a shell. The link is a capability: whoever
// holds it adds files to one Room, for a while, for the person and with the
// AI that asked for it, and reads nothing there. Nothing is kept of a link
// but the files that it brought, so it cannot be taken back alone: it stops
// with its AI. See docs/adr/0067-a-library-of-files-in-each-room.md.

// LinkPrefix starts the address that takes a whole file through an upload
// link, /-/upload/<link>/<name>.
const LinkPrefix = "/-/upload/"

const (
	// LinkTTL is how long an upload link lasts.
	LinkTTL = time.Hour
	// LinkFiles is how many files a link takes, those on their way included.
	LinkFiles = 200
	// LinkBytes is what they may weigh together.
	LinkBytes = 2_000_000_000
)

// What the AI of a link acts with.
const (
	LinkOfConnection = 'c' // a connection over OAuth
	LinkOfToken      = 't' // a personal token
)

// Link is the capability of an upload link.
type Link struct {
	User    int64
	Kind    byte  // LinkOfConnection or LinkOfToken
	AI      int64 // the connection, or the personal token
	Room    int64
	Number  uint64 // random, kept with each file received
	Expires int64  // Unix time
}

const (
	linkSize = 8 + 1 + 8 + 8 + 8 + 8
	// linkPurpose keeps what the key of the library signs for anything else,
	// such as the address of a file, from being an upload link.
	linkPurpose = "upload"
)

// Sign returns the capability and its signature, in base64url.
func (l Link) Sign(key []byte) string {
	b := make([]byte, 0, linkSize)
	b = binary.BigEndian.AppendUint64(b, uint64(l.User)) //nolint:gosec // ids and times are positive
	b = append(b, l.Kind)
	b = binary.BigEndian.AppendUint64(b, uint64(l.AI))   //nolint:gosec // ids and times are positive
	b = binary.BigEndian.AppendUint64(b, uint64(l.Room)) //nolint:gosec // ids and times are positive
	b = binary.BigEndian.AppendUint64(b, l.Number)
	b = binary.BigEndian.AppendUint64(b, uint64(l.Expires)) //nolint:gosec // ids and times are positive
	return credential.SignCapability(key, linkPurpose, b, "")
}

// VerifyLink returns the link that s signs with key, when the signature
// holds and it has not expired.
func VerifyLink(key []byte, s string, now time.Time) (Link, bool) {
	data, ok := credential.VerifyCapability(key, linkPurpose, s, linkSize, "")
	if !ok {
		return Link{}, false
	}
	l := Link{
		User:    int64(binary.BigEndian.Uint64(data[0:8])), //nolint:gosec // signed by this Cahut
		Kind:    data[8],
		AI:      int64(binary.BigEndian.Uint64(data[9:17])),  //nolint:gosec // signed by this Cahut
		Room:    int64(binary.BigEndian.Uint64(data[17:25])), //nolint:gosec // signed by this Cahut
		Number:  binary.BigEndian.Uint64(data[25:33]),
		Expires: int64(binary.BigEndian.Uint64(data[33:41])), //nolint:gosec // signed by this Cahut
	}
	known := l.Kind == LinkOfConnection || l.Kind == LinkOfToken
	return l, known && now.Unix() < l.Expires
}

// holds returns the AI of the link while the link serves: its person is not
// disabled and is in its Room, and the AI may add files to it. It refuses
// the others in the same words, whatever the reason: whoever holds the link
// may be a stranger to the Room. The Logbook keeps the reason.
//
// It does not look at the time: a file whose sending began before the link
// expired arrives after it.
func (l Link) holds(ctx context.Context, tx *sql.Tx) (client string, err error) {
	_, err = account.Check(ctx, tx, l.User)
	if operation.Public(err) {
		return "", linkEnded("its person is disabled, or gone")
	}
	if err != nil {
		return "", err
	}
	var member bool
	err = tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM room_members WHERE room_id = ? AND user_id = ?)", l.Room, l.User).Scan(&member)
	if err != nil {
		return "", err
	}
	if !member {
		return "", linkEnded("its person is not in the Room")
	}
	switch l.Kind {
	case LinkOfConnection:
		client, err = oauth.MayWrite(ctx, tx, l.AI, l.Room)
	case LinkOfToken:
		client, err = account.MayWrite(ctx, tx, l.AI)
	default:
		err = account.ErrInvalidToken
	}
	if errors.Is(err, account.ErrInvalidToken) {
		return "", linkEnded("its AI was disconnected, or may not add files to the Room")
	}
	return client, err
}

// number is the number of the link as the files that it brings keep it.
func (l Link) number() string {
	return strconv.FormatUint(l.Number, 36)
}

// linkEnded refuses a link that no longer serves, for a reason that only
// the Logbook tells.
func linkEnded(reason string) error {
	return operation.LogAs(errLinkEnded, "the upload link no longer works: "+reason)
}

// noRoom returns err, which says that the library, the Cahut or the disk of
// the server has no room for a file, as the sender of this file may read it.
// The one who holds an upload link learns neither what they hold, nor what
// the person of the link could do about it: the Logbook keeps it for them.
func noRoom(link string, err error) error {
	if link == "" || !operation.Public(err) {
		return err
	}
	return operation.LogAs(errLinkNoRoom, err.Error())
}

// checkLink refuses a file of size bytes that would take a link past its
// bounds, in the transaction that starts its upload: of several at once, the
// last ones see the first. A file that someone took out of the library
// since, or that is given up, leaves its place.
func checkLink(ctx context.Context, tx *sql.Tx, roomID int64, link string, size int64) error {
	files, bytes, err := broughtBy(ctx, tx, roomID, link)
	if err == nil && (files >= LinkFiles || bytes+size > LinkBytes) {
		err = errLinkFull
	}
	return err
}

// broughtBy returns how many files a link brought to its Room, and what they
// weigh, those on their way included.
func broughtBy(ctx context.Context, tx *sql.Tx, roomID int64, link string) (files int, bytes int64, err error) {
	err = tx.QueryRowContext(ctx, `
		SELECT count(*), coalesce(sum(c.size), 0) FROM (
			SELECT content_id FROM library_files WHERE room_id = ?1 AND link = ?2
			UNION ALL
			SELECT content_id FROM library_uploads WHERE room_id = ?1 AND link = ?2 AND content_id IS NOT NULL
		) f JOIN library_contents c ON c.id = f.content_id`, roomID, link).Scan(&files, &bytes)
	return files, bytes, err
}

// UploadLink is the upload link that list_files gives an AI.
type UploadLink struct {
	Page   string    `json:"page" jsonschema:"the page that takes files from the person, without signing in"`
	SendTo string    `json:"send_to" jsonschema:"where curl -T sends a file, whose name goes after the last slash"`
	Ends   time.Time `json:"ends_at"`
}

// newLink returns a new upload link to the Room to, for the AI of the call.
//
// The link ends with a letter or a digit. An AI writes the address of its page
// as it is, and what makes an address clickable in a chat takes the
// punctuation at its end for that of the sentence: Markdown leaves out an
// underscore, which would cut one link in 64. The last character comes from
// the signature, so that another number changes it.
func (s *Service) newLink(c *operation.Call, to int64) *UploadLink {
	ends := c.Now.Add(LinkTTL).Truncate(time.Second)
	l := Link{
		User: c.Actor.UserID, Kind: LinkOfConnection, AI: c.Actor.Conn,
		Room: to, Number: binary.BigEndian.Uint64(credential.Random(8)), Expires: ends.Unix(),
	}
	if l.AI == 0 {
		l.Kind, l.AI = LinkOfToken, c.Actor.TokenID
	}
	signed := l.Sign(s.key)
	for strings.HasSuffix(signed, "_") || strings.HasSuffix(signed, "-") {
		l.Number = binary.BigEndian.Uint64(credential.Random(8))
		signed = l.Sign(s.key)
	}
	return &UploadLink{
		Page:   s.console + "upload#" + signed,
		SendTo: strings.TrimSuffix(s.base, "/") + LinkPrefix + signed + "/",
		Ends:   ends,
	}
}

// LinkInput is the input of describe_upload_link.
type LinkInput struct {
	Link string `json:"link" jsonschema:"what follows the # in the address of the page of the link"`
}

// LinkInfo is the output of describe_upload_link: what the page of a link
// says to whoever opens it.
type LinkInfo struct {
	Client string    `json:"client" jsonschema:"the AI that asks for files, by the name that its software gave: on one line, cut to 40 characters"`
	Room   string    `json:"room" jsonschema:"the name of the Room whose library gets them"`
	Title  string    `json:"title" jsonschema:"the title of this Room"`
	Ends   time.Time `json:"ends_at"`
	Files  int       `json:"files_left" jsonschema:"how many more files the link takes"`
	Bytes  int64     `json:"bytes_left" jsonschema:"how many bytes they may weigh together"`
}

// StartLinkInput is the input of start_link_upload.
type StartLinkInput struct {
	Link      string `json:"link" jsonschema:"what follows the # in the address of the page of the link"`
	Name      string `json:"name" jsonschema:"the name of the file, such as team.jpg: a name that is taken becomes team-2.jpg"`
	Size      int64  `json:"size" jsonschema:"its size in bytes, 500 MB at most"`
	Originals bool   `json:"originals,omitempty" jsonschema:"keep the file as it is, with where it was taken"`
}

func (s *Service) registerLinks(r *operation.Registry) {
	operation.Register(r, &operation.Op[LinkInput, LinkInfo]{
		Name:  "describe_upload_link",
		Title: "Describe an upload link",
		Description: "Say which AI asks for files with an upload link, for which Room, until when, and how many more the link takes. " +
			"It serves the page of the link, to whoever holds it.",
		ReadOnly:   true,
		PeopleOnly: true,
		Visitors:   true,
		Secret:     "the upload link",
		Run:        s.describeLink,
	})
	operation.Register(r, &operation.Op[StartLinkInput, Started]{
		Name:  "start_link_upload",
		Title: "Start sending a file through a link",
		Description: "Start sending a file to the library of the Room of an upload link, for whoever holds the link. " +
			"Send its bytes and end it as after start_upload.",
		PeopleOnly: true,
		Visitors:   true,
		Secret:     "the upload link",
		Prepare:    s.prepareLinkUpload,
		Run:        s.startLinkUpload,
	})
}

// follow returns the link that a call gives, with who sends through it and
// its Room, while it holds, and has the call act for them in any case.
// Someone who made the link up, or comes too late, is nobody whom the
// Logbook could name.
func (s *Service) follow(ctx context.Context, c *operation.Call, tx *sql.Tx, signed string) (Link, sender, room.Access, error) {
	l, ok := VerifyLink(s.key, signed, c.Now)
	if !ok {
		return Link{}, sender{}, room.Access{}, errLinkEnded
	}
	from, to := sender{user: l.User, link: l.number()}, room.Access{ID: l.Room}
	if l.Kind == LinkOfToken {
		from.token = l.AI
	} else {
		from.conn = l.AI
	}
	err := tx.QueryRowContext(ctx, "SELECT p.handle, r.name, r.title FROM users p, rooms r WHERE p.id = ? AND r.id = ?", l.User, l.Room).
		Scan(&from.handle, &to.Name, &to.Title)
	if errors.Is(err, sql.ErrNoRows) {
		err = errLinkEnded // its person or its Room was deleted
	}
	if err != nil {
		return Link{}, sender{}, room.Access{}, err
	}
	from.client, err = l.holds(ctx, tx)
	from.actsIn(c)
	c.InRoom(to.ID)
	c.Log(to.Name, "")
	return l, from, to, err
}

func (s *Service) describeLink(ctx context.Context, c *operation.Call, in LinkInput) (LinkInfo, error) {
	l, from, to, err := s.follow(ctx, c, c.Tx, in.Link)
	if err != nil {
		return LinkInfo{}, err
	}
	files, bytes, err := broughtBy(ctx, c.Tx, to.ID, from.link)
	return LinkInfo{
		Client: shownClient(from.client), Room: to.Name, Title: to.Title, Ends: time.Unix(l.Expires, 0).UTC(),
		Files: max(0, LinkFiles-files), Bytes: max(0, LinkBytes-bytes),
	}, err
}

// maxClient is how many characters of the name of an AI the page of a link
// shows.
const maxClient = 40

// How many marks a letter of this name keeps: two accents, which go on any
// letter and pile up without end, or three marks of a script of its own, for
// Hindi writes that many over and under some letters.
const (
	maxAccents = 2
	maxMarks   = 3
)

// shownClient returns the name of an AI for the page of a link, which quotes
// it in a sentence of Cahut, under its logo, or nothing for a name without any
// letter nor digit. The software of the AI chose this name, which must not
// pass for words of Cahut: it comes short, on one line, and without what shows
// nothing, turns the text around or covers it. It loses its double quotation
// marks, but not all that looks like one: the page also sets it in a weight of
// its own.
func shownClient(name string) string {
	marks := maxMarks // of the last letter; none may come first, on what is before the name
	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r) || unicode.In(r, unicode.Z):
			marks = maxMarks
			return ' '
		case unicode.In(r, unicode.Cc, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point):
			return -1
		case unicode.Is(unicode.Quotation_Mark, r) && r != '\'' && r != '’':
			return -1
		case unicode.In(r, unicode.Mn, unicode.Me):
			marks++
			if marks > maxMarks || marks > maxAccents && unicode.Is(unicode.Inherited, r) {
				return -1
			}
		case !unicode.Is(unicode.Mc, r): // which has a place of its own, among the other marks of its letter
			marks = 0
		}
		return r
	}, strings.ToValidUTF8(name, "\uFFFD"))
	name = strings.Join(strings.Fields(name), " ")
	if shown := []rune(name); len(shown) > maxClient {
		name = strings.TrimSpace(string(shown[:maxClient-1])) + "…"
	}
	if !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return ""
	}
	return name
}

// prepareLinkUpload checks the link before the transaction of the call, as
// prepare does the secret of an upload: a link that someone made up never
// holds the write connection of the Cahut.
func (s *Service) prepareLinkUpload(ctx context.Context, c *operation.Call, in StartLinkInput) error {
	return c.Read(ctx, func(tx *sql.Tx) error {
		suspended := settings.CheckActive(ctx, tx)
		_, _, _, err := s.follow(ctx, c, tx, in.Link) // for the Logbook, in any case
		if suspended != nil {
			return suspended
		}
		return err
	})
}

func (s *Service) startLinkUpload(ctx context.Context, c *operation.Call, in StartLinkInput) (Started, error) {
	// Everything is read again: the link may have ended since.
	_, from, to, err := s.follow(ctx, c, c.Tx, in.Link)
	if err != nil {
		return Started{}, err
	}
	return s.begin(ctx, c, to, from, announced{name: in.Name, size: in.Size, originals: in.Originals})
}
