package httpapi

import (
	"fmt"
	"net/http"

	"github.com/rim-buei/kinframe/internal/space"
)

type albumUsage struct {
	Title               string
	Originals, Previews int64
}

func (u albumUsage) Total() int64 { return u.Originals + u.Previews }

func prettyBytes(n int64) string {
	for i, unit := range []string{"TiB", "GiB", "MiB", "KiB"} {
		size := int64(1) << (40 - 10*i)
		if n >= size {
			return fmt.Sprintf("%.1f %s", float64(n)/float64(size), unit)
		}
	}
	return fmt.Sprintf("%d B", n)
}

func (s *Server) handleStorage(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageSpace(w, r, space.RoleAdmin)
	if !ok {
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `
 SELECT a.title,a.deleted_at IS NOT NULL OR m.deleted_at IS NOT NULL AS trashed,
 COALESCE(sum(m.byte_size),0),COALESCE(sum((SELECT sum(byte_size) FROM media_derivatives WHERE media_id=m.id)),0)
 FROM albums a LEFT JOIN media m ON m.album_id=a.id AND m.space_id=a.space_id
 WHERE a.space_id=? GROUP BY a.id,trashed ORDER BY a.title,a.id`, access.Space.ID)
	if err != nil {
		s.pageError(w, r, err)
		return
	}
	defer rows.Close()
	var albums []albumUsage
	var total, trash albumUsage
	for rows.Next() {
		var u albumUsage
		var trashed bool
		if err := rows.Scan(&u.Title, &trashed, &u.Originals, &u.Previews); err != nil {
			s.pageError(w, r, err)
			return
		}
		total.Originals += u.Originals
		total.Previews += u.Previews
		if trashed {
			trash.Originals += u.Originals
			trash.Previews += u.Previews
		} else {
			albums = append(albums, u)
		}
	}
	if err := rows.Err(); err != nil {
		s.pageError(w, r, err)
		return
	}
	var free string
	if s.freeBytes != nil {
		if n, err := s.freeBytes(); err == nil {
			free = prettyBytes(n)
		} else {
			s.logger.Warn("read free disk space", "err", err)
		}
	}
	s.renderPage(w, "storage", map[string]any{"Space": access.Space, "DisplayName": access.Account.DisplayName, "Albums": albums, "Total": total, "Trash": trash, "Free": free})
}
