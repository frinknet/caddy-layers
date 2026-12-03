# caddy-layers

A Caddy v2 plugin that builds a site's config from **layers of Caddyfile**
instead of one file. A trusted base layer is superimposed over the site's own
on-disk config, the merged text is adapted to Caddy JSON, and the result is
served. A layer that does not exist is skipped, not an error, so a site with no
config of its own still runs.

The plugin takes over the `caddyfile` adapter name, so no `--adapter` flag is
needed: `caddy run --config layers.caddy` is layered too. Caddy's own adapter
stays reachable as `caddyfile-native` for debugging an unlayered config, and the
plugin also registers an explicit `layers` adapter name.

## Layers

From highest to lowest precedence:

| # | Layer | Source | Read |
|---|-------|--------|------|
| 1 | **local** | `layers.SetLocalConfig` | in-process, set by the appliance |
| 2..n | **`layer <path>`** | each such global option, in source order | once, at adapt time |
| last | **default** | `DefaultFile` = `/etc/caddy/layers.caddy`, or `$LAYERS_CONFIG` | once, at adapt time |

- **local** is the appliance's trusted config. The plugin embeds nothing: the
  appliance calls `layers.SetLocalConfig` before the adapter runs. It carries the
  `layer ./layers.caddy` line that pulls in the on-disk site layer.
- **`layer <path>`** is a global option; each occurrence adds one successive
  lower layer, and the first one listed is the highest.
- **default** is the lowest layer. `LAYERS_CONFIG` overrides its path.

The on-disk site layer is `./layers.caddy` (`layers.LocalFile`), resolved under
the worktree root the `serve` command was given (`layers.SetWorktree`, so
`serve /srv/www` reads `/srv/www/layers.caddy`). It is the only file read at
runtime and the reload source: the watcher re-parses it and re-applies every
layer when it changes. A writable worktree therefore only lets a site break
itself, never the trusted config.

## Merge

`layers.Merge` combines two layers before adaptation, because Caddy rejects two
global options blocks and two site blocks for the same address:

- global options are appended into one block, so the base's options win;
- a base site block is appended to the user's block with the same address keys,
  unless the user's block already contains every line of the base's body (so a
  shared snippet or import is not duplicated);
- a base `*` block stands for every site, so a layer can add directives to all
  of them; an empty user layer takes the `*` block as-is;
- snippets and top-level `import`s a layer defines are carried over, so a snippet
  the base defines is available to a user block that imports it, and a user's own
  definition of a shared snippet wins.

Within a block the last occurrence of a directive wins, so the base layer takes
precedence and the user's own text is otherwise left intact. `layers.Apply`
superimposes a whole stack in order and skips empty layers.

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
and an explicit `import` is never touched. A top-level line is left alone: Caddy
resolves a top-level import before any snippet exists, so it can only name a
file.

## Reload

`layers.Watch` watches the on-disk layer with inotify (via `fsnotify`) and
re-applies every layer in-process when it changes; it never polls. The watch is
placed on the directory rather than the file so an atomic save (write temp +
rename) is still seen, and metadata-only events are ignored. A parse error is
logged and the last good config keeps serving. `layers.Reload` is the underlying
primitive and is also what the watcher calls; `Adapt` records the reload source
with `caddy.SetLastConfig` so a config reload re-parses the same file.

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