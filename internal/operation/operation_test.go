package operation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cahut.cloud/internal/logbook"
	"cahut.cloud/internal/store"
)

// The people of the test registry: 1 is a member, 2 an administrator of the
// Cahut, and 3 is disabled.
var (
	admin    = Actor{Kind: Admin, Via: "cli"}
	ai       = Actor{Kind: AI, Via: "mcp", UserID: 1, Handle: "olivier", TokenID: 7, Client: "Claude Code"}
	member   = Actor{Kind: Person, Via: "api", UserID: 1, Handle: "olivier", Session: 4}
	adminAI  = Actor{Kind: AI, Via: "mcp", UserID: 2, Handle: "camille", TokenID: 8, Client: "Claude Code"}
	disabled = Actor{Kind: Person, Via: "api", UserID: 3, Handle: "bruno", Session: 5}
	visitor  = Actor{Kind: Visitor, Via: "api"}
	service  = Actor{Kind: Service, Via: "admin-api", Client: "service token account"}
)

type roomIn struct {
	Name string `json:"name"`
}

type roomOut struct {
	ID int64 `json:"id"`
}

// testRegistry returns a registry with operations that create and count
// rooms, a table that needs no other row.
func testRegistry(t *testing.T) (*Registry, *store.DB) {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "cahut.db"), store.CahutSchema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	r := NewRegistry(db)
	r.Now = func() time.Time { return time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC) }
	r.CheckPerson = func(_ context.Context, _ *sql.Tx, userID int64) (bool, error) {
		if userID == 3 {
			return false, Forbiddenf("this person is disabled")
		}
		return userID == 2, nil
	}
	return r, db
}

func createRoom(fail error) *Op[roomIn, roomOut] {
	return &Op[roomIn, roomOut]{
		Name: "create_room",
		Run: func(ctx context.Context, c *Call, in roomIn) (roomOut, error) {
			res, err := c.Tx.ExecContext(ctx, "INSERT INTO rooms (name, kind, title, created_at) VALUES (?, 'team', ?, ?)",
				in.Name, in.Name, store.FormatTime(c.Now))
			if err != nil {
				return roomOut{}, err
			}
			c.Log(in.Name, "a detail")
			if fail != nil {
				return roomOut{}, fail
			}
			id, err := res.LastInsertId()
			return roomOut{ID: id}, err
		},
	}
}

var countRooms = &Op[struct{}, int]{
	Name:     "count_rooms",
	ReadOnly: true,
	Run: func(ctx context.Context, c *Call, _ struct{}) (int, error) {
		var n int
		err := c.Tx.QueryRowContext(ctx, "SELECT count(*) FROM rooms").Scan(&n)
		return n, err
	},
}

func rooms(t *testing.T, db *store.DB) int {
	t.Helper()
	var n int
	if err := db.Read.QueryRowContext(context.Background(), "SELECT count(*) FROM rooms").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func entries(t *testing.T, db *store.DB) []logbook.Entry {
	t.Helper()
	e, err := logbook.List(context.Background(), db.Read, 100)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestChangeIsLoggedWithIt(t *testing.T) {
	r, db := testRegistry(t)
	op := createRoom(nil)
	Register(r, op)
	committed := false
	run := op.Run
	op.Run = func(ctx context.Context, c *Call, in roomIn) (roomOut, error) {
		c.AfterCommit(func() { committed = true })
		return run(ctx, c, in)
	}

	out, err := Do(context.Background(), r, op, ai, roomIn{Name: "Team"})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if out.ID == 0 || rooms(t, db) != 1 {
		t.Errorf("room not created: out = %+v, rooms = %d", out, rooms(t, db))
	}
	if !committed {
		t.Error("AfterCommit did not run")
	}
	got := entries(t, db)
	if len(got) != 1 {
		t.Fatalf("got %d entries, want 1", len(got))
	}
	e := got[0]
	if e.Operation != "create_room" || e.Actor != "ai" || e.UserHandle != "olivier" || e.TokenID != 7 ||
		e.Client != "Claude Code" || e.Via != "mcp" || e.Target != "Team" || e.Detail != "a detail" ||
		e.Outcome != logbook.OK || e.Error != "" || !e.At.Equal(r.Now()) {
		t.Errorf("entry = %+v", e)
	}
}

func TestFailedChangeIsRolledBackAndLogged(t *testing.T) {
	r, db := testRegistry(t)
	op := createRoom(Invalidf("bad name"))
	Register(r, op)
	cleaned, committed := false, false
	run := op.Run
	op.Run = func(ctx context.Context, c *Call, in roomIn) (roomOut, error) {
		c.OnFailure(func() { cleaned = true })
		c.AfterCommit(func() { committed = true })
		return run(ctx, c, in)
	}

	_, err := Do(context.Background(), r, op, admin, roomIn{Name: "Team"})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v, want ErrInvalid", err)
	}
	if rooms(t, db) != 0 {
		t.Error("the change was not rolled back")
	}
	if !cleaned || committed {
		t.Errorf("OnFailure ran = %v, AfterCommit ran = %v", cleaned, committed)
	}
	got := entries(t, db)
	if len(got) != 1 || got[0].Outcome != logbook.Failed || got[0].Error != "invalid input: bad name" || got[0].Target != "Team" {
		t.Errorf("entries = %+v", got)
	}
}

// TestFailureIsLoggedOnceTheCallerLeft has the caller leave while the call
// prepares, as a phone that loses its network does at the end of an upload,
// or while it runs: the Logbook says that it failed.
func TestFailureIsLoggedOnceTheCallerLeft(t *testing.T) {
	for _, during := range []string{"Prepare", "Run"} {
		t.Run(during, func(t *testing.T) {
			r, db := testRegistry(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			leave := func(ctx context.Context, c *Call, step string) error {
				c.Log("Team", "")
				if step == during {
					cancel()
				}
				return ctx.Err()
			}
			op := &Op[roomIn, roomOut]{
				Name:    "create_room",
				Prepare: func(ctx context.Context, c *Call, _ roomIn) error { return leave(ctx, c, "Prepare") },
				Run:     func(ctx context.Context, c *Call, _ roomIn) (roomOut, error) { return roomOut{}, leave(ctx, c, "Run") },
			}
			Register(r, op)
			_, err := Do(ctx, r, op, admin, roomIn{Name: "Team"})
			if !errors.Is(err, context.Canceled) || err.Error() != context.Canceled.Error() {
				t.Errorf("err = %v, want that of the call alone", err)
			}
			got := entries(t, db)
			if len(got) != 1 || got[0].Outcome != logbook.Failed || got[0].Error != "context canceled" || got[0].Target != "Team" {
				t.Errorf("entries = %+v", got)
			}
		})
	}
}

// TestReadIsLoggedOnceTheCallerLeft has an AI leave once it has read, while
// its call waits for another to write its entry: the Logbook has it.
func TestReadIsLoggedOnceTheCallerLeft(t *testing.T) {
	r, db := testRegistry(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	op := &Op[roomIn, roomOut]{
		Name:     "get_room",
		ReadOnly: true,
		Run: func(_ context.Context, c *Call, _ roomIn) (roomOut, error) {
			c.Log("Team", "")
			return roomOut{}, nil
		},
	}
	Register(r, op)
	other, err := db.Write.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	done := make(chan error, 1)
	go func() {
		_, err := Do(ctx, r, op, Actor{Kind: AI, Via: "mcp", UserID: 1, Handle: "olivier", TokenID: 1, Client: "Claude"}, roomIn{Name: "Team"})
		done <- err
	}()
	for deadline := time.Now().Add(10 * time.Second); db.Write.Stats().WaitCount == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the call does not wait to write its entry")
		}
	}
	cancel()
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Errorf("err = %v", err)
	}
	if got := entries(t, db); len(got) != 1 || got[0].Outcome != logbook.OK || got[0].Target != "Team" {
		t.Errorf("entries = %+v", got)
	}
}

// TestOnFailureRunsBeforeAnotherCallBegins has a second call wait for the
// write connection while a first one ends without a change. The files that
// the first one wrote bear a name that the second one may take in its turn:
// they must be gone before its transaction begins.
func TestOnFailureRunsBeforeAnotherCallBegins(t *testing.T) {
	for _, tt := range []struct {
		name  string
		actor Actor
		// end ends the first call, whose context cancel cancels.
		end func(ctx context.Context, c *Call, cancel func()) error
	}{
		{"it fails", admin, func(context.Context, *Call, func()) error { return Invalidf("bad name") }},
		{"it knocks", ai, func(_ context.Context, c *Call, _ func()) error {
			c.Knock()
			return nil
		}},
		{"its caller leaves", admin, func(ctx context.Context, _ *Call, cancel func()) error {
			cancel()
			return ctx.Err()
		}},
		{"its commit fails", admin, func(ctx context.Context, c *Call, _ func()) error {
			// A member that does not exist, which SQLite refuses only when
			// the transaction commits.
			if _, err := c.Tx.ExecContext(ctx, `PRAGMA defer_foreign_keys = ON;
				INSERT INTO room_members (room_id, user_id, role) VALUES (99, 99, 'member')`); err != nil {
				t.Errorf("the call failed before its commit: %v", err)
			}
			return nil
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r, _ := knockingRegistry(t)
			began := make(chan struct{})
			second := &Op[struct{}, int]{Name: "second", Run: func(context.Context, *Call, struct{}) (int, error) {
				close(began)
				return 0, nil
			}}
			Register(r, second)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			callSecond := func() {
				_, err := Do(context.Background(), r, second, admin, struct{}{})
				done <- err
			}
			ran := false
			first := &Op[struct{}, int]{Name: "first", KnocksWhen: "the test says so"}
			first.Run = func(ctx context.Context, c *Call, _ struct{}) (int, error) {
				c.OnFailure(func() {
					ran = true
					select {
					case <-began:
						t.Error("the second call began before OnFailure ran")
					case <-time.After(200 * time.Millisecond):
					}
				})
				waiting := r.db.Write.Stats().WaitCount
				go callSecond()
				for r.db.Write.Stats().WaitCount == waiting {
					time.Sleep(time.Millisecond)
				}
				return 0, tt.end(ctx, c, cancel)
			}
			Register(r, first)

			if _, err := Do(ctx, r, first, tt.actor, struct{}{}); err == nil {
				t.Error("the first call succeeded")
			}
			if err := <-done; err != nil {
				t.Errorf("the second call: %v", err)
			}
			if !ran {
				t.Error("OnFailure did not run")
			}
		})
	}
}

// TestRefusalsOfSecretsNameNobody checks that a call with a secret leaves
// nothing in the Logbook until it has named a person: whoever makes up
// secrets has no name, and would fill it.
func TestRefusalsOfSecretsNameNobody(t *testing.T) {
	for _, tt := range []struct {
		name, secret string
		naming       bool
		want         int
	}{
		{"a sign-in", "", false, 1},
		{"a file of nobody", "the upload", false, 0},
		{"a file of someone", "the upload", true, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r, db := testRegistry(t)
			Register(r, &Op[struct{}, int]{Name: "send", Visitors: true, Secret: tt.secret, Run: func(_ context.Context, c *Call, _ struct{}) (int, error) {
				if tt.naming {
					c.Identify(Person, 1, "olivier")
				}
				return 0, NotFoundf("no such secret")
			}})
			if info, ok := r.Lookup("send"); !ok || info.Secret != tt.secret {
				t.Errorf("Lookup = %+v, %v", info, ok)
			}
			visitor := Actor{Kind: Visitor, Via: "api", Address: "192.0.2.7"}
			if _, err := r.Invoke(context.Background(), "send", visitor, nil); !errors.Is(err, ErrNotFound) {
				t.Errorf("err = %v", err)
			}
			entries, err := logbook.List(context.Background(), db.Read, 10)
			if err != nil || len(entries) != tt.want {
				t.Errorf("%d entries, %v, want %d", len(entries), err, tt.want)
			}
		})
	}
}

func TestReadsAreLoggedForAIsOnly(t *testing.T) {
	r, db := testRegistry(t)
	Register(r, countRooms)

	if _, err := Do(context.Background(), r, countRooms, admin, struct{}{}); err != nil {
		t.Fatal(err)
	}
	if n := len(entries(t, db)); n != 0 {
		t.Errorf("admin read: %d entries, want 0", n)
	}
	if _, err := Do(context.Background(), r, countRooms, ai, struct{}{}); err != nil {
		t.Fatal(err)
	}
	got := entries(t, db)
	if len(got) != 1 || got[0].Operation != "count_rooms" || got[0].Outcome != logbook.OK {
		t.Errorf("AI read: entries = %+v", got)
	}
}

// rules copies the rules of an operation, not its name or its Run.
func rules(op *Op[roomIn, roomOut], from Op[roomIn, roomOut]) {
	op.Level, op.PeopleOnly, op.Visitors, op.KnockFirst = from.Level, from.PeopleOnly, from.Visitors, from.KnockFirst
	op.Services, op.ForServer = from.Services, from.ForServer
}

func TestRefusals(t *testing.T) {
	tests := []struct {
		name  string
		rules Op[roomIn, roomOut]
		actor Actor
		want  error
	}{
		{name: "for people, by an AI", rules: Op[roomIn, roomOut]{PeopleOnly: true}, actor: ai, want: ErrForbidden},
		{name: "knock first, by an AI", rules: Op[roomIn, roomOut]{KnockFirst: true}, actor: adminAI, want: ErrApprovalRequired},
		{name: "for Cahut administrators, by a member", rules: Op[roomIn, roomOut]{Level: CahutAdmin}, actor: member, want: ErrForbidden},
		{name: "for Cahut administrators, by the AI of a member", rules: Op[roomIn, roomOut]{Level: CahutAdmin}, actor: ai, want: ErrForbidden},
		{name: "for server administrators, by a person", rules: Op[roomIn, roomOut]{Level: ServerAdmin}, actor: member, want: ErrForbidden},
		{name: "by a disabled person", actor: disabled, want: ErrForbidden},
		{name: "by a visitor", actor: visitor, want: ErrForbidden},
		{name: "not open to services, by a service", rules: Op[roomIn, roomOut]{Level: CahutAdmin}, actor: service, want: ErrForbidden},
		{name: "for server administrators, by a service", rules: Op[roomIn, roomOut]{Level: ServerAdmin, Services: true}, actor: service, want: ErrForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, db := testRegistry(t)
			op := createRoom(nil)
			rules(op, tt.rules)
			Register(r, op)

			_, err := Do(context.Background(), r, op, tt.actor, roomIn{Name: "Team"})
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if !Public(err) {
				t.Error("the refusal is not public")
			}
			if rooms(t, db) != 0 {
				t.Error("the operation ran")
			}
			got := entries(t, db)
			if len(got) != 1 || got[0].Outcome != logbook.Refused {
				t.Errorf("entries = %+v", got)
			}

			if _, err := Do(context.Background(), r, op, admin, roomIn{Name: "Team"}); err != nil {
				t.Errorf("the administrator was refused: %v", err)
			}
		})
	}
}

func TestServiceWithoutItsToken(t *testing.T) {
	r, db := testRegistry(t)
	op := createRoom(nil)
	op.Services = true
	Register(r, op)
	if _, err := Do(context.Background(), r, op, Actor{Kind: Service, Via: "admin-api"}, roomIn{Name: "Team"}); err == nil || Public(err) {
		t.Errorf("a service without its token: err = %v, want an internal error", err)
	}
	if rooms(t, db) != 0 {
		t.Error("the operation ran")
	}
}

func TestAdmission(t *testing.T) {
	tests := []struct {
		name      string
		rules     Op[roomIn, roomOut]
		actor     Actor
		wantAdmin bool
	}{
		{name: "for any person, by a member", actor: member},
		{name: "for any person, by the command line", actor: admin, wantAdmin: true},
		{name: "for Cahut administrators, by the AI of an administrator", rules: Op[roomIn, roomOut]{Level: CahutAdmin}, actor: adminAI, wantAdmin: true},
		{name: "for server administrators, by the command line", rules: Op[roomIn, roomOut]{Level: ServerAdmin}, actor: admin, wantAdmin: true},
		{name: "knock first, by a person", rules: Op[roomIn, roomOut]{KnockFirst: true}, actor: member},
		{name: "for visitors, by a visitor", rules: Op[roomIn, roomOut]{Visitors: true, PeopleOnly: true}, actor: visitor},
		{name: "open to services, knock first, by a service", rules: Op[roomIn, roomOut]{
			Level: CahutAdmin, KnockFirst: true, PeopleOnly: true, Services: true,
		}, actor: service, wantAdmin: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, db := testRegistry(t)
			op := createRoom(nil)
			rules(op, tt.rules)
			run := op.Run
			var gotAdmin bool
			op.Run = func(ctx context.Context, c *Call, in roomIn) (roomOut, error) {
				gotAdmin = c.Admin
				c.Identify(Person, 9, "someone")
				return run(ctx, c, in)
			}
			Register(r, op)

			if _, err := Do(context.Background(), r, op, tt.actor, roomIn{Name: "Team"}); err != nil {
				t.Fatalf("Do: %v", err)
			}
			if gotAdmin != tt.wantAdmin {
				t.Errorf("c.Admin = %v, want %v", gotAdmin, tt.wantAdmin)
			}
			got := entries(t, db)
			if len(got) != 1 {
				t.Fatalf("entries = %+v", got)
			}
			// A visitor is logged as the person Identify names; Identify
			// changes nobody else.
			// A service is logged as an administrator, under its token.
			wantActor, wantHandle := string(tt.actor.Kind), tt.actor.Handle
			switch tt.actor.Kind {
			case Visitor:
				wantActor, wantHandle = "person", "someone"
			case Service:
				wantActor = "admin"
			}
			if got[0].Actor != wantActor || got[0].UserHandle != wantHandle {
				t.Errorf("entry actor %q %q, want %q %q", got[0].Actor, got[0].UserHandle, wantActor, wantHandle)
			}
			if got[0].Via != tt.actor.Via || got[0].Client != tt.actor.Client {
				t.Errorf("entry via %q, client %q", got[0].Via, got[0].Client)
			}
		})
	}
}

// An administrator of the server calls in a registry what serves the
// server only, while the command line calls everything. See
// docs/adr/0058-a-console-for-the-server.md.
func TestAServerAdministratorCallsWhatServesTheServer(t *testing.T) {
	root := Actor{Kind: Admin, Via: "api", Handle: "root", Session: 1}
	tests := []struct {
		name  string
		rules Op[roomIn, roomOut]
		calls bool
	}{
		{name: "for any person", calls: false},
		{name: "for Cahut administrators", rules: Op[roomIn, roomOut]{Level: CahutAdmin}, calls: false},
		{name: "for server administrators", rules: Op[roomIn, roomOut]{Level: ServerAdmin}, calls: true},
		{name: "for Cahut administrators, and for the server", rules: Op[roomIn, roomOut]{Level: CahutAdmin, ForServer: true}, calls: true},
		{name: "for visitors", rules: Op[roomIn, roomOut]{Visitors: true}, calls: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, _ := testRegistry(t)
			op := createRoom(nil)
			rules(op, tt.rules)
			Register(r, op)
			_, err := Do(context.Background(), r, op, root, roomIn{Name: "Team"})
			if tt.calls && err != nil || !tt.calls && !errors.Is(err, ErrForbidden) {
				t.Errorf("as an administrator of the server: err = %v, want calls %v", err, tt.calls)
			}
			if _, err := Do(context.Background(), r, op, admin, roomIn{Name: "Other"}); err != nil {
				t.Errorf("from the command line: %v", err)
			}
		})
	}
}

func TestForAIs(t *testing.T) {
	tests := []struct {
		info          Info
		member, admin bool
	}{
		{info: Info{}, member: true, admin: true},
		{info: Info{KnockFirst: true}, member: true, admin: true},
		{info: Info{Level: CahutAdmin}, admin: true},
		{info: Info{Level: ServerAdmin}},
		{info: Info{PeopleOnly: true}},
		{info: Info{PeopleOnly: true, Level: CahutAdmin}},
	}
	for _, tt := range tests {
		if got := tt.info.ForAIs(false, false); got != tt.member {
			t.Errorf("%+v ForAIs(false, false) = %v", tt.info, got)
		}
		if got := tt.info.ForAIs(true, false); got != tt.admin {
			t.Errorf("%+v ForAIs(true, false) = %v", tt.info, got)
		}
		// An AI that may only read sees the operations that read.
		if got := tt.info.ForAIs(true, true); got {
			t.Errorf("%+v ForAIs(true, true) = %v", tt.info, got)
		}
		read := tt.info
		read.ReadOnly = true
		if got := read.ForAIs(true, true); got != tt.admin {
			t.Errorf("%+v ForAIs(true, true) = %v", read, got)
		}
		asks := tt.info
		asks.ReadOnlyAIs = true
		if got := asks.ForAIs(true, true); got != tt.admin {
			t.Errorf("%+v ForAIs(true, true) = %v", asks, got)
		}
	}
}

func TestForAIsIn(t *testing.T) {
	tests := []struct {
		info          Info
		member, admin bool // in an individual Cahut
	}{
		{info: Info{}, member: true, admin: true},
		{info: Info{InIndividual: CahutAdmin}, admin: true},
		{info: Info{InIndividual: Nobody}},
		{info: Info{Level: CahutAdmin, InIndividual: AnyPerson}, admin: true},
		{info: Info{Level: ServerAdmin, InIndividual: CahutAdmin}},
	}
	for _, tt := range tests {
		if got := tt.info.ForAIsIn(true, false, false); got != tt.member {
			t.Errorf("%+v ForAIsIn(true, false, false) = %v", tt.info, got)
		}
		if got := tt.info.ForAIsIn(true, true, false); got != tt.admin {
			t.Errorf("%+v ForAIsIn(true, true, false) = %v", tt.info, got)
		}
		// In a collaborative Cahut, InIndividual changes nothing.
		if got, want := tt.info.ForAIsIn(false, false, false), tt.info.ForAIs(false, false); got != want {
			t.Errorf("%+v ForAIsIn(false, false, false) = %v, want %v", tt.info, got, want)
		}
	}
}

// TestInIndividual checks that the registry applies the level of an
// operation in an individual Cahut, which it reads in the transaction of
// the call.
func TestInIndividual(t *testing.T) {
	r, _ := testRegistry(t)
	individual := false
	r.Individual = func(context.Context, *sql.Tx) (bool, error) { return individual, nil }
	list := &Op[roomIn, roomOut]{Name: "list_people", ReadOnly: true, InIndividual: CahutAdmin,
		Run: func(context.Context, *Call, roomIn) (roomOut, error) { return roomOut{}, nil }}
	add := &Op[roomIn, roomOut]{Name: "add_member", InIndividual: Nobody,
		Run: func(context.Context, *Call, roomIn) (roomOut, error) { return roomOut{}, nil }}
	Register(r, list)
	Register(r, add)
	ctx := context.Background()
	member := Actor{Kind: Person, Via: "api", UserID: 1}
	cahutAdmin := Actor{Kind: Person, Via: "api", UserID: 2} // testRegistry makes person 2 an administrator
	for _, who := range []Actor{member, cahutAdmin} {
		if _, err := Do(ctx, r, list, who, roomIn{}); err != nil {
			t.Errorf("list_people by %d in a collaborative Cahut: %v", who.UserID, err)
		}
		if _, err := Do(ctx, r, add, who, roomIn{}); err != nil {
			t.Errorf("add_member by %d in a collaborative Cahut: %v", who.UserID, err)
		}
	}
	individual = true
	if _, err := Do(ctx, r, list, member, roomIn{}); !errors.Is(err, ErrForbidden) || !strings.Contains(err.Error(), "which is individual") {
		t.Errorf("list_people by a member in an individual Cahut: %v", err)
	}
	if _, err := Do(ctx, r, list, cahutAdmin, roomIn{}); err != nil {
		t.Errorf("list_people by an administrator in an individual Cahut: %v", err)
	}
	if _, err := Do(ctx, r, add, cahutAdmin, roomIn{}); !errors.Is(err, ErrForbidden) || !strings.Contains(err.Error(), "each Room keeps one member") {
		t.Errorf("add_member by an administrator in an individual Cahut: %v", err)
	}
}

func TestInvoke(t *testing.T) {
	r, db := testRegistry(t)
	Register(r, createRoom(nil))
	ctx := context.Background()

	out, err := r.Invoke(ctx, "create_room", ai, json.RawMessage(`{"name": "Team"}`))
	if err != nil {
		t.Fatalf("Invoke: %v", err)
	}
	if out.(roomOut).ID == 0 {
		t.Errorf("out = %+v", out)
	}

	_, err = r.Invoke(ctx, "create_room", ai, json.RawMessage(`{"name": "Team", "size": 3}`))
	if !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown field: err = %v, want ErrInvalid", err)
	}
	if got := entries(t, db); len(got) != 2 || got[0].Outcome != logbook.Failed {
		t.Errorf("the invalid call was not logged: %+v", got)
	}

	if _, err := r.Invoke(ctx, "delete_everything", ai, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown operation: err = %v, want ErrNotFound", err)
	}
}

func TestRegister(t *testing.T) {
	r, _ := testRegistry(t)
	Register(r, countRooms)
	Register(r, createRoom(nil))

	infos := r.Ops()
	if len(infos) != 2 || infos[0].Name != "count_rooms" || infos[1].Name != "create_room" {
		t.Errorf("Ops() = %+v", infos)
	}
	if !infos[0].ReadOnly || infos[0].Output.Kind().String() != "int" {
		t.Errorf("count_rooms info = %+v", infos[0])
	}

	for _, name := range []string{"count_rooms", "Bad-Name"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Register(%q) did not panic", name)
				}
			}()
			Register(r, &Op[struct{}, int]{Name: name})
		}()
	}
}

// An error that LogAs wraps reaches its caller whole, and the Logbook keeps
// the other message: a refusal about what an administrator must not read.
func TestAFailureLoggedAsAnotherMessage(t *testing.T) {
	r, db := testRegistry(t)
	refusal := NewRefusalOf[struct {
		Path Quoted `json:"path"`
	}]("test_path", ErrInvalid, "{path} is not a path")
	op := createRoom(LogAs(refusal(struct {
		Path Quoted `json:"path"`
	}{Path: "secret.md"}), "invalid input: test_path"))
	Register(r, op)
	_, err := Do(context.Background(), r, op, admin, roomIn{Name: "Team"})
	var re *Refusal
	if !errors.Is(err, ErrInvalid) || !errors.As(err, &re) || re.Code != "test_path" || !strings.Contains(err.Error(), "secret.md") {
		t.Fatalf("err = %v, want the refusal test_path with its path", err)
	}
	got := entries(t, db)
	if len(got) != 1 || got[0].Error != "invalid input: test_path" {
		t.Errorf("entries = %+v", got)
	}
}
