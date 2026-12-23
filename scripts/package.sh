#!/bin/sh
set -eu

if [ "$#" -ne 4 ]; then
    printf 'Usage: sh scripts/package.sh <deb|pkg> <binary> <version> <output>\n' >&2
    exit 2
fi
format=$1
binary=$2
version=$3
output=$4
license=$(dirname "$0")/../LICENSE
root=$(mktemp -d)
trap 'rm -rf "$root"' EXIT
chmod 755 "$root"

case "$format" in
    deb)
        install -D -m 0755 "$binary" "$root/usr/bin/vaibe"
        install -D -m 0644 "$license" "$root/usr/share/doc/vaibe/copyright"
        mkdir "$root/DEBIAN"
        cat > "$root/DEBIAN/control" <<CONTROL
Package: vaibe
Version: $version
Architecture: amd64
Maintainer: vAIbe OS
Section: utils
Priority: optional
Depends: git
Description: Command-line interface for vAIbe OS
CONTROL
        dpkg-deb --root-owner-group --build "$root" "$output"
        ;;
    pkg)
        mkdir -p "$root/usr/local/bin" "$root/usr/local/share/doc/vaibe"
        install -m 0755 "$binary" "$root/usr/local/bin/vaibe"
        install -m 0644 "$license" "$root/usr/local/share/doc/vaibe/LICENSE"
        pkgbuild --root "$root" --ownership recommended --identifier org.vaibe-os.cli \
            --version "$version" --install-location / "$output"
        ;;
    *)
        printf 'Unsupported package format: %s\n' "$format" >&2
        exit 2
        ;;
esac
