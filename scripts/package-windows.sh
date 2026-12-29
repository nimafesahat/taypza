#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
VERSION="${TAYPZA_VERSION:-0.1.0}"
BUILD=1
if [[ "${1:-}" == "--no-build" ]]; then BUILD=0; fi

if [[ "$BUILD" == "1" ]]; then
  command -v task >/dev/null 2>&1 || { echo "Missing Task: go install github.com/go-task/task/v3/cmd/task@latest" >&2; exit 1; }
  command -v cargo >/dev/null 2>&1 || { echo "Missing Rust/Cargo" >&2; exit 1; }
  command -v x86_64-w64-mingw32-gcc >/dev/null 2>&1 || { echo "Missing MinGW-w64 x64 toolchain" >&2; exit 1; }
  command -v x86_64-w64-mingw32-objcopy >/dev/null 2>&1 || { echo "Missing MinGW-w64 objcopy" >&2; exit 1; }
  command -v ld.lld >/dev/null 2>&1 || { echo "Missing LLVM lld" >&2; exit 1; }
  command -v wails3 >/dev/null 2>&1 || { echo "Missing Wails v3 CLI (project expects v3.2.0)" >&2; exit 1; }

  export GOOS=windows GOARCH=amd64 CGO_ENABLED=1
  export CC="sh $ROOT/scripts/windows-mingw-cc"
  export CXX=x86_64-w64-mingw32-g++
  export CARGO_TARGET_X86_64_PC_WINDOWS_GNU_LINKER="$ROOT/scripts/windows-mingw-cc"
  task build
fi

APP="$ROOT/bin/taypza.exe"
[[ -s "$APP" ]] || { echo "Missing $APP. Run without --no-build or build Taypza first." >&2; exit 1; }
command -v zip >/dev/null 2>&1 || { echo "Missing zip utility" >&2; exit 1; }
command -v sha256sum >/dev/null 2>&1 || { echo "Missing sha256sum utility" >&2; exit 1; }
command -v makensis >/dev/null 2>&1 || { echo "Missing NSIS. On Ubuntu/WSL: sudo apt install nsis" >&2; exit 1; }
command -v curl >/dev/null 2>&1 || { echo "curl is required to fetch the Microsoft WebView2 bootstrapper" >&2; exit 1; }

WEBVIEW_DIR="$ROOT/packaging/windows/webview2"
WEBVIEW_BOOTSTRAPPER="$WEBVIEW_DIR/MicrosoftEdgeWebview2Setup.exe"
mkdir -p "$WEBVIEW_DIR" "$ROOT/bin/release"
if [[ ! -s "$WEBVIEW_BOOTSTRAPPER" ]]; then
  echo "Downloading Microsoft WebView2 Evergreen Bootstrapper..."
  curl --fail --location --retry 3 --output "$WEBVIEW_BOOTSTRAPPER" \
    'https://go.microsoft.com/fwlink/p/?LinkId=2124703'
fi

# Build the user-scope NSIS installer. It installs WebView2 if required and
# preserves the user's AppData settings/models during uninstall.
makensis -V3 -DAPP_VERSION="$VERSION" "packaging/windows/installer.nsi"

# Portable bundle: launcher redirects Taypza's data root into ./data.
STAGE="$ROOT/bin/release/Taypza-Portable-${VERSION}-win-x64"
rm -rf "$STAGE"
mkdir -p "$STAGE/data/models"
cp "$APP" "$STAGE/taypza.exe"
cp packaging/windows/Run-Taypza.vbs "$STAGE/Run-Taypza.vbs"
cp packaging/windows/portable-README.txt "$STAGE/README.txt"
cp LICENSE "$STAGE/LICENSE.txt"
: > "$STAGE/data/models/.keep"

PORTABLE_ZIP="$ROOT/bin/release/Taypza-Portable-${VERSION}-win-x64.zip"
rm -f "$PORTABLE_ZIP"
(cd "$ROOT/bin/release" && zip -qr "$(basename "$PORTABLE_ZIP")" "$(basename "$STAGE")")

(
  cd "$ROOT/bin/release"
  sha256sum "Taypza-Setup-${VERSION}-win-x64.exe" "$(basename "$PORTABLE_ZIP")" > SHA256SUMS.txt
)

echo
echo "Release artifacts created:"
ls -lh "$ROOT/bin/release/Taypza-Setup-${VERSION}-win-x64.exe" "$PORTABLE_ZIP" "$ROOT/bin/release/SHA256SUMS.txt"
