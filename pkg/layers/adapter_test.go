package layers

import (
	"os"
	"path/filepath"
	"strings"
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

func TestRequireLayerAdapterRejectsMissingRegistry(t *testing.T) {
	assertPanics(t, "missing registry", func() {
		requireLayerAdapter(nil)
	})
}

func TestRequireLayerAdapterRejectsMissingAdapter(t *testing.T) {
	assertPanics(t, "missing caddyfile adapter", func() {
		requireLayerAdapter(map[string]caddyconfig.Adapter{})
	})
}

func TestRequireLayerAdapterReturnsTheRegisteredAdapter(t *testing.T) {
	got := requireLayerAdapter(map[string]caddyconfig.Adapter{"caddyfile": Adapter{}})
	if got == nil {
		t.Fatal("expected the registered adapter")
	}
}

func TestLayerAdapterLinkageIsAvailable(t *testing.T) {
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
	tokens, err := caddyfile.Tokenize([]byte(config), "layers.caddy")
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

func TestReadFileReturnsContents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "layer")
	if err := os.WriteFile(path, []byte(":80 {\n\trespond \"x\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := string(readFile(path)); !strings.Contains(got, "respond") {
		t.Errorf("expected the file contents, got %q", got)
	}
}

func TestLayerPathsIgnoresLayerInsideSiteBlock(t *testing.T) {
	body := []byte(":80 {\n\tlayer /etc/inside\n\trespond \"x\"\n}\n")
	if got := layerPaths(body); len(got) != 0 {
		t.Errorf("expected no global layer paths, got %v", got)
	}
}

func TestLayerPathsNeedsGlobalBlock(t *testing.T) {
	if got := layerPaths([]byte("layer /etc/nope\n")); len(got) != 0 {
		t.Errorf("expected no paths without a global options block, got %v", got)
	}
}

func TestLayerPathsHandlesUnbalancedGlobalBlock(t *testing.T) {
	if got := layerPaths([]byte("{\n\tlayer /etc/nope\n")); len(got) != 0 {
		t.Errorf("expected no paths for an unbalanced block, got %v", got)
	}
}

func TestApplyNoLayersReturnsBase(t *testing.T) {
	base := []byte(":80 {\n\trespond \"x\"\n}\n")
	merged, err := Apply(base)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if string(merged) != string(base) {
		t.Errorf("expected the base config back, got %q", merged)
	}
}

func TestApplyBadLayerNamesTheLayer(t *testing.T) {
	_, err := Apply([]byte(":80 {\n\trespond \"x\"\n}\n"),
		Layer{Name: "default", Data: []byte(":80 {\n\trespond \"x\"\n}\n}\n")},
	)
	if err == nil {
		t.Fatal("expected an error for a malformed layer")
	}
	if !strings.Contains(err.Error(), "default layer") {
		t.Errorf("expected the error to name the layer, got: %v", err)
	}
}

func TestAdaptAppliesLayerPaths(t *testing.T) {
	dir := t.TempDir()
	layer := filepath.Join(dir, "base")
	if err := os.WriteFile(layer, []byte(":8080 {\n\trespond \"layer\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	body := []byte("{\n\tlayer " + layer + "\n}\n\n:8080 {\n\trespond \"site\"\n}\n")
	cfg, _, err := Adapter{}.Adapt(body, nil)
	if err != nil {
		t.Fatalf("Adapt: %v", err)
	}
	if !strings.Contains(string(cfg), "layer") {
		t.Errorf("expected the layer's directive to be adapted, got:\n%s", cfg)
	}
}

func TestAdaptExpandsConstsAndSigils(t *testing.T) {
	body := []byte("{\n\tconst who world\n}\n\n(!base) {\n\trespond \"{who}\"\n}\n\n:8080 {\n\tbase\n}\n")
	cfg, _, err := Adapter{}.Adapt(body, nil)
	if err != nil {
		t.Fatalf("Adapt: %v", err)
	}
	if !strings.Contains(string(cfg), "world") {
		t.Errorf("expected the const and sigil to be expanded, got:\n%s", cfg)
	}
}
