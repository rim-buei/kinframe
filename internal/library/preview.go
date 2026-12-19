package library

import (
	"io"
	"net/http"
	"regexp"

	"github.com/rim-buei/kinframe/internal/storage"
)

var previewToken = regexp.MustCompile("^" + uuidPattern + "$")

// A shared link grants access to one explicitly approved thumbnail only.
// Never fall back to the automatic cover for anonymous requests.
func (a *app) previewAlbum(r *http.Request) (album, error) {
	q := r.URL.Query()
	token := q.Get("preview")
	if sharedAlbumPath(r) == "" || !previewToken.MatchString(token) {
		return album{}, missing
	}
	al, err := get[album](r.Context(), a, q.Get("space"), q.Get("album"))
	if err != nil {
		return album{}, err
	}
	if al.hidden() || al.Cover == "" || al.CoverToken != token {
		return album{}, missing
	}
	if q.Has("set") {
		if _, err := get[sharedSelection](r.Context(), a, al.SK, "L-"+q.Get("set")); err != nil {
			return album{}, err
		}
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
