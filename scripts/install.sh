#!/usr/bin/env bash
set -euo pipefail

encode_ref() {
  local LC_ALL=C ref=$1 char i
  for ((i=0; i<${#ref}; i++)); do
    char=${ref:i:1}
    case "$char" in
      [a-zA-Z0-9._~/-]) printf '%s' "$char" ;;
      *) printf '%%%02X' "'$char" ;;
    esac
  done
}

branch_sha() {
  curl -fsSL -H 'Cache-Control: no-cache' "https://api.github.com/repos/vaibe-os/cli/git/ref/heads/$1" |
    sed -n 's/^[[:space:]]*"sha": *"\([a-f0-9]*\)".*/\1/p'
}

download_url() {
  local revision=$1 release='https://github.com/vaibe-os/cli/releases'
  local encoded source snapshot url
  if [[ -z "$revision" ]]; then
    printf '%s/latest/download\n' "$release"
  elif [[ "$revision" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    printf '%s/download/%s\n' "$release" "$revision"
  else
    case "/$revision/" in
      /downloads/*|*//*|*/./*|*/../*)
        printf 'Invalid branch name: %s\n' "$revision" >&2
        return 1
        ;;
    esac
    encoded=$(encode_ref "$revision")
    if ! source=$(branch_sha "$encoded") || [[ ! "$source" =~ ^[a-f0-9]{40}$ ]]; then
      printf 'Could not resolve branch %s.\n' "$revision" >&2
      return 1
    fi
    if ! snapshot=$(branch_sha "downloads/$encoded") || [[ ! "$snapshot" =~ ^[a-f0-9]{40}$ ]]; then
      printf 'No installer has been published for branch %s yet. Check GitHub Actions.\n' "$revision" >&2
      return 1
    fi
    url="https://raw.githubusercontent.com/vaibe-os/cli/$snapshot"
    if [[ "$(curl -fsSL "$url/SOURCE_REVISION")" != "$source" ]]; then
      printf 'No installer is available for the current commit of %s (%s). Check GitHub Actions.\n' "$revision" "$source" >&2
      return 1
    fi
    printf '%s\n' "$url"
  fi
}

install_vaibe() {
  local revision=
  local asset checksum command directory url
  local -a install

  if [[ $# -eq 1 && ( "$1" == -h || "$1" == --help ) ]]; then
    printf 'Usage: bash scripts/install.sh [--revision <tag-or-branch>]\n'
    return
  elif [[ $# -eq 2 && "$1" == --revision && -n "$2" ]]; then
    revision=$2
  elif [[ $# -ne 0 ]]; then
    printf 'Usage: bash scripts/install.sh [--revision <tag-or-branch>]\n' >&2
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
      install=(apt-get install -y --allow-downgrades)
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
  url=$(download_url "$revision")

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
