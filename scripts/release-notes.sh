#!/bin/sh
# Print the text of a GitHub release: what to download, then the changes from
# CHANGELOG.md.
#
#   ./scripts/release-notes.sh 1.2.3
#
# The changes are the section of that version, or "Unreleased" when the
# changelog has no such section.

set -eu

version="${1:?usage: release-notes.sh VERSION}"
version="${version#v}"
cd "$(dirname "$0")/.."

section() {
	awk -v heading="## [$1]" '
		index($0, "## [") == 1 { inside = index($0, heading) == 1; next }
		inside { print }
	' CHANGELOG.md
}

# GitHub shows line breaks in release texts, so wrapped lines are joined.
unwrap() {
	awk '
		{ text = $0; sub(/^ +/, "", text) }
		text == "" || text ~ /^([-#|]|[0-9]+\.)/ || last == "" || last ~ /^#/ {
			if (NR > 1) printf "\n"
			printf "%s", $0
			last = text
			next
		}
		{ printf " %s", text }
		END { printf "\n" }
	'
}

changes=$(section "$version")
[ -n "$changes" ] || changes=$(section Unreleased)

file="outlookgo-${version}"
unwrap <<NOTES
## Download

| System | File | Contents |
|---|---|---|
| Linux, Intel/AMD | \`${file}-linux-amd64.tar.gz\` | desktop app, web app and command line |
| Linux, ARM | \`${file}-linux-arm64.tar.gz\` | web app and command line |
| Windows, Intel/AMD | \`${file}-windows-amd64.zip\` | web app and command line |
| Windows, ARM | \`${file}-windows-arm64.zip\` | web app and command line |
| macOS, Apple chip | \`${file}-macos-arm64.tar.gz\` | web app and command line |
| macOS, Intel | \`${file}-macos-amd64.tar.gz\` | web app and command line |

- **Linux:** unpack and run \`./install.sh\`. The desktop app needs GTK 3 and
  WebKitGTK 4.1 (Debian/Ubuntu: \`libgtk-3-0 libwebkit2gtk-4.1-0\`).
- **Windows:** unpack, open a terminal in the folder and run
  \`.\\outlookgo serve\`. The app opens in your browser.
- **macOS:** unpack, open a terminal in the folder and run
  \`xattr -d com.apple.quarantine outlookgo\`, then \`./outlookgo serve\`. The
  app opens in your browser.

The Windows and macOS programs are not signed, so the system may warn about an
unknown developer. \`checksums.txt\` holds the SHA-256 sums of all files.

## Changes
${changes}
NOTES
