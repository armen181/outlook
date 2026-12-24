#!/bin/sh
# Install outlookgo from a source checkout or a release tarball.
#
#   install.sh              # install for the current user
#   install.sh --system     # install into /usr/local (needs root)
#   install.sh --prefix DIR # install under DIR (default ~/.local)
#   install.sh --no-desktop # install only the CLI/server
#   install.sh --uninstall  # remove what this script installed
#
# The script is scripts/install.sh in a checkout and install.sh in an archive.
#
# The programs go into <prefix>/bin, the desktop app also into the application
# menu. A release archive already holds the programs. In a source checkout the
# script builds them, which needs Go 1.26+ and, for the desktop app, the
# GTK3/WebKitGTK-4.1 development packages; without those only the CLI/server is
# installed.

set -eu

prefix="${HOME}/.local"
system_install=0
with_desktop=1
uninstall=0
app_id="outlookgo"

usage() {
	cat <<'EOF'
usage: install.sh [--system] [--prefix DIR] [--no-desktop] [--uninstall]

  --system      install into /usr/local (requires root)
  --prefix DIR  install prefix (default: ~/.local)
  --no-desktop  install only the CLI/server binary
  --uninstall   remove files installed by a previous run
EOF
}

while [ $# -gt 0 ]; do
	case "$1" in
	--system)
		system_install=1
		prefix="/usr/local"
		shift
		;;
	--prefix)
		prefix="${2:?--prefix needs a directory}"
		shift 2
		;;
	--no-desktop)
		with_desktop=0
		shift
		;;
	--uninstall)
		uninstall=1
		shift
		;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		echo "unknown option: $1" >&2
		usage >&2
		exit 2
		;;
	esac
done

bindir="${prefix}/bin"
data="${XDG_DATA_HOME:-$HOME/.local/share}"
[ "$system_install" = 1 ] && data="${prefix}/share"

if [ "$uninstall" = 1 ]; then
	rm -f "${bindir}/outlookgo" "${bindir}/outlookgo-desktop"
	rm -f "${data}/applications/${app_id}.desktop" \
		"${data}/icons/hicolor/scalable/apps/${app_id}.svg" \
		"${data}/icons/hicolor/256x256/apps/${app_id}.png"
	echo "removed outlookgo from ${prefix}"
	exit 0
fi

if [ "$(id -u)" = 0 ] && [ "$system_install" = 0 ]; then
	echo "run as a normal user, or pass --system to install into /usr/local" >&2
	exit 1
fi
if [ "$system_install" = 1 ] && [ "$(id -u)" != 0 ]; then
	echo "--system needs root (try: sudo $0 --system)" >&2
	exit 1
fi

# programs is the folder with the finished programs.
programs=$(cd "$(dirname "$0")" && pwd)
if [ ! -f "${programs}/outlookgo" ]; then
	source=$(cd "${programs}/.." && pwd)
	command -v go >/dev/null 2>&1 || {
		echo "Go is required to build outlookgo (https://go.dev/dl/)" >&2
		exit 1
	}
	programs=$(mktemp -d)
	trap 'rm -rf "$programs"' EXIT

	echo "building outlookgo…"
	(cd "$source" && go build -trimpath -ldflags "-s -w" -o "${programs}/outlookgo" ./cmd/outlookgo)
	if [ "$with_desktop" = 1 ]; then
		if pkg-config --exists gtk+-3.0 webkit2gtk-4.1 2>/dev/null; then
			echo "building outlookgo-desktop…"
			(cd "$source" && go build -trimpath -ldflags "-s -w" -o "${programs}/outlookgo-desktop" ./cmd/outlookgo-desktop)
		else
			echo "GTK3/WebKitGTK-4.1 development packages not found - skipping the desktop app" >&2
			echo "install them with: sudo apt install libgtk-3-dev libwebkit2gtk-4.1-dev" >&2
		fi
	fi
fi

install -d "$bindir"
install -m 0755 "${programs}/outlookgo" "${bindir}/outlookgo"
echo "installed ${bindir}/outlookgo"

start="outlookgo serve"
if [ "$with_desktop" = 1 ] && [ -f "${programs}/outlookgo-desktop" ]; then
	install -m 0755 "${programs}/outlookgo-desktop" "${bindir}/outlookgo-desktop"
	echo "installed ${bindir}/outlookgo-desktop"
	# The app writes its own menu entry and icons.
	if XDG_DATA_HOME="$data" "${bindir}/outlookgo-desktop" --install; then
		start="outlookgo-desktop"
	else
		echo >&2
		echo "the desktop app cannot start yet: it needs GTK 3 and WebKitGTK 4.1" >&2
		echo "  Debian/Ubuntu: sudo apt install libgtk-3-0 libwebkit2gtk-4.1-0" >&2
		echo "  Fedora:        sudo dnf install gtk3 webkit2gtk4.1" >&2
		echo "  Arch:          sudo pacman -S gtk3 webkit2gtk-4.1" >&2
		echo "then add it to the application menu: ${bindir}/outlookgo-desktop --install" >&2
	fi
fi

case ":${PATH}:" in
*":${bindir}:"*) ;;
*)
	echo
	echo "note: ${bindir} is not in your PATH; add it with:"
	echo "  export PATH=\"${bindir}:\$PATH\""
	;;
esac

echo
echo "done. Start the app with: ${start}"
echo "Sign in, or run 'outlookgo --help' for the command line."
