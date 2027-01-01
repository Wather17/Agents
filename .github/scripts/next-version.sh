#!/usr/bin/env bash
set -euo pipefail

SEMVER_REGEX='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'

usage() {
  cat <<'EOF' >&2
Usage: next-version.sh [--bump auto|patch|minor|major] [--version vX.Y.Z] [--summary-file path]

Prints the next root SemVer tag (vMAJOR.MINOR.PATCH) to stdout.
Ignores legacy tags such as agent-init/v* and prerelease tags.
EOF
}

bump="auto"
override=""
summary_file=""

while [ $# -gt 0 ]; do
  case "$1" in
    --bump)
      [ $# -ge 2 ] || { echo "error: --bump requires a value" >&2; exit 1; }
      bump="$2"
      shift 2
      ;;
    --version)
      [ $# -ge 2 ] || { echo "error: --version requires a value" >&2; exit 1; }
      override="$2"
      shift 2
      ;;
    --summary-file)
      [ $# -ge 2 ] || { echo "error: --summary-file requires a value" >&2; exit 1; }
      summary_file="$2"
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "error: unknown argument: $1" >&2
      usage
      exit 1
      ;;
  esac
done

case "$bump" in
  auto|patch|minor|major) ;;
  *)
    echo "error: invalid --bump value '$bump' (expected auto, patch, minor, or major)" >&2
    exit 1
    ;;
esac

find_latest_tag() {
  git tag --list 'v[0-9]*.[0-9]*.[0-9]*' --merged HEAD --sort=-v:refname \
    | grep -E "$SEMVER_REGEX" \
    | head -n 1 \
    || true
}

tag_exists() {
  git rev-parse -q --verify "refs/tags/$1" >/dev/null 2>&1
}

write_summary() {
  local base_tag="$1"
  local next_tag="$2"
  local mode_label="$3"
  local commit_count="$4"
  local commits_range="$5"

  [ -n "$summary_file" ] || return 0
  {
    printf '### Release version plan\n\n'
    printf '| Field | Value |\n'
    printf '| --- | --- |\n'
    printf '| Base tag | `%s` |\n' "${base_tag:-<none>}"
    printf '| Next version | `%s` |\n' "$next_tag"
    printf '| Bump | %s |\n' "$mode_label"
    printf '| Commits | %s |\n\n' "$commit_count"
    if [ -n "$commits_range" ] && [ "$commit_count" -gt 0 ]; then
      printf '#### Commits included\n\n'
      local list
      list="$(git log --no-merges --format='- `%h` %s' "$commits_range")"
      if [ -n "$list" ]; then
        printf '%s\n' "$list"
      else
        git log --format='- `%h` %s' "$commits_range"
      fi
      printf '\n'
    fi
  } >> "$summary_file"
}

last_tag="$(find_latest_tag)"
commit_count=0
range=""
if [ -n "$last_tag" ]; then
  range="${last_tag}..HEAD"
  commit_count="$(git rev-list --count "$range")"
fi

if [ -n "$override" ]; then
  if ! printf '%s\n' "$override" | grep -qE "$SEMVER_REGEX"; then
    echo "error: invalid --version '$override' (expected vMAJOR.MINOR.PATCH)" >&2
    exit 1
  fi
  if tag_exists "$override"; then
    echo "error: tag '$override' already exists" >&2
    exit 1
  fi
  write_summary "$last_tag" "$override" "explicit override" "$commit_count" "$range"
  printf '%s\n' "$override"
  exit 0
fi

if [ -z "$last_tag" ]; then
  echo "error: no SemVer tag matching vX.Y.Z is reachable from HEAD; pass --version explicitly" >&2
  exit 1
fi

detected_bump=""
mode_label=""

if [ "$bump" = "auto" ]; then
  if [ "$commit_count" -eq 0 ]; then
    echo "error: no new commits since '$last_tag'; refusing to cut an empty release in auto mode" >&2
    exit 1
  fi

  has_major=false
  has_minor=false
  while IFS= read -r sha; do
    [ -n "$sha" ] || continue
    subject="$(git log -1 --format=%s "$sha")"
    body="$(git log -1 --format=%b "$sha")"
    if printf '%s\n' "$subject" | grep -qE '^[a-zA-Z]+(\([^)]+\))?!:' || \
       printf '%s\n' "$body" | grep -qE '^BREAKING[ -]CHANGE:'; then
      has_major=true
      break
    fi
    if printf '%s\n' "$subject" | grep -qE '^feat(\([^)]+\))?:'; then
      has_minor=true
    fi
  done < <(git rev-list --no-merges "$range")

  if [ "$has_major" = true ]; then
    detected_bump="major"
  elif [ "$has_minor" = true ]; then
    detected_bump="minor"
  else
    detected_bump="patch"
  fi
  mode_label="auto (\`$detected_bump\`)"
else
  detected_bump="$bump"
  mode_label="manual (\`$detected_bump\`)"
fi

version_core="${last_tag#v}"
IFS=. read -r major minor patch <<< "$version_core"

case "$detected_bump" in
  major)
    major=$((major + 1))
    minor=0
    patch=0
    ;;
  minor)
    minor=$((minor + 1))
    patch=0
    ;;
  patch)
    patch=$((patch + 1))
    ;;
esac

next_version="v${major}.${minor}.${patch}"
if tag_exists "$next_version"; then
  echo "error: computed tag '$next_version' already exists" >&2
  exit 1
fi

write_summary "$last_tag" "$next_version" "$mode_label" "$commit_count" "$range"
printf '%s\n' "$next_version"
