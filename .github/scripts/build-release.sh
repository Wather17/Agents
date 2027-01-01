#!/usr/bin/env bash

set -Eeuo pipefail

output_dir="${1:?output directory is required}"
version="${2:?version is required}"
if [[ ! "$version" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  printf 'Expected a release version in the form vX.Y.Z, got %s\n' "$version" >&2
  exit 1
fi

commit=$(git rev-parse --short HEAD)
date=$(date -u +"%Y-%m-%dT%H:%M:%SZ")
ldflags="-X main.Version=$version -X main.Commit=$commit -X main.Date=$date -s -w"

platforms=(linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64)
assets=()
mkdir -p -- "$output_dir"
for platform in "${platforms[@]}"; do
  os="${platform%/*}"
  arch="${platform#*/}"
  asset="agent-init-$os-$arch"
  if [[ "$os" == windows ]]; then
    asset+=".exe"
  fi
  GOOS="$os" GOARCH="$arch" CGO_ENABLED=0 go build -ldflags "$ldflags" -o "$output_dir/$asset" ./cmd/agent-init
  test -s "$output_dir/$asset"
  assets+=("$asset")
done

cd -- "$output_dir"
sha256sum -- "${assets[@]}" > checksums.txt
sha256sum --strict -c checksums.txt
