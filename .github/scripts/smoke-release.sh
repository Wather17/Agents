#!/usr/bin/env bash

set -Eeuo pipefail

artifact_dir="$(cd -- "${1:?artifact directory is required}" && pwd)"
asset="${2:?binary filename is required}"
version="${3:?version is required}"

(
  cd -- "$artifact_dir"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum --strict -c checksums.txt
  else
    shasum -a 256 -c checksums.txt
  fi
)

exe="$artifact_dir/$asset"
chmod +x -- "$exe"
output="$("$exe" version)"
printf '%s\n' "$output"
first_line="${output%%$'\n'*}"
if [[ "${first_line%$'\r'}" != "agent-init $version" ]]; then
  printf 'Expected agent-init %s, got %s\n' "$version" "$first_line" >&2
  exit 1
fi

project=$(mktemp -d)
trap 'rm -rf -- "$project"' EXIT
(
  cd -- "$project"
  git init -q
  "$exe" --agent codex --no-commit
  test -s AGENTS.md
  test -s .agents/skills/project-docs/SKILL.md
  test -s .agent-init.json
  test -s scripts/sync-issues.sh
  test -s docs/README.md
  test -z "$(git ls-files)"
)
