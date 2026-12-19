package library

import (
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/rim-buei/kinframe/internal/storage"
)

var previewToken = regexp.MustCompile("^" + uuidPattern + "$")

func previewScope(al album, selection string) string {
	return "cover:" + al.Space + ":" + al.SK + ":" + al.Cover + ":" + al.CoverToken + ":" + selection + ":"
}

// Bind each preview to the thumbnail shown when sharing, even if the gallery changes.
func (a *app) previewAlbum(r *http.Request) (album, error) {
	q := r.URL.Query()
	token := q.Get("preview")
	if sharedAlbumPath(r) == "" || token == "" || len(token) > 512 {
		return album{}, missing
	}
	al, err := get[album](r.Context(), a, q.Get("space"), q.Get("album"))
	if err != nil {
		return album{}, err
	}
	if al.hidden() {
		return album{}, missing
	}
	// Previously issued UUID links remain valid until the cover changes.
	if al.Cover == "" || !previewToken.MatchString(token) || token != al.CoverToken {
		payload, e := a.seal.Open(token)
		item, ok := strings.CutPrefix(string(payload), previewScope(al, q.Get("set")))
		if e != nil || !ok || !strings.HasPrefix(item, "M-") {
			return album{}, missing
		}
		al.Cover = item
	}
	if q.Has("set") {
		if _, err := get[sharedSelection](r.Context(), a, al.SK, "L-"+q.Get("set")); err != nil {
			return album{}, err
		}
	}
	m, err := get[mediaItem](r.Context(), a, al.SK, al.Cover)
	if err != nil {
		return album{}, err
	}
	if m.State != stateReady {
		return album{}, missing
	}
	return al, nil
}

func (a *app) sharedCover(w http.ResponseWriter, r *http.Request) error {
	al, err := a.previewAlbum(r)
	if err != nil {
		return err
	}
	body, err := a.objects.Get(r.Context(), storage.ThumbKey(al.Space, al.Cover))
	if err != nil {
		return err
	}
	defer body.Close()
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("X-Robots-Tag", "noindex, noarchive")
	_, err = io.Copy(w, body)
	return err
}
