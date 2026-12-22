package library

import "cahut.cloud/internal/operation"

// The refusals that people meet when they send files. Those of who may not
// fill a library come from internal/room and internal/account. See
// docs/adr/0037-refusals-with-a-code-for-the-console.md.
var (
	errFileEmpty = operation.NewRefusal("file_empty", operation.ErrInvalid,
		"this file is empty: a library takes files that hold something")
	errFileTooLarge = operation.NewRefusal("file_too_large", operation.ErrInvalid,
		"this file is too large: a file of a library holds 500 MB at most")
	errLibraryFull = operation.NewRefusal("library_full", operation.ErrForbidden,
		"this library holds 2,000 files, the most it may, those on their way included: delete some before you add others")
	errUploadEnded = operation.NewRefusal("upload_ended", operation.ErrNotFound,
		"this upload is unknown, or it ended: start it again")
	errUploadIncomplete = operation.NewRefusalOf[UploadStands]("upload_incomplete", operation.ErrInvalid,
		"{received} of {size} bytes received: send the rest, then finish again")
	errUploadLarger = operation.NewRefusalOf[AnnouncedSize]("upload_larger_than_announced", operation.ErrInvalid,
		"the file is larger than the {size} bytes announced: cancel this upload, then start again with its size")
)

// UploadStands fills the refusal of an upload that ends before its last byte.
type UploadStands struct {
	Received int64 `json:"received" jsonschema:"what arrived, in bytes"`
	Size     int64 `json:"size" jsonschema:"what the upload announced, in bytes"`
}

// AnnouncedSize fills the refusal of a file that goes beyond what its upload
// announced.
type AnnouncedSize struct {
	Size int64 `json:"size" jsonschema:"what the upload announced, in bytes"`
}

// The refusals of an upload link, whose reader may be a stranger to the Room,
// without a session, or an AI that reads the answer of curl: they tell
// nothing of the person, the Room or the Cahut, nor why. The Logbook does.
var (
	errLinkEnded = operation.NewRefusal("upload_link_ended", operation.ErrNotFound,
		"this upload link is unknown, or it no longer works: ask for a new one, which list_files gives an AI with upload_link")
	errLinkFull = operation.NewRefusal("upload_link_full", operation.ErrForbidden,
		"this file goes beyond what an upload link takes, 200 files and 2 GB in all, those on their way included: "+
			"ask for a new one, which list_files gives an AI with upload_link")
	errLinkNoRoom = operation.NewRefusal("upload_link_no_room", operation.ErrForbidden,
		"there is no room left for this file where the link sends it: the members of the Room can make some, from the console of the Cahut")
)

// The refusals of a file that a call names, of what it became since it was
// listed, and of its new name.
var (
	errFileNotFound = operation.NewRefusalOf[NamedFile]("file_not_found", operation.ErrNotFound,
		"no file {file}: list_files gives the names of the files of a Room")
	errFileChanged = operation.NewRefusalOf[NamedFile]("file_changed", operation.ErrInvalid,
		"file {file} changed since the changed_at given: look at it again with list_files")
	// errContentLost refuses a content that is not whole on the disk, as a
	// power cut may leave it: see content.go.
	errContentLost = operation.NewRefusal("content_lost", operation.ErrNotFound,
		"the server does not hold what this file was any more: ask the user to replace it")
	errFileNameTaken = operation.NewRefusalOf[TakenName]("file_name_taken", operation.ErrInvalid,
		"name {name} is taken in the library of the Room {room}: choose another")
)

// NamedFile fills the refusals of a file that the library does not hold, or
// not as the call describes it.
type NamedFile struct {
	File operation.Quoted `json:"file" jsonschema:"the file, as the call named it"`
}

// TakenName fills the refusal of a name that another file of the Room has.
type TakenName struct {
	Name operation.Quoted `json:"name" jsonschema:"the name"`
	Room string           `json:"room" jsonschema:"the name of the Room"`
}
