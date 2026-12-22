package media

import (
	"context"
	"os"
	"syscall"
)

// ReadDetails inspects an existing original without generating new previews.
func ReadDetails(ctx context.Context, input *os.File, size int64, kind Kind) (Details, error) {
	var info Details
	if kind == KindVideo {
		_, err := videoInfo(ctx, input, &info)
		return info, err
	}
	raw, err := syscall.Mmap(int(input.Fd()), 0, int(size), syscall.PROT_READ, syscall.MAP_PRIVATE)
	if err != nil {
		return info, err
	}
	defer syscall.Munmap(raw)
	photo := raw
	if heifType(raw) != "" {
		photo, err = decodeHEIF(ctx, raw)
		if err != nil {
			return info, err
		}
	}
	return photoDetails(photo), nil
}
