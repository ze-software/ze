# Patching the Go Standard Library

How Ze changes one file of a Go standard-library package at build time,
without a fork of the toolchain and without a copy of the package in the tree.

**Status: built.** The generator (`internal/le/go/stdpatch/gen`), the patch, `./le go stdpatch goroot`, le's activation at its root handler and the launcher's bootstrap route exist. The step 1a stamp refusal, the vendor stamps and their refusal in `./le setup install`, `./le go patch-stamps check` in both `./le verify` modes, the EAP-TLS marker reference and ticket suppression, and the ze-setup refusal are built, and so are the QEMU guest profiles, the two Dockerfiles, the CI steps and `./le scratch clean` keeping the trees. Each route has run under the patched tree: a QEMU guest run, the CI runs qemu-nightly 39402173269, CodeQL 39576850399 and govulncheck 39407444997, and a `docker build -f deploy/docker/Dockerfile` on 2026-10-21. Every ze build compiles against the patched standard library, because the EAP-TLS authenticator references the marker constant. The design record is `plan/learned/032-ike-eap-rfc-defects.md` (spec-ike-eap-rfc-defects, D2).

## Why Ze needs it

RFC 5216 Section 2.1.1 says: "If the peer's sessionId is null or unrecognized by
the server, the server MUST choose the sessionId to establish a new session."
Ze's EAP-TLS authenticator runs on `crypto/tls`. In go1.27.3, `crypto/tls` sets
the ServerHello session_id only when it resumes a session, where it echoes the
client's id. A TLS 1.2 full handshake therefore sends an empty session_id, and
the server chooses no sessionId.
<!-- source: internal/core/eap/eap_tls.go -- newTLSMethod -->

The public API of `crypto/tls` has no hook for the ServerHello session_id. The
value is a field of an unexported struct, set inside an unexported method. Only
a change to the package source can set it. The owner chose that route on
2026-10-14, pointing to Vincent Bernat's article
(<https://vincent.bernat.ch/en/blog/2026-go-netip-addrto6>) as the way to do it.

## The runtime traceback patch

The set holds a second patch,
`internal/le/go/stdpatch/patches/runtime-traceback-hexdump-off-stack.patch`,
which fixes a hang in the Go runtime itself. It affects only binaries built with
`-race` (and, by the same route, msan and asan), so it matters to Ze's tests,
not to a shipped binary.

In go1.27.3, `racecall` (`src/runtime/race_arm64.s`) moves SP to the system
stack and calls the race runtime without changing `g`. A SIGQUIT that lands
there traces the user goroutine from a PC inside C code. The unwinder prints
`unknown pc` and calls `tracebackHexdump` (`src/runtime/traceback.go`), which
clamps its range to the goroutine's stack. The SP is not on that stack, so the
range is inverted and `hexdumpWords(lo, hi-lo, ...)` gets a wrapped length:
`fatal error: unsafe.Slice: len out of range`, then `panic during panic`. The
second traceback starts the same goroutine from its saved state, whose SP the
scheduler cleared when it resumed the goroutine, and faults: the process spins
for ever on darwin and is killed by SIGSEGV on linux, and the dump stops after
its first goroutine. `TestSIGQUITDumpDrainsAfterInit` in
`internal/core/crashlog` met it under `-race`. The patch returns from
`tracebackHexdump` when `hi <= lo`, which is what go1.25's end-address
`hexdumpWords` did, apart from an empty line it printed; the length form came
with CL 681375 in go1.26.

golang/go master has the same code on 2026-11-15. It is reported upstream as
[golang/go#83101](https://github.com/golang/go/issues/83101), with the same
guard and a runtime test proposed in
[golang/go#83102](https://github.com/golang/go/pull/83102). When the pinned
toolchain carries a fix, the patch is deleted. The patch file's own header
still reads "not yet reported": its text is part of the key that names the
patched GOROOT, so it is corrected with the next toolchain bump, which changes
that key anyway. No Ze code references the patch, so it carries no marker file
and no guard: a build without it differs only in a SIGQUIT dump under `-race`.

## The idea, and where Ze departs from the article

The article changes the standard library for one build with `go build -overlay`:
a JSON file maps a GOROOT source file to a patched copy, and the go command
compiles the copy in its place. Ze keeps the idea: the change is a diff applied
at build time to the toolchain in use, with no fork and no copy in the tree, and
a Go release that moves the patched code makes the build refuse.

Ze does not keep the delivery. An overlay is read by the go command only.
Tools built on `golang.org/x/tools/go/packages` ask `go list` for the file names
and then open each file from disk. Ze runs two of them as gates
(golangci-lint through `./le go lint`, govulncheck through
`./le verify deps vulnerability`). Probed with go1.27.2 on 2026-10-14, with the
overlay in `GOFLAGS`:

| Tool | Result |
|------|--------|
| `go vet`, `go build`, `go list -compiled` | the overlay is read |
| golangci-lint 2.14.0 | `open /usr/local/go/src/crypto/tls/zz_ze_server_session_id.go: no such file or directory (typecheck)` |
| staticcheck | the same error |
| govulncheck | the same error, while loading packages |

Moving the patch's new constant into the replaced file does not help: these
tools read the unpatched copy on disk, where it is not defined either. So Ze
puts the patched files on disk, in a GOROOT of its own.

## The mechanism: a patched GOROOT

The generator builds a directory that is the toolchain's GOROOT with the patched
files changed, and every Go command that compiles Ze runs with `GOROOT` set to
it. Every tool reads that directory as it reads any GOROOT.

The directory is made of links, so it costs little:

- Every top-level entry other than `src` (`bin`, `pkg`, `lib`, `VERSION`, and the
  rest) is a symlink to the real one. The tree runs the real go binary and the
  real prebuilt tools.
- Under `src`, every directory is a real directory and every file is a symlink
  to the real file. A symlinked directory would not do: the go command does not
  follow one when it expands `std` or `...`, and a tree that linked whole
  directories answered `go list std` with 2 packages instead of 383.
- Some files are real copies. The go command refuses to embed a symlink
  ("cannot embed irregular file"), so every file a `//go:embed` pattern in `std`
  or `cmd` names is copied (44 files, 2.9 MiB on go1.27.2). `cmd` counts because
  the go command builds some of its tools from `src/cmd` on demand. The patched
  file and the file the patch adds are real too.

On go1.27.2 the tree is 30 MiB. Symlinks are used rather than hard links, because
Linux refuses a hard link to a root-owned GOROOT file that the user does not own.

## The layout

| Part | Location | Role |
|------|----------|------|
| The patch | `internal/le/go/stdpatch/patches/<name>.patch` | A git unified diff with paths relative to GOROOT (`a/src/crypto/tls/handshake_server.go`). Its leading text, which `git apply` skips, names this page, quotes the requirement, and carries the review stamp `Ze-Reviewed-Against: go1.27.5` (see "The review stamp") |
| The generator | `internal/le/go/stdpatch/gen` | Builds the patched GOROOT for one toolchain. It imports only the standard library, so it compiles under the unpatched GOROOT, before any tree exists. `internal/le/go/stdpatch/goroot` is its bootstrap entry, which the routes that run before le exists start with `go run` |
| The output | `cache/stdpatch/<key>/goroot` | The tree, keyed by a SHA-256 over a layout version, the `go version`, the real GOROOT path, the patch, and each original GOROOT file. The path is in the key because every symlink names an absolute path into that GOROOT and `cache/` is shared by every checkout |
| The activation | `gen.Activate` | Answers the tree and sets the three values of "What a build sets" in the calling process's environment. le's root handler calls it before any command runs. It records the caller's three values first, and `gen.CallerEnvironment` gives them back, with any patched tree removed, to a program `le exec` starts outside a checkout |
| The command | `./le go stdpatch goroot` (`internal/le/go/stdpatch`) | Prints the tree path for this checkout's toolchain, for plain `go` commands and editors, and for the routes that run before le exists |
| The stamp check | `./le go patch-stamps check` (`internal/le/go/patchstamps`) | Compares every review stamp, standard-library and vendor, with the version it names. `./le verify` runs it in both modes. It is a package of its own because the generator imports only the standard library |

The patch is stored as a diff, not as a patched copy of the file. A copy belongs
to one Go version, so a toolchain bump would silently compile old upstream code.
A diff applies to the GOROOT file of the toolchain in use, or refuses.

The generator does this, each time:

1. Find the real GOROOT with `go env GOROOT`, under the same environment as the
   build, with the toolchain pin from `go.mod`. When the pin names another
   version than the go on PATH, the go command runs the pinned toolchain, whose
   GOROOT is under `GOMODCACHE`. An inherited `GOROOT` that points into
   `cache/stdpatch/` is ignored, so the generator never depends on the trees it
   built.
   The go it runs is the first one on `PATH` with its links resolved. A tree's
   `bin` is a link to the real toolchain's, and a go started through that link
   on macOS finds the tree as its root, because the path it reads for itself
   is the unresolved one. It still receives its `PATH` name as `argv[0]`, so a
   version manager whose go shim links to one dispatcher, such as mise, runs go
   rather than itself; go finds its root from the file it runs, not `argv[0]`.
2. Read each patch's review stamp and compare it with the `go version` of step 1.
   A difference stops here with an error that names both versions, the patch
   file, and the section "When the Go version changes", before any tree is built
   and even when the diff would still apply. A patch with no stamp stops the
   same way. The error ends with the command to run after the repair,
   `./le go stdpatch goroot`.
3. When the real GOROOT of step 1 already carries every patch, answer that
   GOROOT itself and build nothing. This is the QEMU nightly's guest, whose only
   Go is a copy of a tree: there is nothing left to apply, and a build would
   walk the whole Go source over the share at every `le` start and then refuse.
   The answer comes from what the patches produce, never from the marker file
   alone: every file a patch adds holds exactly the patch's text, and every
   hunk's resulting lines, context included, are in the file it changes while
   the lines it replaces are not. Line numbers are not compared, because
   `git apply` does not hold a hunk to them either: the `crypto/tls` hunk lands
   seven lines below the ones it names on go1.27.5. A GOROOT with some of the
   patches, or with one changed line among those the hunks name, goes on to the
   next step, and so does a patch whose hunks do not show all it does (a file
   mode, a rename, a deletion). A change elsewhere in a patched file is not
   seen, here or by `git apply`; the review stamp vouches for the upstream text.
   An added file that is there but cannot be read is an error. The check reads
   the patches and the files they name, and starts no process: that guest has
   no git.
4. When `cache/stdpatch/<key>/goroot` exists and its `VERSION` or `src/go.mod`
   link names nothing on this machine, remove that one key directory, so the next step
   builds it again; otherwise, when it exists, answer it. A tree goes dead when
   its GOROOT goes, such as a package manager replacing the toolchain in place,
   and a dead tree breaks every go command that reads it. Only the build's own
   key is judged. A tree at any other key is never removed, only ignored: the
   key holds the GOROOT path, so another key may belong to another machine that
   shares the cache, whose links name nothing here and everything there. A QEMU
   guest that judged every key once deleted the host's live tree over 9p. The
   walks of the checkout that read Go files skip `cache/` instead
   (`ai/DOCS-TO-CODE.md`'s generator). A directory still being built (`tmp-*`)
   is never a key, so it is never judged.

5. Otherwise build the tree in a new directory under `cache/stdpatch/`, run
   `git apply` in it with `GIT_CEILING_DIRECTORIES` set so that git does not find
   the Ze repository, and check that `go list std cmd` under the new tree answers
   the same packages as under the real GOROOT. Either listing returning no
   packages is an error even when its subprocess exits zero: two empty answers
   cannot certify a standard library. The error names the toolchain and the
   command to rerun after repairing it. Only a valid comparison permits renaming
   the directory to the key. The rename makes two sessions that race produce one
   result: the session that loses deletes its own directory and answers the winner's. The generator
   needs `git` wherever it runs. Every directory of the tree, the key directory
   included, is mode 0755, because a process of another user must reach the tree
   the builder wrote: under `./le test qemu netns` the root-built guest tree is
   read by the uid 1000 `le test fixture` that ze forks as a plugin. A key
   directory only its builder could enter read as absent to that child, which
   then rebuilt the whole tree on every launch and dialled back after the
   daemon's 30 second connect-back wait had expired.
6. When `git apply` refuses, stop with an error that names the Go version, the
   patch file, git's output, and the section "When the Go version changes", and
   that ends with the command to run after the repair. A git that could not be
   started is a different error, which asks for git and not for a review. No
   caller builds without the tree after either error.
<!-- source: internal/le/go/stdpatch/gen/carried.go -- carriesPatches, appliedTo, patchHunks -->
<!-- source: internal/le/go/stdpatch/gen/tree.go -- dropDeadTree -->
<!-- source: internal/le/go/stdpatch/gen/tree.go -- listStdlib, sameStdlib -->
<!-- source: internal/le/doc/index/docstocode.go -- skipPaths -->

`./le scratch clean` reports the size of each tree and keeps every live
one, because a build in another session may be running under it. It drops only
what no build can use: a tree at ANY key whose `VERSION` or `src/go.mod` link
names nothing on this machine (`gen.DeadTree`), and a `tmp-*` staging directory
more than three hours old, which a killed build left. A build judges only its
own key, because it also runs in a QEMU guest where the host's links name
nothing; scratch clean is an operator's command on the machine that owns the
cache, and the guest's tree directory is a tmpfs of its own.
<!-- source: internal/le/scratch/cacheclean.go -- patchedTrees, judgePatchedTree, stagingIdleAge -->

## What a build sets

Three settings select the tree, and each one is needed. All three come from one
answer of the generator:

| Setting | Why |
|---------|-----|
| `GOROOT=<tree>` | the patched source on disk, for the go command and every tool |
| `GOTOOLCHAIN=local` | a toolchain switch sets `GOROOT` to the toolchain it switches to, which would drop the tree. The pin still holds, because the tree was built from the pinned toolchain |
| `<tree>/bin` first on `PATH` | a tool that starts `go` itself (golangci-lint, staticcheck, govulncheck, CodeQL) must find the same go |

Under the tree, `go version` reports the real toolchain's version, so
govulncheck matches standard-library advisories against the right release.

## Every build gets the tree

Inside le there is one producer, le's own process environment. Many le actions
build a child environment from `os.Environ()` and run a plain `go`, without
going through the toolchain package, so a setting made per command would miss
them. le therefore sets the three values once, where it starts, and every child
inherits them:

- le's root handler `run`, the entry of every le command and native hook, calls
  `gen.Activate` before it dispatches. That call answers the tree and sets
  `GOROOT`, `GOTOOLCHAIN=local` and the `PATH` entry with `os.Setenv`. A le
  started by le finds the entry already first and does not add it twice.
- A plain `go` started by le then resolves to `<tree>/bin/go`, because
  `exec.Command` looks the name up on le's current `PATH`, and every
  `os.Environ()` child holds the three values. The toolchain package
  (`internal/le/go/toolchain`) declares none of them again: its environment
  inherits them with the rest of the process environment.
- The tracked build gate refuses ambient `GOFLAGS` and workspaces on purpose, by
  appending its own settings to the inherited environment. It removes no
  `GOROOT`, `GOTOOLCHAIN` or `PATH`, so it inherits the tree like every other
  site.
- When the generator refuses, a le that is already built still dispatches: the
  hooks, the commit flow and `./le go stdpatch goroot` keep working. The three
  values are left unset. Every action that compiles through the toolchain
  package (unit tests, lint, `./le build`, interop image builds, perf, the
  vulnerability scan) refuses with the generator's error, and any other command
  that compiles a package linking `internal/core/eap` fails at the guard below.
  Nothing else refuses.
- A le that does not exist yet cannot be built: a candidate build of a new
  HEAD, a `./le --name` build, or the first build on a fresh checkout or for
  another platform links the guarded package, and the generator refuses first.
  A refused candidate is never published: `./le` reports it once and keeps
  running the newest build in `bin/builds/`. On a checkout with no build at all
  the hooks that run through `./le` fail too. The repair needs no le: it is a
  plain edit of the patch file, described in "When the Go version changes",
  and the commit that lands it changes the input key, so the next `./le` call
  builds le.
<!-- source: internal/le/register.go -- run -->
<!-- source: internal/le/repo/compiles/repositorytrackedbuild.go -- goEnv -->

Outside le, each route runs the same generator itself:

- The `./le` launcher script builds `cmd/ze` with the `ze_le` tag before le
  exists, and that binary links the EAP-TLS authenticator. The script runs the
  generator with `go run`, then builds that one command under the tree. Both
  steps drop any `GOOS`, `GOARCH` or per-architecture setting the caller
  exported, because le and the generator run on this host: a tool shim starts
  the launcher from inside a cross-target run, such as golangci-lint under
  `GOOS=linux`, and the tool le exec then starts still gets the caller's target.
- `ze appliance build`, in the ze-setup binary, runs the gokrazy build without
  le. It cannot activate the tree: ze-setup ships, and a shipped `ze` never
  links an `internal/le` package (`docs/architecture/core-design.md`). The
  function that prepares gok's environment therefore activates nothing. It
  refuses, before it changes any setting, unless `GOROOT` is set,
  `GOTOOLCHAIN=local`, the first `go` on `PATH` is `$GOROOT/bin/go`, and the
  marker file the patch adds exists under `$GOROOT`. It checks the file by
  name and imports nothing from le. The refusal ends with the command line to
  run:

  ```
  GOROOT="$(./le go stdpatch goroot)" && export GOROOT GOTOOLCHAIN=local PATH="$GOROOT/bin:$PATH" && ./bin/ze-host appliance build <name>
  ```

  It also names `./le build gokrazy <gok args>`, the le route. Every route
  through le passes by inheritance: `./le build gokrazy`, and the le tests that
  run `ze appliance build` as a child.
- A QEMU guest or a container has its own GOROOT, so it runs the generator in
  the guest or the build stage and exports the three values. A QEMU guest
  shares the checkout over 9p, so it first mounts a guest-only tmpfs over
  `cache/stdpatch/`: a tree linked into the guest's GOROOT never reaches the
  host's cache (`guestPatchedTree` in `internal/le/test/qemu/run.go`). The
  nightly's `test qemu all` guest runs Ze's own image, which has no Go and no
  git: its command names a copy of the tree, links followed, as `GOROOT` and
  first on `PATH`, and every `le` there answers that copy (step 3 above). The CI workflows
  that run go directly export the three values in a step of their own. In a
  job that also runs `./le`, the generator runs only after `./le` has run once:
  the generator creates `cache/` as a real directory when nothing linked it
  yet, and the launcher's `ensure_cache_link` moves a real `cache/` aside, so
  the exported GOROOT would name a tree that is gone. CodeQL selects the tree
  with `./le go stdpatch goroot` for that reason, and qemu-nightly runs the
  generator after its `./le build host-driver run` step.
  `TestPatchedGOROOTSurvivesTheLauncherCacheLink`
  (`internal/le/workflowcheck`) refuses a job that breaks the order.
<!-- source: le -- build_le, ensure_cache_link -->
<!-- source: internal/le/workflowcheck/stdpatch_cache_link_test.go -- TestPatchedGOROOTSurvivesTheLauncherCacheLink -->
<!-- source: internal/appliance/cmd_build.go -- SetGokGoEnv -->

`./le rfc record` still compiles a deliberately broken copy of a
repository file through `-overlay`. That overlay names only the repository file,
and the standard library comes from `GOROOT`, so the two never meet.
<!-- source: internal/le/test/overlay/overlay.go -- Write -->

The spec lists every site. A missed site cannot ship an unpatched binary that
links the EAP-TLS authenticator (`internal/core/eap`), because of the guard
below. A binary that does not link it builds without error and without the
patch.

## The guard: an unpatched build does not compile

The patch also adds a file to the package. That file declares one exported
constant. For the `crypto/tls` patch the spec names it
`tls.ZeServerChoosesSessionID`. The Ze code that depends on the patch references
the constant. A build under an unpatched GOROOT then stops with:

```
undefined: tls.ZeServerChoosesSessionID
```

The comment at the reference names this page. So a binary that carries the
dependent code is built with the patch, or it is not built. A lint or
vulnerability run under an unpatched GOROOT fails the same way, so no gate
passes over code it did not see.

Three more checks cover what the constant cannot:

| Check | Catches |
|-------|---------|
| The constant | Any build without the tree: CI, a Dockerfile, a developer, a missed site |
| A test of the patched behavior | A tree that adds the constant but not the change |
| The generator's refusal when `git apply` fails | A Go version whose file no longer matches the patch |
| The review stamp | Any Go version other than the one the patch was reviewed against, even when the diff still applies |

Two other guards were rejected. A test alone proves its own build, never the
binary that ships. A runtime self-check makes plain builds work, but it ships a
broken binary that fails at the operator's site instead of at build time.

## Plain `go` and gopls

A plain `go build` or `go test` of a package that links the dependent code fails
with the error above. To use plain commands, set the three values in the shell:

```
export GOROOT="$(./le go stdpatch goroot)"
export GOTOOLCHAIN=local
export PATH="$GOROOT/bin:$PATH"
```

gopls sees the patch when it starts with that environment: gopls v0.23.0, run
under the tree, reported no error at the constant. A gopls daemon shared between
editors keeps the environment of whichever client started it. Started from a
shell without the tree, it reports `undefined: tls.ZeServerChoosesSessionID` at
the reference, while navigation, definitions and references still work. Start the daemon from a shell that has the three exports, or expect
that one diagnostic.

`./le exec gopls` does the exports for you: run from inside the checkout, it
starts gopls with the three values le activated, and run from anywhere else, it
starts gopls with the caller's own GOROOT (`docs/guide/developer-setup.md`,
"Tool caches").
<!-- source: internal/le/exec/exec.go -- programEnvironment -->

## The review stamp

A clean `git apply` proves only that the lines around the change did not move.
Upstream can fix the defect, or change what the function does, in lines the
diff never touches, and the patch would then apply over code nobody read. So
each patch records the version it was reviewed against, in its leading text, and
any other version refuses whether or not the diff applies:

| Patch | Stamp | Compared with |
|-------|-------|---------------|
| standard library, `internal/le/go/stdpatch/patches/` | `Ze-Reviewed-Against: go1.27.5` | the `go version` the tree is built from |
| vendored module, `internal/le/vendorpatch/patches/` | `Ze-Reviewed-Against: <module path> <version>`, for example `github.com/vishvananda/netlink v1.3.1` | the module's line in `vendor/modules.txt` |

A patch with no stamp, or a vendor stamp naming a module the vendor directory
does not hold, refuses the same way: nobody can say it was reviewed. Three places
refuse. The generator refuses a standard-library stamp before it builds a tree
(step 2 above). `./le setup install` re-vendors into an owned staging directory,
then checks each vendor stamp and applies every patch there. A new module
version stops before patching or replacing the current `vendor/`. It reads the
stamp before it asks git whether the patch is already applied, because an
applied patch with a stale stamp is still unreviewed, and it refuses a patch
file that is missing rather than skipping it. Each refusal ends with the
command to run after the repair. And
`./le go patch-stamps check` compares every stamp of both kinds, standard-library
stamps against the version `go.mod` pins as well as the one in use; `./le verify`
runs it in both modes, so a stale stamp turns the verification red.
<!-- source: internal/le/vendorpatch/stamp.go -- CheckStamp -->
<!-- source: internal/le/setup/install.go -- applyVendorPatches -->
<!-- source: internal/le/go/patchstamps/patchstamps.go -- checkPatchStamps -->

## When the Go version changes

The current Go floor is 1.27.5, which fixes six standard-library
vulnerabilities, among them
[GO-2026-7052](https://pkg.go.dev/vuln/GO-2026-7052) and
[GO-2026-7051](https://pkg.go.dev/vuln/GO-2026-7051) in `net/http`.
Its `doFullHandshake` still needs Ze's session-ID patch, and
`tracebackHexdump` in `src/runtime/traceback.go` still needs the empty-range
guard. Both patches were read against that release; their hunks stay the same
and their review stamps name 1.27.5.

1. Change the Go version in `go.mod` as usual.
2. The stamp still names the old version, so the generator refuses. A le that
   is already built keeps dispatching, but every action that compiles through
   the toolchain package refuses, `./le verify` refuses through the stamp
   check, and any other command that compiles a package linking
   `internal/core/eap` fails at the guard. A launcher that has to build le stops
   too, so the steps below are plain edits that need no le. Read the new
   upstream function the patch changes, from the repository so that the
   `go.mod` pin selects the toolchain:
   `grep -n doFullHandshake "$(env -u GOROOT -u GOTOOLCHAIN go env GOROOT)/src/crypto/tls/handshake_server.go"`.
   The `env -u` matters: a shell that ran the appliance command line, or a
   session under le, carries `GOROOT` set to the patched tree and
   `GOTOOLCHAIN=local`, and `go env GOROOT` would then answer the tree, whose
   file is the patched one, without the pin selecting the toolchain. If the
   path printed is under `cache/stdpatch/`, the tree's `bin` is first on
   `PATH`: take it out of `PATH` and run the command again.
3. If upstream now does what the patch did, delete the patch, the constant, the
   reference to it, and the generator if no patch remains
   (`ai/rules/no-layering.md`). The appliance build checks the marker file by
   name, so also delete its marker path constant, the marker check in the
   function that prepares gok's environment, and the test that compares that
   constant with the patch: a check left behind refuses every
   `ze appliance build`. When no patch remains, the rest of that tree check
   goes with the generator, because its refusal names `./le go stdpatch goroot`,
   and the function sets `GOTOOLCHAIN=local` itself again.
4. Otherwise, change the `Ze-Reviewed-Against` line in the patch header to the
   new version and run `./le go stdpatch goroot`, which builds le again if it
   has to. When `git apply`
   refuses, make the patch again from the new GOROOT file: copy the file, apply
   the change by hand, and write the diff with
   `git diff --no-index <original> <patched>`, with the paths changed to
   `a/src/...` and `b/src/...`. Keep the leading text and the new stamp.
5. Run the patched-behavior tests.

A vendored module at a new version takes the same path: read the upstream code
the patch changes, then delete the patch or restamp it, and regenerate it if it
no longer applies.

## Alternatives considered

| Alternative | Why it was rejected |
|-------------|---------------------|
| `go build -overlay`, the article's delivery | golangci-lint, staticcheck and govulncheck cannot open a file an overlay adds (see above), and two of them are Ze gates |
| Select the tree per command in the toolchain package | Many le sites run a plain `go` from `os.Environ()` and never reach the toolchain package, so they would build unpatched. A second route beside the process environment could only disagree with it |
| Trust a clean `git apply` across Go versions | It proves the context lines did not move, never that upstream left the function alone; the review stamp forces the re-read |
| Fork the Go toolchain | Every contributor, CI job, container and the gokrazy build must install the fork, and each Go release must be rebased by hand |
| A full copy of GOROOT per toolchain | Hundreds of megabytes per key, for two changed files |
| A copy of `crypto/tls` in the tree (vendored or `internal/`) | `crypto/tls` uses internal standard-library packages that code outside GOROOT cannot import. The copy also stays on old upstream code after each Go release, silently |
| Mirror the unexported struct layout with `unsafe` | The article measures this route for `net/netip`, and it needs tests to catch layout changes. Here it cannot work at all: the value is set inside an unexported method during the handshake, and the callbacks that run then (`GetConfigForClient`, `GetCertificate`) receive no pointer to the handshake state that holds the ServerHello |
| Ask upstream for an API | Correct in the long term, and it does not fix the current release. If upstream adds the behavior, step 3 above deletes the patch |

## Patching a vendored module

A change Ze needs in a third-party Go module is a diff against the upstream
release, never a fork (`ai/META-DECISIONS.md`). `go.mod`
requires the upstream module with no `replace`, and the diff lives in
`internal/le/vendorpatch/patches/<name>.patch`, with paths relative to the
checkout (`a/vendor/<module>/<file>`). Its leading text names the upstream pull
request that carries the change, or says that none is opened yet, quotes the
requirement it meets, and carries
the review stamp `Ze-Reviewed-Against: <module path> <version>` (see "The review
stamp"). One patch changes one module, the one its stamp names. A GitHub fork
under ze-software exists only to open that pull request.

The difference from a standard-library patch is that a vendored file is in the
tree, so the patch is applied once and the patched file is committed. A GOROOT
file is not in the tree, so that patch is applied at build time.

| Part | Location | Role |
|------|----------|------|
| The patches | `internal/le/vendorpatch/patches/*.patch` | The set is the files present: adding a patch needs no edit anywhere else (`vendorpatch.Patches`) |
| The patch tests | `./le test unit pkg vendor-patches` | Go drops the upstream tests when it vendors a module. Commit each test the patch adds under `vendor/` with the patch. CI races the packages with tracked tests for its Linux build in a separate stage. The patch guards below check the diffs. |
| The re-vendor | `./le setup install` (`internal/le/setup`, `vendorGoDeps`) | Runs `go mod tidy`, then `go mod vendor -o <owned-stage>/vendor`. It checks every stamp against the staged module versions and applies every patch there before publishing the replacement. A command or patch refusal leaves the current `vendor/` untouched |
| The upstream check | `TestPatchedVendorModulesMatchUpstream` (`internal/le/vendorpatch`) | For each module a patch names, reverts its patches in a copy of `vendor/<module>` and requires every file to equal the module at the vendored version, as `go mod download` fetches it. A hand edit no patch records, a dropped patch and a half-applied one all turn it red. It then applies the module's patches forward, in set order, to a second tree written from those upstream files, which is what the re-vendor does: a patch that reverts and cannot be applied turns it red too. The second tree matters, because reverting a patch that adds a file with no `new file mode` line leaves an empty `dev/null` file behind, and a forward apply in the same tree finds it and passes. It reads the module from the Go module cache, which `./le setup install` fills; on a cold cache it needs network access to download the module |
| The guard tests | `TestEveryVendorPatchIsApplied`, and the named guards `TestNetlinkXFRMPatchApplied`, `TestGokrazyPackerReturnsErrorsPatchApplied`, `TestGokrazyUpdaterURLUserinfoPatchApplied`, `TestRuncDirectInitPatchApplied`, `TestGovppStatsV26PatchApplied`, `TestGovppBinapiV26PatchApplied` (`internal/le/vendorpatch`) | The derived guard requires every patch present to be applied: one subtest per patch file, named after the file and found from the directory through `vendorpatch.Patches`, so a new patch is guarded with no test edited. A patch that is not applied fails its own subtest, the others still report, and the failure names `./le setup install` as the recovery. An empty patch directory fails rather than passing over nothing. A deleted patch is simply not listed, which the derived guard cannot see, so each named guard names its patch (the XFRM one and the runc one, every file of their series; `TestGovppStatsV26PatchApplied` pins `govpp-z-stats-v26.patch`; `TestGovppBinapiV26PatchApplied` pins `govpp-z-binapi-v26.patch`) and pins that it is present. Both run `assertVendorPatchApplied`, which checks that every hunk is present with `git apply --reverse --check` and needs no module cache. A patch with later patches stamped for the same module is judged at its place in that stack: in a copy of the files the stack writes, the later patches are reversed in reverse order first, because a later patch can change lines an earlier one added. A failure says whether the patch itself does not reverse or a later patch of its stack does not, which leaves it unjudged |

A plain `go mod vendor` drops every patch. Run `./le setup install` instead.
Its owned dot-prefixed stage sits beside `vendor/`, on the same filesystem.
Only after all patches pass does publication retain the original tree and
rename the patched replacement into place. If that rename fails, it attempts
to restore the original. A publication error retains the stage and names its
path, including the original tree if restoration also failed; setup reports
failure rather than discarding those recovery bytes. Ordinary refusals remove
only the owned stage. `go mod tidy` may still update `go.mod` and `go.sum`
before a refusal: this guarantee protects the existing vendor tree, not every
dependency manifest.
<!-- source: internal/le/setup/install.go -- vendorGoDeps, applyVendorPatches -->
<!-- source: internal/le/test/unit/vendorpatches.go -- vendorPatchPackages -->
<!-- source: internal/le/verify/engine/stages.go -- fullStages -->
<!-- source: internal/le/setup/vendor_stage.go -- publishVendor, vendorPatchArgv -->

Dependabot runs that plain `go mod vendor` for every Go update it opens, so its
branch loses every patch, whatever module it moved, and le no longer builds from
it. `.github/workflows/dependabot-vendor-patches.yml` runs on each Dependabot
push to a `dependabot/go_modules/` branch, applies every patch with the
already-applied probe `applyVendorPatches` uses, pushes the result to the
branch, and dispatches `verify.yml` on it. It does not read the review stamps:
`./le go patch-stamps check` in that verify run refuses a patch whose module
the update moved, and a patch that no longer applies fails the job by name.
<!-- source: .github/workflows/dependabot-vendor-patches.yml -- apply -->

To add a change: vendor the upstream release, make the change in
`vendor/<module>/`, write the diff with `git diff --no-index` between the
upstream file (from `go mod download -json <module>@<version>`, field `Dir`) and
the vendored one, rewrite its paths to `a/vendor/<module>/...` and
`b/vendor/<module>/...`, and add the leading text and stamp. Keep the
`new file mode 100644` line `git diff --no-index` writes for a file the change
adds: without it the patch reverts and cannot be applied, and the upstream
check refuses it. When the upstream
release containing the change is required, delete the patch.
<!-- source: internal/le/vendorpatch/stamp.go -- Patches -->
<!-- source: internal/le/setup/install.go -- applyVendorPatches -->
<!-- source: internal/le/vendorpatch/upstream_test.go -- TestPatchedVendorModulesMatchUpstream -->
<!-- source: internal/le/vendorpatch/vendor_patch_test.go -- TestEveryVendorPatchIsApplied, assertVendorPatchApplied -->
<!-- source: internal/le/vendorpatch/netlink_xfrm_patch_test.go -- TestNetlinkXFRMPatchApplied, netlinkXFRMSeries -->
<!-- source: internal/le/vendorpatch/runc_direct_init_patch_test.go -- TestRuncDirectInitPatchApplied, runcDirectInitSeries -->
<!-- source: internal/le/vendorpatch/govpp_stats_v26_patch_test.go -- TestGovppStatsV26PatchApplied -->
<!-- source: internal/le/vendorpatch/govpp_binapi_v26_patch_test.go -- TestGovppBinapiV26PatchApplied -->

### A patch for a module the tree does not vendor yet

A new module and its patches arrive together, and three facts of the tooling
fix the order:

- `./le setup install` checks every patch of the set against the staged
  `vendor/modules.txt`, and refuses a patch whose module that file does not
  hold (`CheckStamp`). So the patch files and the module must be there in the
  same run.
- The run starts with `go mod tidy`, which drops a required module no Go file
  of the tree imports, and which resolves an import no requirement covers to
  the module's latest release. So the importing file must be in the working
  tree, and `go.mod` must already require the version the patches are stamped
  for.
- The dependency commit holds `go.mod`, `go.sum` and `vendor/` and nothing
  else (`docs/contributing/dependency-approval.md`). The vendored files it
  carries are the patched ones, because the run applied the set before it
  published `vendor/`.

The sequence, with the patch files and the importing file in the working tree
and uncommitted:

```
go mod edit -require=<module>@<version>
./le setup install
```

Commit `go.mod`, `go.sum` and `vendor/` alone. The patch files, their named
guard and the importing file land in the commits after it.

Between writing the patch files and running the sequence, every stamp check in
the checkout refuses, for every session that shares it: the set names a module
`vendor/` does not hold. Run the sequence as soon as the files exist.
<!-- source: internal/le/vendorpatch/stamp.go -- CheckStamp -->
<!-- source: internal/le/setup/install.go -- vendorGoDeps, applyVendorPatches -->

## Reference

- Vincent Bernat's article on `netip.Addr` and IPv4-mapped addresses, the
  `-overlay` update in its section "Modifying the Go standard library":
  <https://vincent.bernat.ch/en/blog/2026-go-netip-addrto6>
- `go help build`, the `-overlay` flag
- `go help environment`, `GOROOT` and `GOTOOLCHAIN`
