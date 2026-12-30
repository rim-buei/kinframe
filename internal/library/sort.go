package library

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

func (al *album) touch() { al.UpdatedAt = time.Now().UnixMilli() }

// Remember the choice independently for each account and space on this browser.
func (ui *screen) applyAlbumSort(a *app, w http.ResponseWriter, r *http.Request) {
	key := "__Host-order-" + ui.BrowseKey
	query := r.URL.Query()
	ui.Sort = query.Get("sort")
	if !query.Has("sort") {
		if c, err := r.Cookie(a.cookieName(key)); err == nil {
			ui.Sort = c.Value
		}
	}
	switch ui.Sort {
	case "captured", "captured-asc", "updated", "oldest", "name", "name-desc":
		ui.Path += "&sort=" + ui.Sort
		if query.Has("sort") && !ui.AlbumsOnly {
			a.cookie(w, key, ui.Sort, 180*86400)
		}
	default:
		ui.Sort = "captured"
	}
}

// Filter only after computing space usage, but before loading dates or paging.
func (ui *screen) filterAlbums() {
	if ui.AlbumQuery == "" {
		return
	}
	ui.Path += "&q=" + url.QueryEscape(ui.AlbumQuery)
	query := strings.ToLower(ui.AlbumQuery)
	ui.Albums = slices.DeleteFunc(ui.Albums, func(al album) bool {
		return al.hidden() || !strings.Contains(strings.ToLower(al.Name), query)
	})
}

// Sort the entire space before slicing. DynamoDB orders albums by random ID.
func (ui *screen) sortAndPageAlbums(after string) {
	rows := slices.DeleteFunc(ui.Albums, func(al album) bool {
		if ui.Trash {
			return !ui.Edit || (al.State != stateAlbumTrash && al.State != stateDeleteFailed)
		}
		return al.hidden()
	})
	slices.SortFunc(rows, func(a, b album) int {
		if ui.Trash {
			return cmp.Or(cmp.Compare(b.UpdatedAt, a.UpdatedAt), strings.Compare(a.SK, b.SK))
		}
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		if ui.Sort == "captured" || ui.Sort == "captured-asc" {
			x, y := a.CaptureDates, b.CaptureDates
			emptyX, emptyY := x == nil || x.First == "", y == nil || y.First == ""
			if emptyX && !emptyY {
				return 1
			}
			if emptyY && !emptyX {
				return -1
			}
			if !emptyX && ui.Sort == "captured" && x.Last != y.Last {
				return strings.Compare(y.Last, x.Last)
			}
			if !emptyX && ui.Sort == "captured-asc" && x.First != y.First {
				return strings.Compare(x.First, y.First)
			}
		}
		if ui.Sort == "updated" || ui.Sort == "oldest" {
			// Existing albums have no timestamp until their first edit.
			if a.UpdatedAt != b.UpdatedAt {
				if a.UpdatedAt == 0 {
					return 1
				}
				if b.UpdatedAt == 0 {
					return -1
				}
				if ui.Sort == "oldest" {
					return cmp.Compare(a.UpdatedAt, b.UpdatedAt)
				}
				return cmp.Compare(b.UpdatedAt, a.UpdatedAt)
			}
		}
		order := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		if ui.Sort == "name-desc" {
			order = -order
		}
		return cmp.Or(order, strings.Compare(a.SK, b.SK))
	})
	if after != "" {
		if i := slices.IndexFunc(rows, func(a album) bool { return a.SK == after }); i >= 0 {
			rows = rows[i+1:]
		}
	}
	ui.Next = ""
	if len(rows) > 48 {
		rows = rows[:48]
		ui.Next = rows[47].SK
	}
	ui.Albums = rows
}
