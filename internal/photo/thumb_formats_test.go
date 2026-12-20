package photo_test

// Decoding a PNG must not depend on the test file importing image/png for
// its side effect: the package registers the formats it claims to read.

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"rakko/internal/photo"
)

func TestDecodeThumbReadsPNGWithoutTheCallerRegisteringIt(t *testing.T) {
	raw, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "one.png")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := photo.DecodeThumb(path); got == nil {
		t.Fatal("the PNG thumbnail did not decode")
	}
}
