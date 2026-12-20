package media

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// VideoTimestamp probes only the already downloaded file. Missing or malformed
// tags must not turn a playable video into a failed import.
func VideoTimestamp(ctx context.Context, input *os.File) (string, error) {
	if _, err := input.Seek(0, 0); err != nil {
		return "", err
	}
	timeout, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(timeout, "ffprobe", "-v", "error", "-protocol_whitelist", "fd", "-format_whitelist", videoFormats,
		"-select_streams", "V:0", "-show_entries", "format_tags=com.apple.quicktime.creationdate,creation_time:stream_tags=creation_time", "-of", "json", "fd:")
	cmd.Stdin = input
	cmd.Env = []string{"LANG=C"}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err = cmd.Start(); err != nil {
		return "", err
	}
	raw, err := io.ReadAll(io.LimitReader(out, 65537))
	if len(raw) > 65536 || err != nil {
		cancel()
	}
	wait := cmd.Wait()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", err
	}
	if wait != nil {
		return "", nil
	}
	type section struct{ Tags map[string]string }
	var info struct {
		Format  section
		Streams []section
	}
	if json.Unmarshal(raw, &info) != nil {
		return "", nil
	}
	var stream string
	if len(info.Streams) > 0 {
		stream = info.Streams[0].Tags["creation_time"]
	}
	return videoDate(info.Format.Tags, stream), nil
}

func videoDate(tags map[string]string, stream string) string {
	for _, raw := range []string{tags["com.apple.quicktime.creationdate"], tags["creation_time"], stream} {
		for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05-0700", time.DateTime} {
			t, err := time.Parse(layout, strings.TrimSpace(raw))
			if err != nil || t.Year() < 1 {
				continue
			}
			if layout == time.DateTime {
				return t.Format(layout)
			}
			return t.Format(time.RFC3339)
		}
	}
	return ""
}
