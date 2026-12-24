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
    oci_field ref
}

release_url() {
  local revision=$1 release='https://github.com/vaibe-os/cli/releases'
  if [[ -z "$revision" ]]; then
    printf '%s/latest/download\n' "$release"
  else
    printf '%s/download/%s\n' "$release" "$revision"
  fi
}

oci_field() {
  local field=$1 asset=${2:-}
  if command -v python3 >/dev/null; then
    python3 -c '
import json, sys
data = json.load(sys.stdin)
field, asset = sys.argv[1:]
if field == "digest":
    values = [layer["digest"] for layer in data["layers"]
              if layer.get("annotations", {}).get("org.opencontainers.image.title") == asset]
    if len(values) != 1:
        sys.exit("Expected exactly one installer layer for " + asset)
    print(values[0])
elif field == "revision":
    print(data["annotations"]["org.opencontainers.image.revision"])
elif field == "ref":
    print(data["object"]["sha"])
else:
    print(data[field])
' "$field" "$asset"
  else
    jq -er --arg field "$field" --arg asset "$asset" '
      if $field == "digest" then
        [.layers[] | select(.annotations["org.opencontainers.image.title"] == $asset) | .digest]
        | if length == 1 then .[0] else error("Expected one installer layer") end
      elif $field == "revision" then .annotations["org.opencontainers.image.revision"]
      elif $field == "ref" then .object.sha
      else .[$field] end'
  fi
}

download_branch() {
  local revision=$1 asset=$2 destination=$3
  shift 3
  local ref source tag token manifest digest published
  local registry='https://ghcr.io/v2/vaibe-os/cli-installer'
  if ! command -v python3 >/dev/null && ! command -v jq >/dev/null; then
    printf 'Branch installation requires python3 or jq to read GitHub Packages metadata.\n' >&2
    return 1
  fi
  case "/$revision/" in
    /downloads/*|*//*|*/./*|*/../*)
      printf 'Invalid branch name: %s\n' "$revision" >&2
      return 1 ;;
  esac
  ref=$(encode_ref "$revision")
  if ! source=$(branch_sha "$ref") || [[ ! "$source" =~ ^[a-f0-9]{40}$ ]]; then
    printf 'Could not resolve branch %s.\n' "$revision" >&2
    return 1
  fi
  tag=$revision
  if [[ "$revision" != main && ! "$revision" =~ ^dev-v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    tag=$(printf '%s' "$revision" | "$@")
    tag="branch-${tag%% *}"
  fi
  if ! token=$(curl -fsSL 'https://ghcr.io/token?service=ghcr.io&scope=repository:vaibe-os/cli-installer:pull' | oci_field token) ||
     [[ ! "$token" =~ ^[A-Za-z0-9._~+/-]+=*$ ]]; then
    printf 'Could not obtain anonymous access to ghcr.io/vaibe-os/cli-installer.\n' >&2
    return 1
  fi
  if ! manifest=$(curl -fsSL -H "Authorization: Bearer $token" -H 'Accept: application/vnd.oci.image.manifest.v1+json' "$registry/manifests/$tag"); then
    printf 'No installer could be downloaded for branch %s. Check GitHub Actions and package visibility.\n' "$revision" >&2
    return 1
  fi
  if [[ "$(printf '%s' "$manifest" | oci_field artifactType)" != application/vnd.vaibe.cli.installers.v1 ]]; then
    printf 'Unexpected artifact type for branch %s.\n' "$revision" >&2
    return 1
  fi
  published=$(printf '%s' "$manifest" | oci_field revision)
  if [[ "$published" != "$source" ]]; then
    printf 'No installer is available for the current commit of %s (%s). Check GitHub Actions.\n' "$revision" "$source" >&2
    return 1
  fi
  digest=$(printf '%s' "$manifest" | oci_field digest "$asset")
  if [[ ! "$digest" =~ ^sha256:[a-f0-9]{64}$ ]]; then
    printf 'Invalid installer digest for %s.\n' "$asset" >&2
    return 1
  fi
  printf 'Downloading %s from GitHub Packages\n' "$asset" >&2
  curl -fsSL -H "Authorization: Bearer $token" "$registry/blobs/$digest" -o "$destination" || return 1
  printf '%s\n' "${digest#sha256:}"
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
  # Capture the quoted path before the function's local variables go out of scope.
  # shellcheck disable=SC2064
  trap "$(printf 'rm -rf -- %q' "$directory")" EXIT
  local expected actual
  if [[ -z "$revision" || "$revision" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    url=$(release_url "$revision")
    printf 'Downloading %s from %s\n' "$asset" "$url"
    curl -fsSL "$url/$asset" -o "$directory/$asset"
    curl -fsSL "$url/SHA256SUMS" -o "$directory/SHA256SUMS"
    expected=$(awk -v file="$asset" '$2 == file { print $1 }' "$directory/SHA256SUMS")
  else
    expected=$(download_branch "$revision" "$asset" "$directory/$asset" "${checksum[@]}")
  fi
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
  hash -r
  local binary=/usr/bin/vaibe selected
  if [[ "$asset" == *.pkg ]]; then binary=/usr/local/bin/vaibe; fi
  printf 'Installed %s. Current PATH selects %s\n' "$binary" "$(command -v vaibe || echo 'no vaibe')"
  "$binary" --version
  if "$binary" --help | grep -E "^[[:space:]]+agent[[:space:]]" >/dev/null; then
    printf 'Optional user setup: vaibe agent install codex claude\n'
    if [[ -t 1 && -r /dev/tty ]]; then
      printf 'Add startup instructions and a skill for codex, claude or both? [skip] '
      if read -r selected </dev/tty; then
        case "$selected" in
          both) "$binary" agent install codex claude ;;
          codex|claude) "$binary" agent install "$selected" ;;
          *) printf 'User settings unchanged.\n' ;;
        esac
      fi
    fi
  fi
}

install_vaibe "$@"
