package httpapi

import (
	"archive/zip"
	"bufio"
	"fmt"
	"io"
	"mime"
	"net/http"

	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/space"
	"github.com/rim-buei/kinframe/internal/validation"
)

// Validate the entire selection before starting the response. Only open one
// original at a time, in the same order as the user's selection form.
func (s *Server) handleAlbumDownload(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageAlbum(w, r, space.RoleViewer)
	if !ok {
		return
	}
	if access.Album.ArchiveState != media.ArchiveHot {
		s.pageError(w, r, media.ErrOriginalArchived)
		return
	}
	if err := r.ParseForm(); err != nil || len(r.PostForm["media"]) == 0 {
		s.pageError(w, r, validation.Error("select at least one item"))
		return
	}
	items, err := s.library.Media.ListMedia(r.Context(), access.Album.ID)
	if err != nil {
		s.pageError(w, r, err)
		return
	}
	available := make(map[string]bool, len(items))
	for i := range items {
		available[items[i].ID] = true
	}
	selected := r.PostForm["media"]
	for _, id := range selected {
		if !available[id] {
			s.pageError(w, r, media.ErrNotFound)
			return
		}
		delete(available, id)
	}
	w.Header().Set("Content-Disposition", `attachment; filename="kinframe.zip"`)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Cache-Control", "private, no-store")
	stream := &downloadStream{ResponseWriter: w}
	archive := zip.NewWriter(stream)
	for i, id := range selected {
		if err := s.addOriginal(r, archive, i+1, access.Album.ID, id); err != nil {
			// Never finalize an incomplete archive as a valid download.
			s.logger.Error("download original", "media", id, "err", err)
			if stream.started {
				panic(http.ErrAbortHandler)
			}
			w.Header().Del("Content-Disposition")
			w.Header().Del("Content-Type")
			s.pageError(w, r, err)
			return
		}
	}
	if err := archive.Close(); err != nil {
		s.logger.Error("finish download", "err", err)
		panic(http.ErrAbortHandler)
	}
}

type downloadStream struct {
	http.ResponseWriter
	started bool
}

func (w *downloadStream) Write(data []byte) (int, error) {
	w.started = true
	return w.ResponseWriter.Write(data)
}

func (s *Server) addOriginal(r *http.Request, archive *zip.Writer, index int, albumID, id string) error {
	// A long download can overlap a move or deletion.
	item, err := s.library.Media.GetMedia(r.Context(), id)
	if err != nil {
		return err
	}
	if item.AlbumID != albumID || item.DeletedAt != nil {
		return media.ErrNotFound
	}
	src, ct, err := s.library.Media.OpenObject(r.Context(), item, "original")
	if err != nil {
		return err
	}
	defer src.Close()
	reader := bufio.NewReader(src)
	prefix, _ := reader.Peek(512)
	ct, _, _ = mime.ParseMediaType(ct)
	if item.Kind == media.KindPhoto {
		ct = http.DetectContentType(prefix)
	}
	ext := map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif",
		"video/mp4": ".mp4", "video/quicktime": ".mov", "video/webm": ".webm", "video/x-m4v": ".m4v"}[ct]
	if ext == "" {
		ext = ".bin"
	}
	date := item.CreatedAt
	if item.CapturedAt != nil {
		date = *item.CapturedAt
	}
	entry, err := archive.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("%04d-%s%s", index, date.Format("20060102-150405"), ext), Method: zip.Store, Modified: date})
	if err != nil {
		return err
	}
	n, err := io.Copy(entry, reader)
	if err == nil && n != item.ByteSize {
		return io.ErrUnexpectedEOF
	}
	return err
}
