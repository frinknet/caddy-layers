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

func TestPathDefaultsToLocalFile(t *testing.T) {
	if got := Path(); got != LocalFile {
		t.Errorf("expected the default %q, got %q", LocalFile, got)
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

func TestReadDefaultFileUsesEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), "default")
	if err := os.WriteFile(path, []byte("admin off\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(DefaultFileEnv, path)
	if got := string(readDefaultFile()); !strings.Contains(got, "admin off") {
		t.Errorf("expected the env override to be read, got %q", got)
	}
}

func TestReadDefaultFileFallsBackToDefaultFile(t *testing.T) {
	os.Unsetenv(DefaultFileEnv)
	if got := readDefaultFile(); got != nil {
		t.Errorf("expected nil when %s is absent, got %q", DefaultFile, got)
	}
}

func TestDefaultLayersReadsLayerPathsInSourceOrder(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first")
	second := filepath.Join(dir, "second")
	for _, p := range []string{first, second} {
		if err := os.WriteFile(p, []byte("{\n\tdebug\n}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(DefaultFileEnv, filepath.Join(dir, "missing"))

	layers := DefaultLayers([]byte("local"), []byte("{\n\tlayer "+first+"\n\tlayer "+second+"\n}\n"))
	if len(layers) != 4 {
		t.Fatalf("expected 4 layers, got %d", len(layers))
	}
	if layers[1].Name != "layer \""+first+"\"" || layers[2].Name != "layer \""+second+"\"" {
		t.Errorf("expected the layer paths in source order, got %q and %q", layers[1].Name, layers[2].Name)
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

func TestApplyNoLayersReturnsLocal(t *testing.T) {
	local := []byte(":80 {\n\trespond \"x\"\n}\n")
	merged, err := Apply(local)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if string(merged) != string(local) {
		t.Errorf("expected the local config back, got %q", merged)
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

func withWorktree(t *testing.T, dir string) {
	t.Helper()
	SetWorktree(dir)
	t.Cleanup(func() { SetWorktree("") })
}

func TestAdaptUsesEmbeddedLocalConfig(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "layers.caddy"), []byte(":8080 {\n\trespond \"site\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	withWorktree(t, dir)
	t.Setenv(DefaultFileEnv, filepath.Join(dir, "missing"))

	SetLocalConfig([]byte("{\n\tadmin off\n}\n"))
	t.Cleanup(func() { SetLocalConfig(nil) })

	cfg, _, err := Adapter{}.Adapt([]byte(":8080 {\n\trespond \"site\"\n}\n"), nil)
	if err != nil {
		t.Fatalf("Adapt: %v", err)
	}
	if !strings.Contains(string(cfg), "admin") && !strings.Contains(string(cfg), "apps") {
		t.Errorf("expected the embedded layer to be adapted, got:\n%s", cfg)
	}
}

func TestAdaptSkipsMissingDefaultLayer(t *testing.T) {
	dir := t.TempDir()
	withWorktree(t, dir)
	t.Setenv(DefaultFileEnv, filepath.Join(dir, "missing"))
	SetLocalConfig(nil)

	cfg, _, err := Adapter{}.Adapt([]byte(":8080 {\n\trespond \"site\"\n}\n"), nil)
	if err != nil {
		t.Fatalf("Adapt: %v", err)
	}
	if !strings.Contains(string(cfg), "apps") {
		t.Errorf("expected a config, got:\n%s", cfg)
	}
}

func TestAdaptExpandsConstsAndSigils(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "layers.caddy"), []byte(":8080 {\n\trespond \"site\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	withWorktree(t, dir)
	t.Setenv(DefaultFileEnv, filepath.Join(dir, "missing"))
	SetLocalConfig([]byte("{\n\tconst who world\n}\n\n(!base) {\n\trespond \"{who}\"\n}\n\n:8080 {\n\tbase\n}\n"))
	t.Cleanup(func() { SetLocalConfig(nil) })

	cfg, _, err := Adapter{}.Adapt([]byte(":8080 {\n\trespond \"site\"\n}\n"), nil)
	if err != nil {
		t.Fatalf("Adapt: %v", err)
	}
	if !strings.Contains(string(cfg), "world") {
		t.Errorf("expected the const and sigil to be expanded, got:\n%s", cfg)
	}
}

func TestReloadReadsTheWorktreeLayer(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "layers.caddy")
	if err := os.WriteFile(path, []byte(":8080 {\n\trespond \"one\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	withWorktree(t, dir)
	t.Setenv(DefaultFileEnv, filepath.Join(dir, "missing"))
	SetLocalConfig(nil)

	if err := Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
}

func TestReloadFailsOnMissingLayer(t *testing.T) {
	withWorktree(t, t.TempDir())
	if err := Reload(); err == nil {
		t.Fatal("expected an error for a missing layer")
	}
}
