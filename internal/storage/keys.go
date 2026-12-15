package storage

import "fmt"

// Keys are stable when a media item moves between albums.
func OriginalKey(spaceID, mediaID string) string {
	return fmt.Sprintf("spaces/%s/media/%s/original", spaceID, mediaID)
}

func ThumbKey(spaceID, mediaID string) string {
	return fmt.Sprintf("spaces/%s/media/%s/thumbnail.jpg", spaceID, mediaID)
}

func PreviewKey(spaceID, mediaID string) string {
	return fmt.Sprintf("spaces/%s/media/%s/preview.jpg", spaceID, mediaID)
}
