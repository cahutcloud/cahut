package library

import "cahut.cloud/internal/operation"

// The refusals that people meet when they send files. See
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
