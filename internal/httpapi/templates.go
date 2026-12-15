package httpapi

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"net/http"
	"time"
)

// Only trusted, built-in templates are parsed as Go HTML templates.
//
//go:embed templates/*.html
var pageFiles embed.FS

func parsePages(base string) *template.Template {
	return template.Must(template.New("pages").Funcs(template.FuncMap{
		"base": func() string { return base }, "bytes": prettyBytes,
		"localTime": func(t time.Time, zone *time.Location, format string) string {
			if zone != nil {
				t = t.In(zone)
			}
			return t.Format(format)
		},
		"fileSize": func(n int64) string {
			if n > 0 && n%(1<<20) == 0 {
				return fmt.Sprintf("%d MiB", n>>20)
			}
			return fmt.Sprintf("%d bytes", n)
		},
		"itemNumber":   func(i int) int { return i + 1 },
		"archiveLabel": archiveStateLabel,
	}).ParseFS(pageFiles, "templates/*.html"))
}

func (s *Server) renderPage(w http.ResponseWriter, name string, data any) {
	if values, ok := data.(map[string]any); ok {
		values["Zone"] = s.cfg.Location
	}
	var buf bytes.Buffer
	if err := s.pages.ExecuteTemplate(&buf, name+".html", data); err != nil {
		s.logger.Error("render page", "page", name, "err", err)
		http.Error(w, "Could not display this page.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}
