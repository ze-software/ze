# Build and refresh the homepage router lab

The homepage runs two independent Ze processes, Ze1 and Ze2, in one browser Linux guest.
The Unkernel source lives in `third_party/unkernel/upstream/` in the Ze checkout.
The dependency archives and Ze build recipes sit beside it. The generated `dist/`
contains the browser entry `web.mjs`, its modules and workers, notices,
and `unkernel.wasm`. The Wasm file carries the single-CPU kernel, a static
arm64 BusyBox with `free` and `top`, `strace`, the current checkout’s arm64 Ze daemon
and both quickstart configurations. The image builds the full Linux Ze
binary with the same feature tags as the regular launcher. On the
homepage, **Start lab** boots Linux and runs
`ze-lab start` in the guest. The launcher starts Ze1 first and opens its CLI as soon as
Ze1 is ready. Ze2 then starts in the same guest and opens the BGP
connection to Ze1 on `127.0.0.1:1179`. Select **Startup log** to
see commands and daemon output with UTC timestamps. During quiet startup
stages, the log shows each daemon’s PID and the CPU ticks it used since the
previous report. It also shows how many ARM code blocks the browser emulator
compiled, how many it failed or refused, and its cumulative compilation time.

Before boot, the homepage shows the download sizes of the kernel, the
compressed guest filesystem and the browser code. It also lists the size of
the Ze executable, the base userland archive and both configs before compression.
The image build records those byte counts and the SHA-256 of the finished
Wasm in `dist/image-sizes.json`. Site generation reads the staged files,
so changing homepage copy can reuse the same image.

Select **Linux shell**, **Ze1 CLI** or **Ze2 CLI** to switch sessions. Each
keeps its input and scrollback. In the Linux shell, inspect the two configs
under `/etc/ze-lab/` and the logs `/run/ze-lab-Ze1.log` and
`/run/ze-lab-Ze2.log`. Enter `ze-lab` to connect to Ze1 from the shell.
Exiting that connection returns to the shell. Exiting a CLI opened from
the selector closes that session and selecting it again reconnects.
**Stop lab** shuts down the guest.

Once both instances are ready, **Pause lab** saves the running VM in the
current browser. **Resume lab** is available on that preview origin after
a pause, including after a reload. The saved VM keeps the Linux files
and Ze configurations. The page opens fresh console connections on
resume. The saved image digest, vCPU count and RAM allocation must
match the current lab. **Start lab** always boots a fresh guest.

At Ze1’s prompt, enter `show bgp peer list` to follow the connection to
Ze2. Once the session reaches Established, `show bgp rib | received` shows
`198.51.100.0/24` from Ze2. [Two-peer quickstart](../../docs/guide/quickstart.md#local-two-peer-lab)

## Diagnose a slow start

The start card shows the lab's vCPU and RAM allocation from the same
settings that launch the VM. Open **Startup log** to see the actual
allocation and use `free -m` in the Linux shell to check how much
memory the guest has available.

Run the local preview from the repository root using Caddy, a required
tool in `./le setup`.

```sh
caddy run --config third_party/unkernel/Caddyfile --adapter caddyfile
```

Open [the isolated preview](http://localhost:8000/). When the host is remote,
forward port 8000 over SSH and open it on the browser's own localhost. Caddy
sets the cross-origin isolation headers for the page and the worker scripts.
An HTTPS deployment also needs these headers on its responses.

Set `ZE_PREVIEW_BIND` to a space-separated list of listener addresses to
compare plain HTTP on the network with localhost. Each address receives
the same headers.
Use localhost or trusted HTTPS to test Safari with native Wasm compilation.

For HTTPS on the LAN, set `ZE_PREVIEW_BIND` to one IP address. Set
`ZE_PREVIEW_TLS_CERT` and `ZE_PREVIEW_TLS_KEY` to the certificate and
private key paths. The certificate needs that IP in its Subject
Alternative Name. From the repository root, run
`caddy run --config third_party/unkernel/Caddyfile.https --adapter caddyfile`
and open the IP on port 8444 (override with `ZE_PREVIEW_PORT`). Using 8444 keeps
the preview server off port 8443, which `ze-lab-ports.py` reserves for Ze1's
HTTPS web interface. The browser decides whether to trust the
certificate.

For a Safari preview, serve the site over HTTPS or open it through
`http://localhost`. When the web server is on another machine, forward its
HTTP port over SSH, then open the forwarded port on localhost. On a plain
HTTP LAN origin Safari 27 can interpret JavaScript and WebAssembly, including
the entire guest kernel. The ARM-to-Wasm counters in **Startup log** describe
Unkernel’s translator. Safari decides how to execute the Wasm it receives.
[Unkernel’s Mac and iPhone tests](https://github.com/pithings/unkernel/blob/3ef745b6d1bbe3c0af1f96cb0ed5591bf7ea2d56/.agents/web.md#engines)

From **Linux shell**, run `free -m` to see total, used and available guest
memory in MiB. Run `top -b -n 2 -d 1` for two process samples.
The second sample shows which process used the guest CPU during the interval.
Each daemon writes its PID before it begins loading its configuration. To see
which system calls Ze2 makes while starting, run:

```sh
read -r pid < /run/ze-lab-Ze2.pid
strace -f -c -p "$pid"
```

Press Ctrl-C to detach and print the syscall counts and timings. Tracing
slows the process while attached. If CPU usage stays high and few calls
appear, sample Go code from a ready Ze CLI using
`show system profile type cpu duration 2s | summary`.

## Connect to the running guest from your computer

Once both instances are ready, choose **Host ports**, then expand **Pair the
local ports**. Download the Python 3 helper on the computer running your
browser, run the displayed command, and enter its one-time token. The page
lets you select each instance’s host SSH port before pairing. The
helper uses Python’s standard library. For a local site preview the command
includes the exact homepage origin.

Keep the homepage tab and the Python process open. With
the default host ports, visit
`https://127.0.0.1:8443/` for Ze’s web interface (or pass `--https-port` to the
helper to bind another loopback port) or run
`ssh -p 2200 lab@127.0.0.1` for Ze1 or
`ssh -p 2222 lab@127.0.0.1` for Ze2 in a native terminal. Use `lab` for both the
username and password. Both processes share the same BGP session you can inspect in the
homepage console. Each fresh guest generates its own TLS certificate and
SSH host key. The helper binds all four listeners to IPv4 loopback. Port
8921 accepts the browser tab's authenticated pairing and stream requests for the
configured origin. The chosen host SSH ports forward to guest
ports 2200 and 2222, and 8443 (or `--https-port`) carries TLS to Ze1. Disconnect local ports to keep working in the browser alone.

## Build machine

Install the host toolchain before disconnecting the Linux build machine.
If building offline, place `linux-7.3.4.tar.xz` (from `cdn.kernel.org`,
gitignored) in `third_party/unkernel/` beforehand; otherwise `build.sh`
downloads it on demand and checks its SHA-256. With these tools and the
Linux archive present, a checkout with empty build caches has all the
sources it needs. The build uses the local Unkernel tree, dependency archives and Ze's vendored Go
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
  flex, bison, m4, Perl, Python 3, curl, patch, tar with gzip, bzip2 and xz,
  and GNU coreutils. The optional `JOBS` variable sets build parallelism.

## Build the image from a fresh checkout

Run from the repository root. The build creates `tmp/browser-router-lab`.
Choose a new directory for the first build and keep it for later refreshes.

```sh
mkdir -p tmp
bash third_party/unkernel/build-image.sh tmp/browser-router-lab
```

For a new directory, `build-image.sh` calls `build.sh`. That script
copies `upstream/` into the build directory before applying patches. It
checks the dependency archives against `SHA256SUMS`, builds the patched linker,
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
| [unkernel at 3ef745b6d1bbe3c0af1f96cb0ed5591bf7ea2d56](https://github.com/pithings/unkernel/tree/3ef745b6d1bbe3c0af1f96cb0ed5591bf7ea2d56) | `upstream/` contains the ordered Linux and LLD patches, CPU emulator, guest tools, browser SDK, licences and third-party notices. |
| [Linux 7.3.4](https://cdn.kernel.org/pub/linux/kernel/v7.x/linux-7.3.4.tar.xz) | Downloaded on demand from `cdn.kernel.org` into `third_party/unkernel/linux-7.3.4.tar.xz` (gitignored, not committed to Git). Verified against SHA-256 `b11b6df8295e8e991ff040b71aaa4994a8b55caa23b6b092907f195b5840fd1f`. |
| [LLVM 22.1.8](https://github.com/llvm/llvm-project/releases/tag/llvmorg-22.1.8) | The upstream release's `lld/`, `cmake/`, `libunwind/include/` and licence files. Build the patched linker against the installed LLVM SDK. The original `llvm-project-22.1.8.src.tar.xz` has SHA-256 `922f1817a0df7b1489272d18134ee0087a8b068828f87ac63b9861b1a9965888`. |
| [BusyBox 1.37.0](https://busybox.net/downloads/busybox-1.37.0.tar.bz2) | Original release source archive, compiled for the guest during the build. |
| [strace 7.3](https://github.com/strace/strace/releases/tag/v7.3) | Original release source archive, statically linked for arm64. The guest and distribution carry its LGPL-2.1-or-later licence and copyright notice. |

The licences and notices from the Unkernel source tree are also available
as `LICENSE`, `LICENSE-MIT` and `THIRD-PARTY.md`. The Linux, LLVM and
BusyBox archives include their respective licence files.
The BusyBox package mentioned in upstream's third-party notices describes
its published guest. The Ze terminal guest compiles the BusyBox source in
this directory.
