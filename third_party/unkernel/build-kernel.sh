#!/usr/bin/env bash
# Build the single-CPU browser kernel from the verified, freshly unpacked sources.
set -euo pipefail

build=$(realpath "${1:?pass the freshly extracted build directory}")
source_dir=$(cd "$(dirname "$0")" && pwd)
unkernel=$build/unkernel
linux=$build/linux
out=$unkernel/vendor/build/kernel
toolchain=$build/kernel-tools
jobs=${JOBS:-2}
llvm_config=${LLVM_CONFIG:-llvm-config}
zig=${ZIG:-zig}
wasm_opt=${WASM_OPT:-wasm-opt}

llvm_version=$("$llvm_config" --version)
llvm_bin=$("$llvm_config" --bindir)
# Kbuild also invokes the host compiler with -fuse-ld=lld. A versioned
# LLVM installation keeps ld.lld in its own bin directory.
export PATH="$llvm_bin:$PATH"
zig_version=$("$zig" version)
binaryen_version=$("$wasm_opt" --version)
if [[ $llvm_version != 22.1.8 || $zig_version != 0.16.* || ! $binaryen_version =~ ^wasm-opt\ version\ 133($|[[:space:]]) ]]; then
    printf 'Found LLVM %s, Zig %s and %s. Set LLVM_CONFIG to llvm-config 22.1.8, ZIG to Zig 0.16.x and WASM_OPT to Binaryen 133.\n' \
        "$llvm_version" "$zig_version" "$binaryen_version" >&2
    exit 1
fi

# The archive has no Git history. Keep LLVM and Kbuild from finding the
# surrounding Ze checkout when the build directory is under its tmp/ tree.
export GIT_CEILING_DIRECTORIES="$build"
export LC_ALL=C

cmake -S "$build/lld" -B "$build/lld-build" -G Ninja \
    -DCMAKE_BUILD_TYPE=Release -DLLVM_DIR="$("$llvm_config" --cmakedir)" \
    -DCMAKE_C_COMPILER="$llvm_bin/clang" -DCMAKE_CXX_COMPILER="$llvm_bin/clang++" \
    -DLLVM_MAIN_SRC_DIR="$build/lld" -DLLVM_INCLUDE_TESTS=OFF
cmake --build "$build/lld-build" --target lld --parallel "$jobs"

mkdir -p "$toolchain" "$out"
for tool in clang llvm-ar llvm-nm llvm-objcopy llvm-objdump llvm-ranlib llvm-readelf llvm-strip; do
    ln -sfn "$llvm_bin/$tool" "$toolchain/$tool"
done
ln -sfn "$build/lld-build/bin/lld" "$toolchain/wasm-ld"
# The emulator and kernel share this ABI, and the emulator header is canonical.
cp "$unkernel/include/kw_emu.h" "$linux/arch/wasm/include/asm/kw_emu.h"
(cd "$unkernel" && "$zig" build "-j$jobs" -Dkwemu-jit=true)

# The browser matches snapshots to the kernel banner. Derive its build ID
# from the verified inputs, this recipe and the selected compiler versions.
build_id=$({
    cat "$source_dir/SHA256SUMS" "$source_dir/build.sh" "$source_dir/build-kernel.sh"
    printf '%s\n' "$llvm_version" "$zig_version" "$binaryen_version"
} | sha256sum)
export KBUILD_BUILD_VERSION=${build_id:0:12}
export KBUILD_BUILD_USER=unkernel KBUILD_BUILD_HOST=unkernel
export KBUILD_BUILD_TIMESTAMP="$(date -u -d "@${SOURCE_DATE_EPOCH:-0}")"

kernel_make=(make -C "$linux" O="$out" ARCH=wasm HOSTCC=gcc
    LLVM="$unkernel/kernel/tools/fake-llvm/" REAL_LLVM="$toolchain/"
    CROSS_COMPILE=wasm64-unknown-unknown- KWEMU="$unkernel/zig-out/lib/libkwemu.a")
# Ze reconciles an IPv6 nftables table even when the router has no RPF rules.
# A configured reverse-path check also uses the IPv6 FIB expression.
guest_config=$out/ze_defconfig
cp "$linux/arch/wasm/configs/kw_defconfig" "$guest_config"
"$linux/scripts/config" --file "$guest_config" \
    --enable IPV6 --enable NF_TABLES_IPV6 --enable NFT_FIB_IPV6
cp "$guest_config" "$out/.config"
"${kernel_make[@]}" olddefconfig
# Kconfig silently drops requests whose dependencies are missing. Check all
# the explicit choices in the merged guest configuration before compiling.
awk '
    /^CONFIG_/ {split($0, a, "="); key=a[1]; value=$0}
    /^# CONFIG_[A-Za-z0-9_]+ is not set$/ {key=$2; value=""}
    !key {next}
    FNR == NR {want[key]=value}
    FNR != NR {have[key]=value}
    {key=""}
    END {
        for (k in want) if (have[k] != want[k]) {
            print "Ze guest kernel setting was lost: " k > "/dev/stderr"
            bad=1
        }
        exit bad
    }
' "$guest_config" "$out/.config"
"${kernel_make[@]}" "-j$jobs" vmlinux
BINARYEN_CORES="$jobs" "$wasm_opt" "$out/vmlinux" -g \
    --memory64-lowering --table64-lowering -O2 -o "$out/vmlinux32.wasm"
