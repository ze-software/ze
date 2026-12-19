# Preparing a Ze preview

A preview lets a reviewer evaluate a particular source tree before a signed
release exists. It carries a version, commit, dirty flag, selected input
hashes and checksums. The version is `nightly-YY.WW.DR`, the release name of
the build's UTC day ([Release Tagging Rules](releasing.md#release-tagging-rules))
with `R`, the build's digit within that day, followed by
`-dirty` when the checkout had uncommitted changes: the first build of Thursday
17 December 2026 is `nightly-26.51.40`, and that of Friday 1 January 2027,
which lies in ISO week 53 of 2026, is `nightly-26.53.50`. The commit is not
part of the version: the linker stamps it into the binary beside the version
and build date, so `ze version --extended` names it on its `commit:` line,
and the manifest's source identity records it with the input digest.
The build date is the UTC time when preparation starts. For example, the
first build on 19 December 2026 is `nightly-26.51.60` even if the commit
was made on 18 December. Both binaries and the manifest keep that start
time if the build crosses midnight. A concurrent commit or generated output
does not change the captured commit or dirty flag when the selected input
bytes, population, tags and toolchain remain identical through native
compilation and archive creation. Preparing a preview does not publish a
release or make a download available on the website.
<!-- source: internal/le/build/preview/preview.go -- Manifest and prepare -->

From the main checkout, choose a new output directory:

```console
./le --name preview build preview run output /absolute/path/to/new-preview images
./le --name preview build preview check path /absolute/path/to/new-preview
```

The optional `index <0-9>` keyword sets the digit `R`, 0 when it is absent:
`index 1` names `nightly-26.51.41` on 17 December 2026. A value outside 0-9
is refused. The producer does not choose the digit itself; the caller passes
it. The nightly workflow passes the next digit of the day: one more than the
highest digit the live nightly of that day and the day's release tags used,
or 0 when the day has no build yet, as `python3
third_party/unkernel/nightly.py next-index` prints it
([Release Tagging Rules](releasing.md#release-tagging-rules)).
<!-- source: internal/le/build/preview/preview.go -- previewVersion, versionIndex -->
<!-- source: internal/le/build/preview/actions.go -- releaseIndex -->
<!-- source: third_party/unkernel/nightly.py -- next_index -->

The command builds static Linux amd64 and arm64 daemon binaries with the default
features and Ze's patched Go toolchain. Each archive contains `ze`, its license
and installation instructions. `manifest.json` records the targets, source
identity and artifact hashes; `SHA256SUMS` also covers the manifest. Existing
output directories are refused. The complete source identity is checked after
both native binaries and archives are complete, before image packaging starts.
An input change during that phase refuses the bundle and names the first
differing input when available. Later Go source edits do not change the
completed outputs or their captured identity. The checker also compares the
SHA-256 of each archived `LICENSE` with the single licence entry in the
captured inputs. Restoring the original file between builds cannot hide a
different licence in either archive.
<!-- source: internal/le/build/preview/check.go -- check, checkArchiveWithin -->
<!-- source: internal/le/build/preview/preview.go -- prepare; internal/le/build/compile/daemon.go -- BuildDaemon -->

Both commands print the bundle directory, manifest and checksum paths, preview
identity, source input count and artifact inventory. The complete per-file
source hashes and image version output remain in `manifest.json`.
<!-- source: internal/le/build/preview/result.go -- Result, summarizePreview, runPreview, checkPreview -->

The optional `images` keyword packages the already inspected native binary for
the Docker daemon's architecture in deployment and lab images. Each build
receives only that binary and `deploy/docker/Dockerfile.runtime`; it compiles no Go and
sends no source checkout or other lab's staged artifacts. Both preview images
carry the binary's exact selected tags, including `ze_distro` and its native
installation commands. The source-building `deploy/docker/Dockerfile` and
`deploy/docker/Dockerfile.lab` retain their own tag selection and do not add
`ze_distro`. Their commands and the preview images therefore have different
inventories. The preview manifest records the exact tags, immutable IDs, local
tags and architecture; each final image is exported as a Docker archive.
Before saving an image, the builder checks the complete `ze version --extended`
report against the version, commit, build date, Go toolchain, platform and
CGO setting of the preview. The portable checker compares the recorded
report and build tags with the manifest without running the image.
This proves neither a second image architecture nor a running BGP session.
Each staged runtime recipe is hashed before its Docker build and must match
the captured recipe input. A later restoration of the checkout cannot hide a
change already copied into a staged recipe.
<!-- source: internal/le/build/preview/images.go -- prepareImages, checkImageVersion, exportImage -->
<!-- source: internal/le/interoplab/runtime_image.go -- StageRuntimeImage -->
<!-- source: deploy/docker/Dockerfile.runtime -- deployment and lab -->

The checker binds every Docker archive to one image record. It checks the
exported manifest/index or classic config identity, actual runtime OS and
architecture, blob hashes and sizes, and the ordered uncompressed filesystem
layer hashes. Docker compatibility metadata must agree with the OCI graph;
BuildKit attestations remain metadata for that one runtime platform. Filesystem
layers use raw tar or gzip; unsupported compression is refused explicitly.
These checks bind the export to the image whose version the producer ran; they
do not authenticate an unsigned bundle's sender.
<!-- source: internal/le/build/preview/docker_archive.go -- checkDockerArchive, imageGraph.walk, archiveContent.layer -->

Each regular file in the outer Docker archive must be dense and at most 16 GiB.
The checker refuses sparse outer files and larger declared sizes before hashing
their content. Filesystem layers inside those dense files can contain sparse
entries. JSON metadata is limited to 16 MiB, and uncompressed filesystem layers
are limited to 16 GiB. A layer whose stream runs past that limit is refused
with the size limit, wherever the stream ran out. The bundle's own
`manifest.json` and `SHA256SUMS` are limited to 16 MiB each; the checker reads
at most one byte past that limit and refuses a larger file before parsing it.
<!-- source: internal/le/build/preview/docker_archive.go -- scanImageArchive, archiveContent.json, archiveContent.layerWithin -->
<!-- source: internal/le/build/preview/check.go -- regularFile, bundleMetadataLimit -->

Verify the checksums before extracting or installing a received bundle:

```console
sha256sum --check SHA256SUMS
tar -xzf ze-nightly-<YY.WW.DR>-linux-amd64.tar.gz
./ze version
sudo ./ze install
sudo ze uninstall
```

Use the archive matching the machine's architecture. Installation creates the
native service; review the initial configuration and provision authentication
before exposing management access. See the [installation guide](../guide/ubuntu-build-install.md)
for configuration and service operation. Checksums detect changed files; an
unsigned preview requires a trusted transfer of the bundle and its identity.
<!-- source: internal/le/build/preview/archive.go -- archiveReadme; internal/le/build/preview/check.go -- check -->

Load an exported image, then give its recorded immutable ID a local tag:

```console
docker load --input ze-nightly-<YY.WW.DR>-deployment-linux-amd64.docker.tar
docker tag '<image-id-from-manifest>' ze-local:preview
```

Copy the complete image ID, including its `sha256:` prefix, from the manifest.
Use the deployment image with the [Docker guide](../guide/docker.md), or load and tag
the lab image for [netlab and containerlab](../guide/netlab.md). Mount a configuration
and a persistent state directory using those guides; image archives contain no
per-device credentials or private appliance state.
<!-- source: internal/le/build/preview/images.go -- prepareImages -->

The manual `preview` GitHub workflow runs the same producer and checker and
uploads the bundle as an Actions artifact. Download requires access to that
workflow run; artifacts expire according to its retention setting. The workflow
has a read-only repository token and creates no release or registry publication.
<!-- source: .github/workflows/preview.yml -- workflow_dispatch and permissions -->

## The nightly development build

The owner authorized one publication of a prepared preview: the rolling
development build on `https://nightly.ze-software.net/ze/`. Each night the
workflow of the `ze-software/nightly` repository builds `main` with this
producer, runs the checker, and publishes the checked bundle with
`third_party/unkernel/nightly.py publish-ze`. The archives keep their bytes
and take fixed names, `ze-linux-amd64.tar.gz` and `ze-linux-arm64.tar.gz`.
`manifest.json` is published byte for byte as `preview-manifest.json`. Beside
them is `ze-linux-arm64-lab.tar.gz`, the homepage router lab's Ze, which only
the lab downloads and which is not the download to install: the arm64
archive's members unchanged except `ze`, which is the checked arm64 binary
stripped by LLVM's `llvm-strip --strip-all` of its symbol table (`.symtab`),
that table's string table (`.strtab`) and its debug sections; the
section-name table (`.shstrtab`) stays. The copy is made after the check and outside the bundle,
because the checker reads the version stamp from the symbol table, and
`publish-ze` refuses a copy that changes the program headers, a loaded byte
other than the three ELF header fields locating the section header table, or
a section the program loads. `publish-ze` therefore needs an LLVM, found
through `LLVM_CONFIG` or the `llvm-config` on `PATH`. Beside them too are the
homepage router lab's two configs, `build.json` (the commit,
the version, the build date, each file's size and SHA-256, and the
stripped `ze`'s size),
`SHA256SUMS` and a page generated from `build.json`. A night whose `main`
commit is already published builds nothing.

The site index and `ze/index.html` both present the two Linux builds directly, "Linux x86-64
(amd64)" and "Linux 64-bit ARM (arm64)", each a plain link to its archive with
its size and SHA-256, so a reader on any computer, a Mac included, can fetch
the build of the Linux machine Ze will run on. `ze/index.html` names the build by its version, build date and 10-character short commit link, says that Ze runs on Linux
and that these are its only builds, and for each archive gives the commands
that fetch it with `SHA256SUMS`, check it, unpack it and install it. The
router lab's archive and configs stay out of that choice: the list of every
file names them as the router lab's. The pages wear the Ze website's design,
linking the website's stylesheet, fonts, logo and Zeledon mascot, and open
dark unless the reader chose light with its theme toggle.

It is an unsigned development build, never a release. It creates no GitHub
Release and no tag, a newer build replaces it, and its `nightly-` name
is never a release's name. `preview-manifest.json` still says `"published": false`:
that is the producer's flag on every bundle it prepares, and `build.json`
and the page both say that it marks the bundle as no signed release, as the
published files are not one either. Check a download with
`sha256sum --check --ignore-missing SHA256SUMS` before you unpack it. The
layout and the command are in `third_party/unkernel/README.md`, "Publish the
nightly site".
<!-- source: third_party/unkernel/nightly.py -- publish_ze, PREVIEW_MANIFEST_NOTE, find_llvm_strip, check_lab_strip, write_lab_archive, ze_index, ZE_PLATFORMS -->

Appliance ISO and disk images need separate provisioning. A private image built
with a user's credentials is a private test artifact. Before publishing an
evaluation image, prepare a credential-free provisioning path or fresh
per-device credentials, retain the complete corresponding source and build
instructions, and satisfy the project's release signing and publication gates.
Boot and installation evidence for one architecture does not establish another
architecture's support. Do not include a seeded private ISO or disk image in this
preview bundle.
<!-- source: internal/appliance/cmd_iso.go -- installer ISO; internal/appliance/cmd_passwd.go -- appliance credentials; internal/le/build/preview/preview.go -- preview artifact population -->

The authenticated stable artifact and distribution contracts remain owned by
the release-build and release-distribution specifications. A prepared build
stays named `nightly-` and is never presented as a release until the owner authorizes the separate publication
step; website links must name artifacts that are actually available.
<!-- source: docs/architecture/appliance/release-build.md -- release build contract; plan/release/delivery/spec-release-distribution.md -- owner amendments -->
