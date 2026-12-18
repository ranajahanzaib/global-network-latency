#!/usr/bin/env bash
# Run on the production host with a verified, extracted snapshot directory.
set -euo pipefail
revision=${1:?revision required}
image_base=${2:?image base required}
incoming=${3:?snapshot directory required}
[[ "$revision" =~ ^[0-9a-f]{40}$ ]] || exit 2
[[ "$image_base" =~ ^ghcr\.io/[a-z0-9._/-]+$ ]] || exit 2
root="$HOME/observatory"
mkdir -p "$root/releases" "$root/snapshots"
exec 9>"$root/deploy.lock"
flock -n 9 || { echo "Another deployment is active" >&2; exit 1; }
snapshot=$(cd "$incoming" && find . -type f -print0 | sort -z | xargs -0 sha256sum | sha256sum | cut -d' ' -f1)
release="$root/releases/$revision-$snapshot"
mkdir -p "$release"
snapshot_dir="$root/snapshots/$snapshot"
if [[ ! -d "$snapshot_dir" ]]; then
  mv "$incoming" "$snapshot_dir"
fi
cp "$(dirname "$0")/compose.yaml" "$release/compose.yaml"
umask 077
cat > "$release/.env" <<ENV
COMPUTE_IMAGE=$image_base-compute:$revision
WEB_IMAGE=$image_base-web:$revision
SNAPSHOT_DIR=$snapshot_dir
ENV
compose() { docker compose --project-name observatory --env-file "$release/.env" -f "$release/compose.yaml" "$@"; }
compose pull
previous=""
if [[ -L "$root/current" ]]; then previous=$(readlink -f "$root/current"); fi
if ! compose up -d --wait --wait-timeout 240; then
  echo "Deployment failed" >&2
  if [[ -n "$previous" ]]; then
    docker compose --project-name observatory --env-file "$previous/.env" -f "$previous/compose.yaml" up -d --wait --wait-timeout 240
  fi
  exit 1
fi
ln -sfn "$release" "$root/current.new"
mv -Tf "$root/current.new" "$root/current"
