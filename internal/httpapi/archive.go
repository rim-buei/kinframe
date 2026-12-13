package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rim-buei/kinframe/internal/jobs"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/space"
)

func jobJSON(j jobs.Job) map[string]any {
	return map[string]any{
		"id":           j.ID,
		"type":         j.Type,
		"album_id":     j.AlbumID,
		"status":       j.Status,
		"progress_pct": j.ProgressPct,
		"eta_seconds":  j.ETASeconds,
		"error":        nullIfEmpty(j.Error),
		"attempts":     j.Attempts,
		"created_at":   j.CreatedAt.UTC().Format(time.RFC3339),
		"updated_at":   j.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

type enqueueAlbumJob func(context.Context, media.Album) (jobs.Job, error)

func (s *Server) albumJobAPI(enqueue enqueueAlbumJob) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		access, ok := s.apiAlbum(w, r, space.RoleAdmin)
		if !ok {
			return
		}
		job, err := enqueue(r.Context(), access.Album)
		if err != nil {
			writeArchiveErr(w, err)
			return
		}
		album, err := s.media.GetAlbum(r.Context(), access.Album.ID)
		if err != nil {
			s.logger.Error("reload album after enqueue", "job", job.ID, "err", err)
			// The job was accepted even if its album can no longer be read.
			writeJSON(w, http.StatusAccepted, map[string]any{"album": nil, "job": jobJSON(job)})
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"album": albumJSON(album), "job": jobJSON(job)})
	}
}

func (s *Server) albumJobForm(enqueue enqueueAlbumJob, flash string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		access, ok := s.pageAlbum(w, r, space.RoleAdmin)
		if !ok {
			return
		}
		_, err := enqueue(r.Context(), access.Album)
		redirectAlbum(w, r, access.Album.ID, flash, err)
	}
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	a, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	job, err := s.jobs.Get(r.Context(), chi.URLParam(r, "jobID"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	if _, _, err := s.spaces.RequireMembership(r.Context(), job.SpaceID, a.ID, space.RoleViewer); err != nil {
		writeMediaErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, jobJSON(job))
}

func writeArchiveErr(w http.ResponseWriter, err error) {
	if errors.Is(err, jobs.ErrJobConflict) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
}
