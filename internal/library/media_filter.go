package library

import (
	"net/url"
	"time"
)

type mediaFilter struct {
	Kind, Start, End string
}

func parseMediaFilter(q url.Values) (mediaFilter, error) {
	f := mediaFilter{Kind: q.Get("kind"), Start: q.Get("start"), End: q.Get("end")}
	if f.Kind != "" && f.Kind != "photo" && f.Kind != "video" {
		return mediaFilter{}, invalid
	}
	for _, date := range []string{f.Start, f.End} {
		if date == "" {
			continue
		}
		if day, err := time.Parse(time.DateOnly, date); err != nil || day.Year() == 0 {
			return mediaFilter{}, invalid
		}
	}
	if f.End != "" && f.Start > f.End {
		return mediaFilter{}, invalid
	}
	return f, nil
}

func (f mediaFilter) Active() bool { return f != (mediaFilter{}) }

func (f mediaFilter) matches(m mediaItem) bool {
	if f.Kind != "" && (f.Kind == "video") != (m.Kind == "video") {
		return false
	}
	if f.Start == "" && f.End == "" {
		return true
	}
	// Use the same local camera day (or UTC upload day) as the timeline.
	t := m.captureClock()
	day := t.Format(time.DateOnly)
	return !t.IsZero() && day >= f.Start && (f.End == "" || day <= f.End)
}

// Keep filters out of media, share and settings URLs.
func (ui screen) GalleryPath() string {
	if !ui.Filter.Active() {
		return ui.Path
	}
	q := url.Values{}
	for k, v := range map[string]string{"kind": ui.Filter.Kind, "start": ui.Filter.Start, "end": ui.Filter.End} {
		if v != "" {
			q.Set(k, v)
		}
	}
	return ui.Path + "&" + q.Encode()
}
