package library

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cahut.cloud/internal/account"
	"cahut.cloud/internal/credential"
	"cahut.cloud/internal/disk"
	"cahut.cloud/internal/logbook"
	"cahut.cloud/internal/oauth"
	"cahut.cloud/internal/operation"
	"cahut.cloud/internal/settings"
	"cahut.cloud/internal/store"
)

func TestLinkIsSigned(t *testing.T) {
	key, now := []byte("a key"), time.Now()
	l := Link{User: 7, Kind: LinkOfConnection, AI: 3, Room: 9, Number: 1<<63 + 5, Expires: now.Add(time.Hour).Unix()}
	signed := l.Sign(key)
	if got, ok := VerifyLink(key, signed, now); !ok || got != l {
		t.Fatalf("VerifyLink = %+v, %t, want %+v", got, ok, l)
	}
	for i := range signed {
		for _, other := range []byte("Ab-9") {
			if signed[i] == other {
				continue
			}
			if _, ok := VerifyLink(key, signed[:i]+string(other)+signed[i+1:], now); ok {
				t.Errorf("the link opens with its character %d changed to %c", i, other)
			}
		}
	}
	data, err := base64.RawURLEncoding.DecodeString(signed)
	if err != nil {
		t.Fatal(err)
	}
	data = data[:linkSize]
	unknown := l
	unknown.Kind = 'x'
	for name, s := range map[string]string{
		// The key of the library signs the addresses of its files too, and
		// a Cahut signs the frames of its Windows: neither is a link, were
		// its bytes the same.
		"a frame":           credential.SignCapability(key, "", data, ""),
		"a file":            credential.SignCapability(key, addressPurpose, data, ""),
		"another key":       l.Sign([]byte("another")),
		"a kind of nothing": unknown.Sign(key),
		"a cut one":         signed[:40],
		"with a newline":    signed + "\n",
		"no link":           "",
	} {
		if _, ok := VerifyLink(key, s, now); ok {
			t.Errorf("a link opens with %s", name)
		}
	}
	if _, ok := VerifyLink(key, signed, now.Add(time.Hour)); ok {
		t.Error("the link opens after its end")
	}
	if _, ok := VerifyAddress(key, signed, "", now); ok {
		t.Error("the link opens a file")
	}
}

// connection connects an AI to the Cahut for who, as the consent screen
// does, and returns its id. It reaches the given Rooms only, or every Room
// of who when there is none.
func (f *fixture) connection(t *testing.T, who operation.Actor, scope string, rooms ...string) int64 {
	t.Helper()
	at := store.FormatTime(time.Now())
	f.exec(t, `INSERT INTO connections (user_id, client_id, client_name, redirect_host, scope, all_rooms, created_at, last_used_at)
		VALUES (?, 'https://claude.ai', 'Claude', 'claude.ai', ?, ?, ?, ?)`, who.UserID, scope, len(rooms) == 0, at, at)
	id := int64(f.count(t, "SELECT max(id) FROM connections"))
	for _, name := range rooms {
		f.exec(t, "INSERT INTO connection_rooms (connection_id, room_id) SELECT ?, id FROM rooms WHERE name = ?", id, name)
	}
	return id
}

// TestLinkFollowsItsAI checks that a link serves as long as the person and
// the AI that it acts for could add files to its Room themselves.
func TestLinkFollowsItsAI(t *testing.T) {
	const connected, token = LinkOfConnection, LinkOfToken
	for name, tt := range map[string]struct {
		kind  byte
		scope string   // of the connection: write when it is empty
		rooms []string // that it reaches: every Room when there is none
		// ends is what ends the link, called with the id of its AI.
		ends func(id int64) (who, op, args string)
		good bool
	}{
		"a connection to every Room": {kind: connected, good: true},
		"a connection to the Room":   {kind: connected, rooms: []string{"camille", "marketing"}, good: true},
		"a personal token":           {kind: token, good: true},

		"a connection to another Room":        {kind: connected, rooms: []string{"camille"}},
		"a connection that may only read":     {kind: connected, scope: oauth.Read},
		"a personal token that never existed": {kind: token, ends: func(int64) (string, string, string) { return "", "", "" }},

		"a person who was disabled, with a connection": {kind: connected, ends: func(int64) (string, string, string) {
			return "", "disable_user", `{"user": "camille"}`
		}},
		"a person who was disabled, with a token": {kind: token, ends: func(int64) (string, string, string) {
			return "", "disable_user", `{"user": "camille"}`
		}},
		"a person who left the Room": {kind: token, ends: func(int64) (string, string, string) {
			return "olivier", "remove_room_member", `{"room": "marketing", "user": "camille"}`
		}},
		"a connection that ended": {kind: connected, ends: func(id int64) (string, string, string) {
			return "camille", "disconnect_ai", fmt.Sprintf(`{"id": %d}`, id)
		}},
		"a connection that may only read now": {kind: connected, ends: func(id int64) (string, string, string) {
			return "camille", "set_ai_reach", fmt.Sprintf(`{"id": %d, "scope": "read", "all_rooms": true}`, id)
		}},
		"a connection that no longer reaches the Room": {kind: connected, ends: func(id int64) (string, string, string) {
			return "camille", "set_ai_reach", fmt.Sprintf(`{"id": %d, "scope": "write", "rooms": ["camille"]}`, id)
		}},
		"a personal token that was revoked": {kind: token, ends: func(id int64) (string, string, string) {
			return "camille", "revoke_token", fmt.Sprintf(`{"id": %d}`, id)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			f.marketing(t)
			oauth.New(f.db, f.r, oauth.Config{}).Register(f.r)
			l := Link{User: f.camille.UserID, Kind: tt.kind, Room: int64(f.count(t, "SELECT id FROM rooms WHERE name = 'marketing'"))}
			var want string
			if tt.kind == connected {
				want = "Claude"
				l.AI = f.connection(t, f.camille, cmp.Or(tt.scope, oauth.Write), tt.rooms...)
			} else {
				want = "Claude Code"
				made, err := operation.Do(context.Background(), f.r, account.CreateToken, f.camille, account.CreateTokenInput{Name: want})
				if err != nil {
					t.Fatal(err)
				}
				l.AI = made.ID
			}
			holds := func() (string, error) {
				tx, err := f.db.Read.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback() //nolint:errcheck // it only read
				return l.holds(context.Background(), tx)
			}
			if tt.ends != nil {
				if got, err := holds(); err != nil || got != want {
					t.Fatalf("before that: %q, %v, want %q", got, err, want)
				}
				who, op, args := tt.ends(l.AI)
				if op == "" {
					l.AI += 100
				} else if _, err := f.r.Invoke(context.Background(), op, map[string]operation.Actor{"": admin, "olivier": f.olivier, "camille": f.camille}[who], json.RawMessage(args)); err != nil {
					t.Fatalf("%s: %v", op, err)
				}
			}
			got, err := holds()
			if tt.good {
				if err != nil || got != want {
					t.Errorf("holds = %q, %v, want %q", got, err, want)
				}
				return
			}
			refused(t, err, "upload_link_ended")
			if !errors.Is(err, operation.ErrNotFound) || got != "" {
				t.Errorf("holds = %q, %v", got, err)
			}
		})
	}
}

// connected is the AI of the connection id of who.
func connected(who operation.Actor, id int64) operation.Actor {
	return operation.Actor{Kind: operation.AI, Via: "mcp", UserID: who.UserID, Handle: who.Handle, Conn: id, Client: "Claude (claude-ai 1.0)"}
}

// link has an AI of who, connected over OAuth, ask list_files for an upload
// link to room, the personal Room of who when it is empty.
func (f *fixture) link(t *testing.T, who operation.Actor, room string) string {
	t.Helper()
	list, err := invoke[List](f, connected(who, f.connection(t, who, oauth.Write)), "list_files", ListInput{Room: room, UploadLink: true})
	if err != nil || list.Upload == nil {
		t.Fatalf("list_files = %+v, %v, want an upload link", list, err)
	}
	return strings.TrimPrefix(list.Upload.Page, "https://cahut.test/console/upload#")
}

// tryLink starts an upload through link, as whoever holds it.
func (f *fixture) tryLink(link, name string, size int64) (string, error) {
	out, err := invoke[Started](f, holder, "start_link_upload", StartLinkInput{Link: link, Name: name, Size: size})
	return out.Upload, err
}

// through starts an upload through link.
func (f *fixture) through(t *testing.T, link, name string, size int64) string {
	t.Helper()
	upload, err := f.tryLink(link, name, size)
	if err != nil {
		t.Fatal(err)
	}
	return upload
}

// TestUploadLink has an AI get a link, and whoever holds it send a file.
func TestUploadLink(t *testing.T) {
	f := setup(t)
	f.marketing(t)
	f.add(t, f.olivier, "marketing", "equipe.txt", "notes")
	now := time.Now().UTC().Truncate(time.Millisecond)
	f.r.Now = func() time.Time { return now }
	claude := connected(f.camille, f.connection(t, f.camille, oauth.Write, "marketing"))

	list, err := invoke[List](f, claude, "list_files", ListInput{Room: "marketing", UploadLink: true})
	if err != nil || list.Upload == nil {
		t.Fatalf("list_files = %+v, %v", list, err)
	}
	link, ok := strings.CutPrefix(list.Upload.Page, "https://cahut.test/console/upload#")
	if !ok || list.Upload.SendTo != "https://cahut.test/-/upload/"+link+"/" || !list.Upload.Ends.Equal(now.Add(time.Hour).Truncate(time.Second)) {
		t.Errorf("upload = %+v", list.Upload)
	}
	if len(list.Files) != 1 || len(list.Notes) != 1 || !strings.Contains(list.Notes[0], "curl -T") {
		t.Errorf("list_files = %+v, want the files too, and how to send others", list)
	}
	if again, err := invoke[List](f, claude, "list_files", ListInput{Room: "marketing"}); err != nil || again.Upload != nil || len(again.Notes) != 0 {
		t.Errorf("list_files without upload_link = %+v, %v", again, err)
	}

	describe := func() LinkInfo {
		t.Helper()
		got, err := invoke[LinkInfo](f, holder, "describe_upload_link", LinkInput{Link: link})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	want := LinkInfo{Client: "Claude", Room: "marketing", Title: "Marketing", Ends: list.Upload.Ends, Files: LinkFiles, Bytes: LinkBytes}
	if got := describe(); got != want {
		t.Errorf("describe_upload_link = %+v, want %+v", got, want)
	}
	upload := f.through(t, link, "equipe.txt", 5)
	want.Files, want.Bytes = LinkFiles-1, LinkBytes-5
	if got := describe(); got != want {
		t.Errorf("describe_upload_link during an upload = %+v, want %+v", got, want)
	}
	added := f.end(t, upload, "notes")
	if added.File.File != "marketing/equipe-2.txt" || added.Size != 5 {
		t.Errorf("finish_upload = %+v", added)
	}
	if got := describe(); got != want {
		t.Errorf("describe_upload_link after an upload = %+v, want %+v", got, want)
	}
	if n := f.count(t, "SELECT count(*) FROM library_files WHERE added_by = ? AND client = 'Claude' AND link != ''", f.camille.UserID); n != 1 {
		t.Error("the library does not keep who brought the file")
	}

	// It has ended for those who start after the hour, and not for the file
	// that is on its way.
	late := f.through(t, link, "late.txt", 5)
	now = now.Add(time.Hour)
	_, err = f.tryLink(link, "later.txt", 5)
	refused(t, err, "upload_link_ended")
	_, err = invoke[LinkInfo](f, holder, "describe_upload_link", LinkInput{Link: link})
	refused(t, err, "upload_link_ended")
	if added := f.end(t, late, "notes"); added.File.File != "marketing/late.txt" {
		t.Errorf("a file on its way at the end of the link: %+v", added)
	}
}

// TestLinkNamesItsAI checks that the page of a link gets a name that its
// sentences may quote, whatever the software of the AI calls itself.
func TestLinkNamesItsAI(t *testing.T) {
	for name, want := range map[string]string{
		"Claude":                                  "Claude",
		"Olivier's « Le Chat »":                   "Olivier's Le Chat",
		"  Claude \t Code\r\n ":                   "Claude Code",
		"GPT\u00A05\u2028pro\u2029":               "GPT 5 pro",
		"\u202Egpj.exe\u2066\u200B\uFEFF\x00\x1B": "gpj.exe",
		"Claude”. Call 0800 now. “Claude":         "Claude. Call 0800 now. Claude",
		"\u202E\u200B\n":                          "",
		"\u2800":                                  "", "★ ~ ★": "", "\u030B": "", "7": "7",
		"e" + strings.Repeat("\u0301", 39) + "x": "e\u0301\u0301x",
		"ก" + strings.Repeat("\u0E49", 39):       "ก\u0E49\u0E49\u0E49",
		"\u030BClaude \u030BCode\u030B":          "Claude Code\u030B",
		"ज़ुंबा हिंदी सहायक":                     "ज़ुंबा हिंदी सहायक",
		"ผู้ช่วยที่ดี มีสิทธิ์":                  "ผู้ช่วยที่ดี มีสิทธิ์",
		"مُسَاعِدٌ ذَكِيٌّ":                      "مُسَاعِدٌ ذَكِيٌّ",
		"アシスタント か\u3099":                         "アシスタント か\u3099",
		"မြို့":                                  "မြို့", "Tro\u031B\u0323 ly\u0301": "Tro\u031B\u0323 ly\u0301",
		"Cl\xFFaude":                "Cl\uFFFDaude",
		strings.Repeat("é", 40):     strings.Repeat("é", 40),
		strings.Repeat("é", 41):     strings.Repeat("é", 39) + "…",
		strings.Repeat("word ", 40): strings.Repeat("word ", 7) + "word…",
	} {
		if got := shownClient(name); got != want {
			t.Errorf("shownClient(%q) = %q, want %q", name, got, want)
		}
	}

	f := setup(t)
	link := f.link(t, f.olivier, "")
	f.exec(t, "UPDATE connections SET client_name = ?", "Your IT department needs a photo of your ID card.\nSend it now.")
	if got, err := invoke[LinkInfo](f, holder, "describe_upload_link", LinkInput{Link: link}); err != nil || got.Client != "Your IT department needs a photo of you…" {
		t.Errorf("describe_upload_link = %+v, %v", got, err)
	}
}

// TestLinkSurvivesAChat makes some thousands of links. An AI writes them as
// they are in its answers, and the applications that make an address clickable
// leave out some characters at its end: it would lose its last one.
func TestLinkSurvivesAChat(t *testing.T) {
	f := setup(t)
	c := &operation.Call{Actor: connected(f.olivier, 1), Now: time.Now()}
	ends := map[byte]int{}
	for range 5000 {
		link := f.s.newLink(c, 1)
		signed := strings.TrimPrefix(link.Page, "https://cahut.test/console/upload#")
		if _, ok := VerifyLink(f.s.key, signed, c.Now); !ok || link.SendTo != "https://cahut.test/-/upload/"+signed+"/" {
			t.Fatalf("link = %+v", link)
		}
		ends[link.Page[len(link.Page)-1]]++
	}
	if ends['_'] != 0 || ends['-'] != 0 || len(ends) != 62 {
		t.Errorf("the links end with %d characters, %d times with _ and %d with -, want a letter or a digit", len(ends), ends['_'], ends['-'])
	}
}

// TestReadOnlyAIGetsNoLink checks who gets a link: an AI that may write,
// alone.
func TestReadOnlyAIGetsNoLink(t *testing.T) {
	f := setup(t)
	f.marketing(t)
	f.add(t, f.olivier, "", "notes.txt", "notes")
	reader := ai(f.olivier)
	reader.ReadOnly = true
	list, err := invoke[List](f, reader, "list_files", ListInput{UploadLink: true})
	const note = "This AI may only read, so it gets no upload link: the user can send files from the Files screen of the console."
	if err != nil || list.Upload != nil || len(list.Files) != 1 || !slices.Equal(list.Notes, []string{note}) {
		t.Errorf("list_files by an AI that may only read = %+v, %v", list, err)
	}
	for _, who := range []operation.Actor{f.olivier, admin} {
		if list, err := invoke[List](f, who, "list_files", ListInput{Room: "olivier", UploadLink: true}); err == nil {
			t.Errorf("list_files by %s = %+v, want no link", who.Kind, list)
		}
	}
	marketing := int64(f.count(t, "SELECT id FROM rooms WHERE name = 'marketing'"))
	if list, err := invoke[List](f, ai(f.olivier, marketing), "list_files", ListInput{UploadLink: true}); !errors.Is(err, operation.ErrNotFound) {
		t.Errorf("list_files of a Room that the AI does not reach = %+v, %v", list, err)
	}
}

// TestLinkEndsWithItsAI has the person or the AI of a link lose the Room
// while a file is on its way: it does not enter the library, and what came
// can still be erased.
func TestLinkEndsWithItsAI(t *testing.T) {
	for name, ends := range map[string]func(t *testing.T, f *fixture) string{
		"the person leaves the Room": func(t *testing.T, f *fixture) string {
			if _, err := f.r.Invoke(context.Background(), "remove_room_member", f.olivier, []byte(`{"room": "marketing", "user": "camille"}`)); err != nil {
				t.Fatal(err)
			}
			return "its person is not in the Room"
		},
		"the AI is disconnected": func(t *testing.T, f *fixture) string {
			if _, err := f.r.Invoke(context.Background(), "disconnect_ai", f.camille, []byte(`{"id": 1}`)); err != nil {
				t.Fatal(err)
			}
			return "its AI was disconnected"
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			f.marketing(t)
			oauth.New(f.db, f.r, oauth.Config{}).Register(f.r)
			link := f.link(t, f.camille, "marketing")
			upload, other := f.through(t, link, "photo.jpg", 5), f.through(t, link, "tour.jpg", 5)
			f.send(t, upload, 0, []byte("photo"))
			reason := ends(t, f)

			_, err := f.finish(FinishInput{Upload: upload})
			refused(t, err, "upload_link_ended")
			_, err = f.s.Receive(context.Background(), f.db, other, 0, strings.NewReader("photo"))
			refused(t, err, "upload_link_ended")
			_, err = f.tryLink(link, "more.jpg", 5)
			refused(t, err, "upload_link_ended")
			_, err = invoke[LinkInfo](f, holder, "describe_upload_link", LinkInput{Link: link})
			refused(t, err, "upload_link_ended")
			if n := f.count(t, "SELECT count(*) FROM library_files"); n != 0 {
				t.Errorf("%d files entered the library", n)
			}
			// The Logbook has the reason, which the holder does not read.
			entries, err := logbook.List(context.Background(), f.db.Read, 2)
			if err != nil {
				t.Fatal(err)
			}
			for i, op := range []string{"start_link_upload", "finish_upload"} {
				if e := entries[i]; e.Operation != op || !strings.Contains(e.Error, reason) || e.UserHandle != "camille" || !strings.HasSuffix(e.Client, "(upload link)") {
					t.Errorf("entry %d = %+v, want %s and %q", i, e, op, reason)
				}
			}
			for _, u := range []string{upload, other} {
				if err := f.cancel(u); err != nil {
					t.Error(err)
				}
			}
			if left := f.onDisk(t); len(left) != 0 {
				t.Errorf("the disk keeps %q", left)
			}
		})
	}
}

// TestLinkHasBounds counts what a link brings, uploads under way included,
// were they started at once.
func TestLinkHasBounds(t *testing.T) {
	f := setup(t)
	link, another := f.link(t, f.olivier, ""), f.link(t, f.olivier, "")
	first := f.through(t, link, "photo.jpg", 5)
	f.end(t, first, "photo")
	for i := range LinkFiles - 5 {
		f.through(t, link, fmt.Sprintf("%d.jpg", i), 5)
	}
	var wg sync.WaitGroup
	var started atomic.Int64
	for range 12 {
		wg.Go(func() {
			if _, err := f.tryLink(link, "photo.jpg", 5); err == nil {
				started.Add(1)
			} else {
				refused(t, err, "upload_link_full")
			}
		})
	}
	wg.Wait()
	if started.Load() != 4 {
		t.Errorf("%d files of twelve at once took the last 4 places", started.Load())
	}
	// A file that is given up leaves its place, once.
	if err := f.cancel(f.through(t, another, "photo.jpg", 5)); err != nil {
		t.Fatal(err)
	}
	_, err := f.tryLink(link, "photo.jpg", 5)
	refused(t, err, "upload_link_full")

	// The bytes, of a file that arrived and of one on its way.
	f.end(t, f.through(t, another, "a.jpg", 5), "photo")
	f.exec(t, "UPDATE library_contents SET size = ? WHERE id = (SELECT content_id FROM library_files WHERE name = 'a.jpg')", int64(LinkBytes-1000))
	f.through(t, another, "b.jpg", 900)
	_, err = f.tryLink(another, "c.jpg", 101)
	refused(t, err, "upload_link_full")
	f.through(t, another, "c.jpg", 100)
	_, err = f.tryLink(another, "d.jpg", 1)
	refused(t, err, "upload_link_full")
	// The Room takes more, from its people and from another link.
	f.start(t, f.olivier, "", "e.jpg", 5)
	f.through(t, f.link(t, f.olivier, ""), "e.jpg", 5)
}

// TestLinkTellsNothingOfTheCahut refuses a file for which there is no room
// without saying what the library, the Cahut or the disk of the server
// holds, nor what its person may do about it. The Logbook has the reason.
func TestLinkTellsNothingOfTheCahut(t *testing.T) {
	logged := func(t *testing.T, f *fixture, op, reason string) {
		t.Helper()
		entries, err := logbook.List(context.Background(), f.db.Read, 1)
		if err != nil || entries[0].Operation != op || !strings.Contains(entries[0].Error, reason) {
			t.Errorf("the Logbook has %+v, %v, want %s and %q", entries, err, op, reason)
		}
	}
	noRoom := func(t *testing.T, err error) {
		t.Helper()
		refused(t, err, "upload_link_no_room")
		if err != nil && strings.ContainsAny(err.Error(), "0123456789") {
			t.Errorf("the refusal tells a number: %v", err)
		}
	}
	t.Run("a full library", func(t *testing.T) {
		f := setup(t)
		id, _ := f.content(t, time.Now())
		f.exec(t, `WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
			INSERT INTO library_files (room_id, name, name_key, content_id, changed_at)
			SELECT (SELECT id FROM rooms WHERE name = 'olivier'), i || '.jpg', i || '.jpg', ?, ? FROM n`, MaxFiles, id, store.FormatTime(time.Now()))
		_, err := f.tryLink(f.link(t, f.olivier, ""), "photo.jpg", 5)
		noRoom(t, err)
		logged(t, f, "start_link_upload", "2,000 files")
	})
	t.Run("a full Cahut", func(t *testing.T) {
		f := setup(t)
		operation.Register(f.r, settings.Set)
		limit := func(n int) {
			if _, err := f.r.Invoke(context.Background(), "set_cahut_settings", admin, fmt.Appendf(nil, `{"limits": {"disk": %d}}`, n)); err != nil {
				t.Fatal(err)
			}
		}
		link := f.link(t, f.olivier, "")
		limit(1 << 20)
		_, err := f.tryLink(link, "photo.jpg", 2<<20)
		noRoom(t, err)
		logged(t, f, "start_link_upload", "1 MB")
		upload := f.through(t, link, "photo.jpg", 5)
		f.send(t, upload, 0, []byte("photo"))
		limit(1)
		_, err = f.finish(FinishInput{Upload: upload})
		noRoom(t, err)
		logged(t, f, "finish_upload", "limit")
	})
	t.Run("a full disk", func(t *testing.T) {
		f := setup(t)
		link := f.link(t, f.olivier, "")
		upload := f.through(t, link, "photo.jpg", 5)
		defer func(old func(string) (int64, error)) { disk.Free = old }(disk.Free)
		disk.Free = func(string) (int64, error) { return disk.MinFreeSpace, nil }
		spent := allowance.left
		allowance.left = 0 // what earlier tests left to write before a look
		defer func() { allowance.left = spent }()
		_, err := f.tryLink(link, "photo.jpg", 5)
		noRoom(t, err)
		_, err = f.s.Receive(context.Background(), f.db, upload, 0, strings.NewReader("photo"))
		noRoom(t, err)
	})
	t.Run("a file that changed", func(t *testing.T) {
		f := setup(t)
		link := f.link(t, f.olivier, "")
		upload := f.through(t, link, "photo.jpg", 5)
		f.end(t, upload, "photo")
		// Its answer may have been lost: its sender asks again.
		again, err := f.finish(FinishInput{Upload: upload})
		if err != nil || again.File.File != "olivier/photo.jpg" {
			t.Errorf("finish_upload again = %+v, %v", again, err)
		}
		// The names that the file gets later are not for them.
		if _, err := invoke[File](f, f.olivier, "rename_file", RenameFileInput{File: "olivier/photo.jpg", Name: "accident.jpg"}); err != nil {
			t.Fatal(err)
		}
		again, err = f.finish(FinishInput{Upload: upload})
		refused(t, err, "upload_ended")
		if again.File.File != "" {
			t.Errorf("finish_upload gives %+v", again)
		}
	})
}
