#!/usr/bin/env bash
# Build the terminal runtime from the vendored source tree and release archives.
set -euo pipefail

source_dir=$(cd "$(dirname "$0")" && pwd)
upstream_sources() (
    cd "$source_dir/upstream"
    # Keep local source edits and additions. Leave ignored compiler output
    # and locally deleted files out of both the copy and its fingerprint.
    git ls-files --cached --others --exclude-standard --deduplicate -z -- . |
        while IFS= read -r -d '' path; do
            if [[ -f $path || -L $path ]]; then printf '%s\0' "$path"; fi
        done |
        LC_ALL=C sort -zu |
        tar --null --no-recursion --files-from=- --format=gnu --mtime=@0 \
            --owner=0 --group=0 --mode='a=rX,u+w' -cf -
)
runtime_inputs() (
    cd "$source_dir"
    sha256sum SHA256SUMS build.sh build-kernel.sh build-guest.sh build-browser.mjs guest-busybox.patch || return
    # Hash the source files, executable bits and symlink targets consistently
    # across checkouts with different timestamps, owners and umasks.
    upstream_sources | sha256sum | sed 's/  -$/  upstream/'
)
if [[ $# == 1 && $1 == --runtime-inputs ]]; then
    runtime_inputs
    exit
fi
if [[ $# != 1 ]]; then
    echo "Usage: $0 NEW_BUILD_DIRECTORY" >&2
    exit 2
fi

inputs=$(runtime_inputs)
(cd "$source_dir" && sha256sum -c SHA256SUMS)
# Never extract over an existing source tree or publish an incomplete dist.
mkdir -- "$1"
build=$(cd "$1" && pwd)
mkdir "$build"/{unkernel,linux,busybox}
upstream_sources | tar -xf - -C "$build/unkernel"
cat "$source_dir"/linux-7.3.4.tar.xz.{0,1} | tar -xJ -C "$build/linux" --strip-components=1
tar -xJf "$source_dir/llvm-lld-22.1.8.tar.xz" -C "$build"
tar -xjf "$source_dir/busybox-1.37.0.tar.bz2" -C "$build/busybox" --strip-components=1

tar -xJf "$source_dir/strace-7.3.tar.xz" -C "$build"

patches="$build/unkernel/kernel/patches"
for change in "$patches"/llvm/*.patch; do
    patch --batch --forward --fuzz=0 -d "$build/lld" -p2 < "$change"
done
while IFS= read -r change; do
    patch --batch --forward --fuzz=0 -d "$build/linux" -p1 < "$patches/linux/$change"
done < "$patches/linux/series"
patch --batch --forward --fuzz=0 -d "$build/unkernel" -p1 < "$source_dir/guest-busybox.patch"

bash "$source_dir/build-kernel.sh" "$build"
bash "$source_dir/build-guest.sh" "$build"
node "$source_dir/build-browser.mjs" "$build/unkernel" "$build/dist.tmp"
cp "$source_dir"/{LICENSE,LICENSE-MIT,THIRD-PARTY.md} "$build/dist.tmp/"
cp "$build/busybox/LICENSE" "$build/dist.tmp/LICENSE-BusyBox"
cp "$build/strace-7.3/COPYING" "$build/dist.tmp/NOTICE-strace"
cp "$build/strace-7.3/LGPL-2.1-or-later" "$build/dist.tmp/LICENSE-strace"
cp "$source_dir/README.md" "$build/dist.tmp/SOURCE.md"
if [[ $(runtime_inputs) != "$inputs" ]]; then
    printf 'The runtime sources or recipes changed during compilation. Build again in a fresh directory with bash %q %q\n' \
        "$source_dir/build.sh" "${build}-new" >&2
    exit 1
fi
mv "$build/dist.tmp" "$build/dist"
printf '%s\n' "$inputs" > "$build/runtime-inputs.sha256"
printf 'Built browser runtime in %s/dist\n' "$build"
