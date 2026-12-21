#!/usr/bin/env bash
# Builds the registry, starts it on a free port and runs the OCI distribution conformance suite
# against it. CONFORMANCE is the path to the built suite, see the conformance README.
#
#   CONFORMANCE=/path/to/conformance scripts/conformance.sh
set -euo pipefail

: "${CONFORMANCE:?set CONFORMANCE to the path of the built conformance suite}"
[ -x "$CONFORMANCE" ] || { echo "conformance: $CONFORMANCE is not an executable file" >&2; exit 2; }

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
work=$(mktemp -d)
server=""
status=1

cleanup() {
	if [ -n "$server" ]; then
		kill "$server" 2>/dev/null || true # only the server this script started
		wait "$server" 2>/dev/null || true
	fi
	if [ "$status" -eq 0 ]; then
		rm -rf "$work"
	else
		echo "conformance: kept $work (server.log, results/)" >&2
	fi
}
trap cleanup EXIT

(cd "$root" && go build -o "$work/mercy-registry" ./cmd/mercy-registry)

# Ask the kernel for a free port. Ports 5000 and 8119 belong to other things on this machine.
port=""
for _ in $(seq 1 20); do
	candidate=$(python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
	if [ "$candidate" != 5000 ] && [ "$candidate" != 8119 ]; then
		port=$candidate
		break
	fi
done
[ -n "$port" ] || { echo "conformance: no free port found" >&2; exit 2; }

user=conformance
password=$(head -c 18 /dev/urandom | base64 | tr -d '/+=')
printf '%s' "$password" | "$work/mercy-registry" hash-password "$user" >"$work/credentials"

# --min-free 0: the suite is not testing the disk guard, and a nearly full disk would fail it.
"$work/mercy-registry" serve \
	--listen "127.0.0.1:$port" \
	--root "$work/data" \
	--credentials "$work/credentials" \
	--min-free 0 \
	>"$work/server.log" 2>&1 &
server=$!

for _ in $(seq 1 50); do
	curl -fs -o /dev/null "http://127.0.0.1:$port/v2/" && break
	kill -0 "$server" 2>/dev/null || { echo "conformance: the registry stopped at start-up" >&2; cat "$work/server.log" >&2; exit 2; }
	sleep 0.2
done

export OCI_REGISTRY="127.0.0.1:$port"
export OCI_TLS=disabled
export OCI_USERNAME="$user"
export OCI_PASSWORD="$password"
export OCI_RESULTS_DIR="$work/results"
export OCI_VERSION=1.1
# Everything the registry supports is on, including the options that are off by default.
export OCI_API_BLOBS_DIGEST_HEADER=true
export OCI_API_MANIFESTS_DIGEST_HEADER=true
export OCI_API_BLOBS_UPLOAD_CANCEL=true
export OCI_API_MANIFESTS_TAG_PARAM=true
# The registry refuses anonymous mounting on purpose: a mount needs "from", so nobody can use
# a digest to find out what other repositories hold.
export OCI_API_BLOBS_MOUNT_ANONYMOUS=false
# Sparse manifests (descriptors whose blobs were never pushed) stay off, the registry rejects them.
export OCI_DATA_SPARSE=false

# Run in the work folder so an oci-conformance.yaml in the caller's folder is not picked up.
cd "$work"
set +e
"$CONFORMANCE"
status=$?
set -e
exit "$status"
