#!/usr/bin/env bash

set -Eeuo pipefail

root_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
script_path="$root_dir/scripts/sync-issues.sh"
test_path="$(mktemp -d)"
trap 'rm -rf -- "$test_path"' EXIT

fail() {
  printf 'FAIL: %s\n' "$1" >&2
  exit 1
}

assert_file_contains() {
  local file="$1"
  local expected="$2"
  grep -F -- "$expected" "$file" >/dev/null \
    || fail "expected $file to contain: $expected"
}

run_success_case() {
  local script="$1"
  local name="$2"
  local target="$test_path/$name"
  local log="$target/gh.log"

  mkdir -p -- "$target/issues"
  printf 'stale cache\n' > "$target/issues/stale.md"
  printf 'notes\n' > "$target/issues/notes.txt"

  if ! (
    cd -- "$target"
    GH_CALL_LOG="$log" \
      PATH="$root_dir/internal/templates/testdata:$PATH" \
      bash "$script"
  ); then
    fail "$name synchronization failed"
  fi

  assert_file_contains "$target/issues/notes.txt" 'notes'
  [[ ! -e "$target/issues/stale.md" ]] \
    || fail "$name kept a stale issue file after a successful sync"
  [[ -f "$target/issues/42-first-issue.md" ]] \
    || fail "$name did not create the titled issue file"
  [[ -f "$target/issues/7-issue.md" ]] \
    || fail "$name did not create the fallback-slug issue file"
  [[ "$(wc -l < "$log")" -eq 1 ]] \
    || fail "$name made more than one GitHub CLI call"
  ! grep -F -- 'issue view' "$log" >/dev/null \
    || fail "$name still called gh issue view"

  assert_file_contains "$target/issues/42-first-issue.md" '**Labels**: bug, status:ready'
  assert_file_contains "$target/issues/42-first-issue.md" $'line two\twith tab'
  assert_file_contains "$target/issues/42-first-issue.md" '### Comentário por @alice:'
  assert_file_contains "$target/issues/42-first-issue.md" 'comentário 2'

  local no_labels="$target/issues/8-sem-rtulosna-pauta.md"
  local no_body="$target/issues/9-sem-descrio.md"
  [[ -f "$no_labels" && -f "$no_body" ]] \
    || fail "$name did not create the issues with empty fields"
  diff -u <(printf '%s\n' $'# Issue #8: Sem rótulos\tna pauta' '' \
    '## Descrição' 'Critério de aceite' 'segunda linha' '') "$no_labels"
  diff -u <(printf '%s\n' '# Issue #9: Sem descrição' '**Labels**: bug' '' \
    '## Descrição' '' '' '## Discussão' '### Comentário por @alice:' \
    $'comentário\tcom tab') "$no_body"
}

run_failure_case() {
  local mode="$1"
  local target="$test_path/$mode"
  local log="$target/gh.log"

  mkdir -p -- "$target/issues"
  printf 'existing cache\n' > "$target/issues/existing.md"

  if (
    cd -- "$target"
      GH_MODE="$mode" \
      GH_CALL_LOG="$log" \
      PATH="$root_dir/internal/templates/testdata:$PATH" \
      bash "$script_path"
  ); then
    fail "$mode response returned success"
  fi

  assert_file_contains "$target/issues/existing.md" 'existing cache'
}

run_empty_case() {
  local target="$test_path/empty"
  local log="$target/gh.log"

  mkdir -p -- "$target/issues"
  printf 'stale cache\n' > "$target/issues/stale.md"
  printf 'notes\n' > "$target/issues/notes.txt"

  if ! (
    cd -- "$target"
      GH_MODE=empty \
      GH_CALL_LOG="$log" \
      PATH="$root_dir/internal/templates/testdata:$PATH" \
      bash "$script_path"
  ); then
    fail 'empty issue synchronization failed'
  fi

  assert_file_contains "$target/issues/notes.txt" 'notes'
  [[ ! -e "$target/issues/stale.md" ]] \
    || fail 'empty synchronization kept a stale issue file'
  [[ "$(find "$target/issues" -maxdepth 1 -type f -name '*.md' -print | wc -l)" -eq 0 ]] \
    || fail 'empty synchronization created issue files'
}

run_publication_failure_case() {
  local target="$test_path/$1"
  local log="$target/gh.log"

  mkdir -p -- "$target/issues" "$target/bin"
  printf 'existing cache\n\n' > "$target/issues/stale.md"
  printf 'notes\n' > "$target/issues/notes.txt"

  if [[ "$1" == collision ]]; then
    mkdir -- "$target/issues/42-first-issue.md"
    printf 'keep me\n' > "$target/issues/42-first-issue.md/aux"
  else
    printf 'original first issue\n' > "$target/issues/42-first-issue.md"
    cat > "$target/bin/mv" <<'MOCK'
#!/usr/bin/env bash
set -Eeuo pipefail
if [[ "${2:-}" == issues.tmp.*/42-first-issue.md && "${@: -1}" == issues/ ]]; then
  "$REAL_MV" -- "$2" issues/
  "$REAL_MV" -- "$3" issues/
  printf 'injected publication failure\n' >&2
  exit 1
fi
exec "$REAL_MV" "$@"
MOCK
    chmod +x "$target/bin/mv"
  fi
  cp -R -- "$target/issues" "$target/previous"

  if (
    cd -- "$target"
    REAL_MV="$(command -v mv)" GH_CALL_LOG="$log" \
      PATH="$target/bin:$root_dir/internal/templates/testdata:$PATH" bash "$script_path"
  ) > "$target/sync.log" 2>&1; then
    fail "$1 returned success"
  fi

  assert_file_contains "$target/sync.log" 'Erro:'
  if [[ "$1" == interrupted-publication ]]; then
    assert_file_contains "$target/sync.log" 'injected publication failure'
  fi
  diff -r -- "$target/previous" "$target/issues"
}

run_worktree_and_root_cases() {
  local repo="$test_path/git-main"
  local wt="$test_path/git-wt"
  local custom="$test_path/custom-issues"
  local log="$test_path/git-gh.log"

  mkdir -p -- "$repo/scripts" "$repo/subdir"
  cp -- "$script_path" "$repo/scripts/sync-issues.sh"
  chmod +x "$repo/scripts/sync-issues.sh"
  git -C "$repo" init -q
  git -C "$repo" config user.email "test@example.com"
  git -C "$repo" config user.name "Test"
  git -C "$repo" add scripts/sync-issues.sh
  git -C "$repo" commit -q -m "chore: add sync script"
  git -C "$repo" worktree add -q --detach "$wt" HEAD

  # 1. Invoking secondary worktree's script from the main checkout writes into the worktree.
  if ! (
    cd -- "$repo"
    GH_CALL_LOG="$log" \
      PATH="$root_dir/internal/templates/testdata:$PATH" \
      bash "$wt/scripts/sync-issues.sh"
  ); then
    fail 'worktree invocation failed'
  fi
  [[ -f "$wt/issues/42-first-issue.md" ]] \
    || fail 'worktree invocation did not write into worktree issues/'
  [[ ! -e "$repo/issues" ]] \
    || fail 'worktree invocation unexpectedly polluted main checkout issues/'

  # 2. Invoking from a subdirectory resolves to the repository root.
  if ! (
    cd -- "$repo/subdir"
    GH_CALL_LOG="$log" \
      PATH="$root_dir/internal/templates/testdata:$PATH" \
      bash "$repo/scripts/sync-issues.sh"
  ); then
    fail 'subdirectory invocation failed'
  fi
  [[ -f "$repo/issues/42-first-issue.md" ]] \
    || fail 'subdirectory invocation did not write into repo root issues/'
  [[ ! -e "$repo/subdir/issues" ]] \
    || fail 'subdirectory invocation created subdir/issues/'

  # 3. Explicit ISSUES_DIR overrides automatic root resolution.
  if ! (
    cd -- "$repo"
    ISSUES_DIR="$custom" \
      GH_CALL_LOG="$log" \
      PATH="$root_dir/internal/templates/testdata:$PATH" \
      bash "$wt/scripts/sync-issues.sh"
  ); then
    fail 'explicit ISSUES_DIR invocation failed'
  fi
  [[ -f "$custom/42-first-issue.md" ]] \
    || fail 'explicit ISSUES_DIR did not receive synced issues'
}

run_success_case "$script_path" root
run_failure_case failure
run_failure_case malformed
run_empty_case
run_publication_failure_case collision
run_publication_failure_case interrupted-publication
run_worktree_and_root_cases

printf 'PASS: sync-issues.sh aggregation and cache safety checks\n'
