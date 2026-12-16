package library

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

func (al *album) touch() { al.UpdatedAt = time.Now().UnixMilli() }

// Sort the entire space before slicing. DynamoDB orders albums by random ID.
func (ui *screen) sortAndPageAlbums(after string) {
	rows := slices.DeleteFunc(ui.Albums, func(al album) bool {
		return al.hidden() && !(ui.Edit && (al.State == stateAlbumTrash || al.State == stateDeleteFailed))
	})
	slices.SortFunc(rows, func(a, b album) int {
		if a.hidden() != b.hidden() {
			if a.hidden() {
				return 1
			}
			return -1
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
