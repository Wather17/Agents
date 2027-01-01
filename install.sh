#!/bin/sh

set -eu

compute_sha256() {
  file="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$file" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$file" | awk '{print $1}'
  else
    printf 'error: neither sha256sum nor shasum is installed\n' >&2
    exit 1
  fi
}

lookup_expected_sha256() {
  checksum_file="$1"
  asset_name="$2"
  awk -v target="$asset_name" '
    NF >= 2 {
      name = $2
      sub(/^\*/, "", name)
      if (name == target) {
        print tolower($1)
        exit
      }
    }
  ' "$checksum_file"
}

validate_version() {
  ver="$1"
  case "$ver" in
    latest) return 0 ;;
    *)
      if printf '%s\n' "$ver" | grep -Eq '^(agent-init/)?v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'; then
        return 0
      fi
      printf "error: invalid AGENT_INIT_VERSION '%s' (expected latest, vX.Y.Z, or agent-init/vX.Y.Z)\n" "$ver" >&2
      exit 1
      ;;
  esac
}

detect_platform() {
  raw_os="$(uname -s)"
  case "$raw_os" in
    Linux) os="linux" ;;
    Darwin) os="darwin" ;;
    *)
      printf 'error: unsupported operating system: %s\n' "$raw_os" >&2
      exit 1
      ;;
  esac

  raw_arch="$(uname -m)"
  case "$raw_arch" in
    x86_64|amd64) arch="amd64" ;;
    aarch64|arm64) arch="arm64" ;;
    *)
      printf 'error: unsupported architecture: %s\n' "$raw_arch" >&2
      exit 1
      ;;
  esac
}

main() {
  if ! command -v curl >/dev/null 2>&1; then
    printf 'error: curl is required to install agent-init\n' >&2
    exit 1
  fi

  version="${AGENT_INIT_VERSION:-latest}"
  validate_version "$version"

  install_dir="${AGENT_INIT_INSTALL_DIR:-${XDG_BIN_HOME:-$HOME/.local/bin}}"
  base_url="${AGENT_INIT_DOWNLOAD_BASE_URL:-https://github.com/Wather17/Agents/releases}"
  base_url="${base_url%/}"

  detect_platform
  asset="agent-init-${os}-${arch}"

  if [ "$version" = "latest" ]; then
    download_prefix="${base_url}/latest/download"
  else
    download_prefix="${base_url}/download/${version}"
  fi

  tmp_dir="$(mktemp -d)"
  tmp_dest=""
  trap 'rm -rf "$tmp_dir"; if [ -n "$tmp_dest" ] && [ -e "$tmp_dest" ]; then rm -f "$tmp_dest"; fi' EXIT INT TERM

  printf 'Downloading %s (%s)...\n' "$asset" "$version"
  curl -fsSL "${download_prefix}/${asset}" -o "${tmp_dir}/${asset}"
  curl -fsSL "${download_prefix}/checksums.txt" -o "${tmp_dir}/checksums.txt"

  expected="$(lookup_expected_sha256 "${tmp_dir}/checksums.txt" "$asset")"
  if [ -z "$expected" ]; then
    printf 'error: checksum entry for %s not found in checksums.txt\n' "$asset" >&2
    exit 1
  fi

  actual="$(compute_sha256 "${tmp_dir}/${asset}" | tr '[:upper:]' '[:lower:]')"
  if [ "$actual" != "$expected" ]; then
    printf 'error: checksum mismatch for %s (expected %s, got %s)\n' "$asset" "$expected" "$actual" >&2
    exit 1
  fi

  mkdir -p "$install_dir"
  tmp_dest="$(mktemp "${install_dir}/.agent-init.XXXXXX")"
  cp "${tmp_dir}/${asset}" "$tmp_dest"
  chmod 0755 "$tmp_dest"
  dest="${install_dir}/agent-init"
  mv -f "$tmp_dest" "$dest"
  tmp_dest=""

  printf 'Installed agent-init to %s\n' "$dest"
  "$dest" version

  case ":${PATH:-}:" in
    *":${install_dir}:"*) ;;
    *)
      printf '\nwarning: %s is not in your PATH.\n' "$install_dir" >&2
      printf 'Add it to your shell profile, for example:\n  export PATH="%s:$PATH"\n' "$install_dir" >&2
      ;;
  esac
}

main "$@"
