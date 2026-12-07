package layers

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/caddyserver/caddy/v2"
)

// LayerFileSystem is a read-only filesystem for loading config layers and
// imports at adapt time. It is intentionally decoupled from caddyhttp so
// adapt-time loading does not depend on request-bound state.
type LayerFileSystem interface {
	// Open opens the named file for reading.
	Open(path string) (io.ReadCloser, error)
	// ReadFile reads the named file and returns its contents.
	ReadFile(path string) ([]byte, error)
}

var (
	filesystemsMu sync.Mutex
	filesystems   = make(map[string]LayerFileSystem)

	// LocalFS is the default local OS filesystem, used when no backend
	// prefix is given in a spec.
	LocalFS LayerFileSystem = localFS{}
)

type localFS struct{}

func (localFS) Open(path string) (io.ReadCloser, error) {
	return os.Open(path)
}

func (localFS) ReadFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func init() {
	RegisterFilesystem("local", LocalFS)
}

// RegisterFilesystem registers a read-only filesystem under the given name.
// Modules with IDs like caddy.fs.<name> should call this in their init().
func RegisterFilesystem(name string, fs LayerFileSystem) {
	filesystemsMu.Lock()
	defer filesystemsMu.Unlock()
	filesystems[name] = fs
}

// isRegisteredFilesystem reports whether a name is registered in the
// package-level filesystem registry.
func isRegisteredFilesystem(name string) bool {
	filesystemsMu.Lock()
	defer filesystemsMu.Unlock()
	_, ok := filesystems[name]
	return ok
}

// Resolve splits a spec into a filesystem and path. A spec of the form
// <name>:path resolves <name> against registered filesystems (including
// Caddy modules registered under caddy.fs.<name>); a bare path with no
// prefix uses the local OS filesystem. An unknown backend name is an error.
func Resolve(spec string) (LayerFileSystem, string, error) {
	name, path, hasPrefix := strings.Cut(spec, ":")
	if !hasPrefix || name == "" {
		return LocalFS, spec, nil
	}

	filesystemsMu.Lock()
	fs, ok := filesystems[name]
	filesystemsMu.Unlock()
	if ok {
		return fs, path, nil
	}

	// Not in the package registry; check Caddy's module registry for
	// a caddy.fs.<name> module.
	mi, err := caddy.GetModule("caddy.fs." + name)
	if err != nil {
		return nil, "", fmt.Errorf("no such filesystem: %s", name)
	}
	instance := mi.New()
	fs, ok = instance.(LayerFileSystem)
	if !ok {
		return nil, "", fmt.Errorf("caddy.fs.%s does not implement LayerFileSystem", name)
	}

	// Cache for next time.
	RegisterFilesystem(name, fs)
	return fs, path, nil
}

// ResolveRelative resolves a spec against a base directory. If the spec has
// no backend prefix (or is local:-prefixed) and is not absolute, it is joined
// with baseDir. Other backend-qualified specs are resolved as-is.
func ResolveRelative(spec string, fallbackFS LayerFileSystem, baseDir string) (LayerFileSystem, string, error) {
	fs, path, err := Resolve(spec)
	if err != nil {
		return nil, "", err
	}
	if fallbackFS != nil {
		fs = fallbackFS
	}
	// Join relative paths with baseDir for bare and local:-prefixed specs,
	// since they refer to the local filesystem relative to the enclosing file.
	name, _, hasPrefix := strings.Cut(spec, ":")
	if !hasPrefix || name == "local" {
		if !filepath.IsAbs(path) && baseDir != "" {
			path = filepath.Join(baseDir, path)
		}
	}
	return fs, path, nil
}

// ensure LocalFS implements LayerFileSystem.
var _ LayerFileSystem = LocalFS
