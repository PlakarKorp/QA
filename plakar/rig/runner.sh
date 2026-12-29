#!/usr/bin/env bash
#
# Prepares a GitHub runner for the plakar-bench workflow, after install.sh.
# Registering it needs a token, so that part is left to a person.
set -euo pipefail

ROOT="${BENCH_ROOT:-/data/bench}"
# The runner updates itself once it is registered.
VERSION=2.339.1
SHA256=54f810059f43463d2caf9d57fec2fc04fab8f57fd207c6d77be57ff7f07ba11f
ACCOUNT=plakar-runner
DIR="$ROOT/runner"

[ "$(id -u)" = 0 ] || { echo "runner.sh: must run as root" >&2; exit 1; }
[ -x /usr/local/bin/plakar-bench ] || { echo "runner.sh: run install.sh first" >&2; exit 1; }
export DEBIAN_FRONTEND=noninteractive

apt-get -o DPkg::Lock::Timeout=300 update -qq
apt-get -o DPkg::Lock::Timeout=300 install -y -qq --no-install-recommends sudo >/dev/null

id "$ACCOUNT" >/dev/null 2>&1 ||
	useradd --system --home-dir "$DIR" --no-create-home --shell /usr/sbin/nologin "$ACCOUNT"

tmp="$(mktemp -d "$ROOT/tmp/runner.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT
echo "$ACCOUNT ALL=(root) NOPASSWD: /usr/local/bin/plakar-bench" > "$tmp/sudoers"
visudo -cqf "$tmp/sudoers"
install -m 0440 "$tmp/sudoers" /etc/sudoers.d/plakar-runner

if [ ! -x "$DIR/config.sh" ]; then
	tarball="actions-runner-linux-x64-$VERSION.tar.gz"
	curl -fsSL -o "$tmp/$tarball" "https://github.com/actions/runner/releases/download/v$VERSION/$tarball"
	echo "$SHA256  $tmp/$tarball" | sha256sum -c --quiet
	mkdir -p "$DIR"
	tar -C "$DIR" --no-same-owner -xzf "$tmp/$tarball"
	"$DIR/bin/installdependencies.sh" >/dev/null
	chown -R "$ACCOUNT:$ACCOUNT" "$DIR"
fi
chmod 0750 "$DIR"

cat <<EOF
Ready. To register it, with a token from the runner group's page:

    cd $DIR
    sudo -u $ACCOUNT ./config.sh --url https://github.com/PlakarKorp --runnergroup <group> --labels plakar-bench
    ./svc.sh install $ACCOUNT && ./svc.sh start
EOF
