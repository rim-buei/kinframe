package library

import (
	"fmt"
	"slices"
	"testing"
)

func TestAlbumOrder(t *testing.T) {
	var rows []album
	for i, name := range []string{"Beta", "Alpha", "Summer", "April", "Hidden"} {
		rows = append(rows, album{task: task{metadata: metadata{SK: fmt.Sprintf("A-%d", i)}, State: stateHot}, Name: name, UpdatedAt: []int64{0, 0, 10, 20, 30}[i]})
	}
	rows[4].State = stateAlbumTrash
	for order, want := range map[string][]string{
		"updated":   {"April", "Summer", "Alpha", "Beta"},
		"oldest":    {"Summer", "April", "Alpha", "Beta"},
		"name":      {"Alpha", "April", "Beta", "Summer"},
		"name-desc": {"Summer", "Beta", "April", "Alpha"},
	} {
		ui := screen{Sort: order, Albums: slices.Clone(rows)}
		ui.sortAndPageAlbums("")
		var names []string
		for _, al := range ui.Albums {
			names = append(names, al.Name)
		}
		if !slices.Equal(names, want) {
			t.Errorf("%s: %v", order, names)
		}
	}
}

func TestAlbumOrderAcrossPages(t *testing.T) {
	var rows []album
	for i := range 100 {
		rows = append(rows, album{task: task{metadata: metadata{SK: fmt.Sprintf("A-%03d", i)}, State: stateHot}, Name: "Same", UpdatedAt: int64(i/2 + 1)})
	}
	seen := map[string]bool{}
	var after string
	for _, count := range []int{48, 48, 4} {
		ui := screen{Sort: "updated", Albums: slices.Clone(rows)}
		ui.sortAndPageAlbums(after)
		if len(ui.Albums) != count {
			t.Fatalf("page size %d", len(ui.Albums))
		}
		for _, al := range ui.Albums {
			if seen[al.SK] || int(al.UpdatedAt) != 50-len(seen)/2 {
				t.Fatal(al)
			}
			seen[al.SK] = true
		}
		after = ui.Next
	}
	if after != "" {
		t.Fatal("unexpected next page")
	}
}
