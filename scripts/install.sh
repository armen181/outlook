#!/bin/sh
# Install outlookgo from a source checkout or a release tarball.
#
#   ./scripts/install.sh              # install from this checkout (user-local)
#   ./scripts/install.sh --system     # install into /usr/local (needs root)
#   ./scripts/install.sh --prefix DIR # install under DIR (default ~/.local)
#   ./scripts/install.sh --no-desktop # skip the desktop launcher entry
#   ./scripts/install.sh --uninstall  # remove what this script installed
#
# The script builds the binaries with Go, installs them into
# <prefix>/bin and registers a desktop entry for the current user. It needs
# Go 1.22+ and the GTK3/WebKitGTK-4.1 development packages for the desktop
# build; without them only the CLI/server is installed.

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
appdir="${prefix}/share/applications"
entry="${appdir}/${app_id}.desktop"

data_home="${XDG_DATA_HOME:-$HOME/.local/share}"
user_entry="${data_home}/applications/${app_id}.desktop"

if [ "$uninstall" = 1 ]; then
	rm -f "${bindir}/outlookgo" "${bindir}/outlookgo-desktop"
	rm -f "$entry" "$user_entry"
	echo "removed outlookgo from ${prefix}"
	exit 0
fi

here=$(cd "$(dirname "$0")/.." && pwd)

if [ "$(id -u)" = 0 ] && [ "$system_install" = 0 ]; then
	echo "run as a normal user, or pass --system to install into /usr/local" >&2
	exit 1
fi
if [ "$system_install" = 1 ] && [ "$(id -u)" != 0 ]; then
	echo "--system needs root (try: sudo $0 --system)" >&2
	exit 1
fi

command -v go >/dev/null 2>&1 || {
	echo "Go is required to build outlookgo (https://go.dev/dl/)" >&2
	exit 1
}

echo "building outlookgo…"
(cd "$here" && go build -trimpath -ldflags "-s -w" -o "${TMPDIR:-/tmp}/outlookgo.build" ./cmd/outlookgo)

desktop_built=0
if [ "$with_desktop" = 1 ]; then
	if pkg-config --exists gtk+-3.0 webkit2gtk-4.1 2>/dev/null; then
		echo "building outlookgo-desktop…"
		(cd "$here" && go build -trimpath -ldflags "-s -w" -o "${TMPDIR:-/tmp}/outlookgo-desktop.build" ./cmd/outlookgo-desktop)
		desktop_built=1
	else
		echo "GTK3/WebKitGTK-4.1 development packages not found - skipping the desktop app" >&2
		echo "install them with: sudo apt install libgtk-3-dev libwebkit2gtk-4.1-dev" >&2
	fi
fi

install -d "$bindir"
install -m 0755 "${TMPDIR:-/tmp}/outlookgo.build" "${bindir}/outlookgo"
rm -f "${TMPDIR:-/tmp}/outlookgo.build"
echo "installed ${bindir}/outlookgo"

if [ "$desktop_built" = 1 ]; then
	install -m 0755 "${TMPDIR:-/tmp}/outlookgo-desktop.build" "${bindir}/outlookgo-desktop"
	rm -f "${TMPDIR:-/tmp}/outlookgo-desktop.build"
	echo "installed ${bindir}/outlookgo-desktop"

	if [ "$system_install" = 1 ]; then
		install -d "$appdir"
		target="$entry"
	else
		install -d "$(dirname "$user_entry")"
		target="$user_entry"
	fi
	cat >"$target" <<EOF
[Desktop Entry]
Type=Application
Name=Outlook Go
Comment=Microsoft 365 and IMAP mail and calendar client
Exec=${bindir}/outlookgo-desktop
Icon=${app_id}
Terminal=false
Categories=Network;Email;Calendar;
StartupWMClass=${app_id}
EOF
	echo "installed ${target}"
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
echo "done. Start the app with: outlookgo-desktop"
echo "Sign in, or run 'outlookgo --help' for the command line."
