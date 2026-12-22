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
)

// The refusals of a file that a call names, and of its new name.
var (
	errFileNotFound = operation.NewRefusalOf[NamedFile]("file_not_found", operation.ErrNotFound,
		"no file {file}: list_files gives the names of the files of a Room")
	errFileNameTaken = operation.NewRefusalOf[TakenName]("file_name_taken", operation.ErrInvalid,
		"name {name} is taken in the library of the Room {room}: choose another")
)

// NamedFile fills the refusal of a file that the library does not hold.
type NamedFile struct {
	File operation.Quoted `json:"file" jsonschema:"the file, as the call named it"`
}

// TakenName fills the refusal of a name that another file of the Room has.
type TakenName struct {
	Name operation.Quoted `json:"name" jsonschema:"the name"`
	Room string           `json:"room" jsonschema:"the name of the Room"`
}
