package library

const (
	roleOwner         = "owner"
	roleAdmin         = "admin"
	roleEditor        = "editor"
	roleViewer        = "viewer"
	stateHot          = "hot"
	stateGlacier      = "glacier"
	stateArchiving    = "archiving"
	stateRestoring    = "restoring"
	stateAlbumTrash   = "album-trash"
	stateDeleting     = "deleting"
	stateDeleted      = "deleted"
	stateDeleteFailed = "delete-failed"
	stateTrash        = "trash"
	statePurging      = "purging"
	statePurgeFailed  = "purge-failed"
	stateUploading    = "uploading"
	stateInterrupted  = "interrupted"
	stateReady        = "ready"
	stateDuplicate    = "duplicate"
	stateFailed       = "failed"
	stateAvailable    = "available"
	stateExport       = "export"
	stateOpen         = "open"
	stateUsed         = "used"
	workPending       = "pending"
)

func (m membership) canManage() bool { return m.Role == roleOwner || m.Role == roleAdmin }
func (m membership) canEdit() bool   { return m.canManage() || m.Role == roleEditor }
func (m membership) canInvite(role string) bool {
	switch role {
	case roleAdmin:
		return m.Role == roleOwner
	case roleEditor, roleViewer:
		return m.canManage()
	default:
		return false
	}
}
