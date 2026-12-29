#!/usr/bin/env bash
set -euo pipefail

repo_dir="${1:-}"
if [[ -z "$repo_dir" || ! -f "$repo_dir/Cargo.toml" || ! -f "$repo_dir/include/tinyasr.h" ]]; then
  echo "usage: $0 /path/to/checked-out-tinyasr" >&2
  exit 2
fi
if ! command -v cargo >/dev/null 2>&1; then
  echo "Rust/Cargo is required to build TinyASR" >&2
  exit 1
fi
if ! grep -q 'license = "GPL-3.0-or-later"' "$repo_dir/Cargo.toml"; then
  echo "unexpected TinyASR license metadata; review this checkout before building" >&2
  exit 1
fi
(cd "$repo_dir" && cargo build --release --features c-api)
echo "Built $repo_dir/target/release/libtinyasr.a"
echo "Header: $repo_dir/include/tinyasr.h"
