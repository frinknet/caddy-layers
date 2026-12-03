package layers

import (
	"os"
	"path/filepath"
	"testing"
)

// Reload re-adapts the config at configPath over the layers it names.
func TestReloadAdaptsConfig(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "layers.caddy")
	layer := filepath.Join(dir, "base")
	if err := os.WriteFile(layer, []byte(":8080 {\n\trespond \"one\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	body := []byte("{\n\tlayer " + layer + "\n}\n\n:8080 {\n\trespond \"one\"\n}\n")
	if err := os.WriteFile(config, body, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Reload(config); err != nil {
		t.Fatalf("Reload: %v", err)
	}
}

// Reload with a missing config file is an error, not a panic.
func TestReloadFailsOnMissingConfig(t *testing.T) {
	if err := Reload(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected an error reloading a missing config")
	}
}

// layerStack names each layer after its path, in source order.
func TestLayerStackNamesLayersInOrder(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first")
	second := filepath.Join(dir, "second")
	for _, p := range []string{first, second} {
		if err := os.WriteFile(p, []byte(":8080 {\n\trespond \"x\"\n}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	body := []byte("{\n\tlayer " + first + "\n\tlayer " + second + "\n}\n")
	layers := layerStack(body)
	if len(layers) != 2 {
		t.Fatalf("expected 2 layers, got %d", len(layers))
	}
	if layers[0].Name != "layer \""+first+"\"" || layers[1].Name != "layer \""+second+"\"" {
		t.Errorf("expected the paths in source order, got %q and %q", layers[0].Name, layers[1].Name)
	}
}
