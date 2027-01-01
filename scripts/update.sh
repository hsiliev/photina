#!/usr/bin/env bash
set -Eeuo pipefail

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
repo_dir=$(dirname -- "$script_dir")
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

# Warnings are red on a terminal, plain when stderr is redirected or piped.
if [[ -t 2 ]]; then
  _red=$(tput setaf 1 2>/dev/null || printf '\033[31m')
  _reset=$(tput sgr0 2>/dev/null || printf '\033[0m')
else
  _red='' _reset=''
fi
warn() { printf '%swarning: %s%s\n' "$_red" "$*" "$_reset" >&2; }

usage() {
  cat <<'EOF'
Usage: update.sh [--no-pull]

Pull the latest changes of this repository (git pull --rebase when a
fast-forward is not possible; skip with --no-pull), download the latest released binary for this
machine (checksum verified; warns when the checkout is not that release), link ./photina into ${PHOTINA_BIN_DIR:-/usr/local/bin}, and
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
  # --tags --force so a release tag that was moved to a newer commit is
  # updated locally; git never clobbers an existing tag otherwise, which would
  # leave "git describe --exact-match" below reporting a stale tag.
  git fetch --all --prune --tags --force
  git pull --ff-only || git pull --rebase
  # The pull may have replaced this script: continue in the new copy.
  exec "$script_dir/update.sh" --no-pull
fi

# The binaries are not in git: always download the LATEST release for this
# machine, and warn when the checked-out sources are not that release.
download_binary() {
  local arch name base tag slug tmp checkout
  case "$(uname -m)" in
    x86_64|amd64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) die "unsupported architecture $(uname -m)" ;;
  esac
  name=photina-linux-$arch
  command -v curl >/dev/null || die 'curl is required to download the release'
  slug=${PHOTINA_REPO:-$(git -C "$repo_dir" remote get-url origin 2>/dev/null | sed -E 's#^.*github\.com[:/]##; s#\.git$##; s#/+$##' || true)}
  # The remote may carry credentials (https://user:token@github.com/...); the
  # sed above drops them, and this keeps anything that is not owner/repo out of URLs and logs.
  [[ $slug =~ ^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$ ]] || slug=hsiliev/photina
  if [[ -n ${PHOTINA_RELEASE_URL:-} ]]; then  # testing/mirror override
    tag=custom
    base=$PHOTINA_RELEASE_URL
  else
    # /releases/latest redirects to /releases/tag/<tag>.
    tag=$(curl -fsSL -o /dev/null -w '%{url_effective}' "https://github.com/$slug/releases/latest" 2>/dev/null || true)
    tag=${tag##*/}
    if [[ -z $tag || $tag == latest ]]; then
      tag=latest
      base="https://github.com/$slug/releases/latest/download"
    else
      base="https://github.com/$slug/releases/download/$tag"
    fi
    checkout=$(git -C "$repo_dir" describe --tags --exact-match 2>/dev/null || true)
    if [[ $tag != latest && $checkout != "$tag" ]]; then
      warn "the sources and the binary do not match: the binary is release $tag, the checkout is ${checkout:-$(git -C "$repo_dir" describe --tags --always 2>/dev/null || echo unknown)}."
      warn "check out $tag (git checkout $tag) or pull the matching branch, or build the binary with ./build.sh."
    fi
  fi
  tmp=$(mktemp -d)
  echo "Downloading $name ($tag) from $slug"
  if curl -fsSL -o "$tmp/$name" "$base/$name" && curl -fsSL -o "$tmp/SHA256SUMS" "$base/SHA256SUMS"; then
    (cd "$tmp" && grep -F " $name" SHA256SUMS | sha256sum -c --quiet -) || { rm -rf "$tmp"; die "checksum mismatch for $name"; }
    chmod 0755 "$tmp/$name"
    mv -f "$tmp/$name" "$repo_dir/$name"
    rm -rf "$tmp"
  else
    rm -rf "$tmp"
    [[ -x $repo_dir/$name ]] || die "cannot download $name from $base and none is present (build it with ./build.sh)"
    warn "download failed; keeping the existing $name"
  fi
}

bin_dir=${PHOTINA_BIN_DIR:-/usr/local/bin}
download_binary
# The ./photina launcher picks the binary for this machine. Link it into the PATH.
echo "Linking $bin_dir/photina -> $repo_dir/photina"
sudo ln -sfn "$repo_dir/photina" "$bin_dir/photina"

"$repo_dir/photina" caddy update
