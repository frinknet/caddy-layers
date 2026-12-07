package layers

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/caddyserver/caddy/v2"
)

// layerSource is a named layer whose snippets are scanned for duplicates.
type layerSource struct {
	name    string
	data    []byte
	fs      LayerFileSystem
	baseDir string
}

// checkDuplicateSnippets resolves the file imports a layer stack names and
// reports any snippet defined more than once, with the file and line of each
// definition. It runs before adaptation so the error names the layer and file
// the duplicate came from instead of the merged text.
func checkDuplicateSnippets(sources []layerSource) error {
	origins := map[string][]string{}
	visited := map[string]bool{}
	queue := append([]layerSource(nil), sources...)

	for len(queue) > 0 {
		src := queue[0]
		queue = queue[1:]
		if visited[src.name] {
			continue
		}
		visited[src.name] = true

		parsed, err := parseFile(src.data, src.name)
		if err != nil {
			// let the adapter report the parse error with its own location
			continue
		}

		for _, block := range parsed.blocks {
			if !block.snippet() || !hasOptions(block.body) {
				continue
			}
			name := strings.TrimSuffix(strings.TrimPrefix(block.keys, "("), ")")
			key := strings.ToLower(name)
			origins[key] = append(origins[key], fmt.Sprintf("%s:%d", src.name, block.openLine))
		}

		for _, stmt := range parsed.imports {
			target := fileImportTarget(stmt)
			if target == "" {
				continue
			}
			fs, path, err := ResolveRelative(target, src.fs, src.baseDir)
			if err != nil {
				continue
			}
			// Key visited by the spec for backend-qualified imports so
			// base:foo.caddy and local:foo.caddy don't collide; for bare
			// paths key by the resolved absolute path so the same relative
			// name from different directories stays distinct.
			visitedKey := target
			if _, _, hasPrefix := strings.Cut(target, ":"); !hasPrefix {
				visitedKey = path
			}
			if visited[visitedKey] {
				continue
			}
			data, err := fs.ReadFile(path)
			if err != nil {
				continue
			}
			queue = append(queue, layerSource{target, data, fs, filepath.Dir(path)})
		}
	}

	var dups []string
	for key, locs := range origins {
		if len(locs) > 1 {
			dups = append(dups, fmt.Sprintf("%s (%s)", key, strings.Join(locs, ", ")))
		}
	}
	if len(dups) == 0 {
		return nil
	}
	sort.Strings(dups)
	return fmt.Errorf("duplicate snippet definition: %s", strings.Join(dups, "; "))
}

// fileImportTarget returns the file spec an import statement names, or "" when
// the import is a snippet reference (or a path that cannot be resolved). A spec
// may be <name>:path to use a non-local backend; a bare path defaults to local.
func fileImportTarget(stmt string) string {
	fields := strings.Fields(stmt)
	if len(fields) < 2 || fields[0] != "import" {
		return ""
	}
	target := fields[1]
	if strings.ContainsAny(target, "{}") {
		return ""
	}
	// A backend-qualified spec is always a file import. Check the package
	// registry first, then Caddy's module registry (caddy.fs.<name>) so a
	// backend registered in its own init() is still recognized even if the
	// package registry hasn't seen it yet.
	if name, _, ok := strings.Cut(target, ":"); ok && name != "" {
		if isRegisteredFilesystem(name) {
			return target
		}
		if _, err := caddy.GetModule("caddy.fs." + name); err == nil {
			return target
		}
	}
	if !strings.Contains(target, "/") {
		if _, err := os.Stat(target); err != nil {
			return ""
		}
	}
	return target
}
