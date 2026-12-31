# Router lab build (`third_party/unkernel/`)

Parent: [Third-Party Builds](README.md)

The homepage router lab runs Linux in the visitor's browser on the Unkernel
emulator. Ze builds two things from the vendored upstream tree
(`third_party/unkernel/upstream/`) and the release archives beside it: the
emulator's browser SDK and the lab image. Neither is part of a shipped `ze`.
How to build, refresh and diagnose the lab, and what the SDK, the guest's
BusyBox and the web standards were read to do, is in
`third_party/unkernel/README.md` (its `## Facts` section).

## The two build steps

| Step | Command | What it writes |
|------|---------|----------------|
| Runtime | `build.sh NEW_BUILD_DIRECTORY` | A fresh build directory: the copied upstream tree with Ze's patches applied, the patched LLD, the kernel (`build-kernel.sh`), the base initramfs with Ze's BusyBox and a static `strace` (`build-guest.sh`), and the SDK in `dist/` (`build-browser.mjs`) with the licence and notice files and `SOURCE.md`. It records the runtime input record in `runtime-inputs.sha256` |
| Image | `build-image.sh BUILD_DIRECTORY` | `dist/unkernel-base.wasm`: the kernel and the base initramfs followed by a second newc archive that holds only the `ze-lab` launcher, so the image carries no Ze daemon and no lab configuration. Beside it, `dist/unkernel-base.json` records the lab build identity, the image's SHA-256 and its image, kernel, compressed filesystem and base archive sizes in bytes |

`build-image.sh` calls `build.sh` when the directory does not exist yet, and
reuses the runtime of an existing directory only while the runtime input
record still matches it.

`install-toolchain.sh` installs the toolchain both steps need (LLVM with
Clang and LLD, Zig, Binaryen, Node.js and the Ubuntu build packages) on
Ubuntu 24.04 for x86_64, each from a pinned and checked source, so a CI
runner or a disposable container can build the lab; it prints the variables
the build reads.

## Input records

- **Runtime input record.** `build.sh --runtime-inputs` prints the SHA-256 of
  `SHA256SUMS`, the build recipes, `build-browser.mjs`, both patch files and
  every tracked or untracked file of `upstream/`. A runtime build records it,
  and an image build refuses a runtime whose record differs.
- **Lab input record.** `build-image.sh --lab-inputs` prints the runtime input
  record followed by the SHA-256 of `build-image.sh` and of `ze-lab.sh`. Its
  SHA-256, which `build-image.sh --lab-identity` prints, is the lab build
  identity: it changes whenever the SDK's or the image's inputs change. It is
  computed only by `build-image.sh`, and an image build refuses to finish when
  the record changed while it ran.

## Ze's changes to the upstream code

Ze never edits `upstream/`. Its changes are patch files applied with
`--fuzz=0` to the copy in the build directory, each released under the
licence of the code it changes:

| Patch | Licence | Change |
|-------|---------|--------|
| `guest-busybox.patch` | GPL-2.0-or-later | The guest builder takes the BusyBox compiled from the release archive in this directory instead of downloading Alpine's static package |
| `sdk-guest-network.patch` | MIT | The SDK's guest network. A `wisp` spec with routes and no server builds no inner backend, so `fetchRoutes` refuses every other name and address at once. `fetchRoutes` never sends the guest a `Content-Length` taken from the browser's response, because a cross-origin answer that hides its `Content-Encoding` shows the encoded length of a decoded body: an HTTP/1.1 answer with a body is chunked, an HTTP/1.0 answer ends its body by closing the connection, and HEAD, 204 and 304 answers carry neither a body nor a length |

## The guest's tools

The base initramfs's BusyBox starts from `allnoconfig` and enables only the
applets the guest's `/init`, its network setup, the launcher and the
interactive shell call (`build-guest.sh`, `options`). For the launcher's
downloads it carries `wget` (plain HTTP only, with `-T` timeouts), `tar` with
gzip support, `gunzip` and `sha256sum` with `-c`.

BusyBox is compiled with Zig's Clang and an empty `BB_GLOBAL_CONST`
(`CONFIG_EXTRA_CFLAGS`). With BusyBox's default, a `const` pointer to each
applet's globals, Clang reads the pointer before the applet assigns it, so
`awk` and `wget` write through NULL and die on SIGSEGV at their start.

## The launcher

`ze-lab start` downloads Ze before it starts the daemons. The page maps one
host name to the nightly base URL, and the launcher declares that name
(`nightly_host`) and Ze's directory on the site (`nightly_directory`) once,
at its top, beside the Go declaration the page renders, which a test compares
with it. After the guest's DHCP lease it downloads `SHA256SUMS` and the two
archives (`ze_archive` and `config_archive`, the names `nightly.py`
publishes). The Ze archive is the router lab's own,
`ze-linux-arm64-lab.tar.gz`: the version's files of the preview's arm64
archive, at the archive's root and without the host launcher, with `ze`
replaced by the preview's arm64 binary without VPP, which the lab cannot use,
stripped by `llvm-strip --strip-all` of its debug sections, `.symtab` and
`.strtab`, which no segment maps (the section-name table `.shstrtab` stays). The
launcher never downloads the full `ze-linux-arm64.tar.gz`, whose archive and
binary do not fit the guest's root tmpfs together while it unpacks. It
downloads each file whole over plain HTTP, never resumed or conditional, because the page
forwards those headers to a site that answers no CORS preflight. It checks
both archives against their lines before it unpacks either, and starts no
daemon when a download or a check fails. A record written last,
`/run/ze-lab-installed.sha256`, tells a later start in the same guest that
the files are in place.
<!-- source: third_party/unkernel/ze-lab.sh -- nightly_host, nightly_directory, fetch_ze, download, verify, install_ze -->

## Invariants

- An image over 100 MiB is refused: every visitor downloads it to start the
  lab.
- The SDK and the image of one build come from the same build directory, and
  the lab build identity covers the inputs of both.
<!-- source: third_party/unkernel/build.sh -- runtime_inputs, upstream_sources -->
<!-- source: third_party/unkernel/build-image.sh -- lab_inputs, lab_identity, check_runtime_inputs -->
<!-- source: third_party/unkernel/build-guest.sh -- BusyBox applet options -->
<!-- source: third_party/unkernel/build-kernel.sh -- kernel build -->
<!-- source: third_party/unkernel/install-toolchain.sh -- build toolchain installer -->
<!-- source: third_party/unkernel/ze-lab.sh -- guest launcher -->
<!-- source: third_party/unkernel/sdk-guest-network.patch -- buildNet, fetchRoutes -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| The nightly publishes, beside the preview's arm64 archive kept byte for byte, a stripped arm64 archive that only the router lab downloads. In Thomas's words (voice-transcribed), first "strip" for the preview producer's arm64 build, then "have an extra stripped version for the lab". That the preview producer stays unstripped and the lab's copy is an extra file is the main session's reading of the second message. | Stripping the preview producer's binaries or archives; publishing `ze/ze-linux-arm64.tar.gz` as anything but the preview's arm64 archive, byte for byte; the router lab downloading the unstripped preview archive | 4a00c26941 | 2026-12-16 |
