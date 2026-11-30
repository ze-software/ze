#!/usr/bin/env bash
# Refresh the published guest image while keeping the compiled browser runtime.
set -euo pipefail

if [[ $# -lt 1 || $# -gt 2 || -z $1 ]]; then
    echo "Usage: $0 BUILD_DIRECTORY [PATCHED_GOROOT]" >&2
    exit 2
fi
source_dir=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$source_dir/../.." && pwd)
build=$(realpath -m -- "$1")
shift
if [[ ! -e $build ]]; then
    bash "$source_dir/build.sh" "$build"
else
    (cd "$source_dir" && sha256sum -c --quiet SHA256SUMS)
fi
unkernel=$build/unkernel
kernel=$unkernel/vendor/build/kernel/vmlinux32.wasm
base=$unkernel/vendor/build/initramfs/base.cpio
mkcpio=$unkernel/guest/tools/mkcpio.py
bundler=$unkernel/kernel/tools/bundle.mjs
dist=$build/dist
for input in "$kernel" "$base" "$mkcpio" "$bundler" "$dist/web.mjs"; do
    if [[ ! -s $input ]]; then
        printf 'The runtime in %s is incomplete. Missing %s. Build in a fresh directory with bash %q %q\n' \
            "$build" "$input" "$source_dir/build-image.sh" "${build}-new" >&2
        exit 1
    fi
done

check_runtime_inputs() {
    local current
    current=$(bash "$source_dir/build.sh" --runtime-inputs)
    if [[ ! -s $build/runtime-inputs.sha256 || $(<"$build/runtime-inputs.sha256") != "$current" ]]; then
        printf 'The runtime in %s has missing or outdated source and recipe checksums. Build in a fresh directory with bash %q %q\n' \
            "$build" "$source_dir/build-image.sh" "${build}-new" >&2
        exit 1
    fi
}
check_runtime_inputs

work=$(mktemp -d -- "$build/.ze-image.XXXXXXXX")
image=
cleanup() {
    rm -rf -- "$work"
    if [[ -n $image ]]; then rm -f -- "$image" "$image.tmp"; fi
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

payload=$work/root
install -d -m 755 "$payload"/usr/bin "$payload"/etc/ze-lab/{r1,r2} "$payload/usr/share/licenses/ze"
bash "$source_dir/build-ze.sh" "$payload/usr/bin/ze" "$@"
install -m 644 "$repo/LICENSE" "$payload/usr/share/licenses/ze/LICENSE"
install -m 755 "$source_dir/ze-lab.sh" "$payload/usr/bin/ze-lab"
for router in r1 r2; do
    install -m 600 "$repo/examples/quickstart/$router.conf" "$payload/etc/ze-lab/$router/ze.conf"
done

# Linux unpacks consecutive newc archives. Only the second archive changes
# when Ze or the lab configuration changes.
python3 "$mkcpio" "$payload" "$work/ze.cpio"
cat "$base" "$work/ze.cpio" | gzip -n -9 > "$work/initrd.cpio.gz"
image=$(mktemp -- "$dist/.unkernel.XXXXXXXX")
node "$bundler" "$kernel" "$work/initrd.cpio.gz" --cmdline "console=hvc0 rdinit=/init kw.root=base" -o "$image"
bytes=$(stat -c %s "$image")
if ((bytes > 100 * 1024 * 1024)); then
    printf 'The image is %s bytes. GitHub accepts files up to 100 MiB. Reduce the guest payload and run this build again.\n' "$bytes" >&2
    exit 1
fi
chmod 644 "$image"
check_runtime_inputs
mv -fT -- "$image" "$dist/unkernel.wasm"
image=
printf 'Built %s/dist/unkernel.wasm (%s bytes). At the guest shell, type ze-lab.\n' "$build" "$bytes"
