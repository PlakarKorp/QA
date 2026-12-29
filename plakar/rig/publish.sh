#!/usr/bin/env bash
#
# Publishes the last runs on the gh-pages branch, as its only commit: the pages
# are large, and their history would soon outweigh the repository.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
REPO="${PUBLISH_REPO:-git@github.com:PlakarKorp/QA.git}"
KEEP="${PUBLISH_KEEP:-10}" # a run is about 70 MB, and a Pages site is 1 GB at most
KEY="$ROOT/deploy_key"

if [ ! -f "$KEY" ]; then
	echo "publish: no $KEY, the report stays on this machine"
	exit 0
fi
set -a; . "$ROOT/env"; set +a

stage="$(mktemp -d "$ROOT/tmp/publish.XXXXXX")"
trap 'rm -rf "$stage"' EXIT
mkdir "$stage/results"

# Run IDs start with their date.
for run in $(find "$ROOT/results" -mindepth 2 -maxdepth 2 -name run.json | sort | tail -n "$KEEP"); do
	dir="$(dirname "$run")"
	mkdir "$stage/results/$(basename "$dir")"
	find "$dir" -type f \( -name run.json -o -name '*.svg' -o -name '*.log' \) \
		-exec cp {} "$stage/results/$(basename "$dir")/" \;
done
"$ROOT/bin/plakar-bench" report -root "$stage"

cd "$stage/results"
find . -name run.json -delete
touch .nojekyll
git init -q -b gh-pages
git add -A
git -c user.name=plakar-bench -c user.email=plakar-bench@localhost commit -q -m "plakar: publish the benchmark report"
export GIT_SSH_COMMAND="ssh -i '$KEY' -o IdentitiesOnly=yes -o UserKnownHostsFile='$ROOT/known_hosts' -o StrictHostKeyChecking=yes"
git push -q --force "$REPO" gh-pages
