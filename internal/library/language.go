package library

import (
	"errors"
	"html/template"
	"net/http"
	"strconv"
	"strings"
)

type preferences struct {
	metadata
	Language string
	Theme    string `dynamodbav:",omitempty"`
}

var page = localizedTemplate("en")
var japanesePage = localizedTemplate("ja")

func localizedTemplate(lang string) *template.Template {
	translate := func(s string) string {
		if lang == "ja" {
			if v, ok := japanese[s]; ok {
				return v
			}
		}
		return s
	}
	return template.Must(template.New("library").Funcs(template.FuncMap{
		"copyBatch":      func() int { return copyBatch },
		"selectionLimit": func() int { return selectionLimit },
		"exportLimit":    func() int { return exportLimit },
		"formatInt":      func(n int) string { return formatCount(int64(n)) },
		"hidden":         album.hidden, "formatSize": formatSize, "formatCount": formatCount, "t": translate, "lang": func() string { return lang },
	}).Parse(markup))
}

func formatCount(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// Preserve the browser's ordering when quality weights are equal.
func browserLanguage(header string) string {
	best, weight := "en", 0.0
	for _, entry := range strings.Split(header, ",") {
		tag, param, hasWeight := strings.Cut(entry, ";")
		base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(tag)), "-")
		if base != "ja" && base != "en" {
			continue
		}
		q := 1.0
		if hasWeight {
			key, value, _ := strings.Cut(strings.TrimSpace(param), "=")
			n, err := strconv.ParseFloat(value, 64)
			if key != "q" || err != nil || n > 1 {
				continue
			}
			q = n
		}
		if q > weight {
			best, weight = base, q
		}
	}
	return best
}

func (a *app) preferences(r *http.Request, uid string) (preferences, error) {
	p, err := get[preferences](r.Context(), a, uid, "preferences")
	if errors.Is(err, missing) {
		return preferences{metadata: metadata{PK: uid, SK: "preferences"}, Language: "auto"}, nil
	}
	return p, err
}

// Only HTML responses need a preference read, not individual thumbnails.
func (a *app) resolveLanguage(r *http.Request, ui *screen) error {
	ui.Language = browserLanguage(r.Header.Get("Accept-Language"))
	if ui.User.User != "" {
		p, err := a.preferences(r, ui.User.User)
		if err != nil {
			return err
		}
		ui.Preference = p.Language
		if p.Theme == "dark" || p.Theme == "light" {
			ui.Theme = p.Theme
		}
		if p.Language == "ja" || p.Language == "en" {
			ui.Language = p.Language
		}
	}
	return nil
}

func (a *app) localizedPage(w http.ResponseWriter, r *http.Request, ui screen) error {
	if err := a.resolveLanguage(r, &ui); err != nil {
		return err
	}
	w.Header().Set("Content-Language", ui.Language)
	return a.renderPage(w, ui)
}

func (a *app) changePreferences(w http.ResponseWriter, r *http.Request, uid string) error {
	lang := r.PostFormValue("language")
	if lang != "auto" && lang != "ja" && lang != "en" {
		return invalid
	}
	theme := r.PostFormValue("theme")
	if theme != "" && theme != "auto" && theme != "dark" && theme != "light" {
		return invalid
	}
	p, err := a.preferences(r, uid)
	if err != nil {
		return err
	}
	p.Language = lang
	// Older language-only forms omit the theme.
	if theme != "" {
		p.Theme = theme
	}
	if err = a.save(r.Context(), p); err != nil {
		return err
	}
	return a.redirect(w, r, r.URL.RequestURI())
}

func (a *app) writeError(w http.ResponseWriter, r *http.Request, ui screen, code int) {
	// Avoid another database call if the request failed due to a service error.
	if code == http.StatusInternalServerError {
		ui.Language = browserLanguage(r.Header.Get("Accept-Language"))
	} else {
		_ = a.resolveLanguage(r, &ui)
	}
	message := http.StatusText(code)
	if code == http.StatusNotFound && strings.HasPrefix(r.URL.Path, "/s/") {
		message = "This link is invalid, expired or no longer available."
	}
	if code == http.StatusConflict {
		message = "This item changed. Refresh the page and try again."
	}
	if ui.Language == "ja" {
		if translated, ok := japanese[message]; ok {
			message = translated
		}
	}
	w.Header().Set("Content-Language", ui.Language)
	http.Error(w, message, code)
}
