#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

die() {
  echo "windows-syso: $*" >&2
  exit 1
}

VERSION="${TAYPZA_VERSION:-$(tr -d '[:space:]' < "$ROOT/VERSION")}"
if [[ ! "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  die "invalid Taypza version '$VERSION' (expected MAJOR.MINOR.PATCH, e.g. 0.1.0)"
fi
WIN_VERSION="${VERSION}.0"

command -v wails3 >/dev/null 2>&1 || die "Missing Wails v3 CLI (wails3). Install with: go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0"

for source in \
  "packaging/windows/info.json" \
  "packaging/windows/taypza.exe.manifest" \
  "assets/branding/taypza.ico"; do
  [[ -f "$ROOT/$source" ]] || die "missing required Windows resource input: $source"
done

TMP_DIR="$(mktemp -d "$ROOT/.taypza-syso.XXXXXX")"
trap 'rm -rf "$TMP_DIR"' EXIT
TMP_REL="${TMP_DIR#"$ROOT"/}"

# Generate version-stamped copies of the committed Windows metadata so VERSION
# is the single source of truth for reproducible resource builds.
sed -E \
  -e "s/(\"(file_version|product_version|FileVersion|ProductVersion)\"[[:space:]]*:[[:space:]]*\")[^\"]*(\")/\1${WIN_VERSION}\3/g" \
  "$ROOT/packaging/windows/info.json" > "$TMP_DIR/info.json"
sed -E \
  -e "s/(<assemblyIdentity[^>]*[[:space:]]version=\")[^\"]*(\")/\1${WIN_VERSION}\2/" \
  "$ROOT/packaging/windows/taypza.exe.manifest" > "$TMP_DIR/taypza.exe.manifest"

grep -q "\"${WIN_VERSION}\"" "$TMP_DIR/info.json" || die "failed to stamp version into Windows info.json"
grep -q "version=\"${WIN_VERSION}\"" "$TMP_DIR/taypza.exe.manifest" || die "failed to stamp version into Windows manifest"

wails3 generate syso \
  -arch amd64 \
  -icon assets/branding/taypza.ico \
  -manifest "$TMP_REL/taypza.exe.manifest" \
  -info "$TMP_REL/info.json" \
  -out cmd/voxtype/taypza_windows_amd64.syso
