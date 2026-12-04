# caddy-layers

A Caddy v2 plugin that builds a site's config from **layers of Caddyfile**
instead of one file. The layers a config names with `layer` global options are
superimposed over it, the merged text is adapted to Caddy JSON, and the result is
served. A layer that does not exist is skipped, not an error, so a config whose
layers are missing still runs.

The plugin takes over the `caddyfile` adapter name, so no `--adapter` flag is
needed: `caddy run --config layers.caddy` is layered too. Caddy's own adapter
stays reachable as `caddyfile-native` for debugging an unlayered config, and the
plugin also registers an explicit `layers` adapter name.

## Layers

A config is layered only by the `layer <path>` global options it declares. Each
occurrence names one successive lower layer, in source order; the first listed
is the highest. There is no built-in file name and no implicit default layer: a
config with no `layer` lines is served as-is.

The plugin embeds nothing and names no file itself. The appliance decides what
config to load and passes it to the adapter; the reload source is whatever
`layer` paths that config names (see Reload).

## Merge

`layers.Merge` combines two layers before adaptation, because Caddy rejects two
global options blocks and two site blocks for the same address:

- global options are appended into one block, so the base's options win;
- a base site block is appended to the user's block with the same address keys,
  unless the user's block already contains every line of the base's body (so a
  shared snippet or import is not duplicated);
- a base `*` block stands for every site; it is kept as its own block and folded
  into every site after adaptation (see below), so it reaches sites defined in any
  layer and sites pulled in through an import alike;
- snippets and top-level `import`s a layer defines are carried over, so a snippet
  the base defines is available to a user block that imports it, and a user's own
  definition of a shared snippet wins.

Within a block the last occurrence of a directive wins, so the base layer takes
precedence and the user's own text is otherwise left intact. `layers.Apply`
superimposes a whole stack in order and skips empty layers.

A `*` block is absorbed into every site once the config is adapted to JSON, so
the served config never carries a catch-all block of its own. Because this runs
after the native caddyfile adapter has resolved every `import`, a site pulled in
through a top-level sigil reference receives the `*` directives too, which a
text-level merge could not reach. On a clash the `*` block wins: a header key it
sets overrides the site's, and any other directive of the same kind replaces the
site's.

## Consts

`layers.ExpandConsts` resolves `const` directives on the token stream before the
native caddyfile adapter runs. A const is a compile-time name/value pair
substituted as raw text into the block that declares it and every block nested
inside it. Both an inline form and a block form are accepted:

```caddyfile
const site example.com
const root /srv/www/{site}

const {
    site example.com
    root /srv/www/{site}
}
```

A value may reference an earlier const with `{key}`, and references settle to a
fixed point, so `root /srv/www/{site}` becomes `/srv/www/example.com`. A const
declared at the top level or in the global options block is inherited by every
site block; a const declared inside a site or handler block stays scoped to that
block, so sibling sites never see each other's consts. An undeclared `{name}` is
left untouched, so Caddy placeholders such as `{host}` and `{query.domain}` keep
working.

## Sigils

A snippet definition marked with `!` can be pulled in without the `import`
keyword. The sigil is stripped from the definition, and a line holding only the
name inside a block becomes an import:

```caddyfile
(!app:base) {
    root * /srv/www
    file_server
}

:80 {
    app:base
}
```

`layers.ExpandSigils` runs on the merged config, after `Merge` and before
`ExpandConsts`, so a name marked in any layer is usable bare in any layer. Only
marked names are rewritten, so a stray line is still the error it always was,
and an explicit `import` is never touched. A top-level reference works too, as
long as the merged config defines the snippet before it: `Merge` carries snippets
above the user's own statements, so the import resolves.

## Reload

`layers.Watch(configPath)` watches the original config file **and** every file it
names with `layer`, using inotify (via `fsnotify`), and re-applies every layer
in-process when any of them changes; it never polls. The plugin runs its own
watcher rather than relying on Caddy's, so a reload is always in-process. The
watch is placed on the directories rather than the files so an atomic save
(write temp + rename) is still seen, and metadata-only events are ignored. A
parse error is logged and the last good config keeps serving.
`layers.Reload(configPath)` is the underlying primitive and is also what the
watcher calls; both re-adapt the config at `configPath`. The appliance passes
the config path in, so the plugin never hardcodes a file name.

## Layout

- `layers.go` — the plugin entry point. Its `init()` calls `layers.Register()`,
  which wires the adapters and the `layer` global option into Caddy.
- `pkg/layers/` — the plugin:
  - `adapter.go` — registration, the config adapter, the layer stack, and the
    inotify reload watcher;
  - `merge.go` — superimposing two layers;
  - `const.go` — `const` expansion;
  - `sigil.go` — the `!` snippet marker and bare-name imports.
- `test/` — `unit.sh` (canonical unit layer) and `e2e.sh` (canonical e2e layer).
- `www/` — the shipped demo site and Caddyfile.

## Build

The image is built by `./build.sh`, which derives the tag from `NOTICE` and
produces `<slug>:test`. It is a multi-stage build: assets, Caddy via
`xcaddy --replace` at the local tree, then a scratch composition with the Caddy
binary, `toybox`, certificates, timezone data, licenses, and `www/`. The builder
image is `caddy:2.11.9-builder-alpine`; the `go` directive tracks the image's Go
version.

## Test

Both layers run inside the builder container; no host Go toolchain is used.

    sh test/unit.sh     # gofmt -l . && go vet ./... && go test -timeout=120s ./...
    ./build.sh          # build <slug>:test
    sh test/e2e.sh      # run the image against test/e2e/fixtures, compare exact bytes

The e2e harness starts `<slug>:test` with each fixture's `layers.caddy` mounted at
`/etc/caddy/layers.caddy` and its `www/` at `/srv/www`, publishes the fixture
ports on the host, and compares exact bytes with `curl`. It prints `PASS:` or
`FAIL:` per check and `e2e: PASS` or `e2e: FAIL` at the end. It also checks that
the image resolves the same Caddy version as `go.mod` and that deliberately
broken Caddyfiles are rejected by `caddy validate`.

## License

MIT-T. See `LICENSE` and `NOTICE`.