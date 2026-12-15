package media

import (
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Original filenames are display metadata, never filesystem or storage keys.
func safeFilename(raw string) string {
	raw = path.Base(strings.ReplaceAll(raw, "\\", "/"))
	raw = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune(`<>:"|?*`, r) {
			return '_'
		}
		return r
	}, raw)
	raw = strings.Trim(raw, " .")
	for len(raw) > 220 {
		_, n := utf8.DecodeLastRuneInString(raw)
		raw = raw[:len(raw)-n]
	}
	return strings.Trim(raw, " .")
}

type MediaItem struct{ ID, OriginalFilename, ContentType string }

// DownloadName keeps the original name when its extension matches the media.
func (m MediaItem) DownloadName() string {
	name := safeFilename(m.OriginalFilename)
	if name == "" {
		name = "kinframe-" + m.ID
	}
	ext := map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif", "image/heic": ".heic", "image/heif": ".heif", "video/mp4": ".mp4", "video/quicktime": ".mov", "video/webm": ".webm", "video/x-m4v": ".m4v", "video/x-matroska": ".mkv", "video/ogg": ".ogv", "video/x-msvideo": ".avi"}[m.ContentType]
	if ext == "" {
		ext = ".bin"
	}
	existing := strings.ToLower(path.Ext(name))
	if existing == ext || existing == ".jpeg" && ext == ".jpg" {
		return name
	}
	return name + ext
}
