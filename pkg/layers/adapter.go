package layers

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	_ "unsafe"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig"
	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/fsnotify/fsnotify"
	"go.uber.org/zap"
)

// Layer is a named layer that is superimposed over the layers before it.
type Layer struct {
	Name string
	Data []byte
	// fs is the filesystem the layer was read from (local if unset).
	fs LayerFileSystem
	// baseDir is the directory of the layer file, for resolving relative imports.
	baseDir string
}

//go:linkname configAdapters github.com/caddyserver/caddy/v2/caddyconfig.configAdapters
var configAdapters map[string]caddyconfig.Adapter

// nativeAdapter is the config adapter caddy registered for a layer, kept so
// that the layered adapter can delegate to it without recursion.
var nativeAdapter caddyconfig.Adapter

// Register wires the layer plugin into Caddy's registries. It is called once
// from the root package's init(), which is the plugin entry point, so that the
// registrations live in the main thing rather than in this package's init.
// It is safe to call more than once: the registrations are idempotent.
func Register() {
	native := requireLayerAdapter(configAdapters)

	caddyconfig.RegisterAdapter("layers", Adapter{})
	nativeAdapter = native
	// keep caddy's own adapter reachable for debugging an unlayered config
	configAdapters["caddyfile-native"] = nativeAdapter

	// take over the default name so that no --adapter flag is needed: plain
	// `caddy run --config layers.caddy` is layered too
	configAdapters["caddyfile"] = Adapter{}

	// `layer <path>` is a global option: each occurrence adds a successive
	// lower layer. The adapter reads the collected paths back out of the
	// parsed options under the "layer" key.
	httpcaddyfile.RegisterGlobalOption("layer", parseLayerOption)
}

// parseLayerOption handles the `layer <path>` global option. It builds on what
// an earlier `layer` option in the same config produced, so multiple lines
// accumulate in source order: the first one listed is the highest layer.
func parseLayerOption(d *caddyfile.Dispenser, existing any) (any, error) {
	d.Next() // consume option name

	if !d.Next() {
		return nil, d.ArgErr()
	}
	path := d.Val()
	if path == "" {
		return nil, d.ArgErr()
	}

	paths, _ := existing.([]string)
	return append(paths, path), nil
}

func requireLayerAdapter(adapters map[string]caddyconfig.Adapter) caddyconfig.Adapter {
	if adapters == nil {
		panic("layers: caddy's config adapter registry is unavailable; the caddy version is incompatible")
	}
	native := adapters["caddyfile"]
	if native == nil {
		panic("layers: caddy's caddyfile config adapter is unavailable; the caddy version is incompatible")
	}
	return native
}

// Adapter adapts a config to Caddy JSON after superimposing the layers its
// `layer <path>` global options name over it. It is registered as the "layers"
// config adapter, so `caddy run --config layers.caddy --adapter layers` gives
// the layers priority over the config body.
type Adapter struct{}

// Adapt implements caddyconfig.Adapter.
func (Adapter) Adapt(body []byte, options map[string]any) ([]byte, []caddyconfig.Warning, error) {
	merged, err := Apply(body, layerStack(body)...)
	if err != nil {
		return nil, nil, err
	}

	if nativeAdapter == nil {
		return nil, nil, fmt.Errorf("the caddyfile config adapter is not registered")
	}

	adapted, warnings, err := nativeAdapter.Adapt(merged, options)
	if err != nil {
		return nil, nil, err
	}
	// fold the `*` block into every site now that imports are resolved, so a
	// site pulled in through a top-level sigil reference gets the `*` directives
	adapted, err = absorbStar(adapted)
	if err != nil {
		return nil, nil, err
	}
	return adapted, warnings, nil
}

// layerStack builds the layers named by the `layer` global options in body, in
// source order. A path that cannot be read yields a nil-data layer, which Apply
// skips.
func layerStack(body []byte) []Layer {
	specs := layerPaths(body)
	layers := make([]Layer, 0, len(specs))
	for _, spec := range specs {
		fs, path, err := Resolve(spec)
		var data []byte
		if err == nil {
			data, err = fs.ReadFile(path)
		}
		if err != nil {
			caddy.Log().Named("layer").Warn("cannot read layer; skipping",
				zap.String("spec", spec), zap.Error(err))
			layers = append(layers, Layer{Name: "layer " + strconv.Quote(spec)})
			continue
		}
		layers = append(layers, Layer{
			Name:    "layer " + strconv.Quote(spec),
			Data:    data,
			fs:      fs,
			baseDir: filepath.Dir(path),
		})
	}
	return layers
}

// layerPaths returns the `layer <path>` global options declared in body, in
// source order. Only the leading global options block is scanned; a `layer`
// line inside a site block is not a global option.
func layerPaths(body []byte) []string {
	tokens, err := caddyfile.Tokenize(body, "layer")
	if err != nil || len(tokens) == 0 || tokens[0].Text != "{" {
		return nil
	}
	end := matchBrace(tokens, 0)
	if end < 0 {
		return nil
	}
	var paths []string
	for i := 1; i < end; i++ {
		if tokens[i].Text != "layer" {
			continue
		}
		if i+1 < end {
			paths = append(paths, tokens[i+1].Text)
			i++
		}
	}
	return paths
}

// Apply superimposes each layer over base, in order, so that later layers take
// precedence over earlier ones. Empty layers are skipped. Each layer is
// normalized after it is merged, so a sigil-marked name defined in any layer is
// usable bare in any layer, and an explicit import stays the same text.
func Apply(base []byte, layers ...Layer) ([]byte, error) {
	sources := make([]layerSource, 0, len(layers)+1)
	sources = append(sources, layerSource{"configuration", base, LocalFS, ""})
	for _, layer := range layers {
		if len(bytes.TrimSpace(layer.Data)) == 0 {
			continue
		}
		fs := layer.fs
		if fs == nil {
			fs = LocalFS
		}
		sources = append(sources, layerSource{layer.Name, layer.Data, fs, layer.baseDir})
	}
	if err := checkDuplicateSnippets(sources); err != nil {
		return nil, err
	}

	merged := base
	for _, layer := range layers {
		if len(bytes.TrimSpace(layer.Data)) == 0 {
			continue
		}
		next, err := Merge(merged, layer.Data)
		if err != nil {
			return nil, fmt.Errorf("%s layer: %w", layer.Name, err)
		}
		merged = next
	}
	return merged, nil
}

// Watch hot-reloads the config in-process when the original config or any
// layer file it names changes, using inotify (fsnotify) rather than polling.
// It watches the config path the appliance passes in plus every path that
// config names with `layer`, so there is no hardcoded file. It blocks until
// the process exits, so callers run it in a goroutine. A parse error is logged
// and the last good config is kept serving.
func Watch(configPath string) {
	logger := func() *zap.Logger {
		return caddy.Log().Named("layer")
	}

	body, err := os.ReadFile(configPath)
	if err != nil {
		logger().Warn("cannot read config; not watching", zap.Error(err), zap.String("file", configPath))
		return
	}

	paths := []string{configPath}
	for _, spec := range layerPaths(body) {
		fs, path, err := Resolve(spec)
		if err != nil {
			logger().Warn("cannot resolve layer spec; not watching",
				zap.Error(err), zap.String("spec", spec))
			continue
		}
		// Non-local backends cannot be watched with inotify.
		if _, ok := fs.(localFS); !ok {
			continue
		}
		paths = append(paths, path)
	}

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		logger().Warn("cannot create inotify watcher; not watching", zap.Error(err))
		return
	}
	defer watcher.Close()

	// watch the directories, not the files: an atomic save (write temp +
	// rename over the target) replaces the inode, and a watch on the old
	// inode would never fire again. Watching the parent catches the rename
	// and the create of the new file.
	watched := map[string]bool{}
	for _, path := range paths {
		dir := filepath.Dir(path)
		if watched[dir] {
			continue
		}
		watched[dir] = true
		if err := watcher.Add(dir); err != nil {
			logger().Warn("cannot watch directory; skipping", zap.Error(err), zap.String("dir", dir))
		}
	}

	logger().Info("watching config and layers for changes", zap.Strings("files", paths))

	for {
		select {
		case ev, ok := <-watcher.Events:
			if !ok {
				return
			}
			if !contains(paths, ev.Name) {
				continue
			}
			// only react to events that can change the file's content;
			// chmod and other metadata-only events are ignored
			if ev.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename|fsnotify.Remove) == 0 {
				continue
			}
			logger().Info("config or layer changed; reloading", zap.String("file", ev.Name))
			if err := Reload(configPath); err != nil {
				logger().Error("reload failed; keeping last config", zap.Error(err))
			}
		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			logger().Error("watcher error", zap.Error(err))
		}
	}
}

// Reload re-adapts the config at configPath over the layers it names and
// loads the result in-process. It mirrors the adapter's Adapt path so a reload
// sees exactly what a cold start would. It is the appliance's reload
// primitive: the `reload` command and the watcher both call it, and neither
// shells out.
func Reload(configPath string) error {
	body, err := os.ReadFile(configPath)
	if err != nil {
		return err
	}
	merged, err := Apply(body, layerStack(body)...)
	if err != nil {
		return err
	}
	if nativeAdapter == nil {
		return fmt.Errorf("the caddyfile config adapter is not registered")
	}
	cfg, _, err := nativeAdapter.Adapt(merged, nil)
	if err != nil {
		return err
	}
	cfg, err = absorbStar(cfg)
	if err != nil {
		return err
	}
	return caddy.Load(cfg, false)
}

// contains reports whether list holds name.
func contains(list []string, name string) bool {
	for _, item := range list {
		if item == name {
			return true
		}
	}
	return false
}

// readFile returns the layer at spec, or nil when it cannot be read. A spec
// may be <name>:path to use a non-local backend; a bare path defaults to the
// local OS filesystem. A missing layer file is not an error: the layer is
// simply skipped, with a warning.
func readFile(spec string) []byte {
	fs, path, err := Resolve(spec)
	if err != nil {
		caddy.Log().Named("layer").Warn("cannot resolve layer spec; skipping",
			zap.String("spec", spec), zap.Error(err))
		return nil
	}
	data, err := fs.ReadFile(path)
	if err != nil {
		caddy.Log().Named("layer").Warn("cannot read layer; skipping",
			zap.String("spec", spec), zap.String("file", path), zap.Error(err))
		return nil
	}
	return data
}
