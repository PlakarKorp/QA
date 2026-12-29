#!/usr/bin/env bash
#
# Sets up a plakar benchmark machine: tools, data, S3 server, daily run.
# Running it again updates the framework and leaves data and results alone.
#
# Ubuntu, as root. BENCH_ROOT must have about 150 GB free.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ROOT="${BENCH_ROOT:-/data/bench}"
GO_VERSION="${GO_VERSION:-1.26.10}"
# MinIO publishes no binaries any more, hence the builds.
MINIO_VERSION=RELEASE.2025-10-15T17-29-55Z
MC_VERSION=RELEASE.2025-08-13T08-35-41Z
FLAMEGRAPH_COMMIT=41fee1f99f9276008b7cd112fca19dc3ea84ac32
# Pinned with its submodules: the data must not change between two runs.
KORPUS_COMMIT=af037604050e4e24fa93c7270b9fa119f97cb24b

step() { printf '\n==> %s\n' "$*"; }

[ "$(id -u)" = 0 ] || { echo "install.sh: must run as root" >&2; exit 1; }
[ "$(uname -m)" = x86_64 ] || { echo "install.sh: only x86_64 is supported" >&2; exit 1; }
export HOME="${HOME:-/root}" DEBIAN_FRONTEND=noninteractive
mkdir -p "$ROOT"/{bin,src,results}

step "packages"
apt-get -o DPkg::Lock::Timeout=300 update -qq
apt-get -o DPkg::Lock::Timeout=300 install -y -qq --no-install-recommends \
	bpftrace ca-certificates curl gcc git jq libc6-dev make openssh-client openssl perl >/dev/null

step "go $GO_VERSION"
if [ "$("$ROOT/go/bin/go" env GOVERSION 2>/dev/null)" != "go$GO_VERSION" ]; then
	tarball="go$GO_VERSION.linux-amd64.tar.gz"
	tmp="$(mktemp -d "$ROOT/tmp.XXXXXX")"
	trap 'rm -rf "$tmp"' EXIT
	curl -fsSL -o "$tmp/$tarball" "https://go.dev/dl/$tarball"
	sum="$(curl -fsSL 'https://go.dev/dl/?mode=json&include=all' |
		jq -r --arg f "$tarball" '.[].files[] | select(.filename == $f) | .sha256')"
	echo "$sum  $tmp/$tarball" | sha256sum -c --quiet
	rm -rf "$ROOT/go"
	tar -C "$ROOT" -xzf "$tmp/$tarball"
fi
# The root disk is small, so the caches go with the data.
cat > "$ROOT/env" <<EOF
HOME=/root
PATH=$ROOT/go/bin:$ROOT/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin
GOPATH=$ROOT/gopath
GOCACHE=$ROOT/gocache
TMPDIR=$ROOT/tmp
EOF
mkdir -p "$ROOT/tmp"
set -a; . "$ROOT/env"; set +a

step "minio"
build_tag() { # name version
	[ -x "$ROOT/bin/$1" ] && return
	rm -rf "$ROOT/src/$1"
	git -c advice.detachedHead=false clone -q --depth 1 -b "$2" "https://github.com/minio/$1" "$ROOT/src/$1"
	(cd "$ROOT/src/$1" && CGO_ENABLED=0 go build -o "$ROOT/bin/$1" .)
}
build_tag minio "$MINIO_VERSION"
build_tag mc "$MC_VERSION"
id minio >/dev/null 2>&1 || useradd --system --no-create-home --shell /usr/sbin/nologin minio
install -d -o minio -g minio -m 0750 "$ROOT/minio"
if [ ! -f "$ROOT/minio.env" ]; then
	(umask 077; printf 'MINIO_ROOT_USER=bench\nMINIO_ROOT_PASSWORD=%s\n' "$(openssl rand -hex 24)" > "$ROOT/minio.env")
fi

step "sources"
for repo in plakar integrations; do
	[ -d "$ROOT/src/$repo" ] || git clone -q "https://github.com/PlakarKorp/$repo" "$ROOT/src/$repo"
done
[ -d "$ROOT/src/FlameGraph" ] || git clone -q https://github.com/brendangregg/FlameGraph "$ROOT/src/FlameGraph"
git -C "$ROOT/src/FlameGraph" checkout -q "$FLAMEGRAPH_COMMIT"

step "korpus"
[ -d "$ROOT/korpus" ] || git clone -q https://github.com/PlakarKorp/Korpus "$ROOT/korpus"
git -C "$ROOT/korpus" checkout -q "$KORPUS_COMMIT"
git -C "$ROOT/korpus" submodule update --init --depth 1 --jobs 4

step "plakar-bench"
(cd "$HERE" && go build -o "$ROOT/bin/plakar-bench" ./cmd/plakar-bench)
install -m 0755 "$HERE/rig/publish.sh" "$ROOT/bin/plakar-bench-publish"
curl -fsSL https://api.github.com/meta | jq -r '.ssh_keys[] | "github.com " + .' > "$ROOT/known_hosts"
cat > /usr/local/bin/plakar-bench <<EOF
#!/bin/sh
set -a
. "$ROOT/env"
. "$ROOT/minio.env"
exec "$ROOT/bin/plakar-bench" "\$@"
EOF
chmod 0755 /usr/local/bin/plakar-bench
for unit in minio.service plakar-bench.service plakar-bench.timer; do
	sed "s|@ROOT@|$ROOT|g" "$HERE/rig/$unit" > "/etc/systemd/system/$unit"
done
systemctl daemon-reload
systemctl enable -q minio.service
systemctl restart minio.service

step "korpus in S3"
set -a; . "$ROOT/minio.env"; set +a
export MC_HOST_bench="http://$MINIO_ROOT_USER:$MINIO_ROOT_PASSWORD@127.0.0.1:9100"
if [ "$(cat "$ROOT/korpus.s3" 2>/dev/null)" != "$KORPUS_COMMIT" ]; then
	mc --quiet ready bench
	mc --quiet mb --ignore-existing bench/korpus
	mc --quiet mirror --overwrite --remove "$ROOT/korpus" bench/korpus | tail -n 3
	echo "$KORPUS_COMMIT" > "$ROOT/korpus.s3"
fi

systemctl enable -q --now plakar-bench.timer
step "done: \`plakar-bench run\` measures now, the report is in $ROOT/results"
