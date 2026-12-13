package httpapi

import (
	"bytes"
	"embed"
	"html/template"
	"net/http"
)

// Only trusted, built-in templates are parsed as Go HTML templates.
//
//go:embed templates/*.html
var pageFiles embed.FS

var pages = template.Must(template.New("pages").Funcs(template.FuncMap{
	"itemNumber":   func(i int) int { return i + 1 },
	"archiveLabel": archiveStateLabel,
}).ParseFS(pageFiles, "templates/*.html"))

func (s *Server) renderPage(w http.ResponseWriter, name string, data any) {
	var buf bytes.Buffer
	if err := pages.ExecuteTemplate(&buf, name+".html", data); err != nil {
		s.logger.Error("render page", "page", name, "err", err)
		http.Error(w, "Could not display this page.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}
