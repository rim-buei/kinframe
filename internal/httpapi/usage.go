package httpapi

import (
	"fmt"
	"net/http"

	"github.com/rim-buei/kinframe/internal/space"
)

type albumUsage struct {
	Title                   string
	Originals, Previews     int64
	Flexible, Instant, Deep int64
}

func (u albumUsage) Archived() int64 { return u.Flexible + u.Instant + u.Deep }
func (u albumUsage) Standard() int64 { return u.Total() - u.Archived() }
func (u *albumUsage) add(v albumUsage) {
	u.Originals += v.Originals
	u.Previews += v.Previews
	u.Flexible += v.Flexible
	u.Instant += v.Instant
	u.Deep += v.Deep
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
	classes, join := "0,0,0", ""
	if s.usesS3 {
		classes = `sum(CASE WHEN s.storage_class='GLACIER' THEN m.byte_size ELSE 0 END),
 sum(CASE WHEN s.storage_class='GLACIER_IR' THEN m.byte_size ELSE 0 END),
 sum(CASE WHEN s.storage_class='DEEP_ARCHIVE' THEN m.byte_size ELSE 0 END)`
		join = "LEFT JOIN original_storage s ON s.object_key=m.object_key"
	}
	rows, err := s.db.QueryContext(r.Context(), `
 SELECT a.title,a.deleted_at IS NOT NULL OR m.deleted_at IS NOT NULL AS trashed,
 COALESCE(sum(m.byte_size),0),COALESCE(sum((SELECT sum(byte_size) FROM media_derivatives WHERE media_id=m.id)),0),`+classes+`
 FROM albums a LEFT JOIN media m ON m.album_id=a.id AND m.space_id=a.space_id
 `+join+`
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
		if err := rows.Scan(&u.Title, &trashed, &u.Originals, &u.Previews, &u.Flexible, &u.Instant, &u.Deep); err != nil {
			s.pageError(w, r, err)
			return
		}
		total.add(u)
		if trashed {
			trash.add(u)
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
	s.renderPage(w, "storage", map[string]any{"Space": access.Space, "DisplayName": access.Account.DisplayName, "Albums": albums, "Total": total, "Trash": trash, "Free": free, "S3": s.usesS3})
}
