package library

import "github.com/rim-buei/kinframe/internal/storage"

type archiveOption struct {
	Class, Name, Access, Minimum string
}

var archiveOptions = []archiveOption{
	{storage.ClassInstant, "Glacier Instant Retrieval", "Immediate access. Playing videos and downloading originals incur retrieval charges.", "90 days minimum"},
	{storage.ClassGlacier, "Glacier Flexible Retrieval", "Restore typically takes 3–5 hours.", "90 days minimum"},
	{storage.ClassDeepArchive, "Glacier Deep Archive", "Restore typically finishes within 12 hours.", "180 days minimum"},
}

func (screen) ArchiveOptions() []archiveOption { return archiveOptions }

// Albums and queued jobs created before class selection used Flexible Retrieval.
func archiveOptionFor(class string) archiveOption {
	if class == "" {
		class = storage.ClassGlacier
	}
	for _, option := range archiveOptions {
		if option.Class == class {
			return option
		}
	}
	return archiveOption{}
}

func (al album) ArchiveOption() archiveOption { return archiveOptionFor(al.ArchiveClass) }

// Access to originals never grants edit access to an archived album.
func (al album) OriginalsAvailable() bool {
	return al.State == stateHot || (al.State == stateGlacier && al.ArchiveClass == storage.ClassInstant)
}
