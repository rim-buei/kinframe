package library

import (
	"cmp"
	"net/url"
	"slices"
	"strings"
	"time"
)

type mediaFilter struct {
	Kind, Camera, Start, End string
}

func parseMediaFilter(q url.Values) (mediaFilter, error) {
	f := mediaFilter{Kind: q.Get("kind"), Camera: q.Get("camera"), Start: q.Get("start"), End: q.Get("end")}
	if f.Kind != "" && f.Kind != "photo" && f.Kind != "video" {
		return mediaFilter{}, invalid
	}
	if f.Camera != "" && f.Camera != "unknown" {
		name, ok := strings.CutPrefix(f.Camera, "model:")
		if !ok || len(name) > 512 || strings.TrimSpace(name) == "" {
			return mediaFilter{}, invalid
		}
		f.Camera = cameraKey(strings.Join(strings.Fields(name), " "))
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
	if f.Camera != "" && (m.State != stateReady || cameraKey(m.cameraName()) != f.Camera) {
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

type cameraOption struct {
	Value, Name string
	Count       int64
}

func (m mediaItem) cameraName() string {
	if m.Details == nil {
		return ""
	}
	return strings.Join(strings.Fields(m.Details.Camera), " ")
}

// Prefix model names so a literal "Unknown" tag stays distinct from missing metadata.
func cameraKey(name string) string {
	if name == "" {
		return "unknown"
	}
	return "model:" + strings.ToLower(name)
}

type cameraCounts map[string]cameraOption

func (counts cameraCounts) add(m mediaItem) {
	name := m.cameraName()
	key := cameraKey(name)
	option := counts[key]
	if option.Count == 0 {
		option.Value, option.Name = key, name
	}
	option.Count++
	counts[key] = option
}

func (counts cameraCounts) options(selected string) []cameraOption {
	if len(counts) < 2 && selected == "" {
		return nil
	}
	options := make([]cameraOption, 0, len(counts))
	for _, option := range counts {
		options = append(options, option)
	}
	// Keep a filter removable after the last matching item is moved or trashed.
	if _, ok := counts[selected]; selected != "" && !ok {
		var name string
		if selected != "unknown" {
			name = strings.TrimPrefix(selected, "model:")
		}
		options = append(options, cameraOption{Value: selected, Name: name})
	}
	slices.SortFunc(options, func(a, b cameraOption) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Value, b.Value))
	})
	return options
}

// Keep filters out of media, share and settings URLs.
func (ui screen) GalleryPath() string {
	q := url.Values{}
	if ui.FromLinks && ui.Selection == "" {
		q.Set("from", "links")
	}
	if !ui.Filter.Active() && len(q) == 0 {
		return ui.Path
	}
	for k, v := range map[string]string{"kind": ui.Filter.Kind, "camera": ui.Filter.Camera, "start": ui.Filter.Start, "end": ui.Filter.End} {
		if v != "" {
			q.Set(k, v)
		}
	}
	return ui.Path + "&" + q.Encode()
}
