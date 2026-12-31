package library

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/rim-buei/kinframe/internal/storage"
)

const autoArchiveKey = "auto-archive"
const daySeconds = 86400

var archivePeriods = []int{30, 60, 90, 180, 365, 730}

type archivePolicy struct {
	Mode  string // empty inherits the space default, "off" opts out, "custom" sets a rule
	Days  int
	Class string
	Since int64
}

func (p archivePolicy) Enabled() bool         { return p.Mode == "custom" }
func (p archivePolicy) Option() archiveOption { return archiveOptionFor(p.Class) }
func (p archivePolicy) DaysValue() int {
	if p.Enabled() {
		return p.Days
	}
	return 180
}
func (p archivePolicy) ClassValue() string {
	if p.Enabled() {
		return p.Class
	}
	return storage.ClassInstant
}
func (screen) ArchivePeriods() []int { return archivePeriods }

func (al album) effectivePolicy(space archivePolicy) archivePolicy {
	if al.Auto.Mode != "" {
		return al.Auto
	}
	space.Since = max(space.Since, al.Auto.Since)
	return space
}

func (al album) archiveDue(space archivePolicy) int64 {
	p := al.effectivePolicy(space)
	if !p.Enabled() || al.State != stateHot || al.Work != "" || p.Since <= 0 || p.Days <= 0 || p.Class == "" || p.Option().Class == "" {
		return 0
	}
	return max(p.Since, al.LastMediaChangeAt) + int64(p.Days)*daySeconds
}

// One sparse DueWork entry per configured space. Its revision guards both
// policy edits and the cursor of the current pass over the space's albums.
type archiveSchedule struct {
	metadata
	Policy  archivePolicy
	Work    string `dynamodbav:",omitempty"`
	Due     int64  `dynamodbav:",omitempty"`
	After   string
	NextDue int64
	// A large album can span multiple worker invocations.
	Checking, MediaAfter string
	AlbumRev             int64
	Found                bool
}

func (a *app) archiveSchedule(ctx context.Context, sp string) (archiveSchedule, error) {
	s, err := get[archiveSchedule](ctx, a, sp, autoArchiveKey)
	if errors.Is(err, missing) {
		return archiveSchedule{metadata: metadata{PK: sp, SK: autoArchiveKey}}, nil
	}
	return s, err
}

func parsePolicy(r *http.Request, albumLevel bool) (archivePolicy, error) {
	var p archivePolicy
	switch r.PostFormValue("mode") {
	case "inherit":
		if !albumLevel {
			return p, invalid
		}
	case "off":
		p.Mode = "off"
	case "custom":
		p.Mode = "custom"
		p.Class = r.PostFormValue("class")
		if p.Class == "" || archiveOptionFor(p.Class).Class == "" {
			return p, invalid
		}
		for _, days := range archivePeriods {
			if strconv.Itoa(days) == r.PostFormValue("days") {
				p.Days = days
			}
		}
		if p.Days == 0 {
			return p, invalid
		}
	default:
		return p, invalid
	}
	return p, nil
}

func (a *app) saveArchivePolicy(w http.ResponseWriter, r *http.Request, ui screen) error {
	albumLevel := ui.Album.SK != ""
	if albumLevel {
		if !ui.Manage {
			return denied
		}
		if ui.Album.State != stateHot && ui.Album.State != stateGlacier {
			return invalid
		}
	} else if ui.Space.Role != roleOwner {
		return denied
	}
	p, err := parsePolicy(r, albumLevel)
	if err != nil {
		return err
	}
	s, err := a.archiveSchedule(r.Context(), ui.Space.SK)
	if err != nil {
		return err
	}
	previous := s.Policy
	if albumLevel {
		previous = ui.Album.Auto
	}
	p.Since = previous.Since
	if p == previous {
		return a.ruleSaved(w, r, ui, s.Policy)
	}
	// A new or changed rule never counts time before it was selected.
	p.Since = now()
	s = archiveSchedule{metadata: s.metadata, Policy: s.Policy, Work: workPending, Due: p.Since}
	writes := []item{checkRevision(ui.Space), &s}
	if albumLevel {
		ui.Album.Auto = p
		writes = append(writes, ui.Album)
	} else {
		s.Policy = p
	}
	if err = a.save(r.Context(), writes...); err != nil {
		return err
	}
	a.notify(r.Context(), s)
	return a.ruleSaved(w, r, ui, s.Policy)
}

// Only the rule changes. Reuse the page template without loading the gallery.
func (a *app) ruleSaved(w http.ResponseWriter, r *http.Request, ui screen, space archivePolicy) error {
	if r.PostFormValue("inline") != "1" {
		return a.redirect(w, r, ui.GalleryReturn())
	}
	ui.Policy, ui.SpacePolicy = space, space
	if ui.Album.SK != "" {
		ui.Policy = ui.Album.Auto
		if due := ui.Album.archiveDue(space); due != 0 {
			ui.ArchiveDate = time.Unix(due, 0).UTC()
		}
	}
	ui.RuleOnly = true
	return a.localizedPage(w, r, ui)
}

func (a *app) loadArchivePolicy(r *http.Request, ui *screen) error {
	s, err := a.archiveSchedule(r.Context(), ui.Space.SK)
	if err != nil {
		return err
	}
	ui.SpacePolicy = s.Policy
	ui.Policy = s.Policy
	if ui.Album.SK != "" {
		ui.Policy = ui.Album.Auto
		if due := ui.Album.archiveDue(s.Policy); due != 0 && !ui.Busy {
			ready := func(m mediaItem) bool { return m.State == stateReady }
			if slices.ContainsFunc(ui.Media, ready) {
				ui.ArchiveDate = time.Unix(due, 0).UTC()
			} else if ui.Next != "" || r.URL.Query().Has("after") {
				rows, _, err := a.mediaPage(r.Context(), ui.Album.SK, "", 1, ready)
				if err != nil {
					return err
				}
				if len(rows) > 0 {
					ui.ArchiveDate = time.Unix(due, 0).UTC()
				}
			}
		}
	}
	return nil
}

func (s *archiveSchedule) wakeAt(at int64) {
	if s.NextDue == 0 || at < s.NextDue {
		s.NextDue = at
	}
}

// Limit work even for spaces with many albums or large, sparse galleries.
// Check every page for pending uploads before locking the album.
func (a *app) autoArchivePage(ctx context.Context, sp string) (bool, error) {
	s, err := a.archiveSchedule(ctx, sp)
	at := now()
	if err != nil || s.Work != workPending || s.Due > at {
		return false, err
	}
	rows, next, err := list[album](ctx, a, sp, "A-", s.After)
	if err != nil {
		return false, err
	}
	if s.Policy.Enabled() {
		s.wakeAt(at + daySeconds)
	}
	var start []album
	more := next != ""
	budget := 8
albums:
	for _, al := range rows {
		if al.Auto.Enabled() && al.State != stateDeleted {
			s.wakeAt(at + daySeconds)
		}
		due := al.archiveDue(s.Policy)
		if due > at {
			s.wakeAt(due)
		}
		if due != 0 && due <= at {
			if s.Checking != al.SK || s.AlbumRev != al.Rev {
				s.Checking, s.AlbumRev, s.MediaAfter, s.Found = al.SK, al.Rev, "", false
			}
			for budget > 0 {
				media, cursor, e := list[mediaItem](ctx, a, al.SK, "M-", s.MediaAfter)
				if e != nil {
					return false, e
				}
				budget--
				if slices.ContainsFunc(media, func(m mediaItem) bool { return m.State == stateUploading }) {
					s.wakeAt(at + 3600)
					break
				}
				s.Found = s.Found || slices.ContainsFunc(media, func(m mediaItem) bool { return m.State == stateReady })
				s.MediaAfter = cursor
				if cursor != "" {
					if budget == 0 {
						more = true
						break albums
					}
					continue
				}
				if s.Found {
					al.ArchiveClass = al.effectivePolicy(s.Policy).Class
					al.State = stateArchiving
					al.schedule(0)
					start = append(start, al)
				}
				break
			}
		}
		s.After = al.SK
		s.Checking, s.MediaAfter, s.AlbumRev, s.Found = "", "", 0, false
		if budget == 0 {
			more = true
			break
		}
	}
	if !more {
		s.After = ""
		s.Due, s.NextDue = s.NextDue, 0
		if s.Due == 0 {
			s.Work = ""
		}
	}
	// A concurrent rule change, upload request or manual transition invalidates
	// this entire page. DueWork retries from the previous committed checkpoint.
	writes := []item{s}
	for _, al := range start {
		writes = append(writes, al)
	}
	if err = a.save(ctx, writes...); err != nil {
		if writeConflict(err) {
			return false, nil
		}
		return false, err
	}
	// Newly eligible albums are due for independent dispatch by the sweep.
	return more, nil
}
