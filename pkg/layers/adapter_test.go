package layers

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/caddyserver/caddy/v2/caddyconfig"
	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
)

// TestMain registers the plugin the way the root package's init does, so the
// tests that inspect Caddy's registries see a wired-up plugin.
func TestMain(m *testing.M) {
	Register()
	os.Exit(m.Run())
}

func assertPanics(t *testing.T, name string, fn func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatalf("%s: expected a panic", name)
		}
	}()
	fn()
}

func TestRequireArchetypeAdapterRejectsMissingRegistry(t *testing.T) {
	assertPanics(t, "missing registry", func() {
		requireLayerAdapter(nil)
	})
}

func TestRequireArchetypeAdapterRejectsMissingAdapter(t *testing.T) {
	assertPanics(t, "missing caddyfile adapter", func() {
		requireLayerAdapter(map[string]caddyconfig.Adapter{})
	})
}

func TestRequireArchetypeAdapterReturnsTheRegisteredAdapter(t *testing.T) {
	got := requireLayerAdapter(map[string]caddyconfig.Adapter{"caddyfile": Adapter{}})
	if got == nil {
		t.Fatal("expected the registered adapter")
	}
}

func TestArchetypeAdapterLinkageIsAvailable(t *testing.T) {
	if configAdapters == nil {
		t.Fatal("expected caddy's config adapter registry to be linked")
	}
	if configAdapters["caddyfile"] == nil {
		t.Fatal("expected the caddyfile adapter to be registered")
	}
	if configAdapters["caddyfile-native"] == nil {
		t.Fatal("expected caddy's own caddyfile adapter to remain registered")
	}
}

func TestParseLayerOptionCollectsPathsInOrder(t *testing.T) {
	config := `{
	layer /etc/Caddyfile
	layer /srv/www/Caddyfile
}
`
	tokens, err := caddyfile.Tokenize([]byte(config), "Archetype")
	if err != nil {
		t.Fatal(err)
	}

	// walk the global options block the way httpcaddyfile does: each `layer`
	// line is a segment whose first token is the option name
	var got any
	for i := 0; i < len(tokens); i++ {
		if tokens[i].Text != "layer" {
			continue
		}
		seg := []caddyfile.Token{tokens[i], tokens[i+1]}
		got, err = parseLayerOption(caddyfile.NewDispenser(seg), got)
		if err != nil {
			t.Fatalf("parseLayerOption: %v", err)
		}
		i++ // skip the path token
	}

	paths, ok := got.([]string)
	if !ok {
		t.Fatalf("expected []string, got %T", got)
	}
	want := []string{"/etc/Caddyfile", "/srv/www/Caddyfile"}
	if len(paths) != len(want) {
		t.Fatalf("expected %d paths, got %d: %v", len(want), len(paths), paths)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Errorf("path %d: expected %q, got %q", i, want[i], paths[i])
		}
	}
}

func TestParseLayerOptionNeedsAPath(t *testing.T) {
	seg := []caddyfile.Token{{Text: "layer"}}
	if _, err := parseLayerOption(caddyfile.NewDispenser(seg), nil); err == nil {
		t.Fatal("expected an error for a layer without a path")
	}
}

func TestDefaultLayersOrder(t *testing.T) {
	dir := t.TempDir()
	high := filepath.Join(dir, "high")
	low := filepath.Join(dir, "low")
	for _, p := range []string{high, low} {
		if err := os.WriteFile(p, []byte("{\n\tadmin off\n}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	layers := DefaultLayers([]byte("local"), []byte("{\n\tlayer "+high+"\n\tlayer "+low+"\n}\n"))
	if len(layers) != 4 {
		t.Fatalf("expected 4 layers (local + 2 file + default), got %d", len(layers))
	}
	if layers[0].Name != "local" {
		t.Errorf("layer 0: expected the local config, got %q", layers[0].Name)
	}
	if layers[1].Name != "layer \""+high+"\"" {
		t.Errorf("layer 1: expected the first path, got %q", layers[1].Name)
	}
	if layers[2].Name != "layer \""+low+"\"" {
		t.Errorf("layer 2: expected the second path, got %q", layers[2].Name)
	}
	if layers[3].Name != "default" {
		t.Errorf("expected default last, got %q", layers[3].Name)
	}
}
