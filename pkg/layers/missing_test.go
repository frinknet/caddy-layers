package layers

import (
	"path/filepath"
	"testing"
)

// A missing layer file is skipped, not an error.
func TestReadMissingLayerIsNil(t *testing.T) {
	if got := readFile(filepath.Join(t.TempDir(), "nope")); got != nil {
		t.Errorf("expected nil for a missing layer, got %q", got)
	}
}

// A `layer` path that does not exist is skipped: the body still adapts.
func TestAdaptSkipsMissingLayerPath(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope")
	body := []byte("{\n\tlayer " + missing + "\n}\n\n:8080 {\n\trespond \"site\"\n}\n")
	cfg, _, err := Adapter{}.Adapt(body, nil)
	if err != nil {
		t.Fatalf("Adapt: %v", err)
	}
	if len(cfg) == 0 {
		t.Fatal("expected a config even with a missing layer")
	}
}
