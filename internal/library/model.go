// Package library implements the kinframe HTTP API and asynchronous workflows.
package library

import "github.com/rim-buei/kinframe/internal/media"

// Embedded fields keep DynamoDB attribute names flat across all item types.
type metadata struct {
	PK, SK  string
	Rev     int64
	Expires int64 `dynamodbav:",omitempty"`
	remove  bool
}

func (m metadata) meta() metadata { return m }

type item interface{ meta() metadata }

type administrator struct {
	metadata
	User string
}

type session struct {
	metadata
	User, Name string
}

type spaceProfile struct {
	metadata
	Name string
}

type membership struct {
	metadata
	Space, User, Name, Role string
}

type invitation struct {
	metadata
	Space, Name, Role, State, Issuer string
}

type spaceUsage struct {
	metadata
	Size, PreviewBytes int64
	Photos, Videos     int64
}

type task struct {
	metadata
	Space, State string
	Work         string `dynamodbav:",omitempty"`
	Due          int64  `dynamodbav:",omitempty"`
	Attempts     int
}

func (t *task) job() *task { return t }

type album struct {
	Pinned            bool          `dynamodbav:",omitempty"`
	CaptureDates      *captureDates `dynamodbav:",omitempty"`
	Auto              archivePolicy `dynamodbav:",omitempty"`
	LastMediaChangeAt int64         `dynamodbav:",omitempty"`
	FailedTransition  string        `dynamodbav:",omitempty"`
	ArchiveClass      string        `dynamodbav:",omitempty"`
	UpdatedAt         int64         `dynamodbav:",omitempty"`
	task
	Name, Album, Previous, Cursor string
	Cover                         string `dynamodbav:",omitempty"`
	CoverToken                    string `dynamodbav:",omitempty"`
	Waiting                       bool
}

type mediaItem struct {
	CopyFrom   *copySource `dynamodbav:",omitempty"`
	copyChecks []item
	claim      importClaim
	Duplicate  bool           `dynamodbav:",omitempty"`
	Details    *media.Details `dynamodbav:",omitempty"`
	task
	TrashRev, PurgeBatch                            int64 `dynamodbav:",omitempty"`
	Album, User, Name, Kind, MIME, Captured, SHA256 string
	CapturedOverride                                string `dynamodbav:",omitempty"`
	Size, PreviewBytes                              int64
	Accounted                                       bool
	FailedImport                                    bool `dynamodbav:",omitempty"`
}

type sharingLink struct {
	metadata
	CreatedAt  int64 `dynamodbav:",omitempty"`
	Items      []string
	Code       string `dynamodbav:",omitempty"`
	Cover      string `dynamodbav:",omitempty"`
	CoverToken string `dynamodbav:",omitempty"`
}

type exportJob struct {
	task
	User  string
	Items []string `dynamodbav:",omitempty"`
}

func (r *album) finish(state string) {
	r.FailedTransition = ""
	if state == stateFailed && (r.State == stateArchiving || r.State == stateRestoring) {
		r.FailedTransition = r.State
	}
	r.Waiting = false
	r.Cursor = ""
	r.task.finish(state)
}

func (r *task) schedule(delay int64) {
	r.Work = workPending
	r.Due = now() + delay
}

func (r *task) finish(state string) {
	r.State = state
	r.Work = ""
	r.Due = 0
	r.Attempts = 0
}

func (u spaceUsage) Total() int64 { return u.Size + u.PreviewBytes }

// Include trash and archived originals until the worker completes the purge.
func (u *spaceUsage) add(m mediaItem) {
	if !m.Accounted {
		return
	}
	u.Size += m.Size
	u.PreviewBytes += m.PreviewBytes
	if m.Kind == "video" {
		u.Videos++
	} else {
		u.Photos++
	}
}
