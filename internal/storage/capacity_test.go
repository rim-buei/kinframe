package storage

import "testing"

func TestSharedVolumeBudget(t *testing.T) {
	dir := t.TempDir()
	store, err := NewFSStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	free, err := store.FreeBytes()
	if err != nil || free <= 0 {
		t.Fatal(free, err)
	}
	b := DiskBudget{Minimum: free / 2}
	if _, err = b.ReserveUpload(store, dir, free/3, free/3); err != ErrInsufficientSpace {
		t.Fatal(err)
	}
	release, err := b.ReserveObjects(store, free/3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.ReserveObjects(store, free/3); err != ErrInsufficientSpace {
		t.Fatal(err)
	}
	release()
	release()
	if _, err = b.ReserveObjects(store, free/3); err != nil {
		t.Fatal(err)
	}
}
