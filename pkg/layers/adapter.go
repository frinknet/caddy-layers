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
	caddycmd "github.com/caddyserver/caddy/v2/cmd"
	"github.com/fsnotify/fsnotify"
	"go.uber.org/zap"
)

// DefaultFile is the config file of the lowest layer. It is superimposed over
// the local config and under the embedded one.
const DefaultFile = "/etc/caddy/layers.caddy"

// DefaultFileEnv overrides DefaultFile.
const DefaultFileEnv = "LAYERS_CONFIG"

// LocalFile is the on-disk layer the embedded local config pulls in through a
// `layer ./layers.caddy` line. It is the only file read at runtime, and it is
// the site's own content rather than trusted config, so a writable worktree only
// lets a site break itself. It is also the reload source: the watcher re-parses
// it and re-applies every layer.
//
// It is resolved under the worktree root serve was given ("." by default), so
// `serve /srv/www` reads /srv/www/layers.caddy.
const LocalFile = "./layers.caddy"

// localFile is the resolved absolute-or-relative path to the on-disk layer for
// the current worktree root. It is set by SetWorktree and defaults to LocalFile.
var localFile = LocalFile

// SetWorktree points the layer at root: the on-disk layer becomes
// root/layers.caddy. An empty root keeps the default (./layers.caddy). It is
// called once at startup by the serve command.
func SetWorktree(root string) {
	if root == "" || root == "." {
		localFile = LocalFile
		return
	}
	localFile = root + "/layers.caddy"
}

// Path returns the resolved on-disk layer path for the current worktree root.
func Path() string { return localFile }

// Layer is a named layer that is superimposed over the layers before it.
type Layer struct {
	Name string
	Data []byte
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

// Adapter adapts a layer to Caddy JSON after superimposing layer's
// layers over it. It is registered as the "layers" config adapter, so
// `caddy run --config layers.caddy --adapter layers` gives the layers
// priority over the local file.
type Adapter struct{}

// localConfig is the appliance's embedded config, set by the serve command
// before the adapter runs. It is the highest layer and carries the
// `layer ./layers.caddy` line that pulls in the on-disk site layer. The layer
// plugin itself does not embed it: that belongs to the appliance.
var localConfig []byte

// SetLocalConfig sets the embedded local config the adapter superimposes as the
// highest layer. It is called once at startup by the serve command.
func SetLocalConfig(cfg []byte) { localConfig = cfg }

// Adapt implements caddyconfig.Adapter.
func (Adapter) Adapt(body []byte, options map[string]any) ([]byte, []caddyconfig.Warning, error) {
	merged, err := Apply(body, DefaultLayers(localConfig, body)...)
	if err != nil {
		return nil, nil, err
	}

	// resolve `const` directives on the merged token stream before the native
	// caddyfile adapter runs, so they are plain strings by the time it sees them
	merged, err = ExpandConsts(merged)
	if err != nil {
		return nil, nil, err
	}

	if nativeAdapter == nil {
		return nil, nil, fmt.Errorf("the caddyfile config adapter is not registered")
	}

	// record the reload source so a SIGUSR1 (if one ever arrives) re-parses
	// ./layers.caddy and re-applies the layers, without any runtime command
	caddy.SetLastConfig(localFile, "caddyfile", func(file, adapter string) error {
		cfg, _, _, err := caddycmd.LoadConfig(file, adapter)
		if err != nil {
			return err
		}
		return caddy.Load(cfg, true)
	})

	return nativeAdapter.Adapt(merged, options)
}

// Watch hot-reloads the config in-process when localFile changes, using
// inotify (fsnotify) rather than polling. It is the appliance's only reload
// path: no command, no signal, no external process. It blocks until the
// process exits, so callers run it in a goroutine. A parse error is logged
// and the last good config is kept serving.
func Watch() {
	logger := func() *zap.Logger {
		return caddy.Log().Named("layer").With(zap.String("file", localFile))
	}

	if _, err := os.Stat(localFile); err != nil {
		logger().Warn("cannot read layer; not watching", zap.Error(err))
		return
	}

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		logger().Warn("cannot create inotify watcher; not watching", zap.Error(err))
		return
	}
	defer watcher.Close()

	// watch the directory, not the file: an atomic save (write temp +
	// rename over the target) replaces the inode, and a watch on the old
	// inode would never fire again. Watching the parent catches the rename
	// and the create of the new file.
	dir := filepath.Dir(localFile)
	if err := watcher.Add(dir); err != nil {
		logger().Warn("cannot watch layer directory; not watching", zap.Error(err), zap.String("dir", dir))
		return
	}

	logger().Info("watching layer for changes")

	for {
		select {
		case ev, ok := <-watcher.Events:
			if !ok {
				return
			}
			if ev.Name != localFile {
				continue
			}
			// only react to events that can change the file's content;
			// chmod and other metadata-only events are ignored
			if ev.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename|fsnotify.Remove) == 0 {
				continue
			}
			logger().Info("layer changed; reloading")
			if err := Reload(); err != nil {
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

// Reload re-adapts the embedded layer stack over the on-disk layer and loads
// the result in-process. It mirrors the adapter's Adapt path so a reload sees
// exactly what a cold start would. It is the appliance's reload primitive: the
// `reload` command and the watcher both call it, and neither shells out.
func Reload() error {
	body, err := os.ReadFile(localFile)
	if err != nil {
		return err
	}
	merged, err := Apply(body, DefaultLayers(localConfig, body)...)
	if err != nil {
		return err
	}
	merged, err = ExpandConsts(merged)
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
	return caddy.Load(cfg, false)
}

// DefaultLayers returns the layers the adapter superimposes over local, in
// order: local first (highest), then any `layer <path>` global options declared
// in body, then the default file (lowest). local is the appliance's embedded
// config; it carries the `layer ./layers.caddy` line that pulls in the on-disk
// site layer.
//
// The paths come from body rather than from the adapter's options parameter:
// Caddy's options parameter carries command-line options, not the Caddyfile's
// global options block, so the `layer` global option is read back out of the
// config text itself.
func DefaultLayers(local, body []byte) []Layer {
	layers := []Layer{{Name: "local", Data: local}}
	for _, path := range layerPaths(body) {
		layers = append(layers, Layer{Name: "layer " + strconv.Quote(path), Data: readFile(path)})
	}
	return append(layers, Layer{Name: "default", Data: readDefaultFile()})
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

// Apply superimposes each layer over local, in order, so that later layers take
// precedence over earlier ones. Empty layers are skipped. Each layer is
// normalized after it is merged, so a sigil-marked name defined in any layer is
// usable bare in any layer, and an explicit import stays the same text.
func Apply(local []byte, layers ...Layer) ([]byte, error) {
	merged := local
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
	return ExpandSigils(merged)
}

// readDefaultFile returns the default layer, or nil when there is none. A
// missing file is not an error: the layer is simply skipped.
func readDefaultFile() []byte {
	path := os.Getenv(DefaultFileEnv)
	if path == "" {
		path = DefaultFile
	}
	return readFile(path)
}

// readFile returns the layer at path, or nil when it cannot be read. A missing
// layer file is not an error: the layer is simply skipped, with a warning.
func readFile(path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		caddy.Log().Named("layer").Warn("cannot read layer; skipping",
			zap.String("file", path), zap.Error(err))
		return nil
	}
	return data
}
