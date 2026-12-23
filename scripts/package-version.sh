#!/usr/bin/env bash
set -euo pipefail

action=$1
package=$2
target=$3
versions="orgs/${GITHUB_REPOSITORY_OWNER}/packages/container/$package/versions"

case "$action" in
  current)
    if result=$(gh api --paginate "$versions?per_page=100" 2>&1); then
      jq -r --arg tag "$target" '.[] | select((.metadata.container.tags // []) | index($tag)) | .id' <<< "$result"
    elif [[ "$result" != *'(HTTP 404)'* ]]; then
      printf '::warning::Could not identify the previous version of %s:%s.\n' "$package" "$target" >&2
    fi
    ;;
  prune)
    if [[ -z "$target" ]]; then
      exit 0
    fi
    if [[ ! "$target" =~ ^[0-9]+$ ]]; then
      printf '::warning::Expected one previous version ID for %s.\n' "$package" >&2
      exit 0
    fi
    # Check the old version again after pushing. It may still back another tag.
    for attempt in 1 2 3; do
      if ! result=$(gh api "$versions/$target" 2>&1); then
        if [[ "$result" != *'(HTTP 404)'* ]]; then
          printf '::warning::Could not check the tags of %s version %s.\n' "$package" "$target" >&2
        fi
        exit 0
      fi
      if jq -e '(.metadata.container.tags | type) == "array" and (.metadata.container.tags | length) == 0' <<< "$result" >/dev/null; then
        if ! gh api --method DELETE "$versions/$target"; then
          printf '::warning::Could not delete the untagged %s version %s.\n' "$package" "$target" >&2
        fi
        exit 0
      fi
      if [[ "$attempt" != 3 ]]; then
        sleep 2
      fi
    done
    ;;
  *)
    printf 'Usage: package-version.sh current <package> <tag> | prune <package> <version-id>\n' >&2
    exit 2
    ;;
esac
