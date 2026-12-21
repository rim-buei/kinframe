package library

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var staleDate = errors.New("media changed since selection")

func (ui screen) CanEditDates() bool {
	return ui.Edit && ui.Selection == "" && (ui.Album.State == stateHot || ui.Album.State == stateGlacier) && ui.Album.Work == ""
}

func (m mediaItem) DisplayCapture() string {
	if m.CapturedOverride != "" {
		return m.CapturedOverride
	}
	return m.Captured
}

// Use the camera clock, independent of the browser and server time zones.
func (m mediaItem) DateInput() string { return m.captureClock().Format(time.DateTime) }

func (a *app) editDate(w http.ResponseWriter, r *http.Request, ui screen) error {
	if !ui.CanEditDates() || r.URL.Query().Has("set") {
		return denied
	}
	ids, revs := r.PostForm["item"], r.PostForm["rev"]
	if len(ids) == 0 || len(ids) > 48 || len(ids) != len(revs) {
		return invalid
	}
	rows := make([]mediaItem, 0, len(ids))
	seen := map[string]bool{}
	for i, id := range ids {
		if !strings.HasPrefix(id, "M-") || seen[id] {
			return invalid
		}
		seen[id] = true
		m, err := get[mediaItem](r.Context(), a, ui.Album.SK, id)
		if err != nil {
			return err
		}
		if m.State != stateReady || strconv.FormatInt(m.Rev, 10) != revs[i] {
			return staleDate
		}
		rows = append(rows, m)
	}
	if err := adjustDates(rows, r.PostFormValue("mode"), r.PostFormValue("dateTime")); err != nil {
		return err
	}
	ui.Album.CaptureDates = nil
	writes := []item{checkRevision(ui.Space), ui.Album}
	for _, m := range rows {
		writes = append(writes, m)
	}
	if err := a.save(r.Context(), writes...); err != nil {
		return err
	}
	return a.redirect(w, r, ui.Path)
}

func adjustDates(rows []mediaItem, mode, value string) error {
	if mode == "reset" {
		for i := range rows {
			rows[i].CapturedOverride = ""
		}
		return nil
	}
	target, err := time.Parse(time.DateTime, value)
	if err != nil || target.Year() < 1 || target.Format(time.DateTime) != value || (mode != "set" && mode != "shift") {
		return invalid
	}
	// Compare wall times as UTC seconds, without converting camera offsets.
	// Unix seconds avoid time.Duration overflow on centuries-long shifts.
	clocks := make([]int64, len(rows))
	earliest := int64(1<<63 - 1)
	for i, m := range rows {
		t, _ := time.Parse(time.DateTime, m.DateInput())
		clocks[i] = t.Unix()
		earliest = min(earliest, clocks[i])
	}
	for i, m := range rows {
		t := target
		if mode == "shift" {
			t = time.Unix(target.Unix()+clocks[i]-earliest, 0).UTC()
		}
		if t.Year() > 9999 {
			return invalid
		}
		// Preserve the original zone (or lack of one) and never modify Captured.
		switch {
		case m.Captured == "":
			rows[i].CapturedOverride = t.Format(time.RFC3339)
		case len(m.Captured) > len(time.DateTime):
			rows[i].CapturedOverride = t.Format("2006-01-02T15:04:05") + m.Captured[len(time.DateTime):]
		default:
			rows[i].CapturedOverride = t.Format(time.DateTime)
		}
	}
	return nil
}
