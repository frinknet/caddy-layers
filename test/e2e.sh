#!/bin/sh
# e2e test runner — runs the <slug>:test image against the fixtures in
# test/e2e/fixtures and compares exact bytes with curl.
#
# Each fixture directory holds:
#   layers.caddy   the config the image loads (mounted at /etc/caddy/layers.caddy)
#   www/        the document root (mounted at /srv/www)
#   expected/   files whose bytes must match the served response
#   expected_headers  optional "Name: value" lines that must be in the response
#   broken.caddy      optional config that `caddy validate` must reject
#   expected_error    optional lines that must appear in the validate output
#   mounts      optional lines of "src:dst" extra bind mounts (e.g. a layer file)
#   ports       optional lines of "host:container" extra published ports
#
# The image's default config path is /etc/caddy/layers.caddy, so every fixture exercises
# the lowest (default) layer and the `caddyfile` adapter the plugin takes over.
set -u

IMAGE=$(sed -n 's/^Caddy Plugin: //p' ./NOTICE):test
PORT=8080
BASE=http://127.0.0.1:$PORT
WORK=$(mktemp -d)
PASS=0
FAIL=0

cleanup() {
  docker rm -f e2e-layer >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT INT TERM

fail() {
  echo "FAIL: $*"
  FAIL=$((FAIL + 1))
}

pass() {
  echo "PASS: $*"
  PASS=$((PASS + 1))
}

# extra_args <dir> <mode>  mode is "run" or "validate"
extra_args() {
  dir=$1
  mode=$2
  if [ -e "$dir/mounts" ]; then
    while IFS= read -r m; do
      [ -n "$m" ] || continue
      printf -- '-v %s ' "$PWD/$dir/${m%%:*}:${m#*:}"
    done < "$dir/mounts"
  fi
  if [ "$mode" = run ] && [ -e "$dir/ports" ]; then
    while IFS= read -r p; do
      [ -n "$p" ] || continue
      printf -- '-p 127.0.0.1:%s ' "$p"
    done < "$dir/ports"
  fi
}

# run_fixture <name>
run_fixture() {
  name=$1
  dir=test/e2e/fixtures/$name
  cname=e2e-layer

  docker rm -f "$cname" >/dev/null 2>&1 || true

  # shellcheck disable=SC2046
  arch=""
  [ -e "$dir/layers.caddy" ] && arch="-v $PWD/$dir/layers.caddy:/etc/caddy/layers.caddy"
  docker run -d --name "$cname" --no-healthcheck \
    -p 127.0.0.1:$PORT:80 \
    -v "$PWD/$dir/www":/srv/www \
    $arch \
    $(extra_args "$dir" run) \
    "$IMAGE" run --config /etc/caddy/layers.caddy --adapter caddyfile \
    >/dev/null 2>&1 || { fail "$name: container failed to start"; return; }

  # wait for the server to answer
  i=0
  while [ $i -lt 50 ]; do
    if curl -fsS -o /dev/null "$BASE/" 2>/dev/null; then break; fi
    i=$((i + 1))
    sleep 0.2
  done
  if [ $i -ge 50 ]; then
    fail "$name: server did not become ready"
    docker logs "$cname" 2>&1 | tail -5
    return
  fi

  # compare exact bytes for every expected file
  for exp in "$dir"/expected/*; do
    [ -e "$exp" ] || continue
    rel=${exp#"$dir"/expected/}
    got="$WORK/$name-$rel"
    if ! curl -fsS "$BASE/$rel" -o "$got" 2>/dev/null; then
      fail "$name: GET /$rel failed"
      continue
    fi
    if ! cmp -s "$got" "$exp"; then
      fail "$name: /$rel bytes differ"
      echo "--- expected ---"; cat "$exp"
      echo "--- got ---"; cat "$got"
    else
      pass "$name /$rel"
    fi
  done

  # check the extra sites a layer adds: every "host:container" in ports must
  # serve the fixture's index bytes
  if [ -e "$dir/ports" ]; then
    while IFS= read -r p; do
      [ -n "$p" ] || continue
      hostport=${p%%:*}
      got="$WORK/$name-port$hostport"
      if curl -fsS "http://127.0.0.1:$hostport/" -o "$got" 2>/dev/null \
        && cmp -s "$got" "$dir/expected/index.html"; then
        pass "$name / (extra site :$hostport)"
      else
        fail "$name: extra site on :$hostport did not serve the expected bytes"
      fi
    done < "$dir/ports"
  fi

  # check expected response headers, one "Name: value" per line
  if [ -e "$dir/expected_headers" ]; then
    hdr="$WORK/$name-headers"
    curl -fsS -D - -o /dev/null "$BASE/" 2>/dev/null > "$hdr"
    while IFS= read -r line; do
      [ -n "$line" ] || continue
      if grep -q "^$line" "$hdr"; then
        pass "$name header $line"
      else
        fail "$name: missing header '$line'"
      fi
    done < "$dir/expected_headers"
  fi

  docker rm -f "$cname" >/dev/null 2>&1 || true
}

# version check: the image must resolve the same caddy version as go.mod
check_version() {
  want=$(sed -n 's#.*github.com/caddyserver/caddy/v2 \(v[0-9.]*\).*#\1#p' go.mod)
  got=$(docker run --rm --entrypoint /bin/caddy "$IMAGE" version 2>/dev/null | awk '{print $1}')
  if [ "$got" = "$want" ]; then
    pass "caddy version $got matches go.mod"
  else
    fail "caddy version: image has '$got', go.mod wants '$want'"
  fi
}

# validate check: a deliberately broken Caddyfile must be rejected
check_validate_rejects() {
  name=$1
  dir=test/e2e/fixtures/$name
  out="$WORK/$name-validate"
  # shellcheck disable=SC2046
  if docker run --rm \
    -v "$PWD/$dir/broken.caddy":/etc/caddy/layers.caddy \
    $(extra_args "$dir" validate) \
    --entrypoint /bin/caddy "$IMAGE" validate --config /etc/caddy/layers.caddy --adapter caddyfile \
    >"$out" 2>&1; then
    fail "$name: broken Caddyfile was accepted"
    return
  fi
  pass "$name broken Caddyfile rejected"

  # the rejection must name what is wrong, not just fail for any reason
  if [ -e "$dir/expected_error" ]; then
    while IFS= read -r line; do
      [ -n "$line" ] || continue
      if grep -qF "$line" "$out"; then
        pass "$name error mentions $line"
      else
        fail "$name: validate output is missing '$line'"
        echo "--- validate output ---"; cat "$out"
      fi
    done < "$dir/expected_error"
  fi
}

echo "== image: $IMAGE =="
check_version

for d in test/e2e/fixtures/*/; do
  [ -d "$d" ] || continue
  run_fixture "$(basename "$d")"
done

for d in test/e2e/fixtures/*/; do
  [ -e "$d/broken.caddy" ] || continue
  check_validate_rejects "$(basename "$d")"
done

echo ""
echo "=========================================="
echo "  PASS: $PASS   FAIL: $FAIL"
echo "=========================================="
[ "$FAIL" -eq 0 ] && echo "ALL TESTS PASSED" || echo "SOME TESTS FAILED"
exit "$FAIL"