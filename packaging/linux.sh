#!/bin/sh
set -eu

binary=$1
version=$2
output=$3
root=$(mktemp -d)
trap 'rm -rf "$root"' EXIT

install -D -m 0755 "$binary" "$root/usr/bin/vaibe"
license=$(dirname "$0")/../LICENSE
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
