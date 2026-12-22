package media

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// videoInfo probes only the already downloaded file. Missing or malformed
// tags must not turn a playable video into a failed import.
func videoInfo(ctx context.Context, input *os.File, details *Details) (string, error) {
	if _, err := input.Seek(0, 0); err != nil {
		return "", err
	}
	timeout, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(timeout, "ffprobe", "-v", "error", "-protocol_whitelist", "fd", "-format_whitelist", videoFormats,
		"-select_streams", "V:0", "-show_entries", "format_tags=com.apple.quicktime.creationdate,creation_time,com.apple.quicktime.make,com.apple.quicktime.model,make,model:format=duration:stream=width,height:stream_side_data=rotation:stream_tags=creation_time", "-of", "json", "fd:")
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
	type section struct {
		Tags          map[string]string
		Width, Height int
		Duration      string
		Side          []struct{ Rotation int } `json:"side_data_list"`
	}
	var info struct {
		Format  section
		Streams []section
	}
	if json.Unmarshal(raw, &info) != nil {
		return "", nil
	}
	tags := info.Format.Tags
	tag := func(key string) string {
		if v := tags["com.apple.quicktime."+key]; v != "" {
			return v
		}
		return tags[key]
	}
	details.Camera = camera(tag("make"), tag("model"))
	if n, err := strconv.ParseFloat(info.Format.Duration, 64); err == nil && n >= 1 && n < 1e9 {
		details.Seconds = int(n)
	}
	var stream string
	if len(info.Streams) > 0 {
		v := info.Streams[0]
		details.Width, details.Height = v.Width, v.Height
		for _, side := range v.Side {
			if side.Rotation%180 != 0 {
				details.Width, details.Height = v.Height, v.Width
			}
		}
		stream = v.Tags["creation_time"]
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
