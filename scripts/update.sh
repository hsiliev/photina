#!/usr/bin/env bash
set -Eeuo pipefail

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
repo_dir=$(dirname -- "$script_dir")
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
Usage: update.sh [--no-pull]

Pull the latest changes of this repository (git pull --rebase when a
fast-forward is not possible; skip with --no-pull), download the compiled binary for this
machine from the matching GitHub release (checksum verified), link ./photina into ${PHOTINA_BIN_DIR:-/usr/local/bin}, and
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

# The binaries are not in git: download the one for this machine from the
# GitHub release that matches this checkout (its tag, else the latest release).
download_binary() {
  local arch name base tag slug tmp
  case "$(uname -m)" in
    x86_64|amd64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) die "unsupported architecture $(uname -m)" ;;
  esac
  name=photina-linux-$arch
  command -v curl >/dev/null || die 'curl is required to download the release'
  slug=${PHOTINA_REPO:-$(git -C "$repo_dir" remote get-url origin 2>/dev/null | sed -E 's#^(git@|https?://)github\.com[:/]##; s#\.git$##' || true)}
  [[ $slug == */* ]] || slug=hsiliev/photina
  if [[ -n ${PHOTINA_RELEASE_URL:-} ]]; then  # testing/mirror override
    tag=custom
    base=$PHOTINA_RELEASE_URL
  elif tag=$(git -C "$repo_dir" describe --tags --exact-match 2>/dev/null); then
    base="https://github.com/$slug/releases/download/$tag"
  else
    tag=latest
    base="https://github.com/$slug/releases/latest/download"
    echo "warning: this checkout is not at a release tag; using the latest release, which may not match the sources" >&2
  fi
  tmp=$(mktemp -d)
  echo "Downloading $name ($tag) from $slug"
  if curl -fsSL -o "$tmp/$name" "$base/$name" && curl -fsSL -o "$tmp/SHA256SUMS" "$base/SHA256SUMS"; then
    (cd "$tmp" && grep -F " $name" SHA256SUMS | sha256sum -c --quiet -) || { rm -rf "$tmp"; die "checksum mismatch for $name"; }
    chmod 0755 "$tmp/$name"
    mv -f "$tmp/$name" "$repo_dir/$name"
    # Record hash and release so the ./photina launcher can verify the binary.
    printf '%s\ntag=%s\n' "$(grep -F " $name" "$tmp/SHA256SUMS")" "$tag" > "$repo_dir/$name.release"
    rm -rf "$tmp"
  else
    rm -rf "$tmp"
    [[ -x $repo_dir/$name ]] || die "cannot download $name from $base and none is present (build it with ./build.sh)"
    echo "warning: download failed; keeping the existing $name" >&2
  fi
}

bin_dir=${PHOTINA_BIN_DIR:-/usr/local/bin}
download_binary
# The ./photina launcher picks the binary for this machine. Link it into the PATH.
echo "Linking $bin_dir/photina -> $repo_dir/photina"
sudo ln -sfn "$repo_dir/photina" "$bin_dir/photina"

"$repo_dir/photina" caddy update
