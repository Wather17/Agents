#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
NEXT_VERSION="$SCRIPT_DIR/next-version.sh"

TMP_ROOT="$(mktemp -d)"
trap 'rm -rf "$TMP_ROOT"' EXIT

failures=0

fail() {
  printf 'FAIL: %s\n' "$1" >&2
  failures=$((failures + 1))
}

assert_eq() {
  local label="$1"
  local got="$2"
  local want="$3"
  if [ "$got" != "$want" ]; then
    fail "$label: got '$got', want '$want'"
  fi
}

assert_fails() {
  local label="$1"
  local expected_substring="$2"
  shift 2
  local output
  if output="$("$@" 2>&1)"; then
    fail "$label: expected failure, got success ('$output')"
    return
  fi
  if [[ "$output" != *"$expected_substring"* ]]; then
    fail "$label: error '$output' did not contain '$expected_substring'"
  fi
}

new_repo() {
  local name="$1"
  local dir="$TMP_ROOT/$name"
  mkdir -p "$dir"
  git -C "$dir" init -q -b main
  git -C "$dir" config user.name "Test User"
  git -C "$dir" config user.email "test@example.com"
  commit_msg "$dir" -m "chore: initial commit"
  git -C "$dir" tag -a v0.7.0 -m "release: v0.7.0"
  printf '%s\n' "$dir"
}

commit_msg() {
  local dir="$1"
  shift
  git -C "$dir" commit -q --allow-empty "$@"
}

# 1. auto + fix -> patch
repo="$(new_repo auto-fix)"
commit_msg "$repo" -m "fix(cli): handle empty input"
got="$(cd "$repo" && bash "$NEXT_VERSION" --bump auto)"
assert_eq "auto fix" "$got" "v0.7.1"

# 2. auto + feat -> minor (and feat(scope))
repo="$(new_repo auto-feat)"
commit_msg "$repo" -m "fix: small tweak"
commit_msg "$repo" -m "feat(dist): add installer"
got="$(cd "$repo" && bash "$NEXT_VERSION" --bump auto)"
assert_eq "auto feat" "$got" "v0.8.0"

# 3. auto + feat!: -> major
repo="$(new_repo auto-bang)"
commit_msg "$repo" -m "feat!: drop legacy flag"
got="$(cd "$repo" && bash "$NEXT_VERSION" --bump auto)"
assert_eq "auto feat!" "$got" "v1.0.0"

# 4. auto + refactor(scope)!: -> major
repo="$(new_repo auto-scoped-bang)"
commit_msg "$repo" -m "refactor(core)!: change config schema"
got="$(cd "$repo" && bash "$NEXT_VERSION" --bump auto)"
assert_eq "auto scoped bang" "$got" "v1.0.0"

# 5. auto + BREAKING CHANGE: in body -> major
repo="$(new_repo auto-breaking-space)"
commit_msg "$repo" -m "refactor: restructure output" -m "BREAKING CHANGE: JSON keys renamed"
got="$(cd "$repo" && bash "$NEXT_VERSION" --bump auto)"
assert_eq "auto BREAKING CHANGE" "$got" "v1.0.0"

# 6. auto + BREAKING-CHANGE: in body -> major
repo="$(new_repo auto-breaking-hyphen)"
commit_msg "$repo" -m "fix: tighten validation" -m "BREAKING-CHANGE: rejects legacy manifest"
got="$(cd "$repo" && bash "$NEXT_VERSION" --bump auto)"
assert_eq "auto BREAKING-CHANGE" "$got" "v1.0.0"

# 7. auto + non-feat/docs/ci commits -> patch
repo="$(new_repo auto-docs)"
commit_msg "$repo" -m "docs: clarify README"
commit_msg "$repo" -m "ci: pin runner"
got="$(cd "$repo" && bash "$NEXT_VERSION" --bump auto)"
assert_eq "auto docs/ci" "$got" "v0.7.1"

# 8. feat: mentioned only in commit body must NOT trigger minor
repo="$(new_repo auto-body-feat)"
commit_msg "$repo" -m "fix: update docs" -m "feat: this is only prose in the body"
got="$(cd "$repo" && bash "$NEXT_VERSION" --bump auto)"
assert_eq "feat in body stays patch" "$got" "v0.7.1"

# 9. manual bump overrides
repo="$(new_repo manual-overrides)"
commit_msg "$repo" -m "fix: tiny change"
assert_eq "manual patch" "$(cd "$repo" && bash "$NEXT_VERSION" --bump patch)" "v0.7.1"
assert_eq "manual minor" "$(cd "$repo" && bash "$NEXT_VERSION" --bump minor)" "v0.8.0"
assert_eq "manual major" "$(cd "$repo" && bash "$NEXT_VERSION" --bump major)" "v1.0.0"

# 10. explicit valid version override + summary file
repo="$(new_repo explicit-version)"
commit_msg "$repo" -m "fix: one change"
summary="$TMP_ROOT/summary.md"
got="$(cd "$repo" && bash "$NEXT_VERSION" --version v2.3.4 --summary-file "$summary")"
assert_eq "explicit override" "$got" "v2.3.4"
if ! grep -q '`v2.3.4`' "$summary" || ! grep -q 'fix: one change' "$summary"; then
  fail "summary file missing expected release info"
fi

# 11. reject invalid explicit versions and existing tag
repo="$(new_repo invalid-version)"
commit_msg "$repo" -m "fix: one change"
assert_fails "missing v prefix" "invalid --version" bash -c "cd '$repo' && '$NEXT_VERSION' --version 2.3.4"
assert_fails "leading zero" "invalid --version" bash -c "cd '$repo' && '$NEXT_VERSION' --version v01.2.3"
assert_fails "incomplete semver" "invalid --version" bash -c "cd '$repo' && '$NEXT_VERSION' --version v1.2"
assert_fails "prerelease rejected" "invalid --version" bash -c "cd '$repo' && '$NEXT_VERSION' --version v1.2.3-rc.1"
assert_fails "existing tag rejected" "already exists" bash -c "cd '$repo' && '$NEXT_VERSION' --version v0.7.0"
assert_fails "invalid bump rejected" "invalid --bump" bash -c "cd '$repo' && '$NEXT_VERSION' --bump nope"

# 12. ignore legacy agent-init/v* and prerelease tags
repo="$(new_repo ignore-legacy-tags)"
git -C "$repo" tag -a "agent-init/v9.9.9" -m "legacy"
git -C "$repo" tag -a "v9.0.0-alpha.1" -m "prerelease"
commit_msg "$repo" -m "feat: new capability"
got="$(cd "$repo" && bash "$NEXT_VERSION" --bump auto)"
assert_eq "ignores legacy and prerelease tags" "$got" "v0.8.0"

# 13. auto mode fails cleanly when there are no new commits since last tag
repo="$(new_repo no-new-commits)"
assert_fails "no new commits in auto" "no new commits" bash -c "cd '$repo' && '$NEXT_VERSION' --bump auto"

if [ "$failures" -ne 0 ]; then
  printf '%d test(s) failed\n' "$failures" >&2
  exit 1
fi
printf 'All next-version.sh tests passed.\n'
