// Package room manages the Rooms of a Cahut: the personal Room of each
// person, and team Rooms with their owners and members. A Room is at
// <domain>/<room>/. See docs/adr/0009-rooms-and-windows-as-paths.md and
// docs/adr/0013-people-sessions-and-rights.md.
package room

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"cahut.cloud/internal/address"
	"cahut.cloud/internal/mail"
	"cahut.cloud/internal/operation"
	"cahut.cloud/internal/settings"
	"cahut.cloud/internal/store"
)

// Kinds of Rooms, and roles in a Room.
const (
	Personal = "personal"
	Team     = "team"

	Owner  = "owner"
	Member = "member"
)

// Register adds the Room operations to r.
func Register(r *operation.Registry) {
	operation.Register(r, CreateRoom)
	operation.Register(r, ListRooms)
	operation.Register(r, GetRoom)
	operation.Register(r, UpdateRoom)
	operation.Register(r, SetHome)
	operation.Register(r, AddMember)
	operation.Register(r, SetMemberRole)
	operation.Register(r, RemoveMember)
}

// Access is a Room as a call reaches it.
type Access struct {
	ID    int64
	Name  string
	Title string
	Kind  string
	Role  string // the role in the Room of the person the call acts for; empty when they are not in it
}

// The refusals of who does not reach a Room, which people meet when they left
// it while a page of the console still shows it.
var (
	errNotFound = operation.NewRefusalOf[NamedRoom]("room_not_found", operation.ErrNotFound,
		"no Room {room} among yours")
	// NotMember refuses the work of a Room to who is not in it. The uploads
	// of files give it too, from this package, which theirs imports.
	NotMember = operation.NewRefusalOf[OtherRoom]("not_in_room", operation.ErrForbidden,
		"you are not in the Room {room}: only its members have access to it, and the owners of a team Room can add you")
)

// NamedRoom fills the refusal of a Room that the person does not see.
type NamedRoom struct {
	Room operation.Quoted `json:"room" jsonschema:"the Room, as the call named it"`
}

// OtherRoom fills the refusal of a Room that the person is not in.
type OtherRoom struct {
	Room string `json:"room" jsonschema:"the name of the Room"`
}

// Find returns the Room called name, with the role in it of the person the
// call acts for. A Room that the caller may not see answers as one that does
// not exist. Administrators see every Room.
func Find(ctx context.Context, c *operation.Call, name string) (Access, error) {
	var a Access
	var role sql.NullString
	err := c.Tx.QueryRowContext(ctx, `
		SELECT r.id, r.name, r.title, r.kind, m.role FROM rooms r
		LEFT JOIN room_members m ON m.room_id = r.id AND m.user_id = ?
		WHERE r.name = ?`, c.Actor.UserID, name).Scan(&a.ID, &a.Name, &a.Title, &a.Kind, &role)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !role.Valid && !c.Admin {
		return Access{}, errNotFound(NamedRoom{Room: operation.Quoted(name)})
	}
	if err != nil {
		return Access{}, err
	}
	if !c.Actor.Reaches(a.ID) {
		return Access{}, operation.NotFoundf("no Room %q among those you were granted: "+
			"%s can grant you more Rooms by connecting you again", name, c.Actor.Handle)
	}
	a.Role = role.String
	return a, nil
}

// Require returns the Room called name when the caller may act in it as
// role: a Member publishes, an Owner manages the Room. Administrators manage
// every Room, but publish only in their own.
func Require(ctx context.Context, c *operation.Call, name, role string) (Access, error) {
	a, err := Find(ctx, c, name)
	if err != nil {
		return Access{}, err
	}
	switch {
	case role == Owner && (a.Role == Owner || c.Admin):
	case role == Member && a.Role != "":
	case a.Role == "":
		return Access{}, NotMember(OtherRoom{Room: a.Name})
	default:
		return Access{}, operation.Forbiddenf("only the owners of the Room %s, and the administrators of the Cahut, can do this", a.Name)
	}
	return a, nil
}

// Room describes a Room.
type Room struct {
	Name        string    `json:"name" jsonschema:"the Room's name, first part of its address"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty" jsonschema:"what the Room is, in a sentence or two; absent when it has none"`
	Kind        string    `json:"kind" jsonschema:"personal or team"`
	Role        string    `json:"role,omitempty" jsonschema:"your role in the Room, owner or member; empty when you are not in it"`
	Members     int       `json:"members" jsonschema:"how many people are in the Room"`
	Windows     int       `json:"windows" jsonschema:"how many Windows of the Room you see, out of the trash: all but those that others keep for themselves"`
	Home        string    `json:"home,omitempty" jsonschema:"the Window shown at the Room's address, in place of the list of its Windows; empty when the address lists them"`
	CreatedAt   time.Time `json:"created_at"`
}

// seen keeps, among the Windows of a Room, those that the person ?1 sees: all
// but those that others keep for themselves. The command line, and the
// administrators of the server, count them all. See
// docs/adr/0053-windows-for-their-author-alone.md.
const seen = "(access != 'author' OR created_by = ?1 OR ?1 = 0)"

// homeName is the name of the home Window of the Room r, out of the trash,
// when the person ?1 sees it, and windowCount the number of the Windows of
// r that they see, for the queries that describe Rooms.
const (
	homeName    = "(SELECT name FROM windows WHERE id = r.home_window_id AND trashed_at IS NULL AND withdrawn_at IS NULL AND " + seen + ")"
	windowCount = "(SELECT count(*) FROM windows WHERE room_id = r.id AND trashed_at IS NULL AND " + seen + ")"
)

// WindowWithdrawn refuses what would change a Window that the moderators of
// the Cahut withdrew, or open it to someone: a new version, its access, its
// names, a share link, an invitation, the home of its Room. The operations
// of Windows give it too, from this package, which theirs imports. See
// docs/adr/0054-reporting-and-withdrawing-a-window.md.
var WindowWithdrawn = operation.NewRefusalOf[WithdrawnWindow]("window_withdrawn", operation.ErrForbidden,
	"{room}/{window} was withdrawn by the moderators of this Cahut: {reason}. It serves nothing, and changes nothing, "+
		"until they reinstate it, which only they can do: tell the person you act for, or ask the administrators of the Cahut")

// WithdrawnWindow fills the refusal of a withdrawn Window.
type WithdrawnWindow struct {
	Room   string `json:"room" jsonschema:"the Room of the Window"`
	Window string `json:"window" jsonschema:"the name of the Window"`
	Reason string `json:"reason" jsonschema:"why the moderators withdrew it"`
}

// CreateRoomInput is the input of create_room.
type CreateRoomInput struct {
	Title       string `json:"title" jsonschema:"title of the Room, such as Marketing"`
	Description string `json:"description,omitempty" jsonschema:"what the Room is, in a sentence or two of plain text, 300 characters at most"`
	Name        string `json:"name,omitempty" jsonschema:"name of the Room, the first part of its address; from the title when empty"`
	Owner       string `json:"owner,omitempty" jsonschema:"handle of its first owner; you when empty. Only administrators of the Cahut name someone else"`
}

// The refusals of the name of a new Room, which the console says in the
// language of its person.
var (
	badName = operation.NewRefusalOf[NewName]("room_name_invalid", operation.ErrInvalid,
		"name {name}: use 1 to 63 lowercase letters, digits and hyphens, starting and ending with a letter or a digit")
	nameReserved = operation.NewRefusalOf[NewName]("room_name_reserved", operation.ErrInvalid,
		"name {name} is reserved: it names a page of every Cahut")
	nameTaken = operation.NewRefusalOf[NewName]("room_name_taken", operation.ErrInvalid,
		"name {name} is taken, by a Room or a person: choose another")
	nameYours = operation.NewRefusalOf[NewName]("room_name_yours", operation.ErrInvalid,
		"you already have a Room {name}: choose another name")
	nameUnavailable = operation.NewRefusalOf[NewName]("room_name_unavailable", operation.ErrInvalid,
		"name {name} is not available: choose another")
)

// NewName fills the refusal of the name of a new Room.
type NewName struct {
	Name operation.Quoted `json:"name" jsonschema:"the name of the Room"`
}

// CreateRoom creates a team Room, whose first owner is the person who calls
// it, or the one an administrator names.
var CreateRoom = &operation.Op[CreateRoomInput, Room]{
	Name:  "create_room",
	Title: "Create a team Room",
	Description: "Create a team Room, at <domain>/<name>/. You become its owner, and can then add members. " +
		"Windows published in it are for its members. In an individual Cahut, you stay its only member, " +
		"and its name starts with your handle and a hyphen.",
	Run: func(ctx context.Context, c *operation.Call, in CreateRoomInput) (Room, error) {
		title, err := CheckTitle(in.Title)
		if err != nil {
			return Room{}, err
		}
		description, err := CheckDescription(in.Description)
		if err != nil {
			return Room{}, err
		}
		name := in.Name
		if name == "" {
			name = address.Slug(title, "")
		}
		c.Log(name, title)
		if c.Actor.Limited() {
			return Room{}, operation.Forbiddenf("you were granted some Rooms only, and a new Room would be outside them: "+
				"%s can create it in the console", c.Actor.Handle)
		}
		owner, err := owner(ctx, c, in.Owner)
		if err != nil {
			return Room{}, err
		}
		individual, err := settings.IsIndividual(ctx, c.Tx)
		if err != nil {
			return Room{}, err
		}
		if individual {
			name = ownName(cmp.Or(in.Owner, c.Actor.Handle), in.Name, title)
			c.Log(name, title)
		}
		switch {
		case !address.ValidName(name):
			return Room{}, badName(NewName{Name: operation.Quoted(name)})
		case address.Reserved(name):
			return Room{}, nameReserved(NewName{Name: operation.Quoted(name)})
		}
		var taken, theirs bool
		err = c.Tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM rooms WHERE name = ?1) OR EXISTS (SELECT 1 FROM users WHERE handle = ?1),
			  EXISTS (SELECT 1 FROM rooms r JOIN room_members m ON m.room_id = r.id WHERE r.name = ?1 AND m.user_id = ?2)`,
			name, owner).Scan(&taken, &theirs)
		if err != nil {
			return Room{}, err
		}
		switch {
		case taken && individual && theirs:
			return Room{}, nameYours(NewName{Name: operation.Quoted(name)})
		case taken && individual:
			// People of an individual Cahut do not learn what others hold.
			return Room{}, nameUnavailable(NewName{Name: operation.Quoted(name)})
		case taken:
			return Room{}, nameTaken(NewName{Name: operation.Quoted(name)})
		}
		if err := settings.CheckRoom(ctx, c, owner); err != nil {
			return Room{}, err
		}
		r := Room{Name: name, Title: title, Description: description, Kind: Team, Members: 1, CreatedAt: c.Now}
		var id int64
		err = c.Tx.QueryRowContext(ctx, "INSERT INTO rooms (name, kind, title, description, created_at) VALUES (?, 'team', ?, ?, ?) RETURNING id",
			r.Name, r.Title, r.Description, store.FormatTime(c.Now)).Scan(&id)
		if err != nil {
			return Room{}, err
		}
		if _, err := c.Tx.ExecContext(ctx, "INSERT INTO room_members (room_id, user_id, role) VALUES (?, ?, 'owner')", id, owner); err != nil {
			return Room{}, err
		}
		if owner == c.Actor.UserID {
			r.Role = Owner
		}
		c.InRoom(id)
		return r, nil
	},
}

// ownName returns the name of a Room of the person handle in an individual
// Cahut, where it starts with their handle and a hyphen: name with the
// prefix added when it lacks it, or one made from the title. See
// docs/adr/0030-kind-and-limits-of-each-cahut.md.
func ownName(handle, name, title string) string {
	prefix := handle + "-"
	if name != "" {
		if strings.HasPrefix(name, prefix) {
			return name
		}
		return prefix + name
	}
	slug := address.Slug(title, "")
	if slug == "" {
		return ""
	}
	const longest = 63 // the longest name, as address.ValidName has it
	if room := longest - len(prefix); len(slug) > room {
		slug = strings.TrimRight(slug[:room], "-")
	}
	return prefix + slug
}

// owner returns the id of the person who becomes the first owner of a Room:
// the one named by handle, or the person the call acts for.
func owner(ctx context.Context, c *operation.Call, handle string) (int64, error) {
	if handle == "" {
		if c.Actor.UserID == 0 {
			return 0, operation.Invalidf("owner is empty: name the person who owns the Room")
		}
		return c.Actor.UserID, nil
	}
	if handle != c.Actor.Handle && !c.Admin {
		return 0, operation.Forbiddenf("only administrators of the Cahut create Rooms for others")
	}
	return userID(ctx, c.Tx, handle)
}

func userID(ctx context.Context, tx *sql.Tx, handle string) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, "SELECT id FROM users WHERE handle = ?", handle).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, operation.NotFoundf("no person %q in this Cahut", handle)
	}
	return id, err
}

// ListRoomsInput is the input of list_rooms.
type ListRoomsInput struct {
	All bool `json:"all,omitempty" jsonschema:"every Room of the Cahut, for an administrator; your Rooms when false"`
}

// List is the output of list_rooms.
type List struct {
	Rooms []Room `json:"rooms"`
}

// ListRooms lists the Rooms of the person the call acts for, or every Room
// for an administrator.
var ListRooms = &operation.Op[ListRoomsInput, List]{
	Name:        "list_rooms",
	Title:       "List Rooms",
	Description: "List your Rooms in this Cahut, your personal Room first, with your role and how many members and Windows each has.",
	ReadOnly:    true,
	Run: func(ctx context.Context, c *operation.Call, in ListRoomsInput) (List, error) {
		if in.All && !c.Admin {
			return List{}, operation.Forbiddenf("only administrators of the Cahut list every Room")
		}
		where := "m.role IS NOT NULL"
		if in.All {
			where = "1 = 1"
		}
		rows, err := c.Tx.QueryContext(ctx, `
			SELECT r.id, r.name, r.title, r.description, r.kind, m.role, r.created_at,
				(SELECT count(*) FROM room_members WHERE room_id = r.id), `+windowCount+`, `+homeName+`
			FROM rooms r LEFT JOIN room_members m ON m.room_id = r.id AND m.user_id = ?1
			WHERE `+where+`
			ORDER BY r.kind = 'team', m.role IS NULL, r.name`, c.Actor.UserID)
		if err != nil {
			return List{}, err
		}
		defer rows.Close()
		list := List{Rooms: []Room{}}
		for rows.Next() {
			var r Room
			var id int64
			var role, home sql.NullString
			var created string
			if err := rows.Scan(&id, &r.Name, &r.Title, &r.Description, &r.Kind, &role, &created, &r.Members, &r.Windows, &home); err != nil {
				return List{}, err
			}
			if !c.Actor.Reaches(id) {
				continue
			}
			r.Role, r.Home = role.String, home.String
			if r.CreatedAt, err = store.ParseTime(created); err != nil {
				return List{}, err
			}
			list.Rooms = append(list.Rooms, r)
		}
		c.Log("", fmt.Sprintf("%d Rooms", len(list.Rooms)))
		return list, rows.Err()
	},
}

// GetInput is the input of get_room.
type GetInput struct {
	Room string `json:"room" jsonschema:"the Room's name, first part of its address"`
}

// Detail is the output of get_room.
type Detail struct {
	Room
	Files  int      `json:"files" jsonschema:"how many files the library of the Room holds"`
	People []Person `json:"people" jsonschema:"the people in the Room, owners first"`
}

// Person is a person in a Room.
type Person struct {
	Handle string `json:"handle"`
	Name   string `json:"name"`
	Role   string `json:"role" jsonschema:"owner or member of the Room"`
	// Kept is said to those who may take the person out of the Room. See
	// docs/adr/0053-windows-for-their-author-alone.md.
	Kept int `json:"kept,omitempty" jsonschema:"how many Windows of the Room they keep for themselves, which open to the Room if they leave it; given to them, to the owners of the Room and to the administrators"`
}

// GetRoom describes a Room and lists its members.
var GetRoom = &operation.Op[GetInput, Detail]{
	Name:        "get_room",
	Title:       "Describe a Room",
	Description: "Describe a Room of this Cahut: its title, its owners and members, and how many Windows it holds.",
	ReadOnly:    true,
	Run: func(ctx context.Context, c *operation.Call, in GetInput) (Detail, error) {
		c.Log(in.Room, "")
		a, err := Find(ctx, c, in.Room)
		if err != nil {
			return Detail{}, err
		}
		c.InRoom(a.ID)
		return detail(ctx, c, a)
	},
}

// detail describes the Room a.
func detail(ctx context.Context, c *operation.Call, a Access) (Detail, error) {
	d := Detail{Room: Room{Name: a.Name, Title: a.Title, Kind: a.Kind, Role: a.Role}, People: []Person{}}
	var created string
	var home sql.NullString
	err := c.Tx.QueryRowContext(ctx, `
		SELECT r.description, r.created_at, `+windowCount+`, `+homeName+`, (SELECT count(*) FROM library_files WHERE room_id = r.id)
		FROM rooms r WHERE r.id = ?2`, c.Actor.UserID, a.ID).Scan(&d.Description, &created, &d.Windows, &home, &d.Files)
	if err != nil {
		return Detail{}, err
	}
	d.Home = home.String
	if d.CreatedAt, err = store.ParseTime(created); err != nil {
		return Detail{}, err
	}
	rows, err := c.Tx.QueryContext(ctx, `
		SELECT u.handle, u.name, m.role,
			(SELECT count(*) FROM windows w WHERE w.room_id = m.room_id AND w.created_by = m.user_id AND w.access = 'author')
		FROM room_members m JOIN users u ON u.id = m.user_id
		WHERE m.room_id = ? ORDER BY m.role = 'member', u.handle`, a.ID)
	if err != nil {
		return Detail{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.Handle, &p.Name, &p.Role, &p.Kept); err != nil {
			return Detail{}, err
		}
		if a.Role != Owner && !c.Admin && p.Handle != c.Actor.Handle {
			p.Kept = 0
		}
		d.People = append(d.People, p)
	}
	d.Members = len(d.People)
	return d, rows.Err()
}

// UpdateRoomInput is the input of update_room.
type UpdateRoomInput struct {
	Room  string `json:"room" jsonschema:"the Room's name"`
	Title string `json:"title,omitempty" jsonschema:"the new title; the title stays when empty"`
	// A pointer, so that an empty description removes it and an absent one
	// keeps it.
	Description *string `json:"description,omitempty" jsonschema:"the new description, a sentence or two of plain text, 300 characters at most; empty to remove it, and it stays when absent"`
}

// UpdateRoom changes the title of a Room, its description, or both.
var UpdateRoom = &operation.Op[UpdateRoomInput, Detail]{
	Name:  "update_room",
	Title: "Retitle and describe a Room",
	Description: "Change the title of a Room of this Cahut, its description, or both. Its name, and so its address, stays. " +
		"Give the old title and description again to undo it.",
	Run: func(ctx context.Context, c *operation.Call, in UpdateRoomInput) (Detail, error) {
		c.Log(in.Room, "")
		if strings.TrimSpace(in.Title) == "" && in.Description == nil {
			return Detail{}, operation.Invalidf("give a new title, a new description, or both")
		}
		a, err := Require(ctx, c, in.Room, Owner)
		if err != nil {
			return Detail{}, err
		}
		c.InRoom(a.ID)
		var changes []string
		if strings.TrimSpace(in.Title) != "" {
			if a.Title, err = CheckTitle(in.Title); err != nil {
				return Detail{}, err
			}
			if _, err := c.Tx.ExecContext(ctx, "UPDATE rooms SET title = ? WHERE id = ?", a.Title, a.ID); err != nil {
				return Detail{}, err
			}
			changes = append(changes, fmt.Sprintf("title %q", a.Title))
		}
		if in.Description != nil {
			description, err := CheckDescription(*in.Description)
			if err != nil {
				return Detail{}, err
			}
			if _, err := c.Tx.ExecContext(ctx, "UPDATE rooms SET description = ? WHERE id = ?", description, a.ID); err != nil {
				return Detail{}, err
			}
			changes = append(changes, fmt.Sprintf("description %q", description))
		}
		c.Log(a.Name, strings.Join(changes, "; "))
		return detail(ctx, c, a)
	},
}

// SetHomeInput is the input of set_room_home.
type SetHomeInput struct {
	Room   string `json:"room" jsonschema:"the Room's name"`
	Window string `json:"window,omitempty" jsonschema:"name of a Window of the Room, shown at the Room's address; empty to go back to the page that lists the Room's Windows"`
}

// SetHome chooses the Window that a Room shows at its address, in place of
// the page that lists its Windows, or goes back to that page. Readers who
// may not open the Window still get the list of those they may open. See
// docs/adr/0032-the-page-of-a-room.md.
var SetHome = &operation.Op[SetHomeInput, Detail]{
	Name:  "set_room_home",
	Title: "Choose the home page of a Room",
	Description: "Show a Window of a Room of this Cahut at the Room's address, <domain>/<room>/, in place of the page that lists its Windows, " +
		"such as a landing page made for the Room. Readers who may not open that Window still get the list of the Windows they may open. " +
		"An empty window goes back to the list. The Window keeps its own address and its access.",
	Run: func(ctx context.Context, c *operation.Call, in SetHomeInput) (Detail, error) {
		c.Log(in.Room, cmp.Or(in.Window, "the list of its Windows"))
		a, err := Require(ctx, c, in.Room, Owner)
		if err != nil {
			return Detail{}, err
		}
		c.InRoom(a.ID)
		var home sql.NullInt64
		if in.Window != "" {
			var withdrawn bool
			var reason string
			err := c.Tx.QueryRowContext(ctx, `
				SELECT id, withdrawn_at IS NOT NULL, coalesce(withdrawn_reason, '') FROM windows
				WHERE room_id = ?2 AND name = ?3 AND trashed_at IS NULL AND `+seen,
				c.Actor.UserID, a.ID, in.Window).Scan(&home, &withdrawn, &reason)
			if errors.Is(err, sql.ErrNoRows) {
				return Detail{}, operation.NotFoundf("no Window %q in the Room %s, out of the trash: list_windows gives the names of its Windows", in.Window, a.Name)
			}
			if err != nil {
				return Detail{}, err
			}
			if withdrawn {
				return Detail{}, WindowWithdrawn(WithdrawnWindow{Room: a.Name, Window: in.Window, Reason: reason})
			}
		}
		if _, err := c.Tx.ExecContext(ctx, "UPDATE rooms SET home_window_id = ? WHERE id = ?", home, a.ID); err != nil {
			return Detail{}, err
		}
		return detail(ctx, c, a)
	},
}

// MemberInput names a person in a Room, with a role.
type MemberInput struct {
	Room string `json:"room" jsonschema:"the Room's name"`
	User string `json:"user" jsonschema:"handle of the person"`
	Role string `json:"role,omitempty" jsonschema:"owner or member; member when empty"`
}

// AddMember adds a person to a team Room.
var AddMember = &operation.Op[MemberInput, Detail]{
	Name:         "add_room_member",
	Title:        "Add a member to a Room",
	Description:  "Add a person to a team Room, as a member or an owner. They can then open and publish its Windows.",
	KnockFirst:   true,
	InIndividual: operation.Nobody,
	Run: func(ctx context.Context, c *operation.Call, in MemberInput) (Detail, error) {
		role := in.Role
		if role == "" {
			role = Member
		}
		a, id, err := member(ctx, c, in.Room, in.User, role)
		if err != nil {
			return Detail{}, err
		}
		var already bool
		err = c.Tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM room_members WHERE room_id = ? AND user_id = ?)", a.ID, id).Scan(&already)
		if err != nil {
			return Detail{}, err
		}
		if already {
			return Detail{}, operation.Invalidf("%s is already in the Room %s", in.User, a.Name)
		}
		if _, err := c.Tx.ExecContext(ctx, "INSERT INTO room_members (room_id, user_id, role) VALUES (?, ?, ?)", a.ID, id, role); err != nil {
			return Detail{}, err
		}
		if err := notifyAdded(ctx, c, a, id, role); err != nil {
			return Detail{}, err
		}
		return detail(ctx, c, a)
	},
}

// SetMemberRole makes a person of a team Room an owner or a member.
var SetMemberRole = &operation.Op[MemberInput, Detail]{
	Name:         "set_room_member_role",
	Title:        "Change a role in a Room",
	Description:  "Make a person of a team Room an owner or a member of it. A Room keeps at least one owner.",
	KnockFirst:   true,
	InIndividual: operation.Nobody,
	Run: func(ctx context.Context, c *operation.Call, in MemberInput) (Detail, error) {
		a, id, err := member(ctx, c, in.Room, in.User, in.Role)
		if err != nil {
			return Detail{}, err
		}
		current, err := roleOf(ctx, c.Tx, a, id, in.User)
		if err != nil {
			return Detail{}, err
		}
		if current == Owner && in.Role != Owner {
			if err := keepAnOwner(ctx, c.Tx, a); err != nil {
				return Detail{}, err
			}
		}
		if _, err := c.Tx.ExecContext(ctx, "UPDATE room_members SET role = ? WHERE room_id = ? AND user_id = ?", in.Role, a.ID, id); err != nil {
			return Detail{}, err
		}
		return detail(ctx, c, a)
	},
}

// RemoveMemberInput is the input of remove_room_member.
type RemoveMemberInput struct {
	Room string `json:"room" jsonschema:"the Room's name"`
	User string `json:"user" jsonschema:"handle of the person; yourself to leave the Room"`
}

// RemoveMember removes a person from a team Room. Anyone can leave a Room.
var RemoveMember = &operation.Op[RemoveMemberInput, Detail]{
	Name:  "remove_room_member",
	Title: "Remove a member from a Room",
	Description: "Remove a person from a team Room, or leave it yourself. They no longer open or publish its Windows. " +
		"A Room keeps at least one owner.",
	KnockFirst:   true,
	InIndividual: operation.Nobody,
	Run: func(ctx context.Context, c *operation.Call, in RemoveMemberInput) (Detail, error) {
		c.Log(in.Room, in.User)
		need := Owner
		if in.User != "" && in.User == c.Actor.Handle {
			need = Member // leaving
		}
		a, err := Require(ctx, c, in.Room, need)
		if err != nil {
			return Detail{}, err
		}
		c.InRoom(a.ID)
		if a.Kind == Personal {
			return Detail{}, operation.Invalidf("%s is a personal Room: it keeps its person", a.Name)
		}
		id, err := userID(ctx, c.Tx, in.User)
		if err != nil {
			return Detail{}, err
		}
		current, err := roleOf(ctx, c.Tx, a, id, in.User)
		if err != nil {
			return Detail{}, err
		}
		if current == Owner {
			if err := keepAnOwner(ctx, c.Tx, a); err != nil {
				return Detail{}, err
			}
		}
		if _, err := c.Tx.ExecContext(ctx, "DELETE FROM room_members WHERE room_id = ? AND user_id = ?", a.ID, id); err != nil {
			return Detail{}, err
		}
		// What is published in a team Room belongs to the Room: the Windows
		// that the person kept for themself open to it again. See
		// docs/adr/0053-windows-for-their-author-alone.md.
		res, err := c.Tx.ExecContext(ctx, "UPDATE windows SET access = 'room' WHERE room_id = ? AND created_by = ? AND access = 'author'", a.ID, id)
		if err != nil {
			return Detail{}, err
		}
		if n, err := res.RowsAffected(); err != nil {
			return Detail{}, err
		} else if n > 0 {
			c.Log(in.Room, fmt.Sprintf("%s; %d of their Windows for themself open to the Room", in.User, n))
		}
		if id == c.Actor.UserID && !c.Admin {
			a.Role = ""
			return Detail{Room: Room{Name: a.Name, Title: a.Title, Kind: a.Kind}, People: []Person{}}, nil
		}
		return detail(ctx, c, a)
	},
}

// member checks a change to the people of the team Room called room by its
// owners or the administrators: the role, then the Room. It returns the Room
// and the id of the person with handle user.
func member(ctx context.Context, c *operation.Call, room, user, role string) (Access, int64, error) {
	c.Log(room, user+" "+role)
	if role != Owner && role != Member {
		return Access{}, 0, operation.Invalidf("role %q: use owner or member", role)
	}
	a, err := Require(ctx, c, room, Owner)
	if err != nil {
		return Access{}, 0, err
	}
	c.InRoom(a.ID)
	if a.Kind == Personal {
		return Access{}, 0, operation.Invalidf("%s is a personal Room: it has its person only; create a team Room to work with others", a.Name)
	}
	id, err := userID(ctx, c.Tx, user)
	return a, id, err
}

// roleOf returns the role of the person id in the Room a.
func roleOf(ctx context.Context, tx *sql.Tx, a Access, id int64, handle string) (string, error) {
	var role string
	err := tx.QueryRowContext(ctx, "SELECT role FROM room_members WHERE room_id = ? AND user_id = ?", a.ID, id).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", operation.NotFoundf("%s is not in the Room %s", handle, a.Name)
	}
	return role, err
}

// lastOwner refuses to leave a Room without an owner.
var lastOwner = operation.NewRefusalOf[NoOwner]("room_needs_an_owner", operation.ErrInvalid,
	"the Room {room} needs an owner: make another person one first")

// NoOwner fills the refusal of a Room that would have no owner left.
type NoOwner struct {
	Room string `json:"room" jsonschema:"the name of the Room"`
}

// keepAnOwner returns an error wrapping operation.ErrInvalid when the Room a
// has a single owner.
func keepAnOwner(ctx context.Context, tx *sql.Tx, a Access) error {
	var owners int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM room_members WHERE room_id = ? AND role = 'owner'", a.ID).Scan(&owners); err != nil {
		return err
	}
	if owners < 2 {
		return lastOwner(NoOwner{Room: a.Name})
	}
	return nil
}

// notifyAdded tells the person userID, unless they turned such notices
// off, that they are now in the Room a, with role, and who added them.
func notifyAdded(ctx context.Context, c *operation.Call, a Access, userID int64, role string) error {
	o := mail.OutboxOf(c)
	if o == nil {
		return nil
	}
	by := "An administrator of the server"
	if c.Actor.UserID != 0 {
		if err := c.Tx.QueryRowContext(ctx, "SELECT name FROM users WHERE id = ?", c.Actor.UserID).Scan(&by); err != nil {
			return err
		}
	}
	return o.Notify(ctx, c, userID, mail.Optional, func(p mail.Person, _, where string) mail.Letter {
		return mail.Letter{
			Subject: "You were added to " + a.Title,
			Lines:   []string{"Hello " + p.Name + ",", by + " added you to the Room " + a.Title + " on " + where + ", as " + role + "."},
			Action:  &mail.Action{Label: "Open " + a.Title, URL: o.Base + a.Name + "/"},
			After:   []string{"You can turn off these notices on the page of your account, in the console."},
		}
	})
}
