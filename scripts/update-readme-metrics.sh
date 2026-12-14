#!/bin/sh
# Replace the block between the metrics markers in README.md with $1.
set -eu
table=$1
readme=$2
tmp=$(mktemp)
awk -v table="$table" '
  /<!-- metrics:start -->/ { print; while ((getline line < table) > 0) print line; skip = 1; next }
  /<!-- metrics:end -->/ { skip = 0 }
  !skip { print }
' "$readme" > "$tmp"
mv "$tmp" "$readme"
