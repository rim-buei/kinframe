package storage

import "errors"

// ErrObjectArchived means the original is in Glacier (or FS-simulated archive)
// and is not readable until restore completes.
var ErrObjectArchived = errors.New("object is archived")

// Class names used with TransitionStorageClass.
const (
	ClassStandard = "STANDARD"
	ClassGlacier  = "GLACIER" // S3 Glacier Flexible Retrieval
)
