# Build and refresh the homepage router lab

The homepage runs two independent Ze processes, Ze1 and Ze2, in one browser Linux guest.
The Unkernel source lives in `third_party/unkernel/upstream/` in the Ze checkout.
The dependency archives and Ze build recipes sit beside it. The generated `dist/`
contains the browser entry `web.mjs`, its modules and workers, notices,
and the lab image `unkernel-base.wasm`. The image carries the single-CPU
kernel, a static arm64 BusyBox with `free`, `top`, `wget`, `tar`, `gunzip`
and `sha256sum`, `strace`, and the `ze-lab` launcher. It carries no Ze
daemon and no lab configuration. On the
homepage, **Start lab** boots Linux and runs
`ze-lab start` in the guest. The launcher downloads Ze and the two lab
configs from the nightly site ("Ze download at start" below), then starts
Ze1 and opens its CLI as soon as Ze1 is ready. Ze2 then starts in the same guest and opens the BGP
connection to Ze1 on `127.0.0.1:1179`. Select **Startup log** to
see commands and daemon output with UTC timestamps. During quiet startup
stages, the log shows each daemon’s PID and the CPU ticks it used since the
previous report. It also shows how many ARM code blocks the browser emulator
compiled, how many it failed or refused, and its cumulative compilation time.

Before boot, the homepage names the Ze the guest will download, its version
and build date, linked to its page on the nightly site. It shows the download
in two groups, each with its subtotal: what the browser downloads before
Linux boots (the kernel, the compressed guest filesystem and the browser
code) and what the guest downloads after it boots (the lab's Ze archive and
its configs), then the total. It also lists the size of the Ze executable,
the base userland archive and both configs before compression. Every size is
in megabytes to two decimals, rounded up, so no file reads 0.00 MB.
The image build records, for the router lab publication step, the lab build
identity, the SHA-256 of the finished Wasm and its image, kernel, compressed
filesystem and base archive sizes in bytes, in `dist/unkernel-base.json`.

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

## Primary design document (read first)

- `docs/architecture/third_party/unkernel.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide boundaries: nothing here is linked into a shipped `ze` |
| `docs/architecture/third_party/unkernel.md` | The build steps, the input records and Ze's patches to the upstream code |
| `upstream/.agents/js.md` | The emulator SDK, its guest network and its workers |
| `ai/META-DECISIONS-SITUATIONAL.md` | "Third-party dependencies and licensing": a Ze patch keeps the licence of the code it changes |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Ze's build scripts, patches, pinned release archives, the guest launcher `ze-lab.sh` and the nightly site writer `nightly.py` (shell, Python and JavaScript, no Go) |
| `upstream` | The vendored Unkernel source at its pinned commit, never edited in place (TypeScript, Zig and C, no Go) |

## Ze download at start

The image carries no Ze, so `ze-lab start` downloads it in each fresh guest.
The page maps one host name, `nightly.ze-software.net`, to the nightly site
and answers plain HTTP on port 80 for it. The guest cannot reach any other
name or address. The launcher declares that host name and Ze's directory
`ze` once, at its top. It waits for the guest's DHCP lease, then downloads
`SHA256SUMS`, `ze-linux-arm64-lab.tar.gz` and `ze-lab-configs.tar.gz` from
`http://nightly.ze-software.net/ze/` with BusyBox `wget`. The Ze archive is
the router lab's own: the version's files of the preview's arm64 archive, at
the archive's root and without the host launcher, with `ze` replaced by the
preview's arm64 binary without VPP, which the lab cannot use, stripped of
the symbol table (`.symtab`), its string table (`.strtab`) and the debug
sections, which the program never loads (the section-name table `.shstrtab`
stays), by `publish-ze` ("Publish the nightly site", below). The
launcher never downloads the full `ze-linux-arm64.tar.gz`: in the guest's
root tmpfs the full archive and its binary do not fit together while it
unpacks (Facts, the unpack failure row). Each file comes
whole, with a 20-second timeout for the connection and each read. The
launcher checks both archives against their `SHA256SUMS` lines before it
unpacks either. It runs `ze version --extended` in the download directory,
unpacks the configs under `/etc/ze-lab/` and moves Ze to `/usr/bin/ze`.
If either step before the move fails, the next download clears the staged
binary before unpacking another copy.

**Startup log** shows each download with its address, its size and its
duration, the checksum result, the unpack time and the Ze version, in one
line such as `Ze version: ze nightly-26.51.40 (built 2026-12-17T00:47:12Z),
commit cc0347c5011a`. The version is the nightly's name, the release name of
its build day with `nightly-` in front; the commit comes from
`ze version --extended`. When the site
does not answer or an archive does not match its checksum, the log says what
failed and why, and no router starts. A checksum failure names the expected
and received SHA-256. Open the address it names in a browser tab, then press
**Start lab** again.

From the Linux shell, `ze-lab start` downloads again after a failed attempt.
After a finished download it reports the same version and commit and keeps
the files, edited configs included, while `/run/ze-lab-installed.sha256` exists.
Delete that file to download again.
<!-- source: internal/le/site/routerlab_install_test.go -- TestRouterLabInstallRetry -->
<!-- source: third_party/unkernel/ze-lab.sh -- nightly_host, fetch_ze, download, verify, install_ze -->

## Diagnose a slow start

The start card shows the lab's vCPU and RAM allocation from the same
settings that launch the VM. Open **Startup log** to see the actual
allocation and use `free -m` in the Linux shell to check how much
memory the guest has available. Its download and unpack lines show how
much of the start went to fetching Ze.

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
sources it needs. The build uses the local Unkernel tree and the dependency
archives. It compiles no Ze, so it needs no Go.

- LLVM 22.1.8 with Clang, LLD, the WebAssembly target, development libraries,
  CMake files and LLVM tools. Point `LLVM_CONFIG` at its `llvm-config` if the
  executable has a versioned name.
- Zig 0.16.x (set `ZIG` if needed), Binaryen 133 (set `WASM_OPT` to its
  `wasm-opt`), and Node.js 24 or later.
- Git, which lists the upstream sources the build copies and fingerprints.
  When building in a container, mount the tree and its symlink targets at
  their original paths.
- The standard Linux C/C++ build tools, CMake, Ninja, GNU Make, Bash, bc,
  flex, bison, m4, Perl, Python 3, curl, patch, tar with gzip, bzip2 and xz,
  and GNU coreutils. The optional `JOBS` variable sets build parallelism.

## Install the build toolchain

`install-toolchain.sh` installs this toolchain on Ubuntu 24.04 for x86_64. It needs root. It adds LLVM 22.1.8 from `apt.llvm.org` and
checks that repository's signing key against a pinned fingerprint. It refuses
to continue when the repository no longer serves 22.1.8. Zig 0.16.0, Binaryen
133 and Node.js 24.24.0 come from their release archives, and each archive is
checked against a pinned SHA-256. They go under `/opt/unkernel-toolchain`, or
under the directory you give as its argument. The script prints the installed
versions as comments, then the `LLVM_CONFIG`, `ZIG`, `WASM_OPT` and `PATH`
lines the build needs. To build in a disposable container, mount the checkout
at its own path and evaluate those lines before you run `build.sh`:

```sh
docker run --rm -v "$PWD:$PWD" -w "$PWD" ubuntu:24.04 bash -c \
    'eval "$(bash third_party/unkernel/install-toolchain.sh)" &&
     git config --global --add safe.directory "$PWD" &&
     bash third_party/unkernel/build.sh tmp/browser-router-lab'
```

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
kernel, guest userland and browser SDK, and records their inputs. Before
the SDK is built it applies `sdk-guest-network.patch`, Ze's change to the
SDK's guest network, under the SDK's MIT licence: a guest network with
routes and no relay server refuses every other host at once, and every
answer the guest downloads through a route is framed with chunked transfer
encoding, never with a length taken from the browser's response. The image
step then appends the `ze-lab` launcher as a second archive after the base
initramfs, compresses the initramfs, and writes `dist/unkernel-base.wasm`
and its record `dist/unkernel-base.json`. It refuses an image over 100 MiB,
because every visitor downloads the image to start the lab.

`build.sh` writes the browser SDK with `build-browser.mjs`. The script
strips upstream's TypeScript into `.mjs` modules in upstream's layout, so
each relative import still resolves, and uses no bundler and no network.
It starts each of the three workers from a Blob URL, as upstream's own
package does. In `web/worker.mjs`, `web/cpu.mjs` and `web/wasi.mjs` the
starter passes `inlineWorkerUrl`, `inlineCpuUrl` or `inlineWasiUrl` a
one-line module that imports the worker's entry module by its absolute
URL. A browser starts a worker only from a script of the starting thread's
origin, and a Blob URL has that origin, so the SDK can be served from
another site that answers CORS. The script refuses a starter that does not
hold upstream's worker start exactly once, and writes nothing then. It
copies no kernel, because the page passes the image.
`TestBuildBrowserWritesWorkerStubs` checks the SDK it writes, and
`TestRouterLabWorkersStartFromAnotherOrigin` starts the kernel worker and a
CPU worker from a second origin in Chrome.
<!-- source: third_party/unkernel/build-browser.mjs -- startFromStub -->
<!-- source: internal/le/site/browsertest/router_lab_test.go -- TestBuildBrowserWritesWorkerStubs, TestRouterLabWorkersStartFromAnotherOrigin -->

## Rebuild the image after a checkout change

Ze and the two lab configurations are not in the image, so a change to Ze
or to `examples/quickstart/` needs no image build. Rebuild after a change
to the launcher `ze-lab.sh` or to `build-image.sh`. Run the same command
with the prepared directory. The image step reuses the compiled kernel,
the clean base initramfs and the SDK, and repacks only the launcher.

```sh
bash third_party/unkernel/build-image.sh tmp/browser-router-lab
```

When a pinned runtime source or its build recipe changes, the recorded
checksums no longer match. Use the fresh directory named in the error.

The lab input record names everything a lab build is made from: the
runtime input record `build.sh --runtime-inputs` prints, then the SHA-256
of `build-image.sh` and of `ze-lab.sh`. Its SHA-256 is the lab build
identity, which `dist/unkernel-base.json` records as `labIdentity`. Print
either from the repository root:

```sh
bash third_party/unkernel/build-image.sh --lab-inputs
bash third_party/unkernel/build-image.sh --lab-identity
```

The input record uses GNU tar to give every source file a fixed timestamp.
On macOS, install it with `brew install gnu-tar`. The script uses `gtar`
when available there. `TestRouterLabInputRecord` checks the record and
that the identity changes with each of its inputs.
<!-- source: third_party/unkernel/build.sh -- upstream_sources, runtime_inputs -->

## How a lab build reaches the homepage

The site build stages no lab image and no SDK, and nothing is copied into
`../gh-pages/assets/router-lab/`. The homepage's start card names the
nightly site, `https://nightly.ze-software.net/`. The page reads
`router-lab/build.json` there, imports the SDK and boots the image of the
lab build it names, and the guest downloads Ze from the same site. The
nightly workflow publishes a new lab build when the lab build identity
changes on main ("Publish the nightly site", below), so a change to
`ze-lab.sh`, `build-image.sh` or a runtime input reaches visitors the night
after it lands.

To see a lab build before then, review it on the local site server. Run
from the repository root, on the machine that builds the lab:

```sh
bash third_party/unkernel/build-image.sh tmp/router-lab-review
python3 third_party/unkernel/nightly.py publish-router-lab tmp/router-lab-review ../gh-pages/tmp/nightly
python3 third_party/unkernel/nightly.py carry-forward ze ../gh-pages/tmp/nightly
./le --name session site build producer home nightly https://<host>:8445/
./website/serve-website.sh
```

The image build takes a directory that does not exist yet, so it builds
the runtime too. The publication step and the carry-forward each refuse a
site that already holds their project, so remove `../gh-pages/tmp/nightly`
before a second review. `<host>` is the address you open the site at.
`website/serve-website.sh` serves the site on port 8444 and the review
nightly on port 8445, with the same certificate, and answers on the second
port as the nightly site's host does. Accept the certificate of
`https://<host>:8445/` once, open `https://<host>:8444/` and start the lab.
`./le site check` refuses that artifact until a full `./le site build`
names the published nightly site again, and nothing under `tmp/` is
published. The steps and the refusal are in
`docs/contributing/gh-pages.md`, "Review a lab build before it is
published".

## Publish the nightly site

The nightly site, deployed by GitHub Pages from the `ze-software/nightly`
repository at `https://nightly.ze-software.net/`, holds one directory per
project and only the latest build of each. Nothing on it is a release.
`nightly.py` writes it with Python 3's standard library and Git, and
`publish-ze` also runs LLVM's `llvm-strip`. It declares every path, file name
and key of the site once. Each command
writes its project directory under a hidden name first and renames it into
place when every file is written, so a refused run leaves no project
directory behind. A command refuses a site that already holds its project.

| Path | Holds |
|------|-------|
| `index.html`, `index.json` | One Projects row per project from its `build.json`. The HTML page links to each Linux archive and Debian package and to `ze/#verify-and-install`. It shows a day-based `nightly-YY.WW.D` version for `router-lab` and 10-character short commit links. The JSON keeps the raw `build.json` `version` and full 40-character `commit` |
| `ze/ze-linux-amd64.tar.gz`, `ze/ze-linux-arm64.tar.gz` | The preview bundle's archives, byte for byte, under fixed names |
| `ze/ze-linux-amd64.deb`, `ze/ze-linux-arm64.deb` | The preview bundle's unsigned Debian and Ubuntu packages, byte for byte, under fixed names |
| `ze/ze-linux-arm64-lab.tar.gz` | The router lab's Ze: the version's files of the arm64 archive (`LICENSE`, `README.md`, `ze`), at the archive's root and without the launcher, each byte for byte but `ze`, which is the bundle's checked arm64 binary without VPP (kind `lab-binary`) stripped by `llvm-strip --strip-all`. Only the router lab downloads it; it is not the download to install |
| `ze/ze-lab-configs.tar.gz` | The two lab configs, `etc/ze-lab/Ze1/ze.conf` and `etc/ze-lab/Ze2/ze.conf` (mode 600, owner root), for the launcher to unpack at the guest's root |
| `ze/<source archive>` | The source of each LGPL library in the VPP that the archives and packages carry, byte for byte, under the name the VPP pin gives it (`glibc_2.39.orig.tar.xz` and others) |
| `ze/preview-manifest.json` | The bundle's `manifest.json`, byte for byte, `"published": false` included |
| `router-lab/<build12>/` | The SDK (`web.mjs`, `web/`, `core/`), `unkernel-base.wasm`, `LICENSE`, `LICENSE-MIT`, `THIRD-PARTY.md`, `LICENSE-BusyBox`, `LICENSE-strace`, `NOTICE-strace` and `SOURCE.md`. `<build12>` is the first twelve digits of the lab build identity |
| `<project>/build.json`, `<project>/index.html`, `<project>/SHA256SUMS` | The descriptor, a page generated from it, and the checksums of every other file under the project, in `sha256sum`'s format |

`ze/index.html` names the version, build date and commit. Both the site
index and the Ze page group the downloads by the machine Ze will run on,
"Linux x86-64 (amd64)" or "Linux 64-bit ARM (arm64)". Each card links to
the archive and the Debian package with a size and SHA-256 for each.
When a lab-only update carries forward an older Ze build, the cards show
packages only if its `build.json` lists them.

The Ze page gives commands to fetch and check each download against
`SHA256SUMS` before installing it. Debian and Ubuntu users can install the
local package with `sudo apt install ./ze-linux-amd64.deb` or
`sudo apt install ./ze-linux-arm64.deb`. The full list of files identifies
the archive and configs reserved for the router lab.

Every page `nightly.py` writes wears the Ze website's design. It links the
website's own stylesheet, fonts, logo and Zeledon mascot at
`https://ze-software.net/`, copies none of them into the nightly site, and
adds an inline style for its own layout drawn only from the website's
tokens. A page opens dark unless the reader chose light with its theme
toggle, saved under the website's `ze-theme` key; without script it stays
dark, every link works, and only the toggle is hidden.
`TestNightlyPagesWearTheWebsite` and the layout tests compare each address,
the theme bootstrap and the toggle's icons with the website's Go
declarations, and each class a page uses with the website's stylesheets.

Every `build.json` carries `project`, `version`, `commit`, `build-date` and
`files`, each file with its `name` relative to the project, `bytes` and
`sha256`. In `ze/build.json`, `version` is the nightly version, `nightly-YY.WW.DR`. It also
carries `ze-binary-bytes`, the unpacked size of the stripped `ze` in the lab
archive,
`lab-config-bytes`, the size of both lab configs, and
`preview-manifest-note`, which says that the preview manifest's
`"published": false` is the preview producer's own flag and that neither
the bundle nor these files are a signed release. `vpp-version` is the VPP the
archives and packages carry, and `vpp-sources` gives the `name`, `component` and
`license` of each source archive. In `router-lab/build.json`,
`version` is the lab build identity, and the file also carries
`build-directory`, `toolchain` (the `llvm`, `zig`, `binaryen` and `node`
versions), `image` (`path`, `sha256`, `image-bytes`, `kernel-bytes`,
`filesystem-bytes`, `base-archive-bytes`) and `sdk` (`bytes`, the sum of the
directory's `.mjs` files, `entry` and the other `modules`).

Publish Ze from a preview bundle the checker accepted, then the lab build,
then the root index. The nightly workflow writes a new site directory on
each run. A review of a build that has not reached main writes it into
`../gh-pages/tmp/nightly`, which the review server serves ("How a lab build
reaches the homepage", above).

```sh
./le build preview run output /absolute/path/to/new-preview
./le build preview check path /absolute/path/to/new-preview
eval "$(sudo bash third_party/unkernel/install-toolchain.sh)"
python3 third_party/unkernel/nightly.py publish-ze /absolute/path/to/new-preview ../gh-pages/tmp/nightly
python3 third_party/unkernel/nightly.py publish-router-lab tmp/browser-router-lab ../gh-pages/tmp/nightly
python3 third_party/unkernel/nightly.py index ../gh-pages/tmp/nightly
```

`publish-ze` checks the bundle's archives and packages against both
`manifest.json` and `SHA256SUMS`. It refuses a mismatch or a package for
only one architecture. It refuses a bundle whose manifest records no VPP, and
one whose source archives are not exactly those of the bundle's VPP pin,
`vpp-bundle.json`. A bundle without Debian packages is still published.
It derives the lab configs from `examples/quickstart/r1.conf` and
`r2.conf` at the bundle's
commit, which it reads with `git show`, so that commit must be in this
checkout. A bundle prepared from uncommitted changes takes the working
tree's configs instead, while the checkout is at the bundle's commit or
while each working-tree config is byte for byte the commit's own, since
other sessions move HEAD in a shared checkout. Otherwise it refuses and
names the config that differs.

`publish-ze` writes the lab archive from the bundle's `lab-binary`, the arm64
binary without VPP, which the manifest lists with its SHA-256, after the preview checker accepted the
bundle; the bundle and its archives are not touched. It finds `llvm-strip`
in the `--bindir` of the `llvm-config` that `LLVM_CONFIG` names, or of the
`llvm-config` on `PATH` when `LLVM_CONFIG` is unset, and refuses, naming
`LLVM_CONFIG` and `install-toolchain.sh`, when there is none. The nightly
workflow strips with the LLVM 22.1.8 `install-toolchain.sh` installs; any
LLVM's `llvm-strip` writes the same file (Facts, the strip comparison row),
so Ubuntu's `llvm` package serves the tests. It then checks the copy against
the checked binary with Python's `struct` and refuses, naming the condition,
a copy that still holds `.symtab` or a `.debug_*` section, that is not
smaller, whose program header table differs, that changes a loaded byte
other than the ELF header's `e_shoff`, `e_shnum` and `e_shstrndx`, or that
changes or drops a section carrying the alloc flag that has bytes in the file
(`.bss` and `.noptrbss` are `SHT_NOBITS` and have none). It refuses an arm64
archive whose `ze` is not the arm64 binary the manifest lists for installation, or that holds anything other than the
launcher and the version's files. A refusal writes no `ze/` directory.

`publish-router-lab` reads the lab build's `dist/`: the SDK, the image and
its record `unkernel-base.json`, whose `labIdentity` names the build
directory. It refuses a record that does not match the image or carries any
key beyond `labIdentity`, `sha256`, `imageBytes`, `kernelBytes`,
`filesystemBytes` and `baseArchiveBytes`, as the record of an image with Ze
does. It also refuses an empty image or one over 100 MiB, a build without
any of the seven licence and notice files, a worker starter that still
names its worker file through `new URL("./...-entry`, and a site that
already holds a lab build directory. It publishes nothing else from
`dist/`. It records the commit of this checkout, the image's modification
time as the build date, and the versions of the toolchain it finds through
`LLVM_CONFIG`, `ZIG`, `WASM_OPT` and `node`, so run it where the lab was
built.

`carry-forward` copies a project of the live site unchanged into a new site
directory. It reads the project's `SHA256SUMS`, downloads every file it
lists and the list itself, and refuses any file whose SHA-256 differs.
If a download times out, the connection breaks, or the server answers
HTTP 429, 502, 503 or 504, the command retries that request up to three
times, waiting 1, 2 and 4 seconds. Each retry starts at the first byte.
Other HTTP errors and checksum mismatches stop the copy immediately.
<!-- source: third_party/unkernel/nightly.py -- fetch, carry_forward, CARRY_RETRY_STATUS, CARRY_RETRY_SECONDS -->
<!-- source: internal/le/site/nightly_carry_test.go -- TestNightlyCarryForwardHTTPRetries, TestNightlyCarryForwardInterruptedResponse, TestNightlyCarryForwardRefusesADigestMismatch -->

The nightly workflow runs it for each project it does not rebuild, because a
Pages deployment replaces the whole site. A review of a lab change that
leaves Ze as it is runs it in place of `publish-ze`, to fill
`../gh-pages/tmp/nightly/ze/` with the live Ze. The base address defaults
to `https://nightly.ze-software.net/` and may be given as a third argument.

```sh
python3 third_party/unkernel/nightly.py carry-forward ze ../gh-pages/tmp/nightly
```

`next-index` prints the digit `R` the next nightly takes, which the nightly
workflow passes to the preview producer as `index`. The nightlies and the
releases of a UTC day share its digits, and each new build takes one more
than the highest digit the day already used, so the names of one day follow
time: the day's first nightly is `0`, and a release is never `0`
(`docs/contributing/releasing.md`, "Release Tagging Rules"). The site holds
only its latest build, so the command reads the live `ze/build.json`, saved
to a file, and the release tags of a Ze checkout. The live `version` counts
only when it names the current UTC day, and only tags named exactly
`YY.WW.D1` to `YY.WW.D9` for that day count. A missing file means the site
holds no Ze build: the workflow removes the saved file when the site answers
404. The command refuses a file whose `version` is not a nightly name
(`nightly-YY.WW.DR`, optionally followed by `-dirty`), and a day whose builds
already used `9`: no digit is left, and the next UTC day starts at `0`. A
third argument, a date written
`YYYY-MM-DD`, counts that UTC day in place of today.

```sh
curl -s -o tmp/live-ze.json https://nightly.ze-software.net/ze/build.json
python3 third_party/unkernel/nightly.py next-index tmp/live-ze.json .
```

`TestNightlyNextIndex` and `TestNightlyNextIndexRefuses` run it on a fixed
date against a temporary checkout's tags.
<!-- source: third_party/unkernel/nightly.py -- next_index, live_nightly_version, build_day, NIGHTLY_VERSION -->
<!-- source: internal/le/site/nightly_index_test.go -- TestNightlyNextIndex, TestNightlyNextIndexRefuses -->

`TestNightlySiteLayout`, `TestNightlyZeRefusesWithoutStrip`,
`TestNightlyZeRefusesAnAlteredStrip`, `TestNightlyRouterLabLayout`,
`TestNightlyRouterLabRefusesMismatch`, `TestNightlyRouterLabImageSizeBoundary`,
`TestNightlyCarryForwardCopiesTheLiveProject`, `TestNightlySiteIndex` and
`TestNightlyPagesWearTheWebsite` run these commands on fixtures. The Ze tests build a small arm64 Go program for
the bundle's `lab-binary` and strip it with the real `llvm-strip`, found as
`publish-ze` finds it, so they fail rather than skip on a host without LLVM;
the `verify` workflow installs Ubuntu's `llvm` package for them.
<!-- source: third_party/unkernel/nightly.py -- publish_ze, publish_router_lab, carry_forward, site_index -->
<!-- source: third_party/unkernel/nightly.py -- find_llvm_strip, strip_lab_binary, check_lab_strip, write_lab_archive -->
<!-- source: internal/le/site/nightly_publish_test.go -- TestNightlySiteLayout, TestNightlyZeRefusesWithoutStrip, TestNightlyZeRefusesAnAlteredStrip, TestNightlyRouterLabLayout, TestNightlyRouterLabRefusesMismatch -->
<!-- source: third_party/unkernel/nightly.py -- page, page_hero, megabytes, commit_link, day_version, project_display_version, ze_download_cards, ze_index, ZE_PLATFORMS -->
<!-- source: internal/le/site/nightly_pages_test.go -- TestNightlyPagesWearTheWebsite, nightlyCheckWebsiteDesign -->
<!-- source: third_party/unkernel/nightly.py -- read_bundle, read_vpp_sources -->
<!-- source: internal/le/site/nightly_vpp_test.go -- TestNightlyOffersTheSourceOfItsVPP, TestNightlyZeRefusesABundleWithoutItsVPPFiles -->

## Test the lab end to end

The browser tests that boot a real lab build carry the build tag
`routerlab`: each boots Linux in Chrome for several minutes, and they read
two inputs a unit run lacks. `ZE_ROUTER_LAB_BUILD` names a lab build
directory and `ZE_ROUTER_LAB_PREVIEW` a preview bundle; a relative path is
read from the repository root. Each test assembles a nightly site from both
with `nightly.py`, serves it from a second origin that answers as Pages
does, points the homepage at it and presses **Start lab**. A run with the
tag and without an input fails and names the command that makes it.
`publish-ze` strips the lab's Ze, so the host needs an LLVM (`llvm-config`
on `PATH`, or `LLVM_CONFIG`).

```sh
./le build preview run output /absolute/path/to/new-preview
tags="ze_core $(awk '$1 ~ /^ze_/ {print $1}' feature-gates.txt | sort -u | tr '\n' ' ')"
./le job run label router-lab-e2e command env CGO_ENABLED=0 \
    ZE_ROUTER_LAB_BUILD=tmp/browser-router-lab ZE_ROUTER_LAB_PREVIEW=/absolute/path/to/new-preview \
    go test -tags "$tags routerlab" -count=1 -timeout 120m \
    -run '^TestRouterLab(LauncherDownloadsNightly|LauncherRefusesBadChecksum|DownloadsACompressedArchive|RefusesUnmappedNames|PauseResumeWithNetwork|LauncherReportsUnreachableNightly)$' \
    ./internal/le/site/browsertest/
```

`publish-ze` takes the lab configs of the bundle's commit, so a bundle made
from uncommitted changes needs the checkout still at that commit.
<!-- source: internal/le/site/browsertest/router_lab_launcher_test.go -- TestRouterLabLauncherDownloadsNightly, TestRouterLabLauncherRefusesBadChecksum, TestRouterLabDownloadsACompressedArchive, TestRouterLabRefusesUnmappedNames, TestRouterLabPauseResumeWithNetwork, TestRouterLabLauncherReportsUnreachableNightly -->
<!-- source: internal/le/site/browsertest/router_lab_boot_test.go -- labInput, assembleNightlySite, labSite, newLabRun -->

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

## Facts

What the emulator's browser SDK in `upstream/js/` and the guest's BusyBox do,
and what the web standards they run under require, as read. The guest network
and the workers decide where the lab's files may be served from, and how a
file reaches the guest. The last row records what the toolchain installer
installed when it was run.

| Fact | Source | Status | Date |
|------|--------|--------|------|
| With a `wisp` backend spec, `buildNet` always builds the wisp backend from the spec's server list and, when the spec has routes, passes it to `fetchRoutes` as the inner backend; no field of the spec leaves the inner backend out, whatever the server list holds. | third_party/unkernel/upstream/js/core/devices.ts buildNet | verified: read on 2026-12-16 at unkernel 3ef745b6d1bbe3c0af1f96cb0ed5591bf7ea2d56: `buildNet` calls the registry's `wisp` maker (`wispBackend(spec.servers, ...)`) unconditionally, then `fetchRoutes(inner, routes, ...)` when `routes` has a key | 2026-12-16 |
| `connectWs` with zero server URLs opens no WebSocket: its `pending` count starts at 0, so only the `HANDSHAKE_TIMEOUT_MS` (10000 ms) timer fails the first connection, and every call within `RETRY_MS` (5000 ms) after that failure is refused at once with "wisp server unavailable". | third_party/unkernel/upstream/js/core/net-wisp.ts connectWs | verified: read on 2026-12-16: `pending = urls.length`, the `for (const u of urls)` loop is the only place a socket is opened, `setTimeout(fail, HANDSHAKE_TIMEOUT_MS)` is the only other path to `fail`, and the function returns a rejection while `performance.now() - failedAt < RETRY_MS` | 2026-12-16 |
| A string route of `fetchRoutes` forwards only the guest's Range, If-Range, If-Modified-Since and If-None-Match request headers to `fetch()`. | third_party/unkernel/upstream/js/core/net-fetch.ts fetchRoutes | verified: read on 2026-12-16: `fetchFor` keeps only the headers in `FORWARD_HEADERS` (`range`, `if-range`, `if-modified-since`, `if-none-match`) for a string route | 2026-12-16 |
| `fetchRoutes` resolves its routed host names to 198.51.100.1 upward, in route order, from the module constant `ROUTE_BASE` (198.51.100.0/24, at most `MAX_ROUTES`, 254, routes); no option or spec field changes the range. | third_party/unkernel/upstream/js/core/net-fetch.ts fetchRoutes | verified: read on 2026-12-16: `ROUTE_BASE` and `MAX_ROUTES` are `const` declarations of the module, each route takes `ROUTE_BASE + byName.size + 1`, and `FetchRoutesOptions` holds only `log` | 2026-12-16 |
| `fetchRoutes` with no inner backend answers a lookup of a name it does not route with ENOTFOUND, and a connection to an address it does not route with "connection refused", without waiting on any timer. | third_party/unkernel/upstream/js/core/net-fetch.ts fetchRoutes | verified: read on 2026-12-16: `lookup` returns `Promise.reject({ code: "ENOTFOUND" })` and `connect` returns `refused(ev, "connection refused")` when `inner` is undefined | 2026-12-16 |
| `fetchRoutes` answers every guest request with an `HTTP/1.1` status line, whatever HTTP version the request named. For an answer with a body, it sends a `Content-Length` equal to the `content-length` header the browser's `Response` shows when that `Response` shows no `content-encoding`, and otherwise `Transfer-Encoding: chunked`, one chunk per read of the body and a zero-size chunk at its end. The body it writes is the one `fetch()` delivers, unchanged. | third_party/unkernel/upstream/js/core/net-fetch.ts fetchRoutes | verified: read on 2026-12-16 at unkernel 3ef745b6d1bbe3c0af1f96cb0ed5591bf7ea2d56: in `serve`'s `answer`, `len` and `coding` are `res.headers.get("content-length")` and `res.headers.get("content-encoding")`, `chunked` is `!noBody && (len === null \|\| coding !== null)`, the head starts with `HTTP/1.1`, `Content-Length: ${len}` is written when `len !== null && coding === null` and the status is neither 204 nor 304, and `Transfer-Encoding: chunked` otherwise when `chunked`; the body loop emits each `reader.read()` value as it is, or as its hexadecimal size, CRLF, the bytes and CRLF, then `0\r\n\r\n`; `parseHead` reads the request's version only to decide whether to close the connection | 2026-12-16 |
| BusyBox 1.37.0's `wget` sends its request as `HTTP/1.1` with `Connection: close`. It reads an answer framed by `Transfer-Encoding: chunked`: each hexadecimal chunk size, that many bytes, then the next size, until a zero-size chunk, and it exits with "error getting response" when the connection ends before that chunk; it refuses any other transfer coding. With a `Content-Length` and no chunked framing it writes exactly that many bytes and stops, and exits with "connection closed prematurely" only when the connection ends sooner. No configuration option leaves the chunked reading out. | https://busybox.net/downloads/busybox-1.37.0.tar.bz2 1.37.0 networking/wget.c | verified: read on 2026-12-16 in `networking/wget.c` extracted from `third_party/unkernel/busybox-1.37.0.tar.bz2`: `download_one_url` sends `"%s /%s HTTP/1.1\r\n"` and `"Connection: close\r\n"`, sets `G.chunked` for a `transfer-encoding` header whose value is `chunked` and dies with "transfer encoding '%s' is not supported" on any other, and sets `G.got_clen` from `content-length`; `retrieve_file_data` reads each chunk size with `STRTOOFF(G.wget_buf, NULL, 16)` through `fgets_trim_sanitize`, which dies with "error getting response" at end of file, reads `G.content_len` bytes of each chunk or of a `Content-Length` body, stops at a size of 0, and dies with "connection closed prematurely" when `G.content_len` is not 0 after the loop; the only preprocessor guards in those two functions are `ENABLE_FEATURE_WGET_STATUSBAR`, `ENABLE_FEATURE_WGET_TIMEOUT`, `ENABLE_FEATURE_WGET_AUTHENTICATION`, `ENABLE_FEATURE_WGET_LONG_OPTIONS`, `ENABLE_FEATURE_WGET_FTP` and the TLS options (`ENABLE_FEATURE_WGET_OPENSSL`, `ENABLE_FEATURE_WGET_HTTPS`, `SSL_SUPPORTED`), none around the request line or the chunked code | 2026-12-16 |
| `spawnWebWorker` starts the kernel worker with `new Worker(new URL("./web-worker-entry.ts", import.meta.url), { type: "module", name: "unkernel" })`, and `spawnWebCpu` starts each CPU worker the same way from `./web-cpu-entry.ts`: each worker's script is a file beside the module that starts it. | third_party/unkernel/upstream/js/web/worker.ts spawnWebWorker, third_party/unkernel/upstream/js/web/cpu.ts spawnWebCpu | verified: read on 2026-12-16 | 2026-12-16 |
| The SDK fetches the kernel with `fetch(url, { cache: "no-cache", signal })` in `fetchOk`, which `loadKernelModule` calls for a kernel URL; it passes no `mode` and no `credentials` option. | third_party/unkernel/upstream/js/core/load.ts fetchOk, third_party/unkernel/upstream/js/core/load.ts loadKernelModule | verified: read on 2026-12-16 | 2026-12-16 |
| A dedicated Worker's top-level script is fetched with request mode "same-origin", and Fetch answers a same-origin-mode request for a URL of another origin with a network error; the worker's script is then null, "run a worker" fires `error` at the Worker, and the worker never runs. Modules that a module worker's script imports are fetched in "cors" mode. | https://html.spec.whatwg.org/multipage/workers.html 2026-12-16 new-Worker-constructor-and-run-a-worker, https://html.spec.whatwg.org/multipage/webappapis.html 2026-12-16 fetch-a-classic-worker-script-and-fetch-a-single-module-script, https://fetch.spec.whatwg.org/ 2026-12-16 main-fetch | verified: read in the HTML Living Standard and the Fetch Living Standard as served on 2026-12-16. HTML 10.2.6.3, the `new Worker(scriptURL, options)` constructor steps: "Any same-origin URL (including blob: URLs) can be used", then "run a worker". HTML 10.2.4, "run a worker": a classic type runs "fetch a classic worker script", a module type "fetch a module worker script graph"; when the script is null, a task fires an event named `error` at worker. HTML 8.1.4.2, Fetching scripts: "fetch a classic worker script" makes a request whose "mode is "same-origin""; "fetch a single module script" makes a request whose "mode is "cors"", then "If destination is "worker", "sharedworker", or "serviceworker", and isTopLevel is true, then set request's mode to "same-origin"". Fetch 4.1, Main fetch: after the branch for a URL same origin with the request's origin, "request's mode is "same-origin"": "Return a network error" | 2026-12-16 |
| `inlineWorkerUrl`, `inlineCpuUrl` and `inlineWasiUrl` each take a worker's code as a string and return the URL of a Blob of that code with type `text/javascript`. `spawnWebWorker`, `spawnWebCpu` and `spawnWebWasi` each hold one `new URL("./<entry>.ts", import.meta.url)` expression, which upstream's package build replaces with the matching function applied to the bundled entry's code. Ze's `build-browser.mjs` replaces the same expression, after rewriting `.ts` to `.mjs`, with the same function applied to a one-line module that imports the entry module's URL as `import.meta.resolve` gives it. | third_party/unkernel/upstream/js/web/worker.ts inlineWorkerUrl, third_party/unkernel/upstream/js/web/cpu.ts inlineCpuUrl, third_party/unkernel/upstream/js/web/wasi.ts inlineWasiUrl, third_party/unkernel/upstream/build.config.ts WORKERS, third_party/unkernel/build-browser.mjs startFromStub | verified: read on 2026-12-16 at unkernel 3ef745b6d1bbe3c0af1f96cb0ed5591bf7ea2d56: each `inline...Url(code)` is `URL.createObjectURL(new Blob([code], { type: "text/javascript" }))` wrapped in a `URL`; the `WORKERS` table names the `webwasi`, `webcpu` and `web` starters with `wrap` `inlineWasiUrl(...)`, `inlineCpuUrl(...)` and `inlineWorkerUrl(...)`, and `inlinePlugin` replaces the pattern `new URL("./<entry>", import.meta.url)` in each starter; `build-browser.mjs`'s `startFromStub`, written on 2026-12-16, refuses a starter without that pattern exactly once and writes `inline...Url(` + a template string `import ${JSON.stringify(import.meta.resolve("./<entry>.mjs"))};` + `)` in its place | 2026-12-16 |
| Ze's guest kernel has no SMP support: `build-kernel.sh` configures it from `kw_defconfig` with only `IPV6`, `NF_TABLES_IPV6` and `NFT_FIB_IPV6` added, and never merges `kw_smp.config`, the fragment that holds `CONFIG_SMP=y`; the Wasm architecture's `SMP` option has no default. | third_party/unkernel/build-kernel.sh, third_party/unkernel/upstream/kernel/patches/linux/wasm-add-kw_defconfig.patch, third_party/unkernel/upstream/kernel/patches/linux/wasm-add-the-Wasm-WebAssembly-architecture.patch | verified: read on 2026-12-16: `build-kernel.sh` copies `arch/wasm/configs/kw_defconfig` to `ze_defconfig`, enables the three options with `scripts/config` and runs `olddefconfig`; in the defconfig patch `CONFIG_SMP=y` and `CONFIG_NR_CPUS=16` appear only in `arch/wasm/configs/kw_smp.config`, whose header says it is "merged over kw_defconfig (make kw_defconfig kw_smp.config)"; the architecture patch declares `config SMP` as `bool "Symmetric multi-processing (experimental)"` with no `default` line | 2026-12-16 |
| Under COEP `require-corp`, a response to a CORS-mode request needs no `Cross-Origin-Resource-Policy` header. A `fetch()` of a URL string with no `mode` or `credentials` option is a CORS-mode request whose credentials mode is "same-origin", and a response carrying `access-control-allow-origin: *` passes its CORS check. | https://html.spec.whatwg.org/multipage/browsers.html 2026-12-16 cross-origin-embedder-policies, https://fetch.spec.whatwg.org/ 2026-12-16 http-fetch-cors-check-and-request-class | verified: read in the HTML Living Standard and the Fetch Living Standard as served on 2026-12-16. HTML 7.1.4, the "require-corp" value: "When this value is used, fetching cross-origin resources requires the server's explicit permission through the CORS protocol or the Cross-Origin-Resource-Policy header." Fetch 4.4, HTTP fetch: "If request's response tainting is "cors" and a CORS check for request and response returns failure, then return a network error", and the cross-origin resource policy check runs only "If either request's response tainting or response's type is "opaque"". Fetch 4.10, CORS check: "If request's credentials mode is not "include" and origin is `*`, then return success." Fetch 5.4, the Request class: `mode` "If input is a string, it defaults to "cors"", `credentials` "If input is a string, it defaults to "same-origin"" | 2026-12-16 |
| In the SDK's browser entry `web.ts` and the modules it reaches, the only URLs named relative to `import.meta.url` are the default kernel (`unkernel.wasm`), the GL renderer (`virgl.mjs`, `virgl.wasm`), the Vulkan shader translator (`kwvk-naga.wasm`) and the three worker starts; a relative kernel, initrd or distro URL is resolved against the page's `location.href`, the Vulkan translator's URL against `location.href` before `import.meta.url`, and the kernel and CPU worker entry modules state that they find nothing through `import.meta.url`. | third_party/unkernel/upstream/js/web.ts bundledKernelUrl, third_party/unkernel/upstream/js/web/platform.ts webPlatform, third_party/unkernel/upstream/js/core/worker-host.ts toWorkerSource, third_party/unkernel/upstream/js/web/disk.ts openDistroDisk, third_party/unkernel/upstream/js/core/vk-shader.ts wasmBytes, third_party/unkernel/upstream/js/web/web-worker-entry.ts, third_party/unkernel/upstream/js/web/web-cpu-entry.ts | verified: read on 2026-12-16 at unkernel 3ef745b6d1bbe3c0af1f96cb0ed5591bf7ea2d56: `grep -rn 'import\.meta\.url\|location\.href'` over `upstream/js/` outside `node/`, `node.ts` and `cli.ts` finds `bundledKernelUrl`, `bundledGlUrl`, `bundledGlWasmUrl` and `bundledVkShaderUrl` in `web.ts`, the `new Worker(new URL(..., import.meta.url))` of `web/worker.ts`, `web/cpu.ts` and `web/wasi.ts`, `absoluteUrl` and `distroSpec` against `location.href` in `web/platform.ts`, the same in `toWorkerSource` and `openDistroDisk`, and `wasmBytes` preferring `location.href`; the entry modules' header comments say "it finds nothing through import.meta.url" | 2026-12-16 |
| The homepage lab image of website commit 0d6585feb0 records a 114,163,872-byte arm64 `ze` binary (`zeBytes`) inside a gzip-compressed initramfs of 39,659,921 bytes (`filesystemBytes`) that also holds the 1,985,388-byte base archive (`baseArchiveBytes`) and 2,646 bytes of lab configs (`configBytes`); the whole image is 49,041,295 bytes and its kernel 9,381,374. | 0d6585feb0, third_party/unkernel/build-image.sh | verified: on 2026-12-16 `git show 0d6585feb0:assets/router-lab/image-sizes.json` read those six fields; `build-image.sh` wrote them from the payload it compressed, until on 2026-12-16 the image stopped carrying Ze and its record lost `zeBytes` and `configBytes` | 2026-12-16 |
| Lab build 9910cce09d37, the image without Ze, at commit 1e8cef4a0b, records a 10,273,052-byte image (`imageBytes`): a 9,381,373-byte kernel (`kernelBytes`) and an 891,679-byte compressed filesystem (`filesystemBytes`) that holds the 2,007,796-byte base archive (`baseArchiveBytes`). The SDK `build-browser.mjs` wrote beside it is 109 `.mjs` files totalling 2,532,852 bytes. | 1e8cef4a0b, third_party/unkernel/build-image.sh, third_party/unkernel/build-browser.mjs | verified: on 2026-12-16 the record `unkernel-base.json` that `build-image.sh` wrote for lab build 9910cce09d37 read those four fields and `labIdentity` `9910cce09d376da08489c43e1fce1e40077762bf1d82f2faa7221b8fb6b8db55`, which `build-image.sh --lab-identity` printed for the working tree that day; `find -name '*.mjs'` over the same build's `dist/` counted 109 files summing to 2,532,852 bytes | 2026-12-16 |
| The arm64 `ze` of the preview bundle `ze-preview-03dd880d5a1d-3f641ae780c0-dirty` is a 166,445,378-byte static ELF executable, packed in a 79,677,077-byte archive. Every section it runs from (`.text`, `.rodata`, `.gopclntab`, `.go.type`, `.go.func`, `.go.buildinfo`, `.go.fipsinfo`, `.go.module`, `.noptrdata`, `.data`, `.bss`, `.noptrbss` and its two notes) carries the alloc flag and lies in one of its three `PT_LOAD` segments, whose file contents end at offset 119,580,736. The 46,842,178 bytes from offset 119,603,200 to the end of the file hold only sections no segment maps: the compressed DWARF `.debug_*` sections (35,397,280 bytes), `.symtab` (2,803,632), `.strtab` (8,640,976) and `.shstrtab` (290). The section header table sits at offset 400, before `.text`, inside the first of the three `PT_LOAD` segments: that segment starts at offset 0 with a file size of 0x2e17124, so it holds the ELF header and the table's 26 entries of 64 bytes, offsets 400 to 2063. | 03dd880d5a, internal/le/build/preview/preview.go prepare | verified: on 2026-12-16 `readelf -S -W` and `readelf -l -W` (GNU Binutils 2.42) over `ze-preview-03dd880d5a1d-3f641ae780c0-dirty-linux-arm64`, which the preview producer built from 03dd880d5a with uncommitted changes, listed those sections with their flags, offsets and sizes and the section-to-segment mapping, and `stat` gave the binary's and the archive's sizes; the same day the main session's Python ELF reader gave the ELF header's `e_shoff` 400, `e_shnum` 26 and `e_shstrndx` 25, and the three `PT_LOAD` offsets and file sizes 0x0 and 0x2e17124, 0x2e20000 and 0x38ace38, 0x66d0000 and 0xb3a840 | 2026-12-16 |
| In the arm64 `ze` of the preview bundle `ze-preview-03dd880d5a1d-3f641ae780c0-dirty`, `.bss` and `.noptrbss` are `SHT_NOBITS` sections with the write and alloc flags (`WA`), of 0x446d8 and 0x224bbe8 bytes, and occupy no byte of the file. Go 1.27.4's `debug/elf` refuses to read such a section: the doc comment of `Section.Data` says "For an [SHT_NOBITS] section, Data always returns a non-nil error", and `Section.Open` reads one through `nobitsSectionReader`, whose `ReadAt` fails with "unexpected read from SHT_NOBITS section". | 03dd880d5a, internal/le/build/preview/preview.go prepare, https://go.googlesource.com/go go1.27.4 src/debug/elf/file.go | verified: on 2026-12-16 `readelf -S -W` (GNU Binutils 2.42) over `ze-preview-03dd880d5a1d-3f641ae780c0-dirty-linux-arm64`, built by the preview producer from 03dd880d5a with uncommitted changes, listed `[13] .bss NOBITS` with size `0446d8` and flags `WA`, and `[14] .noptrbss NOBITS` with size `224bbe8` and flags `WA`. The same day `src/debug/elf/file.go` of the go1.27.4 toolchain (`go.mod` names `go 1.27.4`), read where Ze's patched GOROOT under `cache/stdpatch/` links it unchanged, since neither of Ze's standard-library patches (`internal/le/go/stdpatch/patches/`) touches `debug/elf`, held that comment at line 109, the `SHT_NOBITS` branch of `Open` returning `io.NewSectionReader(&nobitsSectionReader{}, 0, int64(s.Size))` at lines 130-131, and `ReadAt` returning that error at lines 1852-1853 | 2026-12-16 |
| The router lab guest's root filesystem is a tmpfs about half the size of the guest's `MemTotal`. In the browser guest, which the page starts with 384 MiB (`routerLabMemoryMiB`) from the lab image, `/proc/mounts` shows `rootfs / rootfs rw,size=187492k`, and the SDK's Node CLI booting the same lab image with `--mem 384` shows the same `size=187492k`. Under the SDK's Node CLI with the build directory's default kernel (upstream's bundled kernel and base initramfs, without the launcher), `--mem 384` gives a rootfs of `size=187616k` with a `MemTotal` of 375880 kB, and `--mem 512` gives `size=252256k` with 505160 kB. | internal/le/site/home.go routerLabMemoryMiB, 1e8cef4a0b | verified: on 2026-12-16 the main session read `/proc/mounts` in the guest of the browser end-to-end tests (`internal/le/site/browsertest/router_lab_launcher_test.go`), and `/proc/mounts` and `/proc/meminfo` in guests booted by the SDK's Node CLI with `--mem 384` and `--mem 512`, on the image of lab build 9910cce09d37 at commit 1e8cef4a0b | 2026-12-16 |
| With the preview's unstripped arm64 archive (79,677,077 bytes, holding a 166,445,378-byte `ze`), `TestRouterLabLauncherDownloadsNightly`, `TestRouterLabDownloadsACompressedArchive`, `TestRouterLabRefusesUnmappedNames` and `TestRouterLabPauseResumeWithNetwork` each download and verify every file in the 384 MiB guest, then fail at the unpack with `tar: write error: No space left on device`. | internal/le/site/browsertest/router_lab_launcher_test.go, third_party/unkernel/ze-lab.sh install_ze, 1e8cef4a0b | verified: on 2026-12-16 the main session ran the four tests against the image of lab build 9910cce09d37 at commit 1e8cef4a0b and read the startup logs they print | 2026-12-16 |
| `llvm-strip-22 --strip-all` (LLVM 22.1.8) of the arm64 `ze` of the preview bundle `ze-preview-03dd880d5a1d-3f641ae780c0-dirty` writes a 119,581,920-byte binary, which `tar -czf` packs into a 40,899,653-byte archive. Run in the router lab guest, the stripped binary prints `ze preview-03dd880d5a1d-3f641ae780c0-dirty (built 2026-12-16T20:34:02Z)` for `ze version` and exits 0. | third_party/unkernel/install-toolchain.sh, 03dd880d5a | verified: on 2026-12-16 the main session ran `llvm-strip-22` and `tar` in the `ze-lab-toolchain:local` container image, which holds LLVM 22.1.8, the version the lab build pins, and ran the stripped binary, mounted read-only, in a guest booted by the SDK's Node CLI with `--mem 384` | 2026-12-16 |
| `llvm-strip --strip-all` of that arm64 `ze` keeps its program header table and every byte of its second and third `PT_LOAD` segments as they were. In the first segment, which starts at offset 0, exactly 6 bytes differ, all within offsets 40 to 62: the ELF header's `e_shoff`, `e_shnum` and `e_shstrndx`, which now name a section header table of 16 entries at offset 119,580,896, after the last loaded byte, with `.shstrtab` at index 15 (26 entries at offset 400, index 25, before). The old table's bytes at offsets 400 to 2063 stay in the file unchanged, not zeroed. Every section carrying the alloc flag lies in a loaded segment and outside the ELF header (the preview ELF row), so each keeps its bytes. LLVM 18.1.3's `llvm-strip` (Ubuntu's `llvm` package) writes a file byte-identical to LLVM 22.1.8's `llvm-strip-22`. | 03dd880d5a, internal/le/build/preview/preview.go prepare | verified: on 2026-12-16 the main session read the ELF header, the program header table and each `PT_LOAD` range of `ze-preview-03dd880d5a1d-3f641ae780c0-dirty-linux-arm64` and of its `llvm-strip-22 --strip-all` copy with a Python ELF reader and compared them byte by byte: the stripped copy's `e_shoff` 119580896, `e_shnum` 16, `e_shstrndx` 15, its program header table identical, its second and third `PT_LOAD` ranges identical, 6 differing bytes in the first, all at offsets 40 to 62; `cmp` of the copy written by `/usr/bin/llvm-strip` (LLVM 18.1.3, Ubuntu's `llvm` package) with the `llvm-strip-22` copy found no differing byte, both 119,581,920 bytes | 2026-12-16 |
| Ubuntu 24.04's `llvm` package (version `1:18.0-59~exp2`, from the `noble/universe` component, which also serves `fish`) depends on `llvm-18` and installs `/usr/bin/llvm-config` and `/usr/bin/llvm-strip`, links into `/usr/lib/llvm-18/bin/`. That `llvm-config` prints `18.1.3` for `--version` and `/usr/lib/llvm-18/bin` for `--bindir`, and that `llvm-strip` reports "Ubuntu LLVM version 18.1.3". | https://packages.ubuntu.com/noble/llvm 1:18.0-59~exp2 usr/bin/llvm-strip | verified: on 2026-12-16 on the development host (Ubuntu 24.04.5, Noble Numbat), where the package was installed at 22:04 UTC that day: `dpkg -s llvm` showed `Status: install ok installed` and `Version: 1:18.0-59~exp2`, `apt-cache show llvm` its `Depends` on `llvm-18 (>= 18~)`, `dpkg -L llvm` listed `/usr/bin/llvm-config` and `/usr/bin/llvm-strip`, `ls -l` showed them linked to `../lib/llvm-18/bin/`, which `dpkg -S` assigns to `llvm-18`, and `apt-cache policy` named `noble/universe` for `llvm` and for `fish`; `/usr/bin/llvm-config --version --bindir` and `/usr/bin/llvm-strip --version` printed the values above | 2026-12-16 |
| In a guest booted from the lab image by the SDK's Node CLI with `--mem 384`, whose root tmpfs is `size=187492k` as in the browser guest, `du -xsk /` reports 2,064 KiB used after boot; 42,008 KiB once the 40,899,653-byte stripped Ze archive is copied into `/var/cache`; 158,788 KiB, the peak, once `tar -xzf` has written its `ze` beside the archive; and 118,844 KiB once the archive is removed. The peak leaves 187,492 - 158,788 = 28,704 KiB free, before the 765-byte lab configs archive and the logs. | 1e8cef4a0b, third_party/unkernel/ze-lab.sh install_ze, internal/le/site/browsertest/router_lab_launcher_test.go TestRouterLabLauncherDownloadsNightly | verified: on 2026-12-16 the startup log of `TestRouterLabLauncherDownloadsNightly` at commit 1e8cef4a0b printed `Downloaded ze-lab-configs.tar.gz ... 0.00 MB (765 bytes)`; the same day the main session booted the image of lab build 9910cce09d37 at commit 1e8cef4a0b under the SDK's Node CLI with `--mem 384`, read `size=187492k` for the root in `/proc/mounts`, copied the stripped archive of the strip row into `/var/cache`, unpacked `ze` beside it with `tar -xzf`, removed the archive, and ran `du -xsk /` after boot and after each step | 2026-12-16 |
| `examples/quickstart/r1.conf` and `r2.conf`, from which `nightly.py` derives the two lab configs, hold no `fib` block, and the derivation adds none: the only plugin endpoint either names is `bgp-rib`. | examples/quickstart/r1.conf, examples/quickstart/r2.conf, third_party/unkernel/nightly.py derive_lab_config | verified: on 2026-12-16 `grep -n fib` over the two configs and over `build-image.sh`, which then held the derivation, found nothing, and `grep -n endpoint` over the configs found `endpoint bgp-rib` in each; on 2026-12-16 `grep -n 'fib'` and `grep -n 'endpoint'` over `nightly.py`, which now holds it, found nothing | 2026-12-16 |
| Upstream's own package is built by obuild: the `build` script of `upstream/package.json` is `obuild`, a development dependency at `^0.4.45`. | third_party/unkernel/upstream/package.json | verified: read on 2026-12-16 at unkernel 3ef745b6d1bbe3c0af1f96cb0ed5591bf7ea2d56 | 2026-12-16 |
| A module Worker started from a Blob URL that a page or a worker created is same-origin with its creator, keeps its creator's embedder policy, and fetches the modules its script imports in "cors" mode, so it may import a module from another origin that answers CORS. | https://url.spec.whatwg.org/ 2026-12-16 origin, https://html.spec.whatwg.org/multipage/workers.html 2026-12-16 set-up-a-worker-environment-settings-object, https://html.spec.whatwg.org/multipage/browsers.html 2026-12-16 create-a-policy-container-from-a-fetch-response, https://html.spec.whatwg.org/multipage/webappapis.html 2026-12-16 fetch-a-single-module-script | verified: read in the URL, HTML and Fetch Living Standards as served on 2026-12-16. URL 4.7, Origin, scheme "blob": "If url's blob URL entry is non-null, then return url's blob URL entry's environment's origin." HTML 10.2.4, "set up a worker environment settings object": "Let origin be a unique opaque origin if worker global scope's url's scheme is "data"; otherwise outside settings's origin." HTML 7.1, "create a policy container from a fetch response": "If response's URL's scheme is "blob", then return a clone of response's URL's blob URL entry's environment's policy container." HTML 8.1.4.2: "fetch a single module script" makes a request whose "mode is "cors"" and sets it to "same-origin" only "If destination is "worker", "sharedworker", or "serviceworker", and isTopLevel is true"; isTopLevel is "false for the fetches resulting from import statements encountered throughout the graph or from import() expressions". The Worker constructor row above quotes "Any same-origin URL (including blob: URLs) can be used" | 2026-12-16 |
| BusyBox 1.37.0 compiled by Zig 0.16.0's Clang for aarch64 with the default `BB_GLOBAL_CONST` (`const`) loads `ptr_to_globals` before `SET_PTR_TO_GLOBALS` stores the newly allocated globals, then writes through the old NULL value: `awk` and `wget` die with SIGSEGV before doing anything. With `CONFIG_EXTRA_CFLAGS="-DBB_GLOBAL_CONST="`, the remedy `include/libbb.h` names for toolchains this optimisation breaks, both run. | https://busybox.net/downloads/busybox-1.37.0.tar.bz2 1.37.0 include/libbb.h, third_party/unkernel/build-guest.sh | verified: on 2026-12-16 the guest kernel logged `awk[110]: segfault at 4 pc 101ceac` and `wget[107]: segfault at 44`; the disassembly at that pc loads the pointer (`ldr x26, [x8]`) before storing the `xzalloc` result to it (`str x10, [x9]`) and then stores through x26; the same BusyBox rebuilt with the empty `BB_GLOBAL_CONST` printed `2` for `awk 'BEGIN{print 1+1}'` and `wget` reported "Connection refused" in the same guest | 2026-12-16 |
| In the `ze-lab-toolchain` image built by `install-toolchain.sh`, `llvm-config-22 --bindir` prints `/usr/lib/llvm-22/bin`, and `/usr/lib/llvm-22/bin/llvm-strip` is a symbolic link to `llvm-objcopy` that reports "Ubuntu LLVM version 22.1.8" for `--version`. | third_party/unkernel/install-toolchain.sh | verified: by the main session on 2026-12-16 in the `ze-lab-toolchain:local` image, with `llvm-config-22 --bindir`, `ls -l` and `llvm-strip --version` | 2026-12-16 |
| In a fresh `ubuntu:24.04` container, `install-toolchain.sh` installed LLVM 22.1.8 (apt version `1:22.1.8~++20260714014902+ca7933e47d3a-1~exp1~20260714135019.80` from apt.llvm.org), Zig 0.16.0, Binaryen 133 and Node.js 24.24.0. | third_party/unkernel/install-toolchain.sh | verified: run by the main session on 2026-12-16 in a fresh `ubuntu:24.04` container; the script printed those versions | 2026-12-16 |
