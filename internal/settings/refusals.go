package settings

import "cahut.cloud/internal/operation"

// The refusals of the limits of the disk, which a person meets in the
// console when they send files past one. Their values hold what each caller
// may know, and the console says them in its language. See
// docs/adr/0037-refusals-with-a-code-for-the-console.md.
var (
	cahutDiskLimit = operation.NewRefusalOf[CahutDisk]("cahut_disk_limit", operation.ErrForbidden,
		"this Cahut keeps {used}, and {added} more would take it past its limit of {limit}, set by the administrators of its server: {remedy}, or {ask}")
	// In an individual Cahut, a member learns no count of the whole Cahut,
	// which would tell them how much the others hold.
	cahutDiskNoRoom = operation.NewRefusalOf[CahutNoRoom]("cahut_disk_no_room", operation.ErrForbidden,
		"this Cahut has no room for {added} more, under the limit that the administrators of its server set: {remedy}, or {ask}")
	personDiskLimit = operation.NewRefusalOf[PersonDisk]("person_disk_limit", operation.ErrForbidden,
		"{person} keep {used}, and {added} more would take them past the limit of each person in this Cahut, {limit}: {remedy}, or {ask}")
)

// CahutDisk fills the refusal of the limit of the disk of a Cahut.
type CahutDisk struct {
	Used   Size   `json:"used" jsonschema:"what the Cahut keeps, in bytes"`
	Added  Size   `json:"added" jsonschema:"what the call would add, in bytes"`
	Limit  Size   `json:"limit" jsonschema:"the limit, in bytes"`
	Remedy Remedy `json:"remedy" jsonschema:"what to delete to make room: files, or skills"`
	Ask    Raiser `json:"ask" jsonschema:"who raises the limit, or asks for it: self, server or cahut"`
}

// CahutNoRoom fills the same refusal for who may not know what the Cahut
// keeps.
type CahutNoRoom struct {
	Added  Size   `json:"added" jsonschema:"what the call would add, in bytes"`
	Remedy Remedy `json:"remedy" jsonschema:"what to delete to make room: files, or skills"`
	Ask    Raiser `json:"ask" jsonschema:"who raises the limit, or asks for it: self, server or cahut"`
}

// PersonDisk fills the refusal of the limit of the disk of each person, in
// an individual Cahut.
type PersonDisk struct {
	Person Keeper `json:"person" jsonschema:"the handle of the person whose limit it is, empty for the one who calls"`
	Used   Size   `json:"used" jsonschema:"what they keep, in bytes"`
	Added  Size   `json:"added" jsonschema:"what the call would add, in bytes"`
	Limit  Size   `json:"limit" jsonschema:"the limit of each person, in bytes"`
	Remedy Remedy `json:"remedy" jsonschema:"what to delete to make room: files, or skills"`
	Ask    Raiser `json:"ask" jsonschema:"who raises the limit, or asks for it: self, server or cahut"`
}

// Size is a number of bytes, which an English message says as Bytes does.
type Size int64

func (s Size) String() string { return Bytes(int64(s)) }

// Remedy is what a caller deletes to make room on the disk of a Cahut.
type Remedy string

// What makes room for a file or a Window, and for a skill.
const (
	remedyFiles  Remedy = "files"
	remedySkills Remedy = "skills"
)

func (r Remedy) String() string {
	const files = "files that no Window shows, or purge Windows from the trash, which still count"
	if r == remedySkills {
		return "delete a skill, or " + files
	}
	return "delete " + files
}

// Raiser is who gives a caller a higher limit: an administrator of the
// server raises it, an administrator of the Cahut asks them, and anyone else
// asks an administrator of the Cahut.
type Raiser string

const (
	raiserSelf   Raiser = "self"
	raiserServer Raiser = "server"
	raiserCahut  Raiser = "cahut"
)

func (r Raiser) String() string {
	switch r {
	case raiserSelf:
		return "raise the limit with set_cahut_settings"
	case raiserServer:
		return "ask the administrators of the server for a higher limit"
	}
	return "ask an administrator of the Cahut about a higher limit"
}

// Keeper is the handle of the person who keeps what a limit counts, or
// empty for the caller. An English message names what they keep.
type Keeper string

func (k Keeper) String() string {
	if k == "" {
		return "your Windows and your files"
	}
	return "the Windows and the files of " + string(k)
}
