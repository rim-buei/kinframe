package httpapi

import (
	"errors"
	"github.com/rim-buei/kinframe/internal/storage"
	"net/http"
	"syscall"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/rim-buei/kinframe/internal/jobs"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/space"
	"github.com/rim-buei/kinframe/internal/validation"
)

// Log route patterns, never raw invite tokens, callback parameters or cookies.
func (s *Server) requestError(r *http.Request, err error) (int, string) {
	var input validation.Error
	switch {
	case errors.Is(err, storage.ErrInsufficientSpace), errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		return http.StatusInsufficientStorage, storage.ErrInsufficientSpace.Error()
	case errors.As(err, &input):
		return http.StatusBadRequest, string(input)
	case errors.Is(err, space.ErrNotFound), errors.Is(err, media.ErrNotFound), errors.Is(err, jobs.ErrNoJob):
		return http.StatusNotFound, "not found"
	case errors.Is(err, space.ErrForbidden):
		return http.StatusForbidden, "forbidden"
	case errors.Is(err, space.ErrInvalidInvite):
		return http.StatusBadRequest, space.ErrInvalidInvite.Error()
	case errors.Is(err, space.ErrInviteGone):
		return http.StatusBadRequest, space.ErrInviteGone.Error()
	case errors.Is(err, media.ErrTooLarge):
		return http.StatusRequestEntityTooLarge, media.ErrTooLarge.Error()
	}
	for _, conflict := range []error{media.ErrForbiddenEdit, media.ErrOriginalArchived, media.ErrAlbumLimit, media.ErrUploadConflict, jobs.ErrJobConflict} {
		if errors.Is(err, conflict) {
			return http.StatusConflict, conflict.Error()
		}
	}
	route := ""
	if rc := chi.RouteContext(r.Context()); rc != nil {
		route = rc.RoutePattern()
	}
	s.logger.ErrorContext(r.Context(), "request failed", "method", r.Method, "route", route, "request_id", middleware.GetReqID(r.Context()), "err", err)
	return http.StatusInternalServerError, "internal error"
}

func (s *Server) apiError(w http.ResponseWriter, r *http.Request, err error) {
	status, message := s.requestError(r, err)
	writeJSON(w, status, map[string]string{"error": message})
}

func (s *Server) pageError(w http.ResponseWriter, r *http.Request, err error) {
	status, message := s.requestError(r, err)
	http.Error(w, message, status)
}

func (s *Server) errorMessage(r *http.Request, err error) string {
	_, message := s.requestError(r, err)
	return message
}

// Hide private resources on page reads. Mutations retain a forbidden response.
func (s *Server) accessError(w http.ResponseWriter, r *http.Request, err error, minRole space.Role) {
	if minRole == space.RoleViewer && errors.Is(err, space.ErrForbidden) {
		err = space.ErrNotFound
	}
	s.pageError(w, r, err)
}
