package library

import (
	"io"
	"net/http"

	"github.com/rim-buei/kinframe/internal/storage"
)

func previewScope(al album) string {
	return "share:" + al.Space + ":" + al.SK + ":" + al.Cover + ":" + al.CoverToken + ":"
}

func (a *app) serveThumb(w http.ResponseWriter, r *http.Request, space, cover string) error {
	body, err := a.objects.Get(r.Context(), storage.ThumbKey(space, cover))
	if err != nil {
		return err
	}
	defer body.Close()
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("X-Robots-Tag", "noindex, noarchive")
	_, err = io.Copy(w, body)
	return err
}
