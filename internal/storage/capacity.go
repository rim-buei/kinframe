package storage

import (
	"errors"
	"math"
	"os"
	"sync"
	"syscall"
)

var ErrInsufficientSpace = errors.New("insufficient disk space for this upload")

// DiskBudget accounts for in-flight writes on each filesystem, including
// staging and objects on a shared volume. The check is local to one app.
type DiskBudget struct {
	Minimum int64
	mu      sync.Mutex
	pending map[uint64]int64
}

func (b *DiskBudget) reserve(dir string, bytes int64) (func(), error) {
	if b == nil || b.Minimum == 0 {
		return func() {}, nil
	}
	var info syscall.Stat_t
	if err := syscall.Stat(dir, &info); err != nil {
		return nil, err
	}
	device := uint64(info.Dev)
	b.mu.Lock()
	defer b.mu.Unlock()
	available, err := freeBytes(dir)
	if err != nil {
		return nil, err
	}
	if bytes < 0 || available < b.Minimum || available-b.Minimum-b.pending[device] < bytes {
		return nil, ErrInsufficientSpace
	}
	if b.pending == nil {
		b.pending = make(map[uint64]int64)
	}
	b.pending[device] += bytes
	return sync.OnceFunc(func() { b.mu.Lock(); b.pending[device] -= bytes; b.mu.Unlock() }), nil
}

func (b *DiskBudget) ReserveObjects(objects ObjectStore, size int64) (func(), error) {
	if fs, ok := objects.(*FSStore); ok {
		return b.reserve(fs.root, size)
	}
	return func() {}, nil
}

// Before accepting data, allow for both remaining staging bytes and
// the original copy. Release before reserving exact output sizes.
func (b *DiskBudget) ReserveUpload(objects ObjectStore, dir string, remaining, total int64) (func(), error) {
	if dir == "" {
		dir = os.TempDir()
	}
	release, err := b.reserve(dir, remaining)
	if err != nil {
		return nil, err
	}
	check, err := b.ReserveObjects(objects, total)
	if err != nil {
		release()
		return nil, err
	}
	check()
	return release, nil
}

func freeBytes(dir string) (int64, error) {
	var info syscall.Statfs_t
	if err := syscall.Statfs(dir, &info); err != nil {
		return 0, err
	}
	if uint64(info.Bavail) > math.MaxInt64/uint64(info.Bsize) {
		return math.MaxInt64, nil
	}
	return int64(info.Bavail) * int64(info.Bsize), nil
}
