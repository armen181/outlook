#!/bin/sh
# Build the release archives for Linux, Windows and macOS into dist/.
#
#   ./scripts/package.sh 1.2.3
#
# Needs Linux on amd64 with Go, zip and the GTK 3 / WebKitGTK 4.1 development
# packages: the desktop app exists for Linux only and is part of the
# linux-amd64 archive. The other archives hold the outlookgo program, which is
# the command line, the web app and the MCP server.

set -eu

version="${1:?usage: package.sh VERSION}"
version="${version#v}"
if ! printf "%s\n" "$version" | grep -Eq "^[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.+-]+)?$"; then
	echo "\"$version\" is not a version like 1.2.3 or 1.2.3-rc.1" >&2
	exit 2
fi

cd "$(dirname "$0")/.."
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
mkdir -p dist
ldflags="-s -w -X main.version=${version}"
archives=""

# package GOOS GOARCH NAME: NAME is how the system is called in the file name.
package() {
	name="outlookgo-${version}-$3-$2"
	dir="${stage}/${name}"
	ext=""
	[ "$1" = windows ] && ext=".exe"
	mkdir "$dir"
	echo "building ${name}"
	CGO_ENABLED=0 GOOS="$1" GOARCH="$2" \
		go build -trimpath -ldflags "$ldflags" -o "${dir}/outlookgo${ext}" ./cmd/outlookgo
	if [ "$1-$2" = linux-amd64 ]; then
		CGO_ENABLED=1 GOOS=linux GOARCH=amd64 \
			go build -trimpath -ldflags "$ldflags" -o "${dir}/outlookgo-desktop" ./cmd/outlookgo-desktop
	fi
	cp README.md CHANGELOG.md LICENSE "$dir"
	[ "$1" = linux ] && cp scripts/install.sh "$dir"
	if [ "$1" = windows ]; then
		archive="${name}.zip"
		(cd "$stage" && zip -qr "$archive" "$name")
	else
		archive="${name}.tar.gz"
		tar -C "$stage" --owner=0 --group=0 --numeric-owner -czf "${stage}/${archive}" "$name"
	fi
	mv "${stage}/${archive}" dist/
	archives="${archives} ${archive}"
}

package linux amd64 linux
package linux arm64 linux
package windows amd64 windows
package windows arm64 windows
package darwin amd64 macos
package darwin arm64 macos

# shellcheck disable=SC2086 # one argument per archive
(cd dist && sha256sum $archives >checksums.txt && cat checksums.txt)
