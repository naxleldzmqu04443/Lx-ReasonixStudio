#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TOOLCHAIN_DIR="${REASONIX_TOOLCHAIN_DIR:-}"

usage() {
	cat <<'EOF'
Usage: scripts/build-windows-installer-remote.sh [version]

Builds the Windows x64 portable archive and NSIS installer into dist/.
Version may be v2.4.0 or 2.4.0; when omitted, the newest studio-v* tag is used.

Optional environment:
  REASONIX_TOOLCHAIN_DIR  directory containing go/, node/, npm-global/, nsis/
  GOCACHE, GOPATH         ordinary Go cache overrides
EOF
}

case "${1:-}" in
-h|--help)
	usage
	exit 0
	;;
esac

find_toolchain() {
	local candidate
	if [ -n "$TOOLCHAIN_DIR" ]; then
		return
	fi
	for candidate in "$ROOT/../../.toolchain" "$ROOT/../.toolchain"; do
		if [ -d "$candidate" ]; then
			TOOLCHAIN_DIR="$candidate"
			return
		fi
	done
}

prepend_dir() {
	[ -d "$1" ] && PATH="$1:$PATH"
}

find_toolchain
if [ -n "$TOOLCHAIN_DIR" ]; then
	prepend_dir "$TOOLCHAIN_DIR/nsis/usr/bin"
	prepend_dir "$TOOLCHAIN_DIR/npm-global/bin"
	prepend_dir "$TOOLCHAIN_DIR/node/bin"
	prepend_dir "$TOOLCHAIN_DIR/go/bin"
	if [ -z "${NSISDIR:-}" ] && [ -d "$TOOLCHAIN_DIR/nsis/usr/share/nsis" ]; then
		export NSISDIR="$TOOLCHAIN_DIR/nsis/usr/share/nsis"
	fi
fi
export PATH

require() {
	command -v "$1" >/dev/null 2>&1 || {
		echo "missing build dependency: $1" >&2
		exit 1
	}
}

require go
require node
require pnpm
require makensis
require curl
if ! command -v 7z >/dev/null 2>&1 && ! command -v zip >/dev/null 2>&1; then
	echo "missing archive dependency: install 7z or zip" >&2
	exit 1
fi

VERSION="${1:-}"
if [ -z "$VERSION" ]; then
	TAG="$(git -C "$ROOT" describe --tags --match 'studio-v*' --abbrev=0 2>/dev/null || true)"
	[ -n "$TAG" ] || {
		echo "no version supplied and no studio-v* tag was found" >&2
		exit 1
	}
	VERSION="v${TAG#studio-v}"
elif [[ "$VERSION" != v* ]]; then
	VERSION="v$VERSION"
fi

SEMVER='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-([0-9A-Za-z-]+)(\.[0-9A-Za-z-]+)*)?$'
if [[ ! "$VERSION" =~ $SEMVER ]]; then
	echo "invalid version: $VERSION (expected vMAJOR.MINOR.PATCH[-PRERELEASE])" >&2
	exit 1
fi

echo "==> toolchain"
echo "go:       $(command -v go)"
echo "node:     $(command -v node)"
echo "pnpm:     $(command -v pnpm)"
echo "makensis: $(command -v makensis)"
echo "version:  $VERSION"

bash "$ROOT/scripts/studio-build.sh" windows/amd64 "$VERSION"

INSTALLER="$ROOT/dist/ReasonixStudio-windows-amd64-installer.exe"
[ -s "$INSTALLER" ] || {
	echo "build completed without the expected installer: $INSTALLER" >&2
	exit 1
}

if command -v 7z >/dev/null 2>&1; then
	7z t "$INSTALLER" >/dev/null
fi

echo "==> installer"
ls -lh "$INSTALLER"
if command -v sha256sum >/dev/null 2>&1; then
	sha256sum "$INSTALLER"
fi
