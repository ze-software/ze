#!/usr/bin/env bash
# Rebuild the website's terminal renderer using the pinned local sources.
set -euo pipefail

if [[ $# != 1 ]]; then
    echo "Usage: $0 OUTPUT_DIRECTORY" >&2
    exit 2
fi
source_dir=$(cd "$(dirname "$0")" && pwd)
output=$(realpath -m "$1")
compiler=$(command -v "${ESBUILD:-esbuild}") || {
    echo "Set ESBUILD to the path of the installed esbuild 0.25.2 executable." >&2
    exit 1
}
compiler=$(realpath "$compiler")
if [[ $("$compiler" --version) != 0.25.2 ]]; then
    echo "Set ESBUILD to esbuild 0.25.2, the version in xterm.js's package lock." >&2
    exit 1
fi

(cd "$source_dir" && sha256sum -c SHA256SUMS)
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
tar -xJf "$source_dir/xterm-6.0.0-src.tar.xz" -C "$work"
cd "$work"

# Use upstream's production options and keep its full copyright banner.
banner=$(sed -n '/^    js: `/,/`$/ {s/^    js: `//; s/`$//; p;}' bin/esbuild.mjs)
options=(--bundle --format=esm --target=es2021 --tree-shaking=true
    --minify --legal-comments=none "--banner:js=$banner")
mkdir -p "$output"
"$compiler" src/browser/public/Terminal.ts "${options[@]}" --outfile="$output/xterm.mjs"
"$compiler" addons/addon-fit/src/FitAddon.ts "${options[@]}" --outfile="$output/addon-fit.mjs"
cp css/xterm.css LICENSE "$output/"
cp addons/addon-fit/LICENSE "$output/LICENSE-addon-fit"
