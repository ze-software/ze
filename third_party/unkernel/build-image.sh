#!/usr/bin/env bash
# Build the router lab image: the kernel, the base initramfs and the ze-lab
# launcher, with no Ze daemon and no lab configuration. Reuses the compiled
# browser runtime of an existing build directory.
set -euo pipefail

source_dir=$(cd "$(dirname "$0")" && pwd)

# The lab input record: the runtime input record followed by the digests of
# this image recipe and of the launcher. Its SHA-256 is the lab build
# identity, computed only here.
lab_inputs() (
    cd "$source_dir"
    bash build.sh --runtime-inputs || return
    sha256sum build-image.sh ze-lab.sh
)
lab_identity() {
    local record
    # A command substitution does not inherit errexit: a failed record must
    # fail here rather than hash whatever part of it was printed.
    record=$(lab_inputs) || return
    printf '%s\n' "$record" | sha256sum | cut -d' ' -f1
}

usage() {
    printf 'Usage: %s BUILD_DIRECTORY\n       %s --lab-inputs\n       %s --lab-identity\n' "$0" "$0" "$0" >&2
    exit 2
}
if [[ $# -ne 1 || -z $1 ]]; then usage; fi
case $1 in
    --lab-inputs) lab_inputs; exit ;;
    --lab-identity) lab_identity; exit ;;
    -*) usage ;;
esac

build=$(realpath -m -- "$1")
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
identity=$(lab_identity)

work=$(mktemp -d -- "$build/.ze-image.XXXXXXXX")
image=
cleanup() {
    rm -rf -- "$work"
    if [[ -n $image ]]; then rm -f -- "$image"; fi
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

# The launcher is the image's only Ze file: it runs before anything else can
# reach the guest.
payload=$work/root
install -d -m 755 "$payload/usr/bin"
install -m 755 "$source_dir/ze-lab.sh" "$payload/usr/bin/ze-lab"

# Linux unpacks consecutive newc archives. Only the second archive changes
# when the launcher changes.
python3 "$mkcpio" "$payload" "$work/lab.cpio"
cat "$base" "$work/lab.cpio" | gzip -n -9 > "$work/initrd.cpio.gz"
image=$(mktemp -- "$dist/.unkernel-base.XXXXXXXX")
node "$bundler" "$kernel" "$work/initrd.cpio.gz" --cmdline "console=hvc0 rdinit=/init kw.root=base" -o "$image"
bytes=$(stat -c %s "$image")
if ((bytes == 0)); then
    printf 'The bundler wrote an empty image to %s. Run this build again in a fresh directory with bash %q %q\n' \
        "$image" "$source_dir/build-image.sh" "${build}-new" >&2
    exit 1
fi
if ((bytes > 100 * 1024 * 1024)); then
    printf 'The image is %s bytes, over the 100 MiB this build accepts: every visitor downloads it to start the lab. Remove files from the guest base (build-guest.sh) and run this build again.\n' "$bytes" >&2
    exit 1
fi
chmod 644 "$image"
check_runtime_inputs
if [[ $(lab_identity) != "$identity" ]]; then
    printf 'The image recipe or the launcher changed during the build. Run it again with bash %q %q\n' \
        "$source_dir/build-image.sh" "$build" >&2
    exit 1
fi
# The record the router lab publication step reads beside the image.
python3 - "$image" "$work/initrd.cpio.gz" "$base" "$identity" > "$work/unkernel-base.json" <<'PY'
import hashlib
import json
import sys
from pathlib import Path

image, filesystem, base = map(Path, sys.argv[1:4])
identity = sys.argv[4]
with image.open("rb") as stream:
    digest = hashlib.sha256()
    for chunk in iter(lambda: stream.read(1024 * 1024), b""):
        digest.update(chunk)
image_bytes = image.stat().st_size
filesystem_bytes = filesystem.stat().st_size
record = {
    "labIdentity": identity,
    "sha256": digest.hexdigest(),
    "imageBytes": image_bytes,
    "kernelBytes": image_bytes - filesystem_bytes,
    "filesystemBytes": filesystem_bytes,
    "baseArchiveBytes": base.stat().st_size,
}
print(json.dumps(record, indent=2))
PY
install -m 644 "$source_dir/README.md" "$dist/SOURCE.md"
mv -fT -- "$image" "$dist/unkernel-base.wasm"
image=
mv -fT -- "$work/unkernel-base.json" "$dist/unkernel-base.json"
printf 'Built %s/dist/unkernel-base.wasm (%s bytes), lab build %s.\n' "$build" "$bytes" "$identity"
