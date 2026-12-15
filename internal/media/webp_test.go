package media

import (
	"encoding/base64"

	"testing"
)

func TestWebPUpload(t *testing.T) {
	// A 24x24 opaque gray WebP image.
	raw, err := base64.StdEncoding.DecodeString("UklGRjIAAABXRUJQVlA4ICYAAADwAgCdASoYABgAPpFGnkqlo6MhqAgAsBIJaQAASybQAAD+AAAAAA==")
	if err != nil {
		t.Fatal(err)
	}
	_, _, mime := processFixture(t, raw, KindPhoto, "application/octet-stream")
	if mime != "image/webp" {
		t.Fatal(mime)
	}
}
