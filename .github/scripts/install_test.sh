#!/usr/bin/env bash

set -Eeuo pipefail

root_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
installer="$root_dir/install.sh"
test_dir="$(mktemp -d)"
trap 'rm -rf -- "$test_dir"' EXIT

fail() {
  printf 'FAIL: %s\n' "$1" >&2
  exit 1
}

make_mock_bin() {
  local dir="$1"
  mkdir -p -- "$dir"
  cat > "$dir/uname" <<'MOCK'
#!/usr/bin/env bash
case "${1:-}" in
  -s) printf '%s\n' "${MOCK_UNAME_S:-Linux}" ;;
  -m) printf '%s\n' "${MOCK_UNAME_M:-x86_64}" ;;
  *) exit 1 ;;
esac
MOCK
  cat > "$dir/curl" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
url=""
out=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
printf '%s\n' "$url" >> "${MOCK_CURL_LOG}"
case "$url" in
  */checksums.txt) cp -- "${MOCK_CHECKSUMS}" "$out" ;;
  */agent-init-*) cp -- "${MOCK_BINARY}" "$out" ;;
  *) exit 22 ;;
esac
MOCK
  chmod +x "$dir/uname" "$dir/curl"
}

fake_bin="$test_dir/fake-bin"
cat > "$fake_bin" <<'BIN'
#!/usr/bin/env sh
printf 'agent-init v9.9.9\n'
BIN
chmod +x "$fake_bin"
sha="$(if command -v sha256sum >/dev/null 2>&1; then sha256sum "$fake_bin" | awk '{print $1}'; else shasum -a 256 "$fake_bin" | awk '{print $1}'; fi)"

mock_bin="$test_dir/mock-bin"
make_mock_bin "$mock_bin"

good_checksums="$test_dir/good-checksums.txt"
printf '%s  agent-init-linux-amd64\n' "$sha" > "$good_checksums"
printf '%s  agent-init-darwin-arm64\n' "$sha" >> "$good_checksums"

# 1. Success (latest, Linux amd64, install dir NOT in PATH -> emits warning)
install_dir="$test_dir/install-latest"
log="$test_dir/latest.log"
output="$(
  PATH="$mock_bin:$PATH" \
  MOCK_CURL_LOG="$log" \
  MOCK_BINARY="$fake_bin" \
  MOCK_CHECKSUMS="$good_checksums" \
  AGENT_INIT_INSTALL_DIR="$install_dir" \
  sh "$installer" 2>&1
)"
[[ -x "$install_dir/agent-init" ]] || fail "latest install did not create executable"
grep -Fq "agent-init v9.9.9" <<< "$output" || fail "latest install did not print version"
grep -Fq "not in your PATH" <<< "$output" || fail "expected PATH warning when install dir is absent from PATH"
grep -Fq "https://github.com/Wather17/Agents/releases/latest/download/agent-init-linux-amd64" "$log" || fail "unexpected download URL for latest"

# 2. Success (explicit version, macOS arm64, install dir IN PATH -> no warning)
install_mac="$test_dir/install-mac"
mkdir -p -- "$install_mac"
log_mac="$test_dir/mac.log"
output_mac="$(
  PATH="$install_mac:$mock_bin:$PATH" \
  MOCK_UNAME_S="Darwin" \
  MOCK_UNAME_M="arm64" \
  MOCK_CURL_LOG="$log_mac" \
  MOCK_BINARY="$fake_bin" \
  MOCK_CHECKSUMS="$good_checksums" \
  AGENT_INIT_VERSION="v1.2.3" \
  AGENT_INIT_INSTALL_DIR="$install_mac" \
  sh "$installer" 2>&1
)"
[[ -x "$install_mac/agent-init" ]] || fail "macOS explicit install did not create executable"
grep -Fq "https://github.com/Wather17/Agents/releases/download/v1.2.3/agent-init-darwin-arm64" "$log_mac" || fail "unexpected download URL for explicit macOS version"
if grep -Fq "not in your PATH" <<< "$output_mac"; then
  fail "did not expect PATH warning when install dir is already in PATH"
fi

# 3. Checksum mismatch must fail without altering existing destination
bad_checksums="$test_dir/bad-checksums.txt"
printf '0000000000000000000000000000000000000000000000000000000000000000  agent-init-linux-amd64\n' > "$bad_checksums"
existing_dir="$test_dir/install-existing"
mkdir -p -- "$existing_dir"
printf 'keep-me\n' > "$existing_dir/agent-init"
if PATH="$mock_bin:$PATH" MOCK_CURL_LOG="$test_dir/bad.log" MOCK_BINARY="$fake_bin" MOCK_CHECKSUMS="$bad_checksums" AGENT_INIT_INSTALL_DIR="$existing_dir" sh "$installer" >/dev/null 2>&1; then
  fail "checksum mismatch should have failed"
fi
[[ "$(cat "$existing_dir/agent-init")" == "keep-me" ]] || fail "checksum mismatch modified existing executable"

# 4. Missing asset entry in checksums.txt must fail
missing_checksums="$test_dir/missing-checksums.txt"
printf '%s  agent-init-other\n' "$sha" > "$missing_checksums"
if PATH="$mock_bin:$PATH" MOCK_CURL_LOG="$test_dir/missing.log" MOCK_BINARY="$fake_bin" MOCK_CHECKSUMS="$missing_checksums" AGENT_INIT_INSTALL_DIR="$test_dir/install-missing" sh "$installer" >/dev/null 2>&1; then
  fail "missing checksum entry should have failed"
fi

# 5. Invalid version rejected
if PATH="$mock_bin:$PATH" MOCK_CURL_LOG="$test_dir/ver.log" AGENT_INIT_VERSION="../evil" sh "$installer" >/dev/null 2>&1; then
  fail "invalid AGENT_INIT_VERSION should have failed"
fi

# 6. Unsupported OS/arch rejected
if PATH="$mock_bin:$PATH" MOCK_UNAME_S="FreeBSD" MOCK_CURL_LOG="$test_dir/os.log" sh "$installer" >/dev/null 2>&1; then
  fail "unsupported OS should have failed"
fi
if PATH="$mock_bin:$PATH" MOCK_UNAME_M="i386" MOCK_CURL_LOG="$test_dir/arch.log" sh "$installer" >/dev/null 2>&1; then
  fail "unsupported arch should have failed"
fi

printf 'PASS: install.sh contract and edge-case checks\n'
