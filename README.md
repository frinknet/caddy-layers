# caddy-layers

A Caddy v2 plugin that serves a site from **layers of Caddyfile config**
instead of a single file. A base layer (the appliance's trusted config) is
superimposed over the site's own on-disk config, and the result is adapted to
Caddy JSON and served. A missing layer is skipped, not an error, so a site with
no config of its own still runs.

The plugin takes over the `caddyfile` adapter name, so no `--adapter` flag is
needed: `caddy run --config Archetype` is layered too.

## Layers

From highest to lowest precedence:

1. **local** — the appliance's embedded config. The layer plugin itself embeds
   nothing; the appliance calls `layers.SetLocalConfig` before the adapter runs.
   It carries the `layer ./Archetype` line that pulls in the on-disk site layer.
2. **`layer <path>`** — each global option of that name adds one successive
   lower layer, in source order. The first one listed is the highest.
3. **default** — `DefaultFile` (`/etc/Archetype`), overridable with
   `ARCHETYPE_CONFIG`. This is the lowest layer.

The on-disk site layer is `LocalFile` (`./Archetype`), resolved under the
worktree root the `serve` command was given (`layers.SetWorktree`). It is the
only file read at runtime and the reload source: the watcher re-parses it and
re-applies every layer when it changes.

## Merge

`layers.Merge` combines two layers before adaptation, because Caddy rejects two
global options blocks and two site blocks for the same address:

- global options are appended into one block (last wins);
- a base site block is appended to the user's block with the same address keys,
  unless the user's block already contains every line of the base's body (so a
  shared snippet or import is not duplicated);
- a base `*` block stands for every site, so a layer can add directives to all
  of them; an empty user layer takes the `*` block as-is;
- snippets and top-level `import`s a layer defines are carried over, so a
  snippet the base defines is available to a user block that imports it, and a
  user's own definition of a shared snippet wins.

Within a block the last occurrence of a directive wins, so the base layer takes
precedence and the user's own text is otherwise left intact.

## Consts

`layers.ExpandConsts` resolves `const` directives on the token stream before the
native caddyfile adapter runs. A const is a compile-time name/value pair
substituted as raw text into the block that declares it and every block nested
inside it. Both an inline form (`const site example.com`) and a block form
(`const { ... }`) are accepted, and a value may reference an earlier const with
`{key}`. A const declared at the top level or in the global options block is
inherited by every site block; a const declared inside a site or handler block
stays scoped to that block. An undeclared `{name}` is left untouched, so Caddy
placeholders such as `{host}` and `{query.domain}` keep working.

## Reload

`layers.Watch` watches the on-disk layer with inotify (via `fsnotify`) and
re-applies every layer in-process when it changes; it never polls. The watch is
placed on the directory rather than the file so an atomic save (write temp +
rename) is still seen. A parse error is logged and the last good config keeps
serving. `layers.Reload` is the underlying primitive and is also what the
watcher calls.

## Layout

- `layers.go` — the plugin entry point. Its `init()` calls `layers.Register()`,
  which wires the adapters and the `layer` global option into Caddy.
- `pkg/layers/` — the plugin:
  - `adapter.go` — the config adapter, the layer stack, and the inotify reload watcher;
  - `merge.go` — superimposing two layers;
  - `const.go` — `const` expansion.
- `test/` — `unit.sh` (canonical unit layer) and `e2e.sh` (canonical e2e layer).
- `www/` — the shipped demo site and Caddyfile.

## Build

The image is built by `./build.sh`, which derives the tag from `NOTICE` and
produces `<slug>:test`. It is a multi-stage build: assets, Caddy via
`xcaddy --replace` at the local tree, then a scratch composition with the Caddy
binary, `toybox`, certificates, timezone data, licenses, and `www/`. The
builder image is `caddy:2.11.9-builder-alpine`; the `go` directive tracks the
image's Go version.

## Test

Both layers run inside the builder container; no host Go toolchain is used.

    sh test/unit.sh     # gofmt -l . && go vet ./... && go test -timeout=120s ./...
    ./build.sh          # build <slug>:test
    sh test/e2e.sh      # run the image against test/e2e/fixtures, compare exact bytes

The e2e harness starts `<slug>:test` with each fixture's `Archetype` mounted at
`/etc/Archetype` and its `www/` at `/srv/www`, publishes the fixture port on the
host, and compares exact bytes with `curl`. It also checks that the image
resolves the same Caddy version as `go.mod` and that deliberately broken
Caddyfiles are rejected by `caddy validate`.

## License

MIT-T. See `LICENSE` and `NOTICE`.