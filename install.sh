#!/usr/bin/env bash
set -euo pipefail

install_vaibe() {
  local channel=latest/download
  local asset checksum command directory url
  local -a install

  case "${1:-}" in
    '') ;;
    --main) channel=download/cli-main ;;
    -h|--help)
      printf 'Usage: bash install.sh [--main]\n'
      return
      ;;
    *)
      printf 'Usage: bash install.sh [--main]\n' >&2
      return 2
      ;;
  esac
  if [[ $# -gt 1 ]]; then
    printf 'Usage: bash install.sh [--main]\n' >&2
    return 2
  fi

  case "$(uname -s)/$(uname -m)" in
    Linux/x86_64)
      if ! command -v apt-get >/dev/null || ! command -v dpkg >/dev/null; then
        printf 'The Linux installer requires an amd64 Debian or Ubuntu system.\n' >&2
        return 1
      fi
      asset=vaibe-linux-amd64.deb
      checksum=(sha256sum)
      install=(apt-get install -y)
      if [[ "$channel" == download/cli-main ]]; then
        install+=(--allow-downgrades)
      fi
      ;;
    Darwin/arm64)
      asset=vaibe-macos-arm64.pkg
      checksum=(shasum -a 256)
      install=(installer -pkg)
      ;;
    *)
      printf 'Supported systems: Debian or Ubuntu amd64, and macOS Apple Silicon.\n' >&2
      return 1
      ;;
  esac
  for command in curl "${checksum[0]}" "${install[0]}"; do
    if ! command -v "$command" >/dev/null; then
      printf 'Missing required command: %s\n' "$command" >&2
      return 1
    fi
  done

  directory=$(mktemp -d)
  trap "$(printf 'rm -rf -- %q' "$directory")" EXIT
  url="https://github.com/vaibe-os/cli/releases/$channel"

  printf 'Downloading %s from %s\n' "$asset" "$url"
  curl -fsSL "$url/$asset" -o "$directory/$asset"
  curl -fsSL "$url/SHA256SUMS" -o "$directory/SHA256SUMS"
  local expected actual
  expected=$(awk -v file="$asset" '$2 == file { print $1 }' "$directory/SHA256SUMS")
  actual=$("${checksum[@]}" "$directory/$asset")
  if [[ ! "$expected" =~ ^[[:xdigit:]]{64}$ || "${actual%% *}" != "$expected" ]]; then
    printf 'Checksum verification failed for %s.\n' "$asset" >&2
    return 1
  fi

  if [[ "$asset" == *.deb ]]; then
    chmod 755 "$directory"
    install+=("$directory/$asset")
  else
    install+=("$directory/$asset" -target /)
  fi
  if [[ "$EUID" -ne 0 ]]; then
    install=(sudo "${install[@]}")
  fi
  "${install[@]}"
}

install_vaibe "$@"
