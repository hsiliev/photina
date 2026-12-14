#!/usr/bin/env bash
set -Eeuo pipefail

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
repo_dir=$(dirname -- "$script_dir")
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
Usage: update.sh [--no-pull]

Pull the latest changes of this repository (git pull --rebase when a
fast-forward is not possible; skip with --no-pull), link the ./photina launcher
(compiled binaries are committed) into ${PHOTINA_BIN_DIR:-/usr/local/bin}, and
refresh Photina's managed Caddy configuration ("photina caddy update").
EOF
}

pull=1
case "${1:-}" in
  '') ;;
  --no-pull) pull=0 ;;
  -h|--help) usage; exit 0 ;;
  *) usage >&2; exit 2 ;;
esac
(( $# <= 1 )) || { usage >&2; exit 2; }

if (( pull )); then
  command -v git >/dev/null || die 'git is required'
  cd -- "$repo_dir"
  echo "Pulling changes (branch: $(git rev-parse --abbrev-ref HEAD))"
  git fetch --all --prune
  git pull --ff-only || git pull --rebase
  # The pull may have replaced this script: continue in the new copy.
  exec "$script_dir/update.sh" --no-pull
fi

bin_dir=${PHOTINA_BIN_DIR:-/usr/local/bin}
# The repository ships compiled binaries for x86_64 and aarch64 Linux; the
# ./photina launcher picks the one for this machine. Link it into the PATH.
echo "Linking $bin_dir/photina -> $repo_dir/photina"
sudo ln -sfn "$repo_dir/photina" "$bin_dir/photina"

"$repo_dir/photina" caddy update
