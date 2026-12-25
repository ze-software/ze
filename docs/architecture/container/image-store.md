# The container image store

The image store is the part of the container plugin that puts an image on
disk: it fetches an OCI image from a registry, keeps it in one folder named
by its digest, and gives each container a writable layer and its volumes
above it. The runtime ([runtime.md](runtime.md)) starts a container from what
the store answers. The design originated in `spec-container-2-image-store`;
this page describes what the tree holds today.

## Where it is today

The store lands in phases, and all phases including capped storage are now in
the tree. The wiring: the seam, the commands, the doctor codes, the state keys
and the data directory. The layout: the store root and its folders, staging
emptied at start, non-mutating read-only/unwritable root probing, publication
of an image folder by one rename, and the image listing. The registry client:
references, manifests, platform selection, trust anchors, and blobs checked as
they arrive. Layer application: the archives of an image applied into a staged
root by the rules of its section below. The fetch: `create container image
reference` runs on the store's one worker, enforces `store largest-image`, keeps
the blobs it checked, refuses a fetch that would cross the free-space reserve,
logs mirror fallback warnings, raises and clears the six fetch event codes on
the report bus, and publishes the image; the listing shows fetches in flight
and failed ones (the section "The fetch"). Generations, deletion, capped
volumes and writable layers, and store totals: `update container image name`,
`update container image rollback name`, `clear container layer name`, `delete
container image digest`, `delete container image all`, `show container volume
list`, `delete container volume name`, and `show container store` (with
`caps-enforced` read live from `projquota.Probe`) all answer.

Capped storage enforces `instance storage` (default `256` MiB) and declared
`volume` sizes (default `64` MiB) with ext4 project quotas (`projquota`,
project IDs allocated from `meta/container/project-id` starting at `1000`,
`container-quota` kernel capability at order `791`, `container-storage-quota`
post-config host check at order `792`, `container-storage-usage` runtime check
at order `812`, `doctor-container-kernel-quota-unavailable`,
`doctor-container-kernel-quota-unknown`,
`doctor-container-storage-quota-unavailable`,
`doctor-container-storage-quota-unknown`, and `doctor-container-storage-full`).
Docker and live registry interop tests now cover the pull-only client against
a real CNCF Distribution `v3.1.4` peer (`test/interop-container/Dockerfile.registry`),
a minimal runnable Go greeting container (`test/interop-container/hello/main.go`,
`Dockerfile.hello`), the pinned Redis seed (`cache/container-seed/redis`), and
the live public registry (`TestRegistryInteropDistribution`,
`TestRegistryInteropRedis`, `TestRegistryLivePublicPull`).

| Piece | Where | Today |
|-------|-------|-------|
| The store package | `internal/plugins/container/imagestore`, gated by `ze_container` | `Store` answers all ten image store commands (`show container image list`, `show container store` with live `caps-enforced`, `show container volume list`, `create container image reference`, `update container image name`, `update container image rollback name`, `delete container image digest`, `delete container image all`, `delete container volume name`, `clear container layer name`), ext4 project-quota caps on writable layers and volumes (`quota.go`), `registry trust-anchor`, `store largest-image`, report-bus fetch events, and non-mutating writability checks |
| The seam the runtime asks | `storeseam.go`: `Store`, `SetStoreFactory`, `StoreNotices` (`WithStoppedInstance`, `RestartOnNewGeneration`) | The store package installs its factory from its own `init()`; the runtime package never imports it |
| The seam the commands ask | `storeseam_operations.go`: `ImageOperations`, `StoreChecker`, `StoreDetail`, `StoreUsageChecker` | A store MAY also implement each optional interface; an image command refuses, naming why, when it is not an `ImageOperations` |
| The store a daemon builds | `engineStoreFactory`, `storeseam_engine.go` and `storeseam_zetest.go` | A shipped build builds the store package's store. A `zetest` daemon builds the runtime's fixture store when `ze.test.container.store` is set, and the real store otherwise |
| The commands | `image_cmd.go`, `yang/ze-container-cmd.yang` | Ten command nodes, each proxied to the plugin's process |
| The doctor codes | `doctor_store.go` | Thirteen codes registered from the plugin's package: two for `container-store` (order `796`), two for `container-quota` (order `791`, `DoctorPhasePostConfig`), two for `container-storage-quota` (order `792`, `DoctorPhasePostConfig`), one for `container-storage-usage` (order `812`, `DoctorPhaseRuntime`), and six fetch event codes raised/cleared on the report bus |
| The state keys | `pkg/zefs/keys.go` | Three patterns under `meta/container/`, granted to the plugin |
| The data directory | `internal/core/paths/paths.go` | `ze.data.dir` wins. Without it the directory follows the binary's location, as the config directory does (the table below) |
| The registry client | `internal/plugins/container/registry`, gated by `ze_container` | Resolves a reference and fetches checked blobs (the section below), for the fetch worker |
| The test registry | `internal/test/ociregistry` | An in-process registry the client's and the store's tests fetch from, with scripted faults, a held transfer and a fixed address. `PutLayout` serves an image from an OCI layout folder, its layers streamed from the disk; `SeedLayoutDirFor(root, name)` maps validated pin names (`^[a-z0-9][a-z0-9-]*$`) to `cache/container-seed/<name>` while `SeedLayoutDir(root)` delegates to `"redis"`; `LayoutImageName` reads `io.containerd.image.name` from `index.json` |
| The registry fixture | `internal/test/fixture/register_container_registry.go` | `le test fixture container/registry <port> [redis\|v2\|seed:<name>]...` serves `library/hello:latest` (one text file) and `library/probe:latest` (the test probe) to a functional test's daemon, plus seeded images from `cache/container-seed/<name>`. Bare `redis` requires the Redis seed; repeatable `seed:<name>` requires each named seed and derives its repository from `index.json`'s `io.containerd.image.name` annotation; `v2` adds `ZE_PROBE_GEN=v2` to `library/probe:latest` for a distinct manifest digest (`docs/functional-tests.md`, "The container registry fixture and the seeded Redis image") |
| The seed of pinned images | `internal/le/test/containerseed`, `test/interop-container/*.pin` | `./le test container-seed fetch [name...]` discovers every `test/interop-container/*.pin` file in sorted order (or only the requested pin names) and copies each pinned index, for amd64 and arm64, into `cache/container-seed/<name>`. The only step of the container tests that needs the network |

<!-- source: internal/plugins/container/imagestore/store.go -- Store, newStore, openStore, storePath, withRoot, openRoot, largestImageLimit, CheckStore, CheckStoreSpace, Hold, holders, ListImages -->
<!-- source: internal/plugins/container/imagestore/register.go -- init -->
<!-- source: internal/plugins/container/storeseam.go -- Store, StoreNotices, Ready, VolumeFolder -->
<!-- source: internal/plugins/container/storeseam_operations.go -- ImageOperations, ImageState, VolumeState -->
<!-- source: internal/plugins/container/storeseam_engine.go -- engineStoreFactory -->
<!-- source: internal/plugins/container/storeseam_zetest.go -- engineStoreFactory -->
<!-- source: internal/core/paths/paths.go -- DataDirFromBinary, DefaultDataDir -->
<!-- source: internal/plugins/container/imagestore/redis_test.go -- TestFetchPublishedRedisImage -->

## The data directory and the store layout

The data directory is a folder of its own, never one under the config
directory: the config directory holds the live store and its credentials,
and an image tree holds arbitrary owners, modes and set-user files.
`classifyBinary` recognizes where a binary sits, once, and both
`ConfigDirFromBinary` and `DataDirFromBinary` answer from it, so the two
directories of one binary cannot disagree.

| Binary location | Config directory | Data directory |
|-----------------|------------------|----------------|
| The appliance, `/user/ze` | `/perm/ze` | `/perm/var/lib/ze` |
| A system prefix, `/usr/bin/ze` and the like | `/etc/ze` | `/var/lib/ze` |
| Another prefix, `<prefix>/bin/ze` | `<prefix>/etc/ze` | `<prefix>/var/lib/ze` |
| A relative binary directory, `bin/ze` | `etc/ze` | `var/lib/ze`, made absolute by the store |
| No known layout | none | none: the store refuses every operation and names `ze.data.dir` |

Everything of the feature is under `container/` in the data directory. The
folder names are the field contract: an appliance in the field holds them,
so a name never changes once shipped.

| Path under the data directory | Holds |
|-------------------------------|-------|
| `container/` | The store root. Owned by the user Ze runs as, with no access for group or others, so no local user reaches a set-user file of an image |
| `container/images/sha256-<64 hex digits>/` | One published image: `rootfs/`, `manifest.json`, `config.json`, and the completion mark `complete` |
| `container/layers/` | The writable layers, by container and digest (`layers/<instance>/sha256-<hex>/`, mode `0700`) |
| `container/volumes/` | The persistent volumes, by container and volume name (`volumes/<instance>/<volume>/`, mode `0700`), capped by ext4 project quota when enforced |
| `container/blobs/sha256-<64 hex digits>` | The checked blobs of the one fetch that stopped before it published |
| `container/staging/` | What is not checked, not applied or not removed yet |

Each operation opens the store root, checks it and closes it, so a root that
changed owner or mode while Ze ran is refused at the next operation, and no
handle outlives the call. The root is opened through `os.Root`, so no name
the store builds leaves it. A root that is a symbolic link, is not a folder,
belongs to another user, or is open to group or others is not used: the
operation answers an operator error that names the folder and the command
that fixes it, and nothing is created in it.

The first open of a run that succeeds prepares the root: it creates the
folders that are absent, then empties staging. Staging is emptied once per
run and never again in it, because a later empty would remove the work of a
fetch in flight. The plugin's start tries this preparation, and when it
fails it logs the refusal at WARN under `doctor-container-store-unwritable`;
each operation tries again and answers the refusal it meets. The blobs stay:
a blob takes its digest as its name only after it was checked, so its name
is the proof it is whole.

### Publication and the completion mark

An image is applied under `staging/`, then published by `publish`:

1. The staged folder must hold `rootfs/`, `manifest.json` and `config.json`.
2. The filesystem is synced, so the applied root is on the disk before the
   mark says it is whole. On Linux this is one sync of the store's
   filesystem, cheaper than a sync of each file of the root. The sync also
   reports, once, any write that filesystem lost since the last sync,
   whichever file it belonged to. Publication then fails on purpose: the
   report cannot say whether the lost write was one of this image's files,
   so the store does not vouch for the root. The refusal says the
   filesystem reported a write it could not complete and points at the
   kernel log, and a fetch run again syncs cleanly unless the disk loses
   another write.
3. The completion mark is written into the staged folder, with `O_EXCL`, so
   it is never written through a name that holds anything, and synced.
4. The staged folder is renamed into `images/` by `zefs.RenameNoReplace`,
   which fails when the target exists. A reader sees no folder or a whole
   image, and a second publication of one digest never replaces the first.

The mark is a JSON document, read-only: `digest`, `reference` (the whole
reference the publishing fetch named), `platform`, `registry` (the host that
served the bytes), `fetched`, `expanded-bytes`, `entries` and
`devices-skipped`.

The listing reads `images/`. A folder whose name is no digest, and a digest
folder without a mark, are not images and are passed over: publication
renames a folder only after its mark is written, so neither came from a
whole fetch. A mark that cannot be read, is larger than 64 KiB, or names
another digest than its folder is refused with the folder's path, because
that folder claims to be whole. Each image is one row, in digest order, state `present` (or `previous` when
it is only a configured container's retained previous generation with no
active hold or current generation), its size the expanded bytes. `used-by`
names, sorted and deduplicated, the containers that actively hold the image
or record it as their current or previous generation (the section "Resolve").

Read-only and unwritable store roots are detected without creating or modifying
any file: on Linux, `checkStoreWritable` (`writable_linux.go`) checks
`Fstatfs` for `ST_RDONLY` and then `Faccessat(".", W_OK, 0)` (mapping `EROFS`
to `storeReadOnly` and other errors to `storeNotWritable`); on non-Linux
systems (`writable_other.go`), it calls `unix.Access(path, unix.W_OK)`.
`Store.CheckStore()` runs this probe on the opened root directory.

<!-- source: internal/core/paths/paths.go -- classifyBinary, ConfigDirFromBinary, DataDirFromBinary -->
<!-- source: internal/plugins/container/imagestore/layout.go -- storeFolder, storeSubfolders, storeRoot, prepareStoreRoot, openStoreRoot, checkStoreFolder, makeSubfolders, emptyStaging, storeReadOnly, storeNotWritable -->
<!-- source: internal/plugins/container/imagestore/writable_linux.go -- checkStoreWritable -->
<!-- source: internal/plugins/container/imagestore/writable_other.go -- checkStoreWritable -->
<!-- source: internal/plugins/container/imagestore/publish.go -- imageFacts, completionMark, publish, checkStagedImage, writeMark, syncLostWrite, images, readMark -->
<!-- source: internal/plugins/container/imagestore/digest.go -- parseDigestFolder, digestFolder -->
<!-- source: internal/plugins/container/imagestore/sync_linux.go -- syncFilesystem -->
<!-- test: internal/plugins/container/imagestore/publish_test.go TestPublishIsOneRenameAndRefusesExisting, TestListIgnoresFolderWithoutMark, TestStartEmptiesStagingAndKeepsCheckedBlobs -->
<!-- test: internal/plugins/container/imagestore/layout_test.go TestStoreRootOpenToOthersRefused -->
<!-- test: internal/core/paths/paths_test.go TestDataDirFromBinary, TestDefaultDataDirHonorsOverride -->

## The registry client

The client is pull only, written over the standard library's HTTP client, in
the gated package `internal/plugins/container/registry`. It stores nothing:
it hands the store a resolved image and writes a blob into the file the
store gives it.

**A reference is completed once.** `ParseReference` applies the host rule: the
first component is a registry host when it holds a dot or a colon or is
`localhost`, otherwise the name is a repository of the public hub,
`docker.io`, where a name of one component goes under `library/`. No tag and
no digest means the tag `latest`. `index.docker.io` is written `docker.io`,
and the hub is dialled at `registry-1.docker.io`. The short and the whole
spelling of one image are one value. A part that does not match its grammar
refuses the reference, naming the part: nothing is corrected, an upper-case
repository or registry host included. A digest is SHA-256 in lower-case hex
only.

**Resolve** asks for the manifest by its digest when the reference pins one,
by its tag otherwise. An index is resolved to the entry for Linux on the
running architecture (arm64 variant `v8` equals no variant; an amd64 entry
above the baseline feature level is passed over), and the refusal of an index
without one lists the platforms it offers. Then the image configuration is
fetched, and its platform must be the running one too.

| Object | Checked |
|--------|---------|
| A manifest or an index | At most 4 MiB. Its bytes hash to the digest asked for, to the digest the answer declares in `Docker-Content-Digest`, and, for an index entry, have the size the index declares. The type is the body's `mediaType`, or the answer's content type when the body names none |
| Its type | An OCI index or manifest, a Docker manifest list or manifest. Schema 1, a nested index and any other type are refused by name |
| The configuration | An OCI or Docker image configuration type, otherwise the manifest is not a container image. At most 4 MiB, its digest and size checked as it arrives |
| The layers | From 1 to 128, each an uncompressed, gzip or zstd tar. A foreign or non-distributable layer, a layer with foreign addresses, and an encrypted layer are refused |
| A blob | Each byte counted against the declared size as it arrives, the copy cut before the first byte past it, and the whole hashed against the digest. A refused blob leaves the store's file empty |

**Requests.** The standard client follows no redirect: `follow` does, at
most 10, refusing a redirect from HTTPS to another scheme. Every outbound
connection binds through `network.RealDialer` to the configured
`SourceAddress` (for the registry, any bearer token service it returns, and
any blob redirect host) or `MirrorSourceAddress` (for the mirror); `New`
refuses an unstated `SourceAddress` and refuses a mirror without
`MirrorSourceAddress`. The
authorization header goes only to the exact host and port it was obtained
for, ports written out from the scheme, so a blob redirect to another host
carries none. A transport error and a server error are retried, three
attempts with a delay that doubles from one second. A mismatch is never
retried, because another attempt fetches another file. A body that sends
nothing for 60 seconds ends with the core fetch package's `StallReader`
error, and a context that ends stops the request at once. No proxy is used.

**Authentication.** A 401 is answered once per request. A bearer challenge
sends the credentials, when the configuration holds them, to the realm it
names, and only there; the realm's answer is bounded at 64 KiB and its
token must be token68. A realm over plain HTTP is refused for a registry
reached over HTTPS. A basic challenge sends the credentials to the registry
itself, and is refused when there are none.

**The mirror** is asked first, once, with no credentials. When it fails in
any way, a mismatch included, the registry is asked, with its retries, and
the mirror's failure is kept (`LastMirrorFailure`) for the fetch worker to
report. A mirror served under a path (`Config.MirrorPath`) has that path
placed before the `/v2/` path of every request to it, and never before a
request to the registry; a path with no leading slash, with a query or a
fragment, or set with no mirror, is refused by `New`.

**Trust.** The HTTPS transport verifies the certificate against the system
roots, or against the trust anchor alone when the registry names one, then
applies the RFC 5280 path rules `crypto/x509` leaves out (`certpath.Enforce`,
`docs/architecture/pki/pki-store.md`, "Certification path rules"). There is no
transport without certificate checks.

**Errors.** Each failure is an `Error` of one class, `Failure`: unreachable,
auth-refused, not-found, digest-mismatch or refused. The classes are the
fetch rows of the doctor table below; the container plugin, which owns the
codes and the commands, adds the code and the fix. No error names a
credential, a token or an authorization header: every URL is built without
userinfo, a registry's error body is reduced to its error code, and
`Credentials` print as a placeholder under every format verb. The client
writes no log line.

<!-- source: internal/plugins/container/registry/reference.go -- ParseReference, ParseDigest, Digest, Reference, splitRegistry, endpointHost -->
<!-- source: internal/plugins/container/registry/client.go -- New, Config, Credentials, Transport, Architecture, RunningArchitecture, mirrorPrefix, fromMirrorThenRegistry, withRetry, get, follow, canonicalHost, transportFailure, statusFailure -->
<!-- source: internal/plugins/container/registry/auth.go -- answerChallenge, token, tokenOnce, parseChallenge -->
<!-- source: internal/plugins/container/registry/manifest.go -- Resolve, manifestOnce, parseManifest, selectPlatform, imageParts, checkLayer, checkConfigPlatform -->
<!-- source: internal/plugins/container/registry/blob.go -- FetchBlob, BlobFile, copyVerified -->
<!-- source: internal/plugins/container/registry/errors.go -- Failure, Error -->
<!-- source: internal/test/ociregistry/registry.go -- Start, Options, Fault, PutImage, PutIndex -->
<!-- test: internal/plugins/container/registry/reference_test.go TestParseReferenceForms, TestParseReferenceHostRule, TestParseReferenceRefusesMalformed -->
<!-- test: internal/plugins/container/registry/pull_test.go TestPullAnonymousManifestAndBlobs, TestRetryOnServerErrorThenSuccess, TestBlobStallTimesOut, TestFetchCancelStopsTransfer -->
<!-- test: internal/plugins/container/registry/auth_test.go TestPullBearerTokenExchangeSendsCredentialsToRealmOnly, TestPullBasicChallenge, TestTokenRealmOverPlainHTTPRefused, TestTokenAnswerSizeBound -->
<!-- test: internal/plugins/container/registry/redirect_test.go TestRedirectToOtherHostDropsAuthorization, TestRedirectSameHostKeepsAuthorization, TestRedirectDowngradeRefused, TestRedirectLimit -->
<!-- test: internal/plugins/container/registry/verify_test.go TestManifestDigestMismatchRefused, TestBlobDigestMismatchRefused, TestBlobSizeMismatchRefused, TestDigestMismatchNotRetried, TestManifestSizeBound, TestNonSHA256DigestRefused -->
<!-- test: internal/plugins/container/registry/platform_test.go TestIndexSelectsRunningPlatform, TestIndexWithoutPlatformNamesOffered, TestUnacceptedManifestTypesRefused -->
<!-- test: internal/plugins/container/registry/mirror_test.go TestMirrorTriedFirstThenRegistry, TestMirrorGetsNoRegistryCredentials, TestMirrorPathPrefixesEveryMirrorRequest, TestMirrorPathRule -->
<!-- test: internal/plugins/container/registry/source_address_test.go TestRegistryClientSourceAddress -->
<!-- test: internal/plugins/container/registry/tls_test.go TestHTTPTransportFetchesOverPlainHTTP, TestHTTPSTransportRefusesPlainHTTP, TestTrustAnchorReplacesSystemRoots, TestInvalidChainIsNotCalledUntrusted, TestRefusedCertificateIsNotCalledUnreachable -->
<!-- test: internal/plugins/container/registry/secret_test.go TestCredentialsNeverInErrorOrLog -->
<!-- test: internal/plugins/container/registry/interop_docker_test.go TestRegistryInteropDistribution, TestRegistryInteropRedis -->
<!-- test: internal/plugins/container/registry/interop_live_test.go TestRegistryLivePublicPull -->

## Layer application

An image is hostile input: its layers are archives a registry chose. The
applier turns them, in order, into the root of one staged folder, and
nothing it does can reach a name outside that root. The fetch worker calls
`applyLayers` (`fetch_apply_linux.go`) with the expanded-bytes limit from
`s.largestImageLimit()`.

| Step | What the applier does |
|------|-----------------------|
| Open | `newLayerApplier` creates `staging/<staged>/` with an empty `rootfs/` and a `removed/` folder beside it. `close` removes `removed/` whole and MUST run before the staged folder is published |
| Decompress | Uncompressed tar, gzip and zstd only. The zstd decoder runs in the caller's goroutine with a window of at most 32 MiB |
| Count | Every decompressed byte counts against the largest image size, over all layers, and so does every byte written into a file, which a sparse entry can make larger |
| Check the stream | The whole decompressed stream, the end of the archive included, MUST hash to the digest the image configuration declares for the layer |
| Resolve | Every entry's folder is resolved under a descriptor for the root, through the path-safety library runc vendors (`pathrs-lite`, `MkdirAllHandle` and `OpenatInRoot`). A symbolic link on the way is resolved inside the root, as a process in the container resolves it: an absolute target starts again at the root and a parent step stops at it |
| Change a name | A descriptor-relative system call on that folder (`openat`, `mkdirat`, `symlinkat`, `linkat`, `mknodat`, `renameat`), so no name of the image reaches a path-based call |
| Replace | What a name held is renamed into `removed/` before the entry takes the name, so a new file is a new inode and nothing is written through a link or a shared inode |

The rules, entry by entry:

| Entry or case | What the store does |
|---------------|---------------------|
| Regular file | Created with `O_EXCL` and `O_NOFOLLOW` after the name is moved away, then the owner, the mode, the attributes and the times |
| Folder | Created, or an existing folder is kept and its metadata updated. Its times are set when the layer ends, the last folder first, so they come after its children |
| Symbolic link | Created with its target as written, 1 to 4096 bytes with no NUL |
| Hard link | The target is resolved under the root and MUST be a regular file that exists, otherwise the image is refused. The link shares the target's owner, mode and attributes |
| Whiteout `.wh.<name>` | The name and everything under it move to `removed/`. A whiteout of a name no layer applied changes nothing |
| Opaque marker `.wh..wh..opq` | Each child the folder holds that this layer did not apply moves to `removed/`. A child the layer applied before the marker is held, and one after it is created after the removal, so the archive's order does not matter. Same-layer applied children are tracked by resolved parent directory identity `(dev, ino)` plus child basename (separating path-based implied-folder entry counting from opaque-child protection), so entries written through a symlink and opaque markers on the real directory (or vice versa, including nested paths) match the same directory while hardlinks sharing an inode under another lower-layer name are still removed. `moveAway` renames removed entries into `removed/` rather than unlinking before `close()`, so directory `(dev, ino)` pairs cannot be reused within one image application |
| Other `.wh..wh.` markers | Not created |
| Device node under `dev/` | Not created, and counted as `devices-skipped` in the completion mark |
| Device node elsewhere, or as `dev` itself | The image is refused, naming the entry |
| Named pipe | Created |
| Owner | The numeric user and group, 0 to 4294967294. Names are ignored |
| Mode | The twelve bits, set after the owner, because a change of owner clears the set-user and set-group bits |
| Extended attribute | Kept on a file or a folder for `security.capability`, `user.*` and the two POSIX access-list names, set after the owner, which clears a file capability. `trusted.overlay.*` and `user.overlay.*`, any other name, the libarchive form, an attribute on a link or a pipe, and more than 64 KiB on one entry refuse the image |
| Path | An absolute path, a `..` component, an empty component and a NUL byte refuse the image. A `.` component names the folder it is in and is passed over. A folder's name may end in one slash |
| Lengths | A name over 255 bytes or a path over 4096 bytes refuses the image |
| Entries | At most 500,000 per image. A folder on the way to an entry that its layer names for the first time counts as an entry, because the applier may create it |
| Layers | At most 128 per image |
| Archive | A global PAX header names no file and is passed over. Any other type, a malformed archive and a stream that does not hash to its digest refuse the image |

A refusal is a `layerRefusal`, which names the entry, quoted in ASCII and
cut at 256 bytes, and the rule; the fetch worker reports it under
`doctor-container-image-refused`. A system call that fails, such as an
owner the user Ze runs as cannot give, is an `entryFailure` that carries the
system's error. Either way the staged folder holds part of the image, and
the caller removes it and publishes nothing. The applier and its rules are
built on Linux only. On another system the fetch's `applyLayers`
(`fetch_apply_other.go`) refuses: containers run on Linux only.

<!-- source: internal/plugins/container/imagestore/apply_rules.go -- applyLimits, defaultApplyLimits, applyCounts, refusalRule, layerRefusal, entryFailure, parseEntryPath, entryAttributes, checkAttributeName, entryOwner, checkLinkTarget, openLayerStream, expandedStream -->
<!-- source: internal/plugins/container/imagestore/apply_linux.go -- newLayerApplier, apply, layerState, addImplied, record, holds, applyEntry, applyFile, applyFolder, applyHardLink, applyWhiteout, applyOpaque, moveAway, statDirKey, resolveFolder, stepRealOrLink, openParentDir, readLinkTarget, openRealSubdir, existingFolder, setMetadata -->
<!-- source: internal/test/ociregistry/layout.go -- SeedLayoutDir, SeedLayoutDirFor, LayoutImageName, PutLayout -->
<!-- source: internal/le/test/containerseed/seed.go -- seedCheckout, seedCheckoutInRoot, discoverPins, selectPins -->
<!-- source: internal/test/fixture/register_container_registry.go -- containerRegistry, containerRegistryWords, containerRegistryLoadSeeds, containerRegistrySeedImage, repositoryFromImageName -->
<!-- test: internal/plugins/container/imagestore/apply_test.go TestApplyRegularTreeKeepsOwnerModeTime, TestApplyCompressionsProduceSameTree, TestApplyDiffDigestMismatchRefused -->
<!-- test: internal/plugins/container/imagestore/apply_whiteout_test.go TestApplyWhiteoutRemovesLowerEntry, TestApplyOpaqueDirectoryKeepsSameLayerEntries -->
<!-- test: internal/plugins/container/imagestore/apply_link_test.go TestApplyHardLinkInsideRoot, TestApplyHardLinkOutsideRootRefused, TestApplySymlinkParentResolvedInsideRoot -->
<!-- test: internal/plugins/container/imagestore/apply_refuse_test.go TestApplyParentDirectoryPathRefused, TestApplyReplacesEntryNeverWritesThrough, TestApplyDeviceNodeUnderDevCounted, TestApplyDeviceNodeElsewhereRefused -->
<!-- test: internal/plugins/container/imagestore/apply_xattr_test.go TestApplyOverlayControlAttributeRefused -->
<!-- test: internal/plugins/container/imagestore/apply_xattr_linux_test.go TestApplyXattrFileCapabilityKept -->
<!-- test: internal/plugins/container/imagestore/apply_owner_linux_test.go TestApplyOtherOwnersKept -->
<!-- test: internal/plugins/container/imagestore/apply_bound_test.go TestApplyExpandedSizeBound, TestApplyEntryCountBound, TestApplyLayerCountBound, TestApplyNameAndPathLengthBound -->
<!-- test: internal/plugins/container/imagestore/apply_fuzz_test.go FuzzApplyLayerNeverEscapesRoot -->

## The commands

Each command is a YANG command node of the plugin's command module, bound to
a wire method the plugin's package registers as a proxy to the plugin's
process, internal or forked (`imageCommandRPCs`). As for the restart, the
plugin command is the path of its command node, the keyword of its first leaf
included (`delete container volume name`): the daemon judges the forwarded
words again, against the leaves the model declares for the plugin command,
before it asks the process, and a path short of the keyword names a node that
declares no leaf, where every forwarded word would be refused.
The words and the answer shapes are summarized in
`docs/architecture/container/operator-surface.md`.

| Command | Wire method | Answer |
|---------|-------------|--------|
| `show container image list` | `ze-container:show-image-list` | Rows under `images`: `reference`, `digest`, `size`, `fetched`, `state` (`present`, `fetching`, `failed`, `previous`), `received`, `used-by`, and `error` and `code` for a failed fetch |
| `show container store` | `ze-container:show-store` | One document: `path`, `total`, `free`, `reserve`, `caps-enforced`, and the rows `layers` |
| `show container volume list` | `ze-container:show-volume-list` | Rows under `volumes`: `instance`, `name`, `size`, `used`, `state` (`in-use`, `orphan`) |
| `create container image reference <image>` | `ze-container:create-image` | `reference`, `digest`, `size`, `created`, `started` |
| `update container image name <container>` | `ze-container:update-image` | `name`, `previous-digest`, `digest`, `changed`, `restarted` |
| `update container image rollback name <container>` | `ze-container:update-image-rollback` | `name`, `previous-digest`, `digest`, `restarted` |
| `delete container image digest <digest>` | `ze-container:delete-image` | `deleted` and `kept` rows |
| `delete container image all` | `ze-container:delete-image-all` | The same |
| `delete container volume name <volume> instance <container>` | `ze-container:delete-volume` | `instance`, `name`, `size` |
| `clear container layer name <container>` | `ze-container:clear-layer` | `name`, `cleared`, `restarted` |

A command whose node declares leaves has a proxy that forwards the values the
dispatcher bound to them, never the words as typed (`forwardLeaves`,
`forwardedArgs`): the one value of a one-leaf command, and for the volume
delete the volume, the `instance` keyword and the container, whatever order
the operator typed the two leaves in. Each proxy reads the first value from
the leaf named after the last keyword in the command path. The fetch reads
`reference`, the image delete reads `digest` and the other commands with
arguments read `name`.
The volume delete's `instance` leaf is `ze:keyword-only`: the container is
typed after the `instance` keyword and never by position, so the daemon
refuses `delete container volume name data web` as missing that keyword,
where two spare words open to either leaf once passed its judgment and reached
the proxy unbound. A command with no leaf forwards its
judged words, which are none (`forwardToPlugin`).
<!-- source: internal/plugins/container/yang/ze-container-cmd.yang -- leaf name, leaf reference, leaf digest, leaf instance -->
<!-- source: internal/plugins/container/image_cmd.go -- imageCommandRPCs, forwardedArgs -->

The table identifies the object each value names. Help uses the leaf names
from the command node. For example, `delete container volume name <name>
instance <instance>` takes the volume name first and the container name
after `instance`.
<!-- test: internal/plugins/container/image_forward_test.go TestImageCommandUsageFollowsItsKeyword, TestVolumeDeleteTakesTheContainerOnlyAfterItsKeyword -->

The dispatcher also accepts `delete container volume name instance web data`.
It leaves `instance web` for the argument binder and reads `data` as the
volume. A volume called `name` works in either order. When the daemon checks
the forwarded words, the command path already ends in `name`, so the next
`name` is the volume.
<!-- source: internal/component/command/invocation_match.go -- MatchInvocationPathFields -->
<!-- source: internal/component/command/argbind.go -- keywordIsValueAt, startsKeywordOnlyPair -->
<!-- test: internal/plugins/container/image_forward_test.go TestLeafCommandLinesPassTheForwardJudgment, TestLeafCommandsReachTheStoreThroughTheForward -->

In the plugin's process, `handleCommand` looks the command up in
`imageCommandHandlers`. A handler reads each value at its place
(`forwardedValue`, `forwardedVolume`), never after a keyword, so a container
called `name` is still a container. Words of any other shape never left a
proxy, so they are refused as a Ze defect with the command that runs it, and
the store's operation is not called.

A fetch and an update run for minutes, and a plugin command is cut at 30
seconds unless it declares its own bound. The two commands declare one hour,
the ceiling the plugin protocol allows (`timeout` in the Stage 1 command
declaration, `fetchCommandTimeoutSeconds`), and `TestFetchCommandDeclaresItsBound`
proves it. The fetch command still answers within 20 seconds and the fetch
goes on in the store's worker (the section "The fetch").
<!-- source: internal/plugins/container/image_cmd.go -- fetchCommandTimeoutSeconds, imageCommandDecls -->

## The fetch

`FetchImage` completes the reference and hands the fetch to the store's one
worker. One fetch runs and at most eight wait; a ninth is refused, naming the
queue. A fetch of a reference already queued or running is joined. The
worker is started when a fetch arrives and none runs, takes the fetches one
at a time, and ends when none waits.

| Step | What the worker does |
|------|----------------------|
| Client | `engineClientConfig`: how the registry list of the running config says the registry the reference names is reached (the section below), for the running architecture. Ze contacts no registry that the configuration does not name: a registry with no entry, or whose `source-address` is missing or closed at start, refuses the fetch with `set container registry <host> source-address auto` and sends zero requests (short image names still complete to `docker.io`, which requires its own `container registry docker.io` entry). When a mirror's `source-address` is closed at start, the mirror is skipped (receives nothing) and the fetch queries the registry from its own `source-address`. In a `zetest` daemon, `ze.test.container.registry.port` supplies a loopback mirror only when explicitly set by the test harness; when unset, unlisted registries are refused identically to production |
| Resolve | The client resolves the manifest and reads the image configuration. A digest already in the store downloads no layer: the answer says it was not new |
| Leftover blobs | Every blob in `blobs/` that is no layer of this image is removed: the blobs of a stopped fetch of another image |
| Free space | The bytes to download (manifest, configuration and each layer not kept) must leave the reserve free: the larger of 64 MiB and 5% of the filesystem. Otherwise the fetch is refused before any layer is asked for, naming the three numbers, under `doctor-container-fetch-no-space`. A filesystem whose space cannot be read refuses the fetch too, and so does one that reports zero bytes or a byte count past 64 bits. The doctor check `container-store` reads the same reserve (the section "Doctor codes") |
| Download | Each missing layer is written to `staging/blob-sha256-<hex>`, counted into the bytes received, and renamed into `blobs/` once the client checked its digest and size |
| Apply | The layers are applied in order into `staging/image-sha256-<hex>`, bounded by `s.largestImageLimit()` (`container store largest-image`, `uint32` `1..65536` MiB, default `1024` MiB), each checked against the configuration's `diff_ids`; the manifest and the configuration are written beside the root, byte for byte |
| Publish | `publish`, then the image's blobs are removed. If the mirror failed before the upstream registry answered, `warnMirrorFailure` logs a WARN line under `doctor-container-registry-unreachable` |
| Bind | The binding of the whole reference is written to the digest, also when the digest was already in the store, so a re-fetch of a tag that moved rebinds it. Then the runtime is told the reference is present; the answer names the containers it started |

The fetch command waits at most 20 seconds for its fetch, though it declares a
bound of one hour: a forked plugin's SDK answers `execute-command` on its
socket loop, so a handler that waited for the whole fetch would hold every
other callback of the plugin. A fetch that runs longer is answered with an
operator error saying it is still running, whose fix is the listing; the
fetch goes on to its end, so the early answer costs the caller the wait and
never the image. The fetch runs under the command's context, which for a plugin
command is the plugin's run context: it stops when the plugin stops, and a
caller that goes away does not stop it.
<!-- source: internal/plugins/container/imagestore/fetch.go -- fetchAnswerWaitDefault, Store.FetchImage -->

The listing adds to the published images one row for each fetch in flight,
`fetching` with the bytes it received, and one row for the last failed fetch
of each reference, `failed` with the error's problem and its doctor code. At
most 16 failed rows stay, the oldest leaving first, and a fetch of the
reference that ends removes its row.

| Failure | Code | Fix |
|---------|------|-----|
| The registry or its realm could not be reached | `doctor-container-registry-unreachable` | The fetch again |
| The registry, its realm or a redirect answered with a certificate Ze refuses | `doctor-container-registry-unreachable` | The registry's `trust-anchor` statement for an unknown authority, otherwise the fetch again |
| The registry refused the credentials or the access | `doctor-container-registry-auth-refused` | The registry's credentials statement |
| No such repository, tag or digest | `doctor-container-image-not-found` | The fetch with the right reference |
| A digest or size mismatch | `doctor-container-image-digest-mismatch` | The fetch again |
| A type, a platform or an application rule refused | `doctor-container-image-refused` | Another image, or `store largest-image` for the expanded-bytes bound |
| Too little space | `doctor-container-fetch-no-space` | `delete container image all` |
| A write the system refused, a store folder that failed | `doctor-container-store-unwritable` | `ze show doctor` |
| The binding was not recorded: no engine connection yet, or the state store refused the write | `doctor-container-store-unwritable`, until the doctor table has a class of its own for it | The fetch again |

A binding that cannot be written fails the fetch and keeps the image: the
folder is whole and stays published, the listing shows it present beside
the failed row of its reference, and the runtime is not told, because a
resolve would find no binding. The fetch run again finds the digest present,
downloads nothing and writes the binding.

The store reaches the state store and the report bus through the engine client
the plugin hands every sibling package
(`container.RegisterEngineClientReceiver`, from `register.go`), the same for
an internal and a forked plugin. `container.EngineClient` exposes `RaiseIssue`
and `ClearIssue` (guarded by `startedEngine.refuseBeforeOpen` before startup
completes). When a fetch ends, `reportFetchOutcome` (`fetch.go`) raises the
failure's code on the report bus at `rpc.ReportWarning` severity for the six
fetch event codes (`doctor-container-registry-unreachable`,
`doctor-container-registry-auth-refused`, `doctor-container-image-not-found`,
`doctor-container-image-digest-mismatch`, `doctor-container-image-refused`, and
`doctor-container-fetch-no-space`) with the completed reference as `Subject`,
clears any prior event code when the failure code changes or the fetch
succeeds, and `clearDeletedImageIssue` (`delete.go`) clears it when the image
is deleted. When a report-bus IPC call fails, the store logs a WARN under
`diagnostic.CodeDoctorInternalDefect` with the event code in `issue` so it does
not recurse into doctor diagnostics.

A server that answers with a certificate Ze refuses was reached, so neither the
client nor the store says that it could not be reached: the client's problem is
`the certificate of <host> was refused`, and the store's reason says that a
server the fetch asked presented a certificate that was refused. When no trusted
authority issued it (`Error.AuthorityUntrusted`), `registryFailed` replaces the
retry fix with `set container registry <host> trust-anchor CA`. Any other
refusal keeps the retry fix: a path rule, another host name or a date outside
the certificate's validity. The text says what is wrong with the certificate,
and only the server's operator can replace it.

<!-- source: internal/plugins/container/imagestore/fetch.go -- FetchImage, enqueueFetch, runFetches, fetchQueue, fetchError, failedRow, fetchingRow, isFetchEventCode, reportFetchOutcome, forgetFailureForRef -->
<!-- source: internal/plugins/container/imagestore/fetch_steps.go -- fetchInto, download, checkSpace, readSpace, storeReserve, downloadBlob, countedBlobFile, diffIDs, defaultClientConfig, warnMirrorFailure, registryFailed -->
<!-- source: internal/plugins/container/imagestore/fetch_apply_linux.go -- applyLayers, applyFailed -->
<!-- source: internal/plugins/container/imagestore/registry_config.go -- engineClientConfig -->
<!-- source: internal/plugins/container/imagestore/registry_config_zetest.go -- engineClientConfig -->
<!-- source: internal/plugins/container/sibling_engine.go -- EngineClient, startedEngine, RaiseIssue, ClearIssue -->
<!-- source: test/container/container-image-fetch-external-plugin.ci -- image fetch and listing across a separate forked container plugin process -->
<!-- source: test/container/container-image-fetch-lists-digest.ci -- fetch lists whole reference and digest -->
<!-- source: test/container/container-image-fetched-runs.ci -- fetched image starts waiting container -->
<!-- source: test/container/container-image-names.ci -- short and full image reference completion in listings -->
<!-- source: test/container/container-redis.ci -- fetch and run seeded published Redis image through configured mirror -->
<!-- test: internal/plugins/container/imagestore/fetch_test.go TestFetchCommandAnswersResultAtEnd, TestFetchOfPresentDigestDownloadsNothing, TestFetchReusesCheckedBlob, TestFetchOfAnotherImageRemovesLeftoverBlobs, TestFreeSpaceRefusalBeforeAnyBlob, TestListingShowsFetchingWithBytesReceived, TestFetchQueueBound, TestFetchFailureClassesNameTheirCode, TestFetchShortNameRecordsResolvedDigest -->
<!-- test: internal/plugins/container/imagestore/fetch_certificate_test.go TestFetchSaysTheRegistryCertificateWasRefused -->

### The registry list and store settings

`container registry HOST` holds the settings of one registry: mandatory
`source-address` (`uses zt:source-address`, registered with
`config.RegisterSourceAddress` on `container/registry[*]`), `transport`
(`https`, the default, or `http`), `trust-anchor` (optional `ze:reference
"pki-ca"`, 1 to 255 characters matching `[A-Za-z0-9._-]+`), `mirror`
(`address`, `port` with the default 443, `path` with the default `/`, and
mandatory `source-address` registered with `config.RegisterSourceAddress` on
`container/registry[*]/mirror`),
`authentication` (`username` and `password`, both mandatory, the password a
`ze:sensitive` leaf masked as `/* SECRET-DATA */` in `show config running`)
and `description`.

The image store registers `pki` as a sibling config read
(`container.RegisterSiblingConfigRead(pkiRoot)` in `register.go`). When at
least one registry entry sets `trust-anchor`, `resolveTrustAnchors` lazily
parses the delivered `pki` section with `pki.ParseJSON`, verifies the named
`pki ca` entry exists with a parsed certificate, and copies the certificate's
pure DER bytes into `registryEntry.trustAnchorDER` (keeping `registryList`
comparable with `reflect.DeepEqual`). When building the client config
(`entry.clientConfig` / `listedClientConfig`), those DER bytes are parsed into
an isolated `*x509.CertPool` replacing the system roots for that registry.

The store-wide `container store largest-image` leaf (`uint32` `1..65536` MiB,
default `1024` MiB) and the snapshot of configured instances and declared
volumes are parsed by a separate config sibling (`image-store-config` in
`config_snapshot.go`) so an instance-only configuration leaves `registryList`
as its zero value.

The image store is a config sibling of the container plugin
(`container.RegisterConfigSibling`, from `register.go`), so the list is
judged by the plugin's one rule set: at `ze config validate`, at a reload's
verify and at the boot configure. The parse is the second check of each
bound the schema states, and it adds the rule the schema cannot state: the
name must be a registry an image reference names. It is checked with the
reference grammar itself, so `docker.io` is accepted and `index.docker.io`
or a host with no dot and no colon is refused, naming the registry such a
reference completes to. The mirror's address and port are joined into the
`host:port` the registry client takes and checked by the client's own host
rule. Both `container/registry[*]/source-address` and
`container/registry[*]/mirror/source-address` are closed leaves: at validate,
commit, and reload, a missing or invalid source is refused; at `ze start`, a
closed leaf stays unconfigured and `ze doctor` reports
`doctor-service-not-started` with the exact `set container registry ...` fix.
Whether a registry or its mirror answers is not judged: the fetch
reports that.

The apply only stores the list (`appliedRegistries`). `engineClientConfig`
reads it at each fetch and looks up the registry host the reference
completed to: an entry with a usable `source-address` gives the client its
source address, transport, isolated trust anchor pool when configured, mirror
(only when the mirror's own `source-address` is usable; otherwise the mirror
is skipped while the registry itself is queried), and credentials. An unlisted
host or an entry with no usable `source-address` refuses the fetch with
`set container registry <host> source-address auto` and sends zero requests. A
change reaches the next fetch with nothing restarted, and a fetch in flight
keeps the client it built. The credentials go into the client's registry field
alone, which the client never sends to the mirror.

<!-- source: internal/plugins/container/yang/ze-container-conf.yang -- list registry, leaf trust-anchor, container store, leaf largest-image -->
<!-- source: internal/plugins/container/imagestore/registry_list.go -- registryList, registryEntry, parseRegistrySections, resolveTrustAnchors, parseRegistryEntry, checkRegistryName, parseTransport, parseTrustAnchor, parseMirror, parseMirrorPath, parseAuthentication, listedClientConfig, appliedRegistryList, registryNotConfiguredError, registryNoSourceError, usableSource -->
<!-- source: internal/plugins/container/imagestore/store.go -- Store.RegistryConfigured -->
<!-- source: internal/plugins/container/imagestore/config_snapshot.go -- configSnapshot, appliedConfigSnapshot, parseConfigSnapshotSections, parseConfigSnapshot, parseLargestImageMiB, largestImageBytes -->
<!-- source: internal/plugins/container/imagestore/register.go -- init -->
<!-- source: internal/plugins/container/registry/reference.go -- CheckHost -->
<!-- source: test/container/container-registry-mirror-from-config.ci -- configured docker.io entry and mirror fetch hello over HTTP -->
<!-- source: test/container/container-registry-trust-anchor-unknown-refused.ci -- ze config validate refuses unknown trust-anchor and accepts valid pki ca -->
<!-- source: test/container/container-registry-password-obfuscated.ci -- show config running masks registry authentication password -->
<!-- test: internal/plugins/container/imagestore/registry_list_test.go TestRegistryListIsParsed, TestConfigWithoutRegistryIsTheZeroList, TestRegistryListRefusals, TestRegistryListBoundsAreInclusive, TestRefusalNeverRepeatsThePassword, TestSchemaAcceptsRegistryEntry, TestSchemaRefusesMalformedRegistryEntry -->
<!-- test: internal/plugins/container/imagestore/no_builtin_registry_list_test.go TestUnlistedRegistryRefusedAcrossEmptyAndOtherLists, TestConfiguredRegistryEntryDecidesClient -->
<!-- test: internal/plugins/container/imagestore/no_builtin_registry_test.go TestUnconfiguredRegistryIsRefused, TestMirrorWithoutSourceSkippedAtStart, TestRegistryConfiguredReportsUsableEntries -->
<!-- test: internal/plugins/container/imagestore/registry_list_fetch_test.go TestRegistryEntryMirrorIsAskedFirstOverHTTP, TestRegistryCredentialsReachTheRegistryNeverItsMirror -->
<!-- test: internal/plugins/container/doctor_registry_test.go TestWaitingContainerFixNamesUnconfiguredRegistry -->

<!-- source: internal/plugins/container/image_cmd.go -- imageCommandDecls, imageCommandRPCs, forwardToPlugin, forwardLeaves, forwardArgs, forwardedArgs, imageCommandHandlers, runImageCommand, forwardedValue, forwardedVolume, forwardFault -->
<!-- source: internal/plugins/container/container.go -- commandDecls, handleCommand -->
<!-- source: test/container/container-volume-delete-reaches-store.ci -- volume delete dispatch and absent-volume refusal functional test -->
<!-- test: internal/plugins/container/image_cmd_test.go TestEveryImageCommandIsDeclaredAndHandled, TestImageCommandsReachTheStore, TestImageCommandRefusesWhatItCannotRun, TestFetchCommandDeclaresItsBound -->
<!-- test: internal/plugins/container/image_forward_test.go TestLeafCommandLinesPassTheForwardJudgment, TestLeafCommandsReachTheStoreThroughTheForward, TestRestartForwardsTheBoundName -->

## Resolve

`Resolve` answers the runtime's request for one container, Ready or Absent,
or an error when it cannot answer. The runtime mounts the overlay itself;
the store answers folders and the image's configuration.

| Step | What the store does |
|------|---------------------|
| The request | The container name and each declared volume name must each name one folder (and, for the instance, one state key): not empty, no separator, no two dots, no comma, colon or backslash (the overlay mount cannot carry them). Declared volumes are created under `volumes/<instance>/<volume>/` with mode `0700` and returned in `Ready.Volumes`. `StorageMebibytes` defaults to `256` MiB and each volume's `SizeMebibytes` defaults to `64` MiB. After closing the store directory handle, `applyFolderCap` assigns a project ID from `meta/container/project-id` (starting at `1000`, reading any existing ID via `projquota.ReadProject` and refusing `ErrFolderNotEmpty` on uncapped non-empty folders) and calls `SetLimit` when `projquota.Probe` reports `StateEnforced` |
| The reference | Completed by the reference table. An empty reference is an error naming the container and the `image` statement that sets it, never a short name of the hub. One that does not complete is an error with the same fix |
| The state | Read through the engine client. A store the plugin handed no client, or a key the engine did not answer, is an error, never read as no binding |
| The generation | The record of the container (`meta/container/generation/{container}`) holds the reference, the current digest, the optional previous digest, and up to 20 transition events. When it names the request's reference, it decides the digest, whatever the binding names now: a re-fetch of a tag that moved changes nothing for a container that started. A record of another reference is a config that names another image: the binding of the new reference decides, the old current digest becomes `previous`, and a `switch` event is recorded |
| The binding | With no record for the reference, the binding decides. The digest is recorded as the container's current generation before the answer, with an initial `start` event, so the first start fixes it |
| The image folder | Its completion mark must name the digest. A folder gone, or with no mark, is Absent, never an error: a fetch brings it back. A mark that cannot be read, a configuration that cannot be used, and a folder that cannot be created are errors |
| The writable folder | `layers/<container>/sha256-<hex>/`, created with the store's mode 0700 where absent; the runtime makes `upper` and `work` inside it. The resolve creates it, not the fetch worker, so a start never waits behind a fetch |
| The volume folders | `volumes/<container>/<volume>/`, created with mode 0700 where absent, keyed without the image digest so volume data survives image updates, rollbacks, and layer clears |
| The configuration | `config.json`, bounded at 4 MiB, must be JSON for linux and the running architecture. The entrypoint and the command are two lists, then the environment (each `NAME=value`), the working directory, the user as written, the stop signal, and the exposed ports and declared volumes, sorted. Each list is bounded at 4096 entries, and no value may hold a NUL byte. A configuration that declares no process answers empty fields, as the format allows. A refusal is an error whose fix removes the image folder |

The absent answers, each with the completed reference:

| Reason | When | Detail |
|--------|------|--------|
| `AbsentNeverFetched` | No binding, and the fetch queue knows nothing of the reference | Empty. The fix is `create container image reference <reference>` |
| `AbsentFetchRunning` | No binding, and a fetch of the reference runs or waits | Empty |
| `AbsentFetchFailed` | No binding, and the last fetch of the reference failed | The failure's sentence, then its doctor code in parentheses |
| `AbsentImageLost` | The binding, or the container's generation record, names a digest whose folder the store no longer holds whole | The digest and the fetch that brings it back: the reference for a binding; for a generation record, the reference pinned by that digest, because the record, not the tag, decides |

`Hold` records which digest a container actively holds until its release. Both
the image listing's `used-by` column and the store's deletion/clear/volume
guards consult active holds: `DeleteImage` and `DeleteAllImages` refuse to
delete a held digest or any configured container's current or previous
generation, `ClearLayer` refuses to clear an orphan whose instance is held, and
`DeleteVolume` refuses while the instance is held.

Verified against the published `redis:8.10.3` image in
`TestFetchPublishedRedisImage` (Linux QEMU guest as root): `Entrypoint` is
`["docker-entrypoint.sh"]`, `Cmd` is `["redis-server"]`, `Env` includes
`REDIS_VERSION=8.10.3`, `WorkingDir` is `"/data"`, `ExposedPorts` is
`{"6379/tcp": {}}`, and there are no `Volumes`, `User`, or `StopSignal` fields.

<!-- source: internal/plugins/container/imagestore/resolve.go -- Resolve, resolveRecorded, resolveBound, unbound, readyAnswer, makeWritableFolder, makeVolumeFolder, makeFolder, checkInstance, checkVolume, requestReference -->
<!-- source: internal/plugins/container/imagestore/quota.go -- quotaOps, allocateProjectID, applyFolderCap, folderUsage, CheckStorageUsage -->
<!-- source: internal/core/projquota/quota_linux.go -- Probe, AssignProject, ReadProject, SetLimit, ReadUsage -->
<!-- source: internal/plugins/container/imagestore/imageconfig.go -- readImageConfiguration, parseImageConfiguration, checkProcessConfiguration -->
<!-- source: internal/plugins/container/imagestore/state.go -- engineLink, bindingKey, writeBinding, readBinding, generationRecord, generationEvent, generationEventsMax, appendGenerationEvent, readGeneration, writeFullGeneration, writeGeneration -->
<!-- source: internal/plugins/container/imagestore/fetch.go -- standing -->
<!-- source: internal/plugins/container/imagestore/fetch_steps.go -- present, bind, bindingNotRecorded -->
<!-- source: internal/plugins/container/imagestore/store.go -- Hold, isInstanceHeld, isLayerHeld, holders, ListImages -->
<!-- test: internal/plugins/container/imagestore/resolve_test.go TestResolveAbsentNamesReference, TestResolveAbsentReasons, TestResolveRefusesRequest, TestResolveReadyHandsFoldersAndConfiguration, TestResolveGenerationDecidesOverMovedBinding, TestUserIsHandedAsWritten, TestImageConfigurationRefusals, TestImageConfigurationOverBoundRefused, TestHoldNamesContainerInListing -->
<!-- test: internal/plugins/container/imagestore/state_test.go TestBindingKeyUsesReferenceDigest, TestBindingRecordRefusedWhenUnreadable, TestStoreWithoutEngineRefusesResolve -->
<!-- test: internal/plugins/container/imagestore/fetch_test.go TestFetchBindingRefusedKeepsImage -->

## Generations, update, rollback, and layer clear

`generations.go` manages generation transitions and writable-layer clearing:

- **`UpdateImage`**: validates the configured instance, fetches its configured
  reference synchronously through the serialized fetch queue (`fetchSync`,
  without the 20-second `FetchImage` answer cutoff). If the resolved digest
  matches `current`, it returns unchanged (`Changed: false, Restarted: false`).
  If it matches the retained `previous` digest, it refuses and names
  `ze update container image rollback name <container>` so prior writes in that
  generation's writable layer are never overwritten silently. Otherwise it
  transitions `current` to `previous`, appends an `update` event (retaining at
  most 20 events), writes the generation record **before** calling
  `RestartOnNewGeneration` (so a crash between the two starts into the new
  generation), and then calls `removeDisplacedLayer` to remove
  `layers/<instance>/<oldPrevious>` via staging when distinct and unheld.
  Displaced previous image deletion is left to `delete container image` because
  `container.EngineClient` exposes `StateGet`/`StatePut` without `StateList`.
- **`RollbackImage`**: requires a recorded `previous` generation whose image
  folder still carries a valid completion mark, swaps `current` and `previous`,
  appends a `rollback` event, writes the generation record **before** calling
  `RestartOnNewGeneration`, and restarts the container.
- **`ClearLayer`**: for a configured container, uses
  `StoreNotices.WithStoppedInstance` to stop the container (waiting for cleanup
  and `Hold` release), moves `layers/<instance>/<current>` into staging and
  removes it, recreates an empty folder with mode `0700` while leaving
  `volumes/` untouched, reapplies the configured writable-layer project-quota
  cap (default `256` MiB) outside `withRoot` via `applyFolderCap`, and restarts
  the container only if it was running beforehand and the clear succeeded. For
  an unconfigured (orphan) container, it refuses if held, removes
  `layers/<instance>` via staging, and recreates no folder.

<!-- source: internal/plugins/container/imagestore/generations.go -- fetchSync, UpdateImage, removeDisplacedLayer, RollbackImage, ClearLayer -->
<!-- source: internal/plugins/container/supervise.go -- WithStoppedInstance -->
<!-- source: test/container/container-image-update-rollback.ci -- update no-op, generation transition, separate writable layer, and rollback with prior writes intact -->
<!-- source: test/container/container-layer-clear.ci -- clear container layer wipes writable layer, restarts container, preserves volume -->
<!-- source: test/container/container-volume-survives-update.ci -- volume data survives update and rollback -->
<!-- test: internal/plugins/container/imagestore/generations_test.go TestUpdateWritesGenerationBeforeRestartAndRetention, TestRollbackImageAndRefusals, TestGenerationSwitchAndEventCap, TestClearLayerConfiguredAndOrphan -->

## Deletion, capped volumes, and store totals

`delete.go` implements image removal, volume listing and deletion, and store
totals:

- **`protectedImages`**: combines active runtime `Hold`s and every configured
  container's `current` and `previous` generations. It fails closed if any
  generation record cannot be read.
- **`DeleteImage`**: refuses a digest held by `protectedImages`, naming the
  container and generation (`current`, `previous`, or `held`). Otherwise moves
  `images/sha256-<hex>` into `staging/` via `moveToStagingAndRemove`, removes
  it, and calls `clearDeletedImageIssue` to forget any failed fetch row and
  clear its report-bus issue.
- **`DeleteAllImages`**: removes every image not in `protectedImages` (listing
  protected digests under `kept`), calls `emptyBlobsViaStaging` when the fetch
  queue is idle, and clears report-bus issues for deleted images.
- **`ListVolumes`**: merges configured volumes (`in-use`, with configured size
  in bytes) and on-disk directories under `volumes/<instance>/<volume>/` not
  declared in config (`orphan`), sorted by instance then name, computing `used`
  via `folderUsage` (`projquota.ReadUsage` when project quota is enforced and
  the folder carries a project ID, falling back to iterative symlink-safe
  `dirSize` otherwise).
- **`DeleteVolume`**: refuses a volume still declared in config naming
  `delete container instance <inst> volume <vol>`, refuses while the instance
  holds an active runtime `Hold`, removes the orphan volume via
  `moveToStagingAndRemove` (reporting `dirSize`), and removes the parent
  `volumes/<instance>` folder if empty.
- **`StoreTotals`**: returns `path`, filesystem `total`/`free`/`reserve` from
  `readSpace`, `CapsEnforced` live from `projquota.Probe`, and per-instance
  writable layers with `used` computed by `folderUsage`.

<!-- source: internal/plugins/container/imagestore/delete.go -- moveToStagingAndRemove, dirSize, protectedImages, DeleteImage, DeleteAllImages, clearDeletedImageIssue, emptyBlobsViaStaging, ListVolumes, DeleteVolume, StoreTotals -->
<!-- source: internal/plugins/container/imagestore/quota.go -- allocateProjectID, applyFolderCap, folderUsage, CheckStorageUsage -->
<!-- source: test/container/container-image-delete-in-use-refused.ci -- delete refuses current/previous generations and delete-all keeps them while removing unused images -->
<!-- source: test/container/container-volume-delete.ci -- volume list in-use/orphan transitions, declared volume refusal, orphan volume deletion -->
<!-- test: internal/plugins/container/imagestore/delete_test.go TestDeleteImageAndDeleteAllProtection, TestDeleteAllImagesFailsClosedWhenStateUnreadable, TestStoreTotalsReportsCapsNotEnforcedAndLayers -->
<!-- test: internal/plugins/container/imagestore/volumes_test.go TestVolumesSurviveUpdateAndRollback, TestListAndDeleteVolumes -->
<!-- test: internal/plugins/container/imagestore/quota_test.go TestAllocateProjectIDSkipsUsedIDs, TestApplyFolderCapAssignsAndResizes, TestClearLayerReappliesCap, TestStoreTotalsAndVolumesReportQuota, TestCheckStorageUsageReportsFullFolders -->

## Doctor codes

The plugin registers the store's codes beside the runtime's, from its own
package (`registerContainerDiagnosticCodes`), so a build without `ze_container`
holds none of them. The six codes of a fetch's failures are also declared as
event codes (`registerStoreEventCodes`), after their explanations. The five
storage-cap codes are registered on every platform alongside the store codes.

| Code | Problem | Reported by |
|------|---------|-------------|
| `doctor-container-store-unwritable` | The store folder is absent, on a read-only filesystem, cannot be written, or is open to group or others | The runtime check `container-store`, from the store's `CheckStore`: no data directory, an absent root, a symbolic link, not a folder, another owner, access for group or others, or a non-mutating writability failure (`checkStoreWritable`: `Fstatfs` `ST_RDONLY` + `Faccessat` `W_OK` on Linux; `Access` on non-Linux). Also the WARN line of a start whose preparation failed |
| `doctor-container-store-full` | The data filesystem is below the store's reserve | The runtime check `container-store`, as a warning, from the store's `CheckStoreSpace`, for a root `CheckStore` accepts: the free bytes, the reserve and `ze delete container image all`. A space that cannot be read (statfs failed, a filesystem of zero bytes, a byte count past 64 bits) is the same warning, with `ze show system kernel-log`, never no finding. The reserve is read by `readSpace`, the one reading a fetch refuses on (`doctor-container-fetch-no-space`) |
| `doctor-container-kernel-quota-unavailable` | The kernel was built without `CONFIG_QUOTA` | The post-config kernel capability enrolment `container-quota` (order `791`, `CONFIG_QUOTA`), from `sysctlPresence(kernelcap.ProcPath("sys", "fs"), quotaSysctlDir)` when `/proc/sys/fs/quota` is absent with an enabled container in config. Refuses start/validate/reload |
| `doctor-container-kernel-quota-unknown` | Ze cannot determine whether the kernel was built with `CONFIG_QUOTA` | The same `container-quota` enrolment when `/proc/sys/fs` cannot be read (warning) |
| `doctor-container-storage-quota-unavailable` | The data directory filesystem does not enforce ext4 project quotas | The post-config host check `container-storage-quota` (order `792`), from `checkStorageQuotaDir(storageQuotaDataDir(), storageQuotaProbe)` when `projquota.StateNotEnforced` or `StateNoFeature` is returned with an enabled container in config. Error naming `export ZE_DATA_DIR=<ext4-with-prjquota>` |
| `doctor-container-storage-quota-unknown` | Ze cannot determine whether the data directory enforces ext4 project quotas | The same `container-storage-quota` check when `dataDir` is empty (without probing `"."`), ancestor `os.Stat` fails, or `projquota.Probe` returns `StateUnknown` or `StateUnspecified` (warning naming `export ZE_DATA_DIR=<ext4-with-prjquota>`) |
| `doctor-container-storage-full` | A container writable layer or persistent volume is at or above 90% of its hard project-quota cap | The runtime check `container-storage-usage` (order `812`), from `StoreUsageChecker.CheckStorageUsage`, as a warning naming the instance (and volume), the usage and the cap in MiB, and the fix. For a layer: `set container instance <inst> storage <MiB>` with the value to set, `ze request container restart name <inst>` when a larger cap is configured but not applied, or `ze clear container layer name <inst>` when no larger cap helps. For a volume: `set container instance <inst> volume <vol> size <SIZE>` |
| `doctor-container-registry-unreachable` | A fetch got no usable answer from the registry: it could not be reached, or its certificate was refused | Raised on the report bus at warning severity by `reportFetchOutcome` (`fetch.go`), cleared on code change, success, or image deletion (`delete.go`) |
| `doctor-container-registry-auth-refused` | The registry refused the credentials or the access | Same report-bus lifecycle |
| `doctor-container-image-not-found` | The registry holds no such image or tag | Same report-bus lifecycle |
| `doctor-container-image-digest-mismatch` | A manifest, a configuration or a layer did not match its digest or size | Same report-bus lifecycle |
| `doctor-container-image-refused` | An image was refused: an unsafe entry, a bound, a type, no entry for this platform | Same report-bus lifecycle |
| `doctor-container-fetch-no-space` | A fetch was refused for lack of space | Same report-bus lifecycle |

The two findings of `container-store` differ in severity on purpose. An
unusable root is an error: no image can be fetched and no container can
start on a new image. A filesystem below the reserve is a warning: the
images the store holds still serve their containers, and only a fetch of an
image the store does not hold is refused, as `ze doctor` warns below 5% free
on the config filesystem. The space is read only once the root is usable:
an unusable root is already the error, and its path may name no folder.

`container-storage-usage` warns from 90% of the cap, not at the cap. The kernel
releases what a refused write reserved, so a container whose writes are refused
can sit just below its cap, and a check for a full folder would say nothing. The
cap the kernel enforces is still the whole configured size. The message is
"nearly full" below the cap and "reached its storage cap" from the cap up:

```
container app writable layer is nearly full (92 of 100 MiB)
container app volume data reached its storage cap (64 of 64 MiB)
```

The usage is rounded down to one decimal, so it never reads as the cap while it
is below it. The check has a limit: one large write to a very small cap can be
refused while the folder is below 90%, and that refusal gives no warning.

For a writable layer the fix is a larger cap when one helps, because that keeps
the container's data. `largerLayerCap` proposes twice the configured `storage`,
and doubles again while the usage would still be at 90% or more. Two bounds
apply: the largest `storage` value (`1048576` MiB), and the free space above the
store's reserve (`readSpace`) added to the larger of the usage and the kernel's
limit. The usage is the larger one when the cap was lowered under the data.
Several layers near their
caps are each judged against the same free space. When the free space cannot be
read, that bound is left out: a cap larger than the disk does no harm, and a
failed reading must not lead to the command that deletes data.

A changed `storage` restarts a running container on the same writable folder, so
what it has written stays. The kernel's limit changes only at a start. When it is
near-full and the configured `storage` already takes the usage below 90%, the
answer depends on whether the container is held (`Hold`: it is starting, running
or stopping):

| Container | Answer |
|-----------|--------|
| Held | The fix is `ze request container restart name <inst>`, and the message adds `a cap of 200 MiB is configured and applies when the container restarts` |
| Not held | No finding. A stopped container writes nothing, and its next start applies the cap |

`layerFindings` reports at most one writable layer for each container:

| Container | Layer reported |
|-----------|----------------|
| Configured | Only the layer of the current image generation, read from the generation record. Nothing writes the retained previous layer, and neither fix reaches it |
| Configured, with no generation record | None. No layer is current, `ClearLayer` clears nothing, and the next start writes the record |
| Not configured | The layer that uses the largest part of its cap, because `clear container layer name` removes all of them |

The record is read only for a layer near its cap. A record that cannot be read is
an error of the check, never a missing finding.

The fix is `ze clear container layer name <inst>` only when no larger cap helps.
The message then gives the reason and what the command deletes:

| Reason | What the message adds |
|--------|-----------------------|
| The largest `storage` value would still leave the layer at 90% or more, or is already set | `its cap cannot go high enough, because the largest storage value is 1048576 MiB` |
| Too little free space above the reserve | `its cap cannot go high enough, because the data filesystem has too little free space` |
| The configuration has no such container: setting its storage would create a partial one | `its cap cannot be raised, because the configuration has no container app` |

Each ends with "Clearing the layer deletes everything the container has written
there".

<!-- source: internal/plugins/container/doctor_store.go -- storeDiagnosticCodes, registerStoreEventCodes, storeDoctorChecks, answerStoreUsable, answerStorageUsage, writeLayerRemedy, writeFlooredMiB, storeFinding -->
<!-- source: internal/plugins/container/imagestore/quota.go -- storageNearCap, CheckStorageUsage, layerFindings, layerFuller, isCurrentLayer, largerLayerCap -->
<!-- source: internal/plugins/container/config.go -- instanceConfigEqual -->
<!-- test: internal/plugins/container/imagestore/quota_test.go TestCheckStorageUsageReportsFullFolders, TestCheckStorageUsageReportsOneLayerPerContainer, TestCheckStorageUsageProposesALargerCap -->
<!-- source: internal/plugins/container/kernelcap_linux.go -- capabilityQuota, quotaProbe, sysctlPresence -->
<!-- source: internal/plugins/container/doctor_host_linux.go -- registerHostDoctorChecks, checkContainerStorageQuota, checkStorageQuotaDir -->
<!-- source: internal/plugins/container/storeseam_operations.go -- StorageUsageFinding, NoLargerCap, StoreUsageChecker -->
<!-- source: internal/plugins/container/imagestore/store.go -- CheckStore, CheckStoreSpace -->
<!-- source: internal/plugins/container/imagestore/fetch_steps.go -- readSpace, storeReserve -->
<!-- test: internal/plugins/container/doctor_store_check_test.go TestStoreDoctorCheckAnswersTheStoresRefusal, TestStoreDoctorCheckReportsTheReserve, TestContainerStorageUsageDoctorCheck -->
<!-- test: internal/plugins/container/kernelcap_linux_test.go TestContainerQuotaCapabilityStates -->
<!-- test: internal/plugins/container/doctor_host_linux_test.go TestContainerStorageQuotaDoctorCheck -->
<!-- test: internal/plugins/container/imagestore/space_test.go TestCheckStoreSpaceAnswersTheReserve -->
<!-- source: internal/plugins/container/register.go -- registerContainerDiagnosticCodes -->
<!-- test: internal/plugins/container/doctor_store_test.go TestStoreDiagnosticCodesRegisterFromThePlugin -->

## State keys

The store keeps small records in the daemon's state store, through the SDK
state calls, under three keys the store package grants the plugin
(`statestore.RegisterPluginKeys`). Images, layers and volumes are folders on
the data directory, never keys.

| Key | Holds |
|-----|-------|
| `meta/container/binding/{reference-digest}` | JSON `reference` (the whole form) and `digest`: the digest one image reference is bound to. The key carries the SHA-256 of the whole reference, because a reference holds a slash and a key parameter matches one path segment; the short and the whole spelling share it. Written by every fetch that ends with the image in the store |
| `meta/container/generation/{container}` | JSON `reference`, `current`, optional `previous`, and newest 20 `events` (`time`, `action` in `start`/`update`/`rollback`/`switch`, optional `from`, `to`, `reference`). Records written without `previous` or `events` decode cleanly |
| `meta/container/project-id` | The counter the next storage project id comes from |

<!-- source: pkg/zefs/keys.go -- KeyContainerBinding, KeyContainerGeneration, KeyContainerProjectID -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| `ze doctor` warns when a container's writable layer or volume reaches 90% of its storage cap, not only at the cap | A check that reports only a folder at or above its cap | plan/records/ruling-container-storage-warning-at-90-percent.md | 2026-12-24 |
| For a container's writable layer near its cap, `ze doctor` proposes a larger cap first, and the command that clears the layer only when a larger cap is not possible | A fix line that deletes the container's data while a larger cap would clear the warning | plan/records/ruling-container-storage-larger-cap-first.md | 2026-12-24 |
