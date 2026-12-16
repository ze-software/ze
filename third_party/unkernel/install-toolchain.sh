#!/usr/bin/env bash
# Design: docs/architecture/third_party/unkernel.md -- router lab build toolchain installer
#
# Install the toolchain that build.sh and build-image.sh need (README.md,
# "Build machine") on Ubuntu 24.04 (noble), x86_64, as root: a GitHub-hosted
# ubuntu-24.04 runner or a disposable ubuntu:24.04 container.
#
#   bash third_party/unkernel/install-toolchain.sh [PREFIX]
#
# LLVM comes from apt.llvm.org, whose signing key is checked against a
# pinned fingerprint. Zig, Binaryen and Node.js are release archives,
# each checked against a pinned SHA-256 and unpacked under PREFIX
# (default /opt/unkernel-toolchain). Progress goes to stderr. Stdout
# carries only the installed versions, as comments, and the export
# lines the build needs, so a caller can run: eval "$(bash ... )".
set -euo pipefail

LLVM_MAJOR=22
LLVM_VERSION=22.1.8
LLVM_KEY_URL=https://apt.llvm.org/llvm-snapshot.gpg.key
# The key apt.llvm.org publishes beside its install instructions.
LLVM_KEY_FINGERPRINT=6084F3CF814B57C1CF12EFD515CF4D18AF4F7421
LLVM_APT_SOURCE="https://apt.llvm.org/noble/ llvm-toolchain-noble-${LLVM_MAJOR} main"

# https://ziglang.org/download/index.json, "0.16.0", "x86_64-linux", "shasum".
ZIG_VERSION=0.16.0
ZIG_DIR=zig-x86_64-linux-${ZIG_VERSION}
ZIG_URL=https://ziglang.org/download/${ZIG_VERSION}/${ZIG_DIR}.tar.xz
ZIG_SHA256=70e49664a74374b48b51e6f3fdfbf437f6395d42509050588bd49abe52ba3d00

# binaryen-version_133-x86_64-linux.tar.gz.sha256 of the GitHub release;
# upstream/kernel/build.sh pins the same digest.
BINARYEN_VERSION=133
BINARYEN_DIR=binaryen-version_${BINARYEN_VERSION}
BINARYEN_URL=https://github.com/WebAssembly/binaryen/releases/download/version_${BINARYEN_VERSION}/${BINARYEN_DIR}-x86_64-linux.tar.gz
BINARYEN_SHA256=2dc9c7813f5375db93d96ead4b78222fcc3e2677bbb832297af4797782a37489

# https://nodejs.org/dist/v24.24.0/SHASUMS256.txt, the 24.x LTS line.
NODE_VERSION=24.24.0
NODE_DIR=node-v${NODE_VERSION}-linux-x64
NODE_URL=https://nodejs.org/dist/v${NODE_VERSION}/${NODE_DIR}.tar.xz
NODE_SHA256=e18f625c59096773a08eabc889e41a9b44a265478ca3ad36441b66f8216dde17

# The Ubuntu packages behind the commands build.sh, build-kernel.sh,
# build-guest.sh, build-image.sh and the upstream base-initramfs step run:
# gcc and g++ (HOSTCC, strace's build-host probe), make, CMake and Ninja
# (the patched LLD), bc, flex, bison, m4 and Perl (Kbuild), Python 3
# (mkcpio.py, the image record), Git (the source fingerprint), curl
# (the Linux archive), patch, tar with gzip, bzip2 and xz, and the coreutils,
# findutils, grep, sed, awk and cmp the scripts and strace's configure call.
# zlib and zstd headers satisfy the link interface LLVM's CMake files export.
APT_PACKAGES=(
    build-essential cmake ninja-build make bash bc flex bison m4 perl python3
    git curl ca-certificates patch tar gzip bzip2 xz-utils
    coreutils findutils grep sed mawk diffutils zlib1g-dev libzstd-dev
)
# LLVM with Clang, LLD, its tools, development libraries and CMake files.
LLVM_PACKAGES=("clang-$LLVM_MAJOR" "lld-$LLVM_MAJOR" "llvm-$LLVM_MAJOR" "llvm-$LLVM_MAJOR-dev"
    "llvm-$LLVM_MAJOR-tools" "libpolly-$LLVM_MAJOR-dev")

script=$(realpath -- "$0")

# fail PROBLEM WHY FIX: the problem, why it stops the install, then the fix.
fail() {
    printf 'install-toolchain: %s\n%s\nfix: %s\n' "$1" "$2" "$3" >&2
    exit 1
}

if [[ $# -gt 1 || ${1:-} == -h || ${1:-} == --help ]]; then
    printf 'Usage: bash %s [PREFIX]\nInstalls the router lab build toolchain, as root, on Ubuntu 24.04 x86_64.\nPREFIX defaults to /opt/unkernel-toolchain.\n' "$script" >&2
    exit 2
fi
prefix=${1:-/opt/unkernel-toolchain}
if [[ $prefix != /* ]]; then
    fail "the install prefix '$prefix' is not an absolute path." \
        "The printed ZIG, WASM_OPT and PATH lines must work from any directory." \
        "bash $script $(realpath -m -- "$prefix")"
fi

arch=$(uname -m)
if [[ $arch != x86_64 ]]; then
    fail "this machine is $arch, and this script installs the x86_64 toolchain only." \
        "The pinned Zig, Binaryen and Node.js digests are those of the x86_64 Linux archives." \
        "run it on an x86_64 machine, or in: docker run --rm --platform linux/amd64 ubuntu:24.04"
fi
if [[ $(id -u) != 0 ]]; then
    fail "the install needs root, and it runs as $(id -un)." \
        "It adds an apt repository, installs packages and writes under $prefix." \
        "sudo bash $script $prefix"
fi
codename=$(. /etc/os-release && printf '%s-%s' "${ID:-unknown}" "${VERSION_CODENAME:-unknown}")
if [[ $codename != ubuntu-noble ]]; then
    fail "this system is $codename, and the script supports Ubuntu 24.04 (ubuntu-noble) only." \
        "The LLVM repository it adds and the package names it installs are those of noble." \
        "docker run --rm -it ubuntu:24.04"
fi

# Keep stdout for the result lines; everything else goes to stderr.
exec 3>&1 1>&2

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
export DEBIAN_FRONTEND=noninteractive
apt_install() {
    if ! apt-get install -y -q --no-install-recommends "$@"; then
        fail "apt-get could not install: $*" \
            "The build needs each of these packages." \
            "apt-get update && apt-get install --no-install-recommends $*"
    fi
}

echo "== Ubuntu packages"
apt-get update -q
apt_install "${APT_PACKAGES[@]}" gnupg

echo "== LLVM $LLVM_VERSION from apt.llvm.org"
key=$work/apt.llvm.org.asc
if ! curl -fsSL --retry 3 -o "$key" "$LLVM_KEY_URL"; then
    fail "the LLVM signing key did not download from $LLVM_KEY_URL." \
        "apt cannot check the LLVM packages without it." \
        "curl -fsSL -o /dev/null $LLVM_KEY_URL"
fi
install -d -m 700 "$work/gnupg"
fingerprints=$(GNUPGHOME=$work/gnupg gpg --batch --show-keys --with-colons "$key" 2>/dev/null |
    awk -F: '$1 == "pub" {primary = 1; next} $1 == "fpr" && primary {print $10; primary = 0}')
if [[ $fingerprints != "$LLVM_KEY_FINGERPRINT" ]]; then
    fail "the key at $LLVM_KEY_URL has primary fingerprint '${fingerprints//$'\n'/ }', not the pinned $LLVM_KEY_FINGERPRINT." \
        "A different key could sign packages this script did not intend to trust." \
        "compare the fingerprint apt.llvm.org shows with LLVM_KEY_FINGERPRINT in $script, and update the pin only when the site publishes the new key"
fi
install -d -m 755 /etc/apt/keyrings
install -m 644 "$key" /etc/apt/keyrings/apt.llvm.org.asc
printf 'deb [signed-by=/etc/apt/keyrings/apt.llvm.org.asc] %s\n' "$LLVM_APT_SOURCE" \
    > "$work/llvm.list"
install -m 644 "$work/llvm.list" "/etc/apt/sources.list.d/llvm-toolchain-noble-$LLVM_MAJOR.list"
apt-get update -q

# apt.llvm.org serves only the newest point release of a branch. Install
# the pinned one, and refuse any other: build-kernel.sh accepts only
# LLVM_VERSION, the release whose LLD source llvm-lld-*.tar.xz carries.
served=()
while IFS='|' read -r _ version source; do
    version=${version// /}
    if [[ $source == *apt.llvm.org* ]]; then served+=("$version"); fi
done < <(apt-cache madison "llvm-$LLVM_MAJOR")
pinned=
for version in "${served[@]}"; do
    if [[ $version =~ ^1:${LLVM_VERSION//./\\.}([~+-]|$) ]]; then
        pinned=$version
        break
    fi
done
if [[ -z $pinned ]]; then
    fail "apt.llvm.org serves llvm-$LLVM_MAJOR ${served[*]:-in no version}, not the pinned $LLVM_VERSION." \
        "build-kernel.sh refuses any LLVM but $LLVM_VERSION, because the patched LLD source in llvm-lld-$LLVM_VERSION.tar.xz must match the installed LLVM. Nothing was installed from that repository." \
        "move the pin to the served release (README.md, build-kernel.sh and the llvm-lld archive with SHA256SUMS), or install LLVM $LLVM_VERSION from https://github.com/llvm/llvm-project/releases/tag/llvmorg-$LLVM_VERSION and set LLVM_CONFIG to its llvm-config"
fi
apt_install "${LLVM_PACKAGES[@]/%/=$pinned}"

llvm_config=/usr/lib/llvm-$LLVM_MAJOR/bin/llvm-config
llvm_version=$("$llvm_config" --version)
if [[ $llvm_version != "$LLVM_VERSION" ]]; then
    fail "the installed $llvm_config reports LLVM $llvm_version, not $LLVM_VERSION." \
        "build-kernel.sh refuses any LLVM but $LLVM_VERSION." \
        "apt-cache policy llvm-$LLVM_MAJOR"
fi
llvm_bin=$("$llvm_config" --bindir)
if ! "$llvm_bin/clang" --target=wasm64-unknown-unknown -c -x c /dev/null -o /dev/null; then
    fail "$llvm_bin/clang cannot compile for wasm64-unknown-unknown." \
        "The kernel and its emulator are WebAssembly code." \
        "apt-get install --reinstall clang-$LLVM_MAJOR=$pinned"
fi

# install_archive NAME URL SHA256 DIR: unpack a verified release archive
# as PREFIX/DIR. A directory that exists was unpacked by an earlier run.
install_archive() {
    local name=$1 url=$2 sha256=$3 dir=$4 archive stage
    if [[ -d $prefix/$dir ]]; then
        echo "== $name: $prefix/$dir is already installed"
        return
    fi
    echo "== $name from $url"
    archive=$work/${url##*/}
    if ! curl -fsSL --retry 3 -o "$archive" "$url"; then
        fail "$name did not download from $url." \
            "The build needs $name, and the script installs only the pinned archive." \
            "curl -fsSLO $url"
    fi
    if ! printf '%s  %s\n' "$sha256" "$archive" | sha256sum -c --status; then
        fail "$url has SHA-256 $(sha256sum "$archive" | cut -d' ' -f1), not the pinned $sha256." \
            "A changed or corrupted archive must not enter the build." \
            "check the digest the project publishes for this release against $script"
    fi
    install -d -m 755 "$prefix"
    stage=$(mktemp -d -- "$prefix/.stage.XXXXXXXX")
    tar -xf "$archive" -C "$stage" --no-same-owner
    if [[ ! -d $stage/$dir ]]; then
        rm -rf -- "$stage"
        fail "the $name archive has no top directory $dir." \
            "The printed paths point into that directory." \
            "tar -tf $archive | head"
    fi
    chmod 755 "$stage/$dir"
    mv -T -- "$stage/$dir" "$prefix/$dir"
    rm -rf -- "$stage"
}
install_archive "Zig $ZIG_VERSION" "$ZIG_URL" "$ZIG_SHA256" "$ZIG_DIR"
install_archive "Binaryen $BINARYEN_VERSION" "$BINARYEN_URL" "$BINARYEN_SHA256" "$BINARYEN_DIR"
install_archive "Node.js $NODE_VERSION" "$NODE_URL" "$NODE_SHA256" "$NODE_DIR"

zig=$prefix/$ZIG_DIR/zig
wasm_opt=$prefix/$BINARYEN_DIR/bin/wasm-opt
node_bin=$prefix/$NODE_DIR/bin
zig_version=$("$zig" version)
binaryen_version=$("$wasm_opt" --version)
node_version=$("$node_bin/node" --version)
if [[ $zig_version != "$ZIG_VERSION" || ! $binaryen_version =~ ^wasm-opt\ version\ $BINARYEN_VERSION($|[[:space:]]) || $node_version != "v$NODE_VERSION" ]]; then
    fail "the unpacked tools report Zig $zig_version, $binaryen_version and Node.js $node_version." \
        "The build expects Zig $ZIG_VERSION, Binaryen $BINARYEN_VERSION and Node.js $NODE_VERSION." \
        "rm -rf $prefix/$ZIG_DIR $prefix/$BINARYEN_DIR $prefix/$NODE_DIR && bash $script $prefix"
fi

{
    printf '# llvm-config --version: %s (apt %s)\n' "$llvm_version" "$pinned"
    printf '# %s\n' "$("$llvm_bin/clang" --version | head -n 1)"
    printf '# zig version: %s\n# %s\n# node --version: %s\n' "$zig_version" "$binaryen_version" "$node_version"
    printf 'export LLVM_CONFIG=%q\n' "$llvm_config"
    printf 'export ZIG=%q\n' "$zig"
    printf 'export WASM_OPT=%q\n' "$wasm_opt"
    printf 'export PATH=%q:"$PATH"\n' "$node_bin"
} >&3
