#!/usr/bin/env bash
# Build the terminal runtime from the vendored source tree and release archives.
set -euo pipefail

source_dir=$(cd "$(dirname "$0")" && pwd)
upstream_sources() (
    cd "$source_dir/upstream"
    # macOS ships bsdtar, which cannot set the fixed archive timestamp.
    # Homebrew installs GNU tar alongside it as gtar.
    local pack=tar
    if [[ $OSTYPE == darwin* ]] && command -v gtar >/dev/null; then
        pack=gtar
    fi
    # Keep local source edits and additions. Leave ignored compiler output
    # and locally deleted files out of both the copy and its fingerprint.
    git ls-files --cached --others --exclude-standard --deduplicate -z -- . |
        while IFS= read -r -d '' path; do
            if [[ -f $path || -L $path ]]; then printf '%s\0' "$path"; fi
        done |
        LC_ALL=C sort -zu |
        "$pack" --null --no-recursion --files-from=- --format=gnu --mtime=@0 \
            --owner=0 --group=0 --mode='a=rX,u+w' -cf -
)
runtime_inputs() (
    cd "$source_dir"
    sha256sum SHA256SUMS build.sh build-kernel.sh build-guest.sh build-browser.mjs guest-busybox.patch \
        sdk-guest-network.patch || return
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

LINUX_VERSION="7.3.4"
LINUX_URL="https://cdn.kernel.org/pub/linux/kernel/v7.x/linux-${LINUX_VERSION}.tar.xz"
LINUX_SHA256="b11b6df8295e8e991ff040b71aaa4994a8b55caa23b6b092907f195b5840fd1f"

extract_linux_source() {
    local dest=$1
    local tarball="$source_dir/linux-${LINUX_VERSION}.tar.xz"
    local part0="$source_dir/linux-${LINUX_VERSION}.tar.xz.0"
    local part1="$source_dir/linux-${LINUX_VERSION}.tar.xz.1"

    if [[ -f $tarball ]]; then
        printf '%s  %s\n' "$LINUX_SHA256" "$tarball" | sha256sum -c -
        tar -xJf "$tarball" -C "$dest" --strip-components=1
        return
    fi
    if [[ -f $part0 && -f $part1 ]]; then
        local actual
        actual=$(cat "$part0" "$part1" | sha256sum | awk '{print $1}')
        if [[ $actual != "$LINUX_SHA256" ]]; then
            printf 'Split Linux archive %s + %s has SHA-256 %s, expected %s.\n' \
                "$part0" "$part1" "$actual" "$LINUX_SHA256" >&2
            return 1
        fi
        cat "$part0" "$part1" | tar -xJ -C "$dest" --strip-components=1
        return
    fi

    local stage
    stage=$(mktemp -- "$source_dir/.linux-${LINUX_VERSION}.tar.xz.XXXXXXXX")
    if ! curl -fsSL --retry 3 -o "$stage" "$LINUX_URL"; then
        rm -f -- "$stage"
        printf 'Failed to download Linux %s from %s. Download it manually and place it at %s:\n  curl -fsSL -o %q %q\n' \
            "$LINUX_VERSION" "$LINUX_URL" "$tarball" "$tarball" "$LINUX_URL" >&2
        return 1
    fi
    if ! printf '%s  %s\n' "$LINUX_SHA256" "$stage" | sha256sum -c -; then
        rm -f -- "$stage"
        printf 'Downloaded %s did not match expected SHA-256 %s.\n' "$LINUX_URL" "$LINUX_SHA256" >&2
        return 1
    fi
    chmod 644 "$stage"
    mv -f -- "$stage" "$tarball"
    tar -xJf "$tarball" -C "$dest" --strip-components=1
}

inputs=$(runtime_inputs)
(cd "$source_dir" && sha256sum -c SHA256SUMS)
# Never extract over an existing source tree or publish an incomplete dist.
mkdir -- "$1"
build=$(cd "$1" && pwd)
mkdir "$build"/{unkernel,linux,busybox}
upstream_sources | tar -xf - -C "$build/unkernel"
extract_linux_source "$build/linux"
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
# Ze's MIT change to the SDK's guest network, applied before build-browser.mjs
# strips the SDK (the patch file's preamble says what it changes).
patch --batch --forward --fuzz=0 -d "$build/unkernel" -p1 < "$source_dir/sdk-guest-network.patch"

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
