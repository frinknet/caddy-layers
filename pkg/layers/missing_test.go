package layers

import (
	"os"
	"path/filepath"
	"testing"
)

// A missing layer file is skipped, not an error.
func TestReadMissingLayerIsNil(t *testing.T) {
	if got := readFile(filepath.Join(t.TempDir(), "nope")); got != nil {
		t.Errorf("expected nil for a missing layer, got %q", got)
	}
}

// DefaultLayers skips a missing `layer` path and a missing default file.
func TestDefaultLayersSkipMissingFiles(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "nope")
	os.Setenv(DefaultFileEnv, missing)
	defer os.Unsetenv(DefaultFileEnv)

	layers := DefaultLayers([]byte("local"), map[string]any{"layer": []string{missing}})
	if len(layers) != 3 {
		t.Fatalf("expected 3 layers (local + missing + default), got %d", len(layers))
	}
	if layers[1].Data != nil || layers[2].Data != nil {
		t.Error("expected missing layers to have nil data")
	}
}
