#!/usr/bin/env bash
# Pushes, pulls, compares, deletes and cleans up with the real oras client, against a
# registry it starts itself. SIZE_MB sets the size of the test file.
set -euo pipefail

BIN=$(realpath "${BIN:-bin/mercy-registry}")
ORAS=${ORAS:-oras}
SIZE_MB=${SIZE_MB:-64}
PORT=${PORT:-5081}
HOST=127.0.0.1:$PORT

command -v "$ORAS" >/dev/null || { echo "oras is not installed. Set ORAS to its path."; exit 1; }

work=$(mktemp -d)
server=
cleanup() {
  [ -z "$server" ] || kill "$server" 2>/dev/null || true
  wait 2>/dev/null || true
  rm -rf "$work"
}
trap cleanup EXIT

export DOCKER_CONFIG=$work/docker # keeps the test login out of your own
fail() { echo "FAIL: $*"; tail -5 "$work/log"; exit 1; }
pass() { echo "ok    $*"; }

start() {
  "$BIN" serve --listen "$HOST" --root "$work/store" --credentials "$work/credentials" \
    --min-free 100MB >>"$work/log" 2>&1 &
  server=$!
  for _ in $(seq 50); do
    curl -fs "http://$HOST/v2/" >/dev/null && return
    kill -0 "$server" 2>/dev/null || fail "the registry did not start"
    sleep 0.1
  done
  fail "the registry did not answer"
}
stop() { kill "$server"; wait "$server" || fail "the registry did not stop cleanly"; server=; }

printf secret | "$BIN" hash-password tester >"$work/credentials"
start
mkdir "$work/in" "$work/out"
cd "$work/in"
head -c "${SIZE_MB}M" /dev/urandom >test.iso
echo "a small document" >notes.txt

code=$(curl -s -o /dev/null -w '%{http_code}' -X POST "http://$HOST/v2/mercy/base/blobs/uploads/")
[ "$code" = 401 ] || fail "a push without a password got $code"
pass "a push without a password is refused"

printf secret | "$ORAS" login --plain-http -u tester --password-stdin "$HOST" >/dev/null 2>&1
began=$(date +%s)
"$ORAS" push --plain-http --no-tty "$HOST/mercy/base:0.1.0" \
  --artifact-type application/vnd.mercy.base.iso test.iso:application/x-iso9660-image >/dev/null
pass "pushed $SIZE_MB MB in $(($(date +%s) - began)) s"
peak=$(awk '/VmHWM/ {print int($2 / 1024)}' "/proc/$server/status")
[ "$peak" -lt 100 ] || fail "the registry used $peak MB of memory"
pass "the registry used at most $peak MB of memory"

"$ORAS" push --plain-http --no-tty "$HOST/mercy/docs/notes:1" \
  --artifact-type application/vnd.mercy.doc notes.txt:text/plain >/dev/null

stop
start
"$ORAS" pull --plain-http --no-tty "$HOST/mercy/base:0.1.0" -o "$work/out" >/dev/null
cmp test.iso "$work/out/test.iso" || fail "the pulled file differs"
pass "after a restart, the pulled file is identical"

curl -fs "http://$HOST/ui/" | grep -q 'mercy/base' || fail "the web page does not list mercy/base"
curl -fs "http://$HOST/ui/r/mercy/base:0.1.0" | grep -q 'test.iso' || fail "the artifact page does not list the file"
link=$(curl -fs "http://$HOST/ui/r/mercy/base:0.1.0" | grep -o '/ui/download/[^"]*' | head -1)
(cd "$work/out" && rm test.iso && curl -fsOJ "http://$HOST$link")
cmp test.iso "$work/out/test.iso" || fail "the downloaded file differs, or has another name"
pass "the web page lists the file and downloads it under its own name"

before=$(du -sm "$work/store" | cut -f1)
"$ORAS" manifest delete --plain-http --force "$HOST/mercy/base:0.1.0" >/dev/null
stop
"$BIN" gc --root "$work/store" --grace 0s
after=$(du -sm "$work/store" | cut -f1)
[ $((before - after)) -ge $((SIZE_MB - 1)) ] || fail "the store went from $before MB to only $after MB"
start
"$ORAS" pull --plain-http --no-tty "$HOST/mercy/docs/notes:1" -o "$work/out" >/dev/null
cmp notes.txt "$work/out/notes.txt" || fail "the other artifact was damaged"
pass "deleting freed the space and left the other artifact alone"
echo "All checks passed."
