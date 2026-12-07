package layers

import (
	"io"
	"strings"
	"testing"
)

// memFS is an in-memory read-only filesystem for tests.
type memFS struct {
	data map[string]string
}

func (m *memFS) Open(path string) (io.ReadCloser, error) {
	_, ok := m.data[path]
	if !ok {
		return nil, &fsNotExist{path: path}
	}
	return io.NopCloser(strings.NewReader(m.data[path])), nil
}

func (m *memFS) ReadFile(path string) ([]byte, error) {
	data, ok := m.data[path]
	if !ok {
		return nil, &fsNotExist{path: path}
	}
	return []byte(data), nil
}

type fsNotExist struct {
	path string
}

func (e *fsNotExist) Error() string {
	return "fs: " + e.path + ": no such file or directory"
}

func TestResolveBarePathDefaultsToLocal(t *testing.T) {
	fs, path, err := Resolve("/etc/caddy/layers.caddy")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if fs != LocalFS {
		t.Errorf("expected LocalFS for bare path, got %T", fs)
	}
	if path != "/etc/caddy/layers.caddy" {
		t.Errorf("expected path unchanged, got %q", path)
	}
}

func TestResolveBackendQualified(t *testing.T) {
	fs := &memFS{data: map[string]string{"layers/base.caddy": ":8080 {\n\trespond \"x\"\n}\n"}}
	RegisterFilesystem("testfs", fs)

	gotFS, path, err := Resolve("testfs:layers/base.caddy")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if gotFS != fs {
		t.Errorf("expected the registered filesystem, got %T", gotFS)
	}
	if path != "layers/base.caddy" {
		t.Errorf("expected path %q, got %q", "layers/base.caddy", path)
	}

	data, err := gotFS.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != ":8080 {\n\trespond \"x\"\n}\n" {
		t.Errorf("unexpected contents: %q", data)
	}
}

func TestResolveUnknownBackendIsError(t *testing.T) {
	_, _, err := Resolve("nofs:path/caddy")
	if err == nil {
		t.Fatal("expected an error for an unknown backend")
	}
	if !strings.Contains(err.Error(), "no such filesystem") {
		t.Errorf("expected 'no such filesystem' error, got: %v", err)
	}
}

func TestResolveRelativeBarePath(t *testing.T) {
	fs, path, err := ResolveRelative("sub/import.caddy", LocalFS, "/etc/caddy")
	if err != nil {
		t.Fatalf("ResolveRelative: %v", err)
	}
	if fs != LocalFS {
		t.Errorf("expected LocalFS, got %T", fs)
	}
	if path != "/etc/caddy/sub/import.caddy" {
		t.Errorf("expected joined path, got %q", path)
	}
}

func TestResolveRelativeAbsolutePath(t *testing.T) {
	_, path, err := ResolveRelative("/etc/caddy/sub/import.caddy", LocalFS, "/etc/caddy")
	if err != nil {
		t.Fatalf("ResolveRelative: %v", err)
	}
	if path != "/etc/caddy/sub/import.caddy" {
		t.Errorf("expected absolute path unchanged, got %q", path)
	}
}

func TestResolveRelativeBackendQualified(t *testing.T) {
	fs := &memFS{data: map[string]string{"base/import.caddy": ":8081 {\n}\n"}}
	RegisterFilesystem("memfs", fs)

	gotFS, path, err := ResolveRelative("memfs:base/import.caddy", nil, "/etc/caddy")
	if err != nil {
		t.Fatalf("ResolveRelative: %v", err)
	}
	if gotFS != fs {
		t.Errorf("expected memfs, got %T", gotFS)
	}
	if path != "base/import.caddy" {
		t.Errorf("expected backend path unchanged, got %q", path)
	}
}

func TestRegisterFilesystemOverwrites(t *testing.T) {
	first := &memFS{data: map[string]string{"a": "1"}}
	second := &memFS{data: map[string]string{"a": "2"}}
	RegisterFilesystem("dupf", first)
	RegisterFilesystem("dupf", second)

	fs, _, err := Resolve("dupf:a")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if fs != second {
		t.Errorf("expected the second registration to win")
	}
}
