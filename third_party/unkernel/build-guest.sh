#!/usr/bin/env bash
# Build the terminal guest from the unpacked BusyBox, Linux and Unkernel sources.
set -euo pipefail

build=$(realpath "${1:?pass the freshly extracted build directory}")
busybox=$build/busybox
unkernel=$build/unkernel
headers=$build/guest-uapi
jobs=${JOBS:-2}
llvm_config=${LLVM_CONFIG:-llvm-config}
llvm_bin=$("$llvm_config" --bindir)
ZIG=$(command -v "${ZIG:-zig}")
export ZIG
export SOURCE_DATE_EPOCH=${SOURCE_DATE_EPOCH:-0}
export LC_ALL=C

# The guest uses musl from Zig. Supply AArch64 UAPI headers for the Linux applets.
make -C "$build/linux" O="$headers" ARCH=arm64 "-j$jobs" headers
busybox_make=(make -C "$busybox" ARCH=arm64
    "CC=$ZIG cc -target aarch64-linux-musl -mcpu=generic -idirafter $headers/usr/include"
    "LD=$llvm_bin/ld.lld -m aarch64elf" "AR=$llvm_bin/llvm-ar"
    "NM=$llvm_bin/llvm-nm" "STRIP=$llvm_bin/llvm-strip"
    "OBJDUMP=$llvm_bin/llvm-objdump" "OBJCOPY=$llvm_bin/llvm-objcopy")

# BusyBox requests GNU ld's optional map and diagnostics on the final
# static link. Zig's linker driver rejects those reporting flags.
sed -i 's/echo "-Wl,--warn-common -Wl,-Map,\$EXE.map -Wl,--verbose"/:/' "$busybox/scripts/trylink"

# Start with every applet disabled. Turn on the tools the guest's /init,
# inittab, network setup, interactive shell and the launcher's downloads
# (plain HTTP wget with -T, tar with gzip, gunzip, sha256sum -c) call.
"${busybox_make[@]}" allnoconfig
options=(
    STATIC BUSYBOX SHOW_USAGE DESKTOP LONG_OPTS
    SH_IS_ASH ASH ASH_JOB_CONTROL ASH_EXPAND_PRMT FEATURE_SH_MATH
    FEATURE_EDITING FEATURE_EDITING_FANCY_PROMPT FEATURE_TAB_COMPLETION
    INIT FEATURE_USE_INITTAB FEATURE_INIT_SCTTY HALT POWEROFF REBOOT
    MOUNT FEATURE_MOUNT_FLAGS UMOUNT MOUNTPOINT PIVOT_ROOT CHROOT
    IP FEATURE_IP_ADDRESS FEATURE_IP_LINK FEATURE_IP_ROUTE UDHCPC FLOCK BB_SYSCTL HOSTNAME
    TEST TEST1 TEST2 AWK BASENAME CAT CHGRP CHMOD CHOWN CP CUT DATE FEATURE_DATE_ISOFMT
    DD DU FEATURE_HUMAN_READABLE ECHO ENV FREE GREP HEAD KILL
    LN LS MKDIR MV PRINTF PS PWD RM SED SLEEP FEATURE_FANCY_SLEEP SYNC TAIL
    TOP FEATURE_TOP_CPU_USAGE_PERCENTAGE FEATURE_TOP_CPU_GLOBAL_PERCENTS
    STAT FEATURE_STAT_FORMAT STTY TOUCH TR TRUE TTY UNAME
    WGET FEATURE_WGET_TIMEOUT TAR FEATURE_SEAMLESS_GZ FEATURE_TAR_GNU_EXTENSIONS
    GUNZIP SHA256SUM FEATURE_MD5_SHA1_SUM_CHECK
)
config=$build/guest-busybox.config
# BusyBox declares each applet's globals pointer const, and Zig's Clang loads
# that pointer before the applet assigns it: awk and wget then write through
# NULL and die with SIGSEGV on their first line. libbb.h names the remedy,
# an empty BB_GLOBAL_CONST in CONFIG_EXTRA_CFLAGS.
awk -v options="${options[*]}" '
    BEGIN {
        count=split(options, names, " ")
        for (i=1; i<=count; i++) enabled["CONFIG_" names[i]]=1
    }
    {
        key=$1 == "#" ? $2 : $1
        sub(/=.*/, "", key)
        if (!(key in enabled) && key != "CONFIG_SH_IS_NONE" && key != "CONFIG_SH_IS_HUSH" && key != "CONFIG_EXTRA_CFLAGS") print
    }
    END {
        for (i=1; i<=count; i++) print "CONFIG_" names[i] "=y"
        print "CONFIG_EXTRA_CFLAGS=\"-DBB_GLOBAL_CONST=\""
    }
' "$busybox/.config" > "$config"
"${busybox_make[@]}" KBUILD_DEFCONFIG="$config" defconfig
"${busybox_make[@]}" "-j$jobs" busybox

# Keep the upstream init, guest helper binaries, applet checks and bundler.
# Replace only the source of /bin/busybox in the extracted guest builder.
export KW_BUSYBOX="$busybox/busybox" KW_RELEASE=1 KW_SMP=0 KW_VA=0 KW_VK=0
unset KW_BUILD KW_BASE_OUT KW_DISTRO_OUT KOUT KOUT_SMP
"$unkernel/kernel/build.sh" base

# Append the native arm64 tracer to the base archive so image rebuilds,
# which repack only the launcher, reuse both diagnostic tools without a
# cross-C toolchain.
tracer=$build/strace-7.3
(
    cd "$tracer"
    CC="$ZIG cc -target aarch64-linux-musl -mcpu=generic" \
        CPPFLAGS="-I$tracer/bundled/linux/arch/arm64/include/uapi -I$tracer/bundled/linux/include/uapi -idirafter $headers/usr/include" LDFLAGS=-static \
        ./configure --host=aarch64-linux-musl --build="$(sh build-aux/config.guess)" \
        --enable-bundled=no --enable-mpers=no --without-libdw --without-libunwind --without-libselinux
    make "-j$jobs" SUBDIRS="bundled src"
)
tools_root=$build/guest-tracing
install -Dm755 "$tracer/src/strace" "$tools_root/usr/bin/strace"
"$llvm_bin/llvm-strip" "$tools_root/usr/bin/strace"
install -Dm644 "$tracer/COPYING" "$tools_root/usr/share/licenses/strace/COPYING"
install -m644 "$tracer/LGPL-2.1-or-later" "$tools_root/usr/share/licenses/strace/"
python3 "$unkernel/guest/tools/mkcpio.py" "$tools_root" "$build/strace.cpio"
cat "$build/strace.cpio" >> "$unkernel/vendor/build/initramfs/base.cpio"
