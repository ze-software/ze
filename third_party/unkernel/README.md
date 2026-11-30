# Build and refresh the homepage router lab

The homepage runs two Ze routers in a browser Linux guest. The source
archives and build recipes live in this directory. The generated `dist/`
contains the browser entry `web.mjs`, its modules and workers, notices,
and `unkernel.wasm`. The Wasm file carries the single-CPU kernel, a static
arm64 BusyBox, the current checkout's arm64 Ze daemon and both quickstart
configurations. The homepage runs `ze-lab start` in the guest. It starts
the passive router r2, waits for its daemon to become ready, then starts
r1 and waits for it. Both continue running when the command returns.
Running `ze-lab start` again reuses the running routers. The startup logs
are `/run/ze-lab-r1.log` and `/run/ze-lab-r2.log`.

At a guest shell, `ze-lab` opens r1's interactive CLI and starts the
routers if needed. Once the peers establish, `show bgp rib | received`
on r1 shows `198.51.100.0/24` from r2. [Two-peer quickstart](../../docs/guide/quickstart.md#local-two-peer-lab)

## Build machine

Install the host toolchain before disconnecting the Linux build machine.
With these tools installed, a checkout with empty build caches has all the
sources it needs. The build uses the local archives and Ze's vendored Go
dependencies.

- LLVM 22.1.8 with Clang, LLD, the WebAssembly target, development libraries,
  CMake files and LLVM tools. Point `LLVM_CONFIG` at its `llvm-config` if the
  executable has a versioned name.
- Zig 0.16.x (set `ZIG` if needed), Binaryen 133 (set `WASM_OPT` to its
  `wasm-opt`), and Node.js 24 or later.
- Git and the exact Go toolchain pinned by the checkout's `go.mod`. By
  default the image build prepares Ze's patched standard library with
  that toolchain. A prepared patched GOROOT can also be passed as the
  second argument to `build-image.sh`. When building in a container,
  mount the tree and its symlink targets at their original paths.
- The standard Linux C/C++ build tools, CMake, Ninja, GNU Make, Bash, bc,
  flex, bison, m4, Perl, Python 3, patch, tar with gzip, bzip2 and xz,
  and GNU coreutils. The optional `JOBS` variable sets build parallelism.

## Build the image from a fresh checkout

Run from the repository root. The build creates `tmp/browser-router-lab`.
Choose a new directory for the first build and keep it for later refreshes.

```sh
mkdir -p tmp
bash third_party/unkernel/build-image.sh tmp/browser-router-lab
```

For a new directory, `build-image.sh` calls `build.sh`. That script
checks the source archives against `SHA256SUMS`, builds the patched linker,
kernel, guest userland and browser SDK, and records their inputs. The image
step then compiles Ze from the checkout, adds the two configurations in
separate writable directories, compresses the initramfs, and replaces
`dist/unkernel.wasm`.

## Refresh Ze after a checkout change

For a published refresh, build from the committed Ze revision you want
visitors to run. A local refresh also includes uncommitted changes. The Go
build information in the guest binary records the revision and dirty flag.

Run the same command with the prepared directory. The image step reuses
the compiled kernel, the clean base initramfs and the SDK. It rebuilds Ze
and picks up the current `examples/quickstart/r1.conf` and `r2.conf`.
It replaces the previous image after the new bundle fits the 100 MiB
GitHub file limit.

```sh
bash third_party/unkernel/build-image.sh tmp/browser-router-lab
```

When a pinned runtime source or its build recipe changes, the recorded
checksums no longer match. Use the fresh directory named in the error
and copy its completed distribution to the site.

## Update the homepage image

The normal site build reuses the runtime in
`../gh-pages/assets/router-lab/`. The homepage terminal inside
`.hero-demo` uses that image until an explicit refresh. To install the
completed build, copy the whole distribution so the entry, its relative
module and worker imports, and its sibling Wasm file come from the same
build. Run from the repository root.

```sh
mkdir -p ../gh-pages/assets/router-lab
rsync -a --delete tmp/browser-router-lab/dist/ ../gh-pages/assets/router-lab/
./le site build
```

## Source pins

| Input | Source carried in this directory |
|-------|---------------------------------|
| [unkernel at 3ef745b6d1bbe3c0af1f96cb0ed5591bf7ea2d56](https://github.com/pithings/unkernel/tree/3ef745b6d1bbe3c0af1f96cb0ed5591bf7ea2d56) | Complete upstream source archive, including the ordered Linux and LLD patches, CPU emulator, guest tools, browser SDK, licences and third-party notices. |
| [Linux 7.3.4](https://cdn.kernel.org/pub/linux/kernel/v7.x/linux-7.3.4.tar.xz) | Original release archive split at 80 MiB for Git hosting. Its concatenated SHA-256 is `b11b6df8295e8e991ff040b71aaa4994a8b55caa23b6b092907f195b5840fd1f`. |
| [LLVM 22.1.8](https://github.com/llvm/llvm-project/releases/tag/llvmorg-22.1.8) | The upstream release's `lld/`, `cmake/`, `libunwind/include/` and licence files. Build the patched linker against the installed LLVM SDK. The original `llvm-project-22.1.8.src.tar.xz` has SHA-256 `922f1817a0df7b1489272d18134ee0087a8b068828f87ac63b9861b1a9965888`. |
| [BusyBox 1.37.0](https://busybox.net/downloads/busybox-1.37.0.tar.bz2) | Original release source archive, compiled for the guest during the build. |

The licences and notices from the unkernel archive are also available
as `LICENSE`, `LICENSE-MIT` and `THIRD-PARTY.md`. The Linux, LLVM and
BusyBox archives include their respective licence files.
The BusyBox package mentioned in upstream's third-party notices describes
its published guest. The Ze terminal guest compiles the BusyBox source in
this directory.
