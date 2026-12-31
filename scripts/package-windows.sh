#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

die() {
  echo "package-windows: $*" >&2
  exit 1
}

usage() {
  cat <<'EOF'
Usage: ./scripts/package-windows.sh [--no-build]

Builds the Windows x64 release of Taypza and packages:
  dist/windows/Taypza-Setup-<version>-win-x64.exe
  dist/windows/Taypza-Portable-<version>-win-x64.zip
  dist/windows/SHA256SUMS.txt

Options:
  --no-build   Package the existing bin/taypza.exe without rebuilding.
  -h, --help   Show this help.
EOF
}

BUILD=1
if [[ $# -gt 1 ]]; then
  usage >&2
  die "too many arguments"
fi
case "${1:-}" in
  "") ;;
  --no-build) BUILD=0 ;;
  -h|--help) usage; exit 0 ;;
  *) usage >&2; die "unknown option: $1" ;;
esac

require_tool() {
  local tool="$1"
  local hint="$2"
  command -v "$tool" >/dev/null 2>&1 || die "missing required tool '$tool' ($hint)"
}

VERSION="${TAYPZA_VERSION:-$(tr -d '[:space:]' < "$ROOT/VERSION")}"
if [[ ! "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  die "invalid Taypza version '$VERSION' (expected MAJOR.MINOR.PATCH, e.g. 0.1.0)"
fi

if [[ "$BUILD" == "1" ]]; then
  require_tool go "install Go 1.27+"
  require_tool cargo "install Rust/Cargo"
  require_tool rustc "install Rust/Cargo"
  require_tool task "go install github.com/go-task/task/v3/cmd/task@v3.55.0"
  require_tool wails3 "go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0"
  require_tool x86_64-w64-mingw32-gcc "install gcc-mingw-w64-x86-64-posix"
  require_tool x86_64-w64-mingw32-objcopy "install binutils-mingw-w64-x86-64"
  require_tool ld.lld "install lld"
  if command -v rustup >/dev/null 2>&1 && ! rustup target list --installed | grep -qx 'x86_64-pc-windows-gnu'; then
    die "Rust target x86_64-pc-windows-gnu is not installed; run: rustup target add x86_64-pc-windows-gnu"
  fi

  export GOOS=windows GOARCH=amd64 CGO_ENABLED=1
  export CC="sh $ROOT/scripts/windows-mingw-cc"
  export CARGO_TARGET_X86_64_PC_WINDOWS_GNU_LINKER="$ROOT/scripts/windows-mingw-cc"
  export TAYPZA_VERSION="$VERSION"

  echo "Building Taypza ${VERSION} for Windows x64..."
  task build
fi

APP="$ROOT/bin/taypza.exe"
[[ -s "$APP" ]] || die "missing $APP; run without --no-build or build Taypza first"

require_tool makensis "install NSIS (Ubuntu: sudo apt install nsis)"
require_tool zip "install zip (Ubuntu: sudo apt install zip)"
require_tool sha256sum "install coreutils"
require_tool od "install coreutils"

# Download Microsoft's official Evergreen WebView2 bootstrapper on demand. The
# file is cached under the git-ignored packaging/windows/webview2 directory.
WEBVIEW_DIR="$ROOT/packaging/windows/webview2"
WEBVIEW_BOOTSTRAPPER="$WEBVIEW_DIR/MicrosoftEdgeWebview2Setup.exe"
is_pe_file() {
  [[ -s "$1" ]] && [[ "$(od -An -tx1 -N2 "$1" | tr -d ' \n')" == "4d5a" ]]
}
mkdir -p "$WEBVIEW_DIR"
if ! is_pe_file "$WEBVIEW_BOOTSTRAPPER"; then
  require_tool curl "install curl (Ubuntu: sudo apt install curl)"
  rm -f "$WEBVIEW_BOOTSTRAPPER"
  TMP_BOOTSTRAPPER="$(mktemp "$WEBVIEW_DIR/.webview2.XXXXXX")"
  echo "Downloading Microsoft WebView2 Evergreen Bootstrapper..."
  if ! curl --fail --location --silent --show-error --retry 3 --retry-delay 2 \
    --output "$TMP_BOOTSTRAPPER" \
    'https://go.microsoft.com/fwlink/p/?LinkId=2124703'; then
    rm -f "$TMP_BOOTSTRAPPER"
    die "failed to download the Microsoft WebView2 Evergreen Bootstrapper"
  fi
  if ! is_pe_file "$TMP_BOOTSTRAPPER"; then
    rm -f "$TMP_BOOTSTRAPPER"
    die "downloaded WebView2 bootstrapper is not a valid Windows executable"
  fi
  mv -f "$TMP_BOOTSTRAPPER" "$WEBVIEW_BOOTSTRAPPER"
fi

RELEASE_DIR="$ROOT/dist/windows"
rm -rf "$RELEASE_DIR"
mkdir -p "$RELEASE_DIR"

# NSIS changes its working directory to the script directory, so pass absolute
# (and on MSYS2/Windows, drive-letter) paths for every input and output.
NSIS_ROOT="$ROOT"
NSIS_RELEASE_DIR="$RELEASE_DIR"
case "$(uname -s 2>/dev/null || true)" in
  MINGW*|MSYS*|CYGWIN*)
    if command -v cygpath >/dev/null 2>&1; then
      NSIS_ROOT="$(cygpath -m "$ROOT")"
      NSIS_RELEASE_DIR="$(cygpath -m "$RELEASE_DIR")"
    fi
    ;;
esac

makensis -V3 \
  -DAPP_VERSION="$VERSION" \
  -DPROJECT_ROOT="$NSIS_ROOT" \
  -DOUT_DIR="$NSIS_RELEASE_DIR" \
  "$ROOT/packaging/windows/installer.nsi"

SETUP="$RELEASE_DIR/Taypza-Setup-${VERSION}-win-x64.exe"
[[ -s "$SETUP" ]] || die "NSIS did not produce $SETUP"

# Portable bundle: the VBS launcher redirects Taypza's data root into ./data.
PORTABLE_NAME="Taypza-Portable-${VERSION}-win-x64"
STAGE_PARENT="$(mktemp -d "${TMPDIR:-/tmp}/taypza-portable.XXXXXX")"
trap 'rm -rf "$STAGE_PARENT"' EXIT
STAGE="$STAGE_PARENT/$PORTABLE_NAME"
mkdir -p "$STAGE/data/models"
cp "$APP" "$STAGE/taypza.exe"
cp "$ROOT/packaging/windows/Run-Taypza.vbs" "$STAGE/Run-Taypza.vbs"
cp "$ROOT/packaging/windows/portable-README.txt" "$STAGE/README.txt"
cp "$ROOT/LICENSE" "$STAGE/LICENSE.txt"

# Fixed timestamps plus zip -X make the portable archive reproducible for a
# given executable/license/readme input set.
find "$STAGE" -exec touch -t 202601010000 {} +

PORTABLE_ZIP="$RELEASE_DIR/${PORTABLE_NAME}.zip"
(cd "$STAGE_PARENT" && zip -q -r -X "$PORTABLE_ZIP" "$PORTABLE_NAME")
[[ -s "$PORTABLE_ZIP" ]] || die "failed to create $PORTABLE_ZIP"
rm -rf "$STAGE_PARENT"
trap - EXIT

(
  cd "$RELEASE_DIR"
  sha256sum "$(basename "$SETUP")" "$(basename "$PORTABLE_ZIP")" > SHA256SUMS.txt
)

echo
echo "Release artifacts created in $RELEASE_DIR:"
ls -lh "$SETUP" "$PORTABLE_ZIP" "$RELEASE_DIR/SHA256SUMS.txt"
