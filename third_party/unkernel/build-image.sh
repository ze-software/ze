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
install -d -m 755 "$payload"/usr/bin "$payload"/etc/ze-lab/{Ze1,Ze2} "$payload/usr/share/licenses/ze"
install -m 644 "$repo/LICENSE" "$payload/usr/share/licenses/ze/LICENSE"
install -m 755 "$source_dir/ze-lab.sh" "$payload/usr/bin/ze-lab"
install -m 600 "$repo/examples/quickstart/r1.conf" "$payload/etc/ze-lab/Ze1/ze.conf"
install -m 600 "$repo/examples/quickstart/r2.conf" "$payload/etc/ze-lab/Ze2/ze.conf"

# Derive the browser routers from the quickstart. Both ship the same stored
# verifier from `printf 'lab\n' | ze passwd` for the public lab account.
python3 - "$payload/etc/ze-lab" <<'PY'
import sys
from pathlib import Path

for router, peer, source_peer, source_port, guest_port in (
    ("Ze1", "Ze2", "r2", 2221, 2200),
    ("Ze2", "Ze1", "r1", 2222, 2222),
):
    path = Path(sys.argv[1]) / router / "ze.conf"
    config = path.read_text()
    listener = f"""environment {{
    ssh {{
        enabled true
        server main {{
            ip 127.0.0.1
            port {source_port}
        }}
    }}
"""
    # Ze1 is ready first in the browser. Have Ze2 dial its waiting peer
    # on startup so the first route exchange needs no reconnect backoff.
    no_accept, no_connect = "                accept false\n", "                connect false\n"
    changes = (
        (listener, listener.replace(f"port {source_port}", f"port {guest_port}")),
        ("\nsystem {\n    dns {", f"\nsystem {{\n    host {router}\n    dns {{"),
        ("            plaintext-password lab\n",
         '            password "$2a$10$d3UTIlix5z62bXW6nMuDvOpMVCpSQI1oXx1KcHgHTOzh8CcBwFMsS"\n'),
        (f"\n    peer {source_peer} {{\n", f"\n    peer {peer} {{\n"),
    )
    if router == "Ze1":
        changes += ((no_accept, ""), ("                port 2179\n", "                port 2179\n" + no_connect))
    else:
        changes += ((no_connect, ""), ("                port 2179\n", "                port 2179\n" + no_accept))
    for before, after in changes:
        if config.count(before) != 1:
            sys.exit(f"{router}: expected one matching quickstart config block for {before.strip()!r}")
        config = config.replace(before, after)
    path.write_text(config)
PY
bash "$source_dir/build-ze.sh" "$payload/usr/bin/ze" "$@"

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
python3 - "$image" "$work/initrd.cpio.gz" "$base" "$payload" > "$work/image-sizes.json" <<'PY'
import hashlib
import json
import sys
from pathlib import Path

image, filesystem, base, payload = map(Path, sys.argv[1:])
with image.open("rb") as stream:
    digest = hashlib.sha256()
    for chunk in iter(lambda: stream.read(1024 * 1024), b""):
        digest.update(chunk)
image_bytes = image.stat().st_size
filesystem_bytes = filesystem.stat().st_size
sizes = {
    "sha256": digest.hexdigest(),
    "imageBytes": image_bytes,
    "kernelBytes": image_bytes - filesystem_bytes,
    "filesystemBytes": filesystem_bytes,
    "baseArchiveBytes": base.stat().st_size,
    "zeBytes": (payload / "usr/bin/ze").stat().st_size,
    "configBytes": sum((payload / "etc/ze-lab" / instance / "ze.conf").stat().st_size
                       for instance in ("Ze1", "Ze2")),
}
print(json.dumps(sizes, indent=2))
PY
install -m 644 "$source_dir/README.md" "$dist/SOURCE.md"
mv -fT -- "$image" "$dist/unkernel.wasm"
image=
mv -fT -- "$work/image-sizes.json" "$dist/image-sizes.json"
printf 'Built %s/dist/unkernel.wasm (%s bytes). At the guest shell, type ze-lab.\n' "$build" "$bytes"
