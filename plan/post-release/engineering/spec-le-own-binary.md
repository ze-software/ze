# Spec: le-own-binary

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | tooling |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | Release-independent le tooling: le carries Ze's code, so commits to Ze rebuild le for every session, and the two le builds already disagree about which commands exist |
| RFC gaps | - |
| Depends | - (`spec-le-built-from-head` is closed; `docs/contributing/running-commands.md` carries its design) |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-26 |

Scope is tooling: the RFC, interop and user-story blocks do not apply.

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

`le` is the development program and `ze` is the router. Today both are built
from `cmd/ze`, and `le` is `ze` under another build tag. The everyday `le` links
446 first-party packages, and a second build of `le` for the tools that need Ze
links 1073 (measured 2026-12-26 on this checkout).

| Id | Decision | Thomas's words |
|----|----------|----------------|
| O-1 | Splitting le from ze is its own spec (2026-10-25) | "Spec the split, finish this first" |
| O-2 | The two programs are separate. Checks ask a built `ze`. Tests that run Ze's code live in a Ze test build that `le` starts (2026-12-26) | "we don't want the Z code in Lee, only the L code", "the two programs should be separate" (voice-transcribed; Ze and `le`), then the choice "Ask a Ze binary" |
| O-3 | Image building is handed to `ze-host`, and `le` keeps only the shared toolbox of Ze's component code (2026-12-26) | "Yes, Handle it with ze-host." |

Goal, in four parts:

1. `le` has its own main package and links no code of the router beyond the
   shared toolbox.
2. A check that needs to know what Ze registers asks a built `ze`.
3. A test that runs Ze's code runs in a Ze test build, which `le` starts. The
   words a developer or a `.ci` file types do not change.
4. `./le build gokrazy` starts `ze-host`, which builds the image.

One defect is live and belongs here. Since commit 319109e73a the launcher sends
`./le test ui` to the everyday `le`, which holds no `test fixture`, no
`test peer` and no `test local-data-coverage`. A `.ci` file that calls one of
them fails. `./le test ui pipe-local-command` was run on 2026-12-26 and failed
with "test is a namespace; it needs one of". 125 files under `test/ui` use such
a command. Phase 1 repairs it and lands on its own.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/le-tooling.md` - le's boundaries and the two rulings
  → Decision: `le` contains no tool that loads Ze, and image building goes to `ze-host`
  → Constraint: an le command lives at the directory its name predicts, so a forwarded command keeps its package under `internal/le`
  → Constraint: a helper used by both programs lives outside `internal/le`
- [ ] `docs/architecture/core-design.md` - one command engine, build tags
  → Constraint: `le` answers through the shared command engine and renderer, never one of its own
- [ ] `docs/contributing/running-commands.md` - the launcher, zones, builds of HEAD
  → Constraint: builds follow HEAD, are published by rename, and never replace a running file. The hook commands run on every tool call of every session, so a build that breaks them is never published
- [ ] `docs/architecture/testing/runner-architecture.md` - the functional runner
  → Constraint: the runner picks a command's working directory from le's own registry, so a forwarded command stays registered in `le`
- [ ] `docs/architecture/plugin/feature-gates.md` - feature tags
  → Constraint: a `ze` that a check asks carries every gate of the manifest, or a gated feature reads as absent
- [ ] `docs/architecture/appliance/README.md` - `ze_setup` and `ze-host`
  → Constraint: `ze-setup` ships and shares `ze_setup` with `ze-host`, so a command only le needs is behind a tag of its own
- [ ] `docs/architecture/bgp/README.md` - the engine that holds one test seam
  → Constraint: only the build tag of the read-panic seam changes; the shipped half stays empty
- [ ] `ai/doors/system.md` - shipped `ze` links no `internal/le` and no fixture
  → Constraint: that rule stays, and this spec adds its mirror for `le`

**Key insights:**
- The checks need lists, and two of them already build a `ze` and read its JSON (`docyangcontract.BuildDaemon`, `registered.BuildZe`).
- The YANG compiler runs before Ze can be built, so it stays in `le`.
- `le` resolves names with the developer machine's resolver, and every `cmd/ze` program refuses to. A download that moves from `le` to `ze-host` would stop on a cold cache, so `le` keeps the downloads. The code that does them holds no router code.
- The fleet interface registers web routes as soon as it is linked, so a build that holds it no longer lists what a shipped `ze` lists.
- `internal/test/fixture` imports 16 `internal/le` packages. A test build made of it would link `le` until those edges are cut.
- The BGP, RSVP-TE and PPPoE lab checks decode packets with Ze's own codecs, and the fleet demo renders Ze's web interface in process. A list cannot answer either. The lab checks run in the test build. The fleet demo runs in a build of its own: the test build with `ze_fleet_ui` added, which answers no inventory question.
- The plugin server reaches the everyday `le` by three paths: the editor test cases, the plugin conformance check, and the image builder through its certificate code.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `cmd/ze/main.go` - one main for every program; build tags select what registers
  → Constraint: it installs the crash log flush, the certificate roots and Ze's DNS client before dispatch; `le` keeps the ones its commands rely on
- [ ] `cmd/ze/ze_le_register.go` - one blank import under `ze_le` puts all of `le` into `cmd/ze`
- [ ] `cmd/ze/infra_bgp.go` - links the BGP configuration into the build that runs the editor tests
  → Constraint: the Ze test build keeps this import, or an editor test that must be refused passes
- [ ] `cmd/ze/ze_le_personality_test.go` - shipped `ze` links no `internal/le`; `le` and `ze le` have the same surface
- [ ] `le` - `le_command_zone` picks one of two builds from the first two words, `le_inputs` and `zone_inputs_ze` key them
- [ ] `internal/le/register.go`, `internal/le/register_ze.go` - 52 packages are linked only by the second build
  → Constraint: the root handler links the cache, selects the patched standard library and uses the host resolver, in that order; it moves unchanged
- [ ] `internal/le/build/gokrazy/gokrazy.go` - prepares an instance and runs the image builder in process
  → Constraint: it checks the Go toolchain and the kernel before it builds, and prepares a copy so that the tracked instance is never written
- [ ] `internal/le/test/harnesstool/harnesstool.go` - adapts a harness handler to an le command and takes a job slot
  → Constraint: a runner takes the slot and a helper never does; a help word takes none
- [ ] `internal/appliance/ca.go` - the certificate code, the path from the image builder to the plugin server
- [ ] `internal/component/bgp/reactor/session_panic_inject_le.go` - a test seam compiled only under `ze_le`

**Behavior to preserve:**
- Every `./le` command line, its help, its exit codes and its output, with the exceptions listed under Behavior to change
- The words in `.ci` files: `le test fixture`, `le test peer` and the mocks
- Builds in `bin/builds/`, their names, the lock, the smoke test, `./le rollback`, `./le --name`
- Job admission: one slot per run, taken once
- `./le build gokrazy` arguments, its exit codes and the image it writes
- The hourly store trim, which never waits for a build

**Behavior to change:**
- `le` is built from its own main package
- `ze le` ends, because it is `le` inside `ze`
- The second build of `le` ends; `bin/builds-ze/` holds the Ze test build
- The checks and tests named below reach Ze by starting a program

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Build a `ze` and read its command catalog | `internal/le/doc/yangcontract/command_surfaces.go`, `BuildDaemon`, `runCommandCatalog` | Builds `ze` with every gate and reads the command list as JSON | Extends: one shared builder and reader replaces it and the next row |
| Build a `ze` and read its plugin list | `internal/le/plugin/registered/registered.go`, `BuildZe` | Builds a Linux `ze` and reads the plugin list as JSON | Extends: merged with the row above |
| The plugin list read from committed source | `internal/le/repo/inventory/source.go`, `ReadCommitted` | Walks the imports of `cmd/ze` under `ze_le` and every gate, without starting a program | Extends: it starts from `ze_core`. It reads source and links nothing of Ze, so it stays in `le` |
| Name resolution of developer tools | `internal/core/network`, `EnableHostResolverForTooling` | `le` uses the host's resolver; every other `cmd/ze` program refuses it | Extends: `le` and the Ze test build call it, `ze-host` does not |
| Zone routing in the launcher | `le`, `le_command_zone` | Sends some commands to a second `le` | Replaces: one `le` remains. The build directory, lock and trim of the zone are reused for the Ze test build |
| Forwarding commands | `internal/le/le/root`, `RegisterForwarding`; `internal/le/test/harnesstool` | An le command hands its words to a handler in the same process | Extends: the handler becomes a program |
| Job admission | `internal/le/job` | One slot per heavy run, a nested run finds the slot its parent holds | Extends: the forwarded program inherits the slot the same way |
| Build-tag flavors of `cmd/ze` | `cmd/ze`, `docs/architecture/system-architecture.md` | `ze_core`, `ze_setup`, `ze_distro`, `ze_le`, `zetest` | Extends: `ze_harness` and `ze_host_dev` join, `ze_le` goes |
| The host image builder | `internal/le/build/compile/build.go`, `HostTags`, `HostBinary` | `./le build host-driver` writes `bin/ze-host`, which carries `appliance` | Extends: `le` builds it on demand and starts it |
| Kernel helpers | `internal/appliance/kernelbuilder` | Light package, no component code | Extends: the kernel cache and kernel option readers move beside it |
| The boundary test of shipped `ze` | `cmd/ze/ze_le_personality_test.go`, `TestNormalZeLinksNoInternalLe` | Refuses `internal/le` in a shipped `ze` | Extends: a mirror test holds `le` to the toolbox |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le` | "`le` and `ze` are separate programs, and `le` contains no tool that loads Ze." | agrees | Goals 1 to 3. A check that judges a commit asks a `ze` of that commit. A check that judges the working tree asks a `ze` of the working tree, so both sides of a comparison come from one source |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le` | "`le` hands the building of an appliance image to `ze-host`." | agrees | Goal 4 and AC-6 |
| `docs/architecture/le-tooling.md` | Where it sits | this spec changes the page | "**`le` is a personality of `cmd/ze`.**" | departs | O-2 supersedes it. The section is rewritten in phase 6 |
| `docs/architecture/core-design.md` | Command engine and composition roots | this spec changes the page | "`ze` and `le` are personalities of the single `cmd/ze` codebase." | departs | `le` has its own main package, and `ze le` ends. The shared command engine stays |
| `docs/contributing/running-commands.md` | Launcher builds do not overwrite running binaries | this spec changes the page | "selected lazily by `le_command_zone` for commands that need another zone." | departs | there is one `le`; `bin/builds-ze/` holds the Ze test build |
| `ai/doors/system.md` | The core knows nothing, and everything registers | this spec changes the page | "The `ze`/`le` boundary is directional: `le` may link product composition" | departs | the boundary holds both ways, except for the toolbox |
| `docs/architecture/system-architecture.md` | Composition roots | this spec changes the page | "and exposes its inventory under `ze le`. Shipped builds do not enable `ze_le`." | departs | `ze_le` and `ze le` end |
| `docs/architecture/testing/interop.md` | Optional sidecars | this spec changes the page | "starts `/usr/local/lib/ze-le/ze`, the daemon built with `ze_le`, under `tini`," | departs | the same daemon is built with `ze_harness` |
| `docs/architecture/plugin/feature-gates.md` | Committed plugin source population | this spec changes the page | "le context: `ze_le`, every manifest gate, `GOOS=linux`, `GOARCH=amd64`," | departs | the import graph starts from the shipped `ze_core` build, which is what the list describes |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/le/plugin` | "Every shipped optional feature is default-on and compile-out-able" | agrees | The asked `ze` carries every gate; no gate changes |
| `docs/contributing/running-commands.md` | Design decisions | `internal/le` | "Every Go command le starts, a test run included, keeps its temp dirs in one directory" | agrees | The builds of `ze`, the test build and `ze-host` start through the same toolchain package |
| `docs/architecture/appliance/docker-host.md` | Design decisions | `internal/appliance` | "The QEMU test guest carries Python and ExaBGP, as test-only contents of the docker-host image pinned by checksum, and nothing shipped changes." | agrees | The guest gains the Ze test build, which is staged by the run as `le` is today, and is not shipped |
| `docs/architecture/le-tooling.md` | Design decisions | subsystems | "Publish development documentation under" | agrees | pages are built from the same facts |
| `docs/architecture/le-tooling.md` | Design decisions | subsystems | "Use the feature catalogue" | agrees | the feature report reads the same lists from a built `ze` |
| `docs/architecture/le-tooling.md` | Design decisions | subsystems | "Validate rendered examples using" | agrees | examples are still checked by a `ze` of this checkout |
| `docs/architecture/le-tooling.md` | Design decisions | subsystems | "For Codex CLI, use" | agrees | the hook adapter stays in process in `le` |
| `docs/contributing/running-commands.md` | Design decisions | subsystems | "The age floor below" | agrees | the trim and its floor are unchanged |
| `docs/contributing/running-commands.md` | Design decisions | subsystems | "The Go build cache" | agrees | the budget is unchanged |
| `docs/contributing/spec-workflow.md` | Design decisions | subsystems | "A change to an" | agrees | approval rules unchanged |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | subsystems | "is a dependent gate" | agrees | no gate changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "we should use/store the" | agrees | the compiler and its hash check stay as they are |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "A fresh download generates" | agrees | the generator still runs before anything links Ze |
| `docs/architecture/resolve.md` | Design decisions | subsystems | "Ze itself never reads" | agrees | `ze-host` is a Ze program and never uses the host's DNS: `le` downloads the kernel source and firmware first, and `ze-host` finds them in the cache. The Ze test build never ships and keeps the host resolver that `le` gives these commands today |
| `docs/architecture/resolve.md` | Design decisions | subsystems | "Ze CLI commands obtain" | agrees | not touched |
| `docs/architecture/resolve.md` | Design decisions | subsystems | "Local CLI DNS configuration" | agrees | not touched |
| `docs/architecture/testing/interop.md` | Design decisions | subsystems | "Each Docker interop suite" | agrees | kernel needs stay declared by the suite |
| `docs/architecture/testing/interop.md` | Design decisions | subsystems | "End the historical 4.2" | agrees | not touched |
| `docs/architecture/testing/interop.md` | Design decisions | subsystems | "Repair the scoped VPN" | agrees | not touched |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | subsystems | "PXE and ONIE installers)," | agrees | not touched |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | subsystems | "The ext4 format of" | agrees | not touched |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | subsystems | "and ONIE installers) installs" | agrees | not touched |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | subsystems | "An installer never reformats" | agrees | not touched |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | subsystems | "The partition table of" | agrees | not touched |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | subsystems | "The appliance persistent partition" | agrees | `ze-host` formats it on the build host with the same code |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | subsystems | "The appliance builder takes" | agrees | same builder, same input |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | subsystems | "The n100 model is" | agrees | not touched |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | subsystems | "The n100 model names" | agrees | not touched |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | subsystems | "Ze appliance images and" | agrees | not touched |
| `docs/architecture/third-party-credits.md` | Design decisions | subsystems | "Credit what ships: Go's" | agrees | what ships is unchanged |
| `docs/architecture/third-party-credits.md` | Design decisions | subsystems | "Each credit carries name," | agrees | not touched |
| `docs/architecture/third-party-credits.md` | Design decisions | subsystems | "The curated list stays" | agrees | not touched |
| `docs/architecture/third-party-credits.md` | Design decisions | subsystems | "The appliance image's own" | agrees | not touched |
| `docs/architecture/third-party-credits.md` | Design decisions | subsystems | "The router's web interface" | agrees | not touched |
| `docs/architecture/third-party-credits.md` | Design decisions | subsystems | "The commands are spelled" | agrees | not touched |
| `docs/architecture/third-party-credits.md` | Design decisions | subsystems | "The traffic-usage plugin is" | agrees | not touched |
| `docs/architecture/third-party-credits.md` | Design decisions | subsystems | "The root certificate data" | agrees | not touched |
| `docs/architecture/third-party-credits.md` | Design decisions | subsystems | "Where upstream does not" | agrees | not touched |
| `docs/architecture/third-party-credits.md` | Design decisions | subsystems | "What the licence is" | agrees | not touched |
| `docs/architecture/third-party-credits.md` | Design decisions | subsystems | "carries no per-work attribution:" | agrees | not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | subsystems | "An install of Ze" | agrees | install layout unchanged |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | subsystems | "The launcher runs the" | agrees | this is the installed `ze` launcher, not `./le` |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | subsystems | "The systemd unit that" | agrees | not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | subsystems | "Old versions are kept:" | agrees | not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | subsystems | "The version commands take" | agrees | not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | subsystems | "There is no install.sh." | agrees | not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | subsystems | "Ze does not require" | agrees | not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | subsystems | "A first-release version directory" | agrees | not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | subsystems | "On vendor Linux kernels," | agrees | not touched |
| `docs/contributing/rfc-conformance-gates.md` | Design decisions | subsystems | "A requirement the kernel" | agrees | proof rules unchanged |
| `docs/contributing/rfc-conformance-gates.md` | Design decisions | subsystems | "A commit whose shipped" | agrees | proof rules unchanged |
| `docs/architecture/third_party/unkernel.md` | Design decisions | subsystems | "The nightly publishes, beside" | agrees | published archives unchanged |
| `docs/architecture/fleet-interface.md` | Design decisions | subsystems | "Do not build the" | agrees | the test build does not hold the fleet interface. The website's fleet demo is a build of its own, made only for that command |
| `docs/architecture/fleet-interface.md` | Design decisions | subsystems | "The proposed alarm defaults" | agrees | not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | subsystems | "Thomas chose the following" | agrees | not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | subsystems | "When a critical alarm" | agrees | not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | subsystems | "For Force complete on" | agrees | not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | subsystems | "The post-release device page" | agrees | not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | subsystems | "Start interfaces first, then" | agrees | not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | subsystems | "Start eligible routing protocols" | agrees | not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | subsystems | "Start configured SSH without" | agrees | not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | subsystems | "Stagger eligible routing protocol" | agrees | not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | subsystems | "The three ordering decisions" | agrees | not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | subsystems | "Order BGP in the" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "A commit fails when" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "A configuration that holds" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "The VPP firewall verifier," | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "Every data-plane selector names" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "BGP egress next-hop rewriting" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "Egress export chains configure" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "are BGP engine steps" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "Within an export chain," | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "Explicit next-hop addresses in" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "applies only to forwarded" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "Every automatic filter-chain member" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "Ze always starts. The" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "The rule of 2026-11-23" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "The two rows of" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "Each plugin registers its" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "When a plugin whose" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "Keep existing plugin failure" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "The reactor's subscriber of" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "The two reactor commands" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "An incomplete BGP peer" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "An accepted configuration commit" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "are leaf-lists, so the" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "Table-0 MPLS ingress pushes" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "Ze provides the built-in" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "A BGP prefix-list entry" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "Ze accepts by default" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "Ze never starts with" | agrees | not touched |
| `docs/architecture/core-design.md` | Design decisions | subsystems | "The two 2026-11-26 and" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "The interactive CLI and" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "The settings a client" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "Move them together with" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "BFD client grammar across" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "A session editor (SSH," | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "The adoption offer is" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "permission, the one typing" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "Only the sessions of" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "The config editor's session" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "The allow and deny" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "WireGuard, whose socket the" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "is Ze's one named" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "Refuse the commit: a" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "may stand alone in" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "A deny, drop or" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "The row above that" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "Every named definition a" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "An address group names" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "A list may name" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "Keep `address-group` with `cidr`" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "A nonempty group with" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "The longest matching prefix" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "Equal-length matches on both" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "A management access change" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "root against data-plane pruning" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "Investigate chained set lookups" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "An address group has" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "accepts HTTP and HTTPS" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "modifier for the complement" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "Refuse inversion on an" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "The 2026-12-12 row above" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "{ address-pair-group <name> {" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "as a 6th mutually" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "The two 2026-12-18 rows" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "When the same YANG" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "for the fixed MSS" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "Every service that contacts" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "The source address of" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "Ze has no built-in" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "An IPsec peer that" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "Completion lists the well-known" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "On a service that" | agrees | not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | subsystems | "root protection row above" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "Every appliance image carries" | agrees | `ze-host` runs the same builder |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "refuses to run VPP" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "restart an external VPP:" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "VPP process is alive," | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "crashed or stopped forwarding," | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "One timer: the alive" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "a loss is declared," | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "has exactly two forms." | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "the restart is accepted." | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "systemd configuration: Ze cannot" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "Two limits. The alive" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "Form (1) adopts on" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "A recovery deadline and" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "After a withdrawal Ze" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "The VPP loss itself" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "configured systemd unit is" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "always installed with Ze:" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "Ze starts only its" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "Every Ze patch is" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "means this: nFPM stays" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "VPP is post-release. The" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "Ze starts VPP only" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "Who starts VPP and" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "On a Linux server" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "Without Ze's own VPP," | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "A DEB, an RPM" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "Ze does not work" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "The time between two" | agrees | not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | subsystems | "After a withdrawal for" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "The pipe wins: a" | agrees | the checks print the same answers through the same pipes |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "the command before it." | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "When BGP graceful restart" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "output, a record holding" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "declared pipes away from" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "MTU, MAC address, and" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "stay: they change the" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "Each operational subject owns" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "are standard pipe commands" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "fits the terminal horizontally." | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "Identity-keyed maps no longer" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "field names across all" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "Uniform route payload shape" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "Every command that has" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "When the one word" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "A word left over" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "Every command declares, for" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "key has the BGP" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "Before the first release" | agrees | `ze le` ends with no alias |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "A command may not" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "A configured object whose" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "The one word typed" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "is pre-processing: it narrows" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "The BGP peers are" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "answers the peer rows" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "answers the BGP summary" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "the state cell of" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "A transition row of" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "Every operational JSON key" | agrees | the inventory's keys follow the same form |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "the default key is" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "also want to be" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "selects peers in remote" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "selects a configured name" | agrees | not touched |
| `docs/architecture/api/commands.md` | Design decisions | subsystems | "A named commit holds" | agrees | not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | subsystems | "The token-position rule for" | agrees | not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | subsystems | "The BGP Egress Peer" | agrees | not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | subsystems | "With no daemon running," | agrees | not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | subsystems | "Every Ze routing plugin" | agrees | not touched |
| `docs/architecture/appliance/self-update.md` | Design decisions | subsystems | "The automatic update is" | agrees | not touched |
| `docs/architecture/route-selection.md` | Design decisions | subsystems | "The BGP RIB resolves" | agrees | not touched |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | subsystems | "Record the exact count," | agrees | not touched |
| `docs/architecture/config/environment.md` | Design decisions | subsystems | "Whenever a setting has" | agrees | not touched |
| `docs/architecture/config/environment.md` | Design decisions | subsystems | "Configuration settings remain in" | agrees | not touched |
| `docs/architecture/config/environment.md` | Design decisions | subsystems | "The precedence order in" | agrees | not touched |
| `docs/architecture/config/environment.md` | Design decisions | subsystems | "An environment-only bootstrap variable" | agrees | not touched |
| `docs/architecture/config/environment.md` | Design decisions | subsystems | "Syslog accepts hostnames as" | agrees | not touched |
| `docs/architecture/config/environment.md` | Design decisions | subsystems | "Logging configuration lives under" | agrees | not touched |
| `docs/architecture/config/environment.md` | Design decisions | subsystems | "{ log { syslog" | agrees | not touched |
| `docs/architecture/container/image-store.md` | Design decisions | subsystems | "warns when a container's" | agrees | not touched |
| `docs/architecture/container/image-store.md` | Design decisions | subsystems | "For a container's writable" | agrees | not touched |
| `docs/architecture/api/architecture.md` | Design decisions | subsystems | "modifies an existing config" | agrees | not touched |
| `docs/architecture/api/architecture.md` | Design decisions | subsystems | "Everything on the bus" | agrees | not touched |
| `docs/architecture/api/architecture.md` | Design decisions | subsystems | "list written on a" | agrees | not touched |
| `docs/architecture/api/architecture.md` | Design decisions | subsystems | "list limits who may" | agrees | not touched |
| `docs/architecture/api/architecture.md` | Design decisions | subsystems | "A send and a" | agrees | not touched |
| `docs/architecture/api/architecture.md` | Design decisions | subsystems | "What is written on" | agrees | not touched |
| `docs/architecture/api/architecture.md` | Design decisions | subsystems | "The bus does not" | agrees | not touched |
| `docs/architecture/api/architecture.md` | Design decisions | subsystems | "One display shows every" | agrees | not touched |
| `docs/architecture/api/architecture.md` | Design decisions | subsystems | "Keep allowing plaintext gNMI" | agrees | not touched |
| `docs/architecture/api/architecture.md` | Design decisions | subsystems | "REST, gRPC and gNMI" | agrees | not touched |
| `docs/architecture/api/architecture.md` | Design decisions | subsystems | "Route distribution that is" | agrees | not touched |
| `docs/architecture/api/architecture.md` | Design decisions | subsystems | "An origin NLRI that" | agrees | not touched |
| `docs/architecture/api/architecture.md` | Design decisions | subsystems | "The dissemination role graph" | agrees | not touched |
| `docs/architecture/api/architecture.md` | Design decisions | subsystems | "An API config session" | agrees | not touched |
| `docs/features/interfaces.md` | Design decisions | subsystems | "claims every discovered device" | agrees | not touched |
| `docs/features/interfaces.md` | Design decisions | subsystems | "takes only an explicit" | agrees | not touched |
| `docs/features/interfaces.md` | Design decisions | subsystems | "MTU, MAC address, and" | agrees | not touched |
| `docs/architecture/web-interface.md` | Design decisions | subsystems | "No default: refuse to" | agrees | not touched |
| `docs/architecture/web-interface.md` | Design decisions | subsystems | "Login form + session" | agrees | not touched |
| `docs/architecture/web-interface.md` | Design decisions | subsystems | "Gate the JSON API" | agrees | not touched |
| `docs/architecture/web-interface.md` | Design decisions | subsystems | "Enforce each authenticated user's" | agrees | not touched |
| `docs/architecture/web-interface.md` | Design decisions | subsystems | "A browser that presents" | agrees | not touched |
| `docs/architecture/web-interface.md` | Design decisions | subsystems | "The shared-secret authentication mode," | agrees | not touched |
| `docs/architecture/web-interface.md` | Design decisions | subsystems | "The looking glass is" | agrees | not touched |
| `docs/architecture/web-interface.md` | Design decisions | subsystems | "The RFC 8522 API" | agrees | not touched |
| `docs/architecture/aaa-tacacs.md` | Design decisions | subsystems | "A RADIUS or TACACS+" | agrees | the mock servers move, the client does not change |
| `docs/architecture/fleet-config.md` | Design decisions | subsystems | "A reload that changes" | agrees | not touched |
| `docs/architecture/fleet-config.md` | Design decisions | subsystems | "first provisioning and later" | agrees | not touched |
| `docs/architecture/mcp/overview.md` | Design decisions | subsystems | "MCP gives no access" | agrees | not touched |
| `docs/architecture/config/syntax.md` | Design decisions | subsystems | "The short form at" | agrees | not touched |
| `docs/architecture/config/syntax.md` | Design decisions | subsystems | "A list the printer" | agrees | not touched |
| `docs/architecture/config/syntax.md` | Design decisions | subsystems | "A validation hint whose" | agrees | not touched |
| `docs/architecture/config/syntax.md` | Design decisions | subsystems | "A deactivated list entry" | agrees | not touched |
| `docs/architecture/config/syntax.md` | Design decisions | subsystems | "refuses a config name" | agrees | not touched |
| `docs/architecture/config/syntax.md` | Design decisions | subsystems | "of a BGP peer," | agrees | not touched |
| `docs/architecture/config/syntax.md` | Design decisions | subsystems | "A BGP configuration where" | agrees | not touched |
| `docs/architecture/config/syntax.md` | Design decisions | subsystems | "A duplicate watchdog route," | agrees | not touched |
| `docs/architecture/storage-backends.md` | Design decisions | subsystems | "Configuration restore uses the" | agrees | not touched |
| `docs/architecture/storage-backends.md` | Design decisions | subsystems | "During a live configuration" | agrees | not touched |
| `docs/architecture/storage-backends.md` | Design decisions | subsystems | "Keep the BGP graceful-restart" | agrees | not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | subsystems | "Every engine operation names" | agrees | not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | subsystems | "Engine-to-plugin event delivery never" | agrees | not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | subsystems | "At boot, a plugin" | agrees | not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | subsystems | "Narrow exception to the" | agrees | not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | subsystems | "The looking glass may" | agrees | not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | subsystems | "The web and looking" | agrees | not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | subsystems | "A certificate that cannot" | agrees | not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | subsystems | "mode the RFC 8522" | agrees | not touched |
| `docs/architecture/cli/command-completion.md` | Design decisions | subsystems | "key that declares a" | agrees | not touched |
| `docs/architecture/address-group-owner.md` | Design decisions | subsystems | "with an address group:" | agrees | not touched |
| `docs/architecture/address-group-owner.md` | Design decisions | subsystems | "Move the bounded change" | agrees | not touched |
| `docs/architecture/config/system-update.md` | Design decisions | subsystems | "A Ze release is" | agrees | not touched |
| `docs/architecture/config/system-update.md` | Design decisions | subsystems | "R in YY.WW.DR is" | agrees | not touched |
| `docs/architecture/provisioning/image-server.md` | Design decisions | subsystems | "An enabled image server" | agrees | not touched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | subsystems | "The RIB owes no" | agrees | not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | subsystems | "Static policy groups hold" | agrees | not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | subsystems | "All firewall tables referencing" | agrees | not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | subsystems | "Refresh the shared expiry" | agrees | not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | subsystems | "The 2026-12-13 cross-table row" | agrees | not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | subsystems | "group entries and remaining" | agrees | not touched |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | subsystems | "A peer filtered by" | agrees | not touched |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | subsystems | "Lists refresh at the" | agrees | not touched |
| `docs/architecture/fleet-alarms.md` | Design decisions | subsystems | "For a declared device" | agrees | not touched |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | subsystems | "When Ze does not" | agrees | not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | subsystems | "answers a route refresh" | agrees | not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | subsystems | "Use the 5.0 format" | agrees | not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | subsystems | "An ExaBGP script is" | agrees | not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | subsystems | "The routes of a" | agrees | not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | subsystems | "ExaBGP wrapper endpoints request" | agrees | not touched |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | subsystems | "RIB code the reactor" | agrees | not touched |
| `docs/architecture/meta/role.md` | Design decisions | subsystems | "Follow the RFC, BIRD" | agrees | not touched |
| `docs/guide/graceful-restart.md` | Design decisions | subsystems | "Graceful Restart and Long-Lived" | agrees | not touched |
| `docs/guide/graceful-restart.md` | Design decisions | subsystems | "Preserve LLGR_STALE on every" | agrees | not touched |
| `docs/guide/graceful-restart.md` | Design decisions | subsystems | "Toward an IBGP neighbour" | agrees | not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | subsystems | "Ze excludes BGP route-flap" | agrees | not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | subsystems | "Interface and neighbor change" | agrees | not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | subsystems | "The unit of an" | agrees | not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | subsystems | "A peer's link scope" | agrees | not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | subsystems | "A commit that removes" | agrees | not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | subsystems | "The loss of its" | agrees | not touched |
| `docs/architecture/update-building.md` | Design decisions | subsystems | "Gate draft-simpson 0x0800 FlowSpec" | agrees | not touched |
| `docs/architecture/update-building.md` | Design decisions | subsystems | "A condition-flip rebuild of" | agrees | not touched |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | subsystems | "The IPsec engine (the" | agrees | not touched |
| `docs/research/l2tpv2-ze-integration.md` | Design decisions | subsystems | "The rate of a" | agrees | not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | subsystems | "D-1, a VPP API" | agrees | not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | subsystems | "Ze adopts the VPP," | agrees | not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | subsystems | "single VPP loss timer:" | agrees | not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | subsystems | "D-1 (a VPP API" | agrees | not touched |

"Not touched" means that this spec changes no code and no behavior that the
decision governs. Most rows are here because the test fixtures and `cmd/ze`
cover the whole router. The derivation is rerun at each phase that adds a
directory.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le <words>` from a shell, a hook, CI or a `.ci` file

### Transformation Path
1. The launcher picks the newest build of `le` from `bin/builds/`. There is one kind of `le`.
2. `le` finds the command in its registry. Help, usage errors and job admission are answered in `le`.
3. A command of `le`'s own runs in process.
4. A check gets a `ze` through the shared builder, starts it, and reads one JSON document.
5. A test that runs Ze's code gets the Ze test build and is replaced by it, with the words unchanged.
6. An image build downloads the kernel source, builder image and firmware that the cache lacks, gets `ze-host`, and starts it with the prepared arguments. The docker-host image takes the same path.

The Ze test build follows HEAD, as the second `le` does today. A `ze` that a
check asks is built from the source the check judges: HEAD for a check of a
commit, the working tree for a check of the working tree.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `le` to a built `ze` | `ze harness inventory <list>` prints one JSON document | No |
| `le` to the Ze test build | `ze harness <words>`, same standard streams, same exit code | No |
| `le` to `ze-host` | `ze-host appliance ...`, same standard streams, same exit code | No |

### Changed-Wire Census

**Search evidence:** searched `internal`, `cmd`, `le`, `ze`, `deploy`, `.github`
and `test` for `ze_le`, `linuxle.Base`, `linuxle.Tags`, `BuildLe`,
`./cmd/ze`, `LEBase`, `le_command_zone`, `leHarnessArea`, `HostBinary` and the uses of
`internal/appliance` in `internal/le`. Positive control: the search finds the
known writer (`le`, `build_le`) and the known reader
(`deploy/github-notifier/install.sh`).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| The build identity of `le` (main package and `ze_le` tag) | writer | `le`, `build_le` | builds `./cmd/ze` with `ze_le` and the gates | change to the new main package, no feature tag |
| same | writer | `internal/le/repo/export/build.go`, `BuildLe` | same tags | change |
| same | writer | `internal/le/linuxle/linuxle.go`, `Base`, `Tags` | builds the Linux `le` of the labs, QEMU guest, perf and terminal demos | change, and stage the Ze test build beside it where a forwarded command runs |
| same | writer | `internal/test/fixture`, the `le` help, dispatch, store-trim and L2TP fixtures | each builds a `le` | change |
| same | reader | `deploy/github-notifier/install.sh` | requires `-tags=ze_le,` in the Go build record | change to require the main package path of `le` |
| same | reader | `internal/test/runner/stale.go`, `leBuildTag` | lists what `le` links | change to the new main package |
| same | reader | `internal/le/site/binary/binarymap.go`, `leTag` | measures `le` for the website | change |
| same | reader | `internal/le/go/lint/matrix.go`, `internal/le/arch/nameresolution/nameresolution.go`, `internal/le/repo/featuretags/daemontags.go` | know the tag by name | remove `ze_le`, add the two new tags |
| same | reader | `internal/le/repo/inventory/source.go`, `normalizeLinuxContext` | walks `cmd/ze` with `repofeaturetags.LEBase` | change to the shipped `ze_core` build; the list must not shrink (AC-10) |
| same | writer | `internal/le/test/functional/binaries.go`, `internal/le/test/qemu/mobike.go`, `internal/le/test/deployment/vpppppoe` (`plan.go`, `product_plan.go`, `proof.go`) | build with `repofeaturetags.LEBase` | change to the new `le`, or to the Ze test build where Ze's code runs |
| same | reader | `cmd/ze/ze_le_personality_test.go`, `cmd/ze/root_launcher_test.go`, `cmd/ze/mock_help_output_test.go` | build and compare `le` | change |
| The test seams compiled by `ze_le` | writer | `internal/le/interoplab/suites/binaries.go`, `ze-le-linux`; `test/interop/Dockerfile.ze` | a daemon with `ze_le` added | change to `ze_harness` |
| same | reader | `internal/component/bgp/reactor/session_panic_inject_le.go` | compiled only under `ze_le` | change its constraint to `ze_harness`; the shipped half is unchanged |
| The words of a forwarded command | writer | `test/**/*.ci`, `internal/test/runner` | `le test fixture`, `le test peer`, mocks | preserve |
| same | reader | `internal/le/test`, `internal/le/mock`, `internal/le/chaos` registrations | handler in process today | change the handler, keep the registration |
| Ze's registered lists | writer | the new inventory command in the Ze test build | read from the registries in process | new JSON document, one per list |
| same | reader | `internal/le/{arch,cli,config,doc,feature,site,plugin}` | read the registries in process today | change to read the JSON |
| Image build arguments | writer | `internal/le/build/gokrazy/gokrazy.go` | calls the builder in process | change to start `ze-host` |
| same | reader | `internal/appliance` | the same entry points serve `ze appliance build` | preserve, plus one developer command behind `ze_host_dev` |
| Image build arguments | writer | `internal/le/setup/docker/host/build.go`, `runGok` | calls `buildgokrazy.Run` in process and restores the environment after it | change to start `ze-host`; a child process needs no restore |
| Kernel source, builder image and firmware in the cache | writer | `internal/appliance/kernelbuilder/qemu.go`, `fetchKernelTarball`, `downloadFile`, `fetchPublishedChecksum` (the builder image is the Alpine ISO and its checksum); `internal/appliance/cmd_kernel.go`, `downloadFirmwareBlob` | download during the build, with the resolver of the process they run in | change: the downloads move to the leaf that `le` links and runs first |
| Kernel source, builder image and firmware in the cache | reader | `internal/appliance/cmd_kernel.go`, `ensureFirmwareBlob`; `internal/appliance/kernelbuilder`, `runQEMUBuild` | use the cached file when it is there | preserve |

### Integration Points
- `internal/le/go/toolchain` - every build this spec starts goes through it
- `internal/le/job` - the slot a forwarded run inherits
- `internal/le/scratch` - trims `bin/builds-ze/` as it does today

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | `le` reads Ze through a program's answer, not a registry in its own process |
| No unintended coupling (components stay isolated) | Yes | AC-1 lists the packages `le` may link |
| No duplicated functionality (extends existing, does not recreate) | Yes | two existing builders of `ze` become one; `ze-host` replaces the in-process image build |
| Zero-copy preserved where applicable (refs, not copies) | N-A | no router data path changes |
| Registration over hardcoding, outbound | Yes | each harness command registers in the test build from its own package; each inventory list registers under a name |
| Registration over hardcoding, inbound | Yes | `le_command_zone`, a hand-written list, is deleted. The forwarded set is what the `le` packages registered |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | With the cuts below, `le` keeps about 23 of the 65 component, plugin, appliance and `pkg` packages it links today | simulated on the import graph, 2026-12-26 | more edges to cut | the dependency list of the new main package, end of phase 6 | unvalidated |
| A-2 | The kernel cache, kernel option and disk-tool lookups can leave the image builder's package without its certificate code | their files import only `kernelbuilder` and core packages, read 2026-12-26 | `le` asks `ze-host`, and the trim needs another answer | the dependency list of the new leaf package | unvalidated |
| A-3 | The Ze test build registers what a shipped `ze` registers, plus only its own root | it uses the shipped tags plus one | an inventory names something Ze does not ship | AC-4's comparison test | unvalidated |
| A-4 | Starting one more program per forwarded call is small against a `.ci` test | not measured. About 4,000 calls of `test fixture` and 1,500 of `test peer` are written in `.ci` files | suites slow down | time one suite before and after phase 4 | unvalidated |
| A-5 | A failure-hiding check (`cli catalog`) and the dispatcher check (`cli dispatch`) can be answered by an inventory list | Ze prints every other field of the catalog today | those two run whole in the test build | phase 3 | unvalidated |
| A-6 | The kernel source and firmware downloads can run before the build and be found by it in the cache | both are cached files today, read 2026-12-26 | `ze-host` needs a configured name server, which departs from today's behavior | AC-6 on an empty cache | unvalidated |
| A-7 | The committed plugin list is the same when it starts from `ze_core` | `ze_core` is the build that links the product root | a check loses plugins it judged before | AC-10 | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A command is lost when the builds change | `./le help` shorter than before | AC-2 compares the command trees |
| R-2 | A check passes because the list it read is empty | a check that names zero items | an empty or missing list is an error with exit 2, never a pass (AC-5) |
| R-3 | A hook or commit waits for a build of `ze` | a slow tool call in every session | no hook, `spec`, `session`, `job`, `scratch` or `commit create` path may start a build of `ze`. AC-7 holds it |
| R-4 | A check compares a new page with an old `ze` | a finding that disappears on a second run | the build is keyed on the source it was made from, and the reader refuses another key |
| R-5 | A forwarded run takes two job slots, or none | a second row in `./le job report` | the slot is taken in `le` and inherited (AC-3) |
| R-6 | Guests and containers get `le` and not the Ze test build | "cannot start" inside a guest | both are staged by the one function that builds the Linux `le` |
| R-7 | Checks get slower, because Ze must be built first | measured in phase 3 | one build serves every check of a run, and the Go cache keeps it warm. The cost was accepted in O-2 |
| R-8 | Another session's half-written edit breaks the build of a working-tree `ze` | a compile error naming a file nobody here touched | the message names the file and says that the check did not run |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | `./le` for every session, the hooks included. No shipped program changes behavior |
| How is it reverted? | Each phase is its own commit. The launcher keeps running the previous build when a new one fails its smoke test |
| Who else touches this path? | Every session. `spec-le-builds-every-personality` (skeleton) and `spec-snapshot-builds-and-built-commits` (design) name the same launcher and builders |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le test ui pipe-local-command` | → | the launcher reaches a build that holds the harness commands | `TestLauncherSendsEverySuiteToABuildWithTheHarness` |
| `./le help` | → | the new main package of `le` | `TestLeHasItsOwnMainPackage` |
| `./le cli list` | → | the shared builder and the inventory command | `TestCLIListReadsABuiltZe` |
| `le test fixture <name>` in a `.ci` file | → | the Ze test build | `test/ui/le-forwards-to-the-test-build.ci` |
| `./le build gokrazy` | → | `ze-host` | `TestBuildGokrazyStartsZeHost` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The dependency list of `le`'s main package, on macOS and Linux | It holds `internal/le`, core packages, test-runner packages with no Ze code, and the toolbox: the command engine and its registry, and the YANG compiler with what it needs. The test prints any other package with the import that brings it in | The toolbox packages, by O-3. The kernel and file-system leaves under `internal/appliance`, because they hold no component code and the trim needs them with no build |
| AC-2 | `./le help \| json` before and after the split | Every command and action listed before is listed after, with the same help | None missing. `ze le` is not an `le` command and ends |
| AC-3 | `le test fixture`, `le test peer`, each mock, each suite, `chaos run`, typed as today | The command runs in the Ze test build and answers the same output and exit code, under one job slot | Runner commands that hold no Ze code stay in `le`, because starting a program would gain nothing |
| AC-4 | The inventory of the Ze test build against a shipped-tag `ze` of the same source | The lists that both can print are equal | The test build's own root, which the inventory names as its own and leaves out. The fleet demo's build refuses to print an inventory, because it holds more than a shipped `ze` |
| AC-5 | Each converted check, on a tree with one planted fault and on a clean one | It reports the fault with exit 1, and passes the clean tree. When `ze` cannot be built or a list is empty, it exits 2 and says that the check did not run | None: a check that cannot read Ze has no verdict |
| AC-6 | `./le build gokrazy` with the arguments used today | `ze-host` writes the same image, and `le` returns its exit code. When `bin/ze-host` is older than its sources, it is built first. With an empty kernel cache and no name server configured for Ze, the downloads succeed as today. The docker-host image build answers the same | `./ze-host appliance build` stays the operator's command, because it is the same builder |
| AC-7 | A commit that changes only router code, then hooks, `./le spec current`, `./le job report` and the store trim | They answer from the present `le`, and no build of `le` or `ze` starts | A commit that changes the toolbox or `le` starts one build of `le`, because `le` changed |
| AC-8 | `./le test ui pipe-local-command` after phase 1 alone | The test passes | Suites with no harness command keep the everyday build in phase 1; phase 6 removes the distinction |
| AC-9 | Each shipped `ze` flavor, built and asked for `help` | It lists the same commands as before this spec, and its dependency list holds only product packages: no `internal/le`, no fixture, no inventory or harness command | `zetest` builds keep their test seams, because they are test binaries and never ship |
| AC-10 | The committed plugin list, read before and after `ze_le` goes, from one commit | Both lists name the same plugins and registrations | None: the source did not change, so neither may the list |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestLauncherSendsEverySuiteToABuildWithTheHarness` | AC-8: each suite command whose `.ci` files name a harness command reaches a build that holds it | |
| `TestLeHasItsOwnMainPackage` | AC-2: the built `le` names its own main package and lists the whole command tree | |
| `TestLeLinksOnlyTheToolbox` | AC-1 | |
| `TestNormalZeLinksNoInternalLe` | AC-9, with the harness and inventory packages added | |
| `TestInventoryMatchesTheShippedZe` | AC-4 | |
| `TestCLIListReadsABuiltZe` | AC-5: the first converted check | |
| `TestAnEmptyInventoryIsNotAPass` | AC-5: an empty or absent list exits 2 | |
| `TestForwardedCommandKeepsWordsAndExitCode` | AC-3 | |
| `TestForwardedRunHoldsOneSlot` | AC-3, R-5 | |
| `TestBuildGokrazyStartsZeHost` | AC-6: arguments and exit code | |
| `TestImageDownloadsRunInLe` | AC-6: on an empty cache `le` fetches, and `ze-host` resolves no name | |
| `TestCommittedPluginListKeepsEveryPlugin` | AC-10 | |
| `TestEverydayCommandsStartNoZeBuild` | AC-7, R-3 | |
| `TestTheBuiltZeMatchesTheSourceItIsAskedAbout` | R-4 | |

### Boundary Tests (numeric inputs)
N-A: no numeric input is added.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `pipe-local-command` | `test/ui/pipe-local-command.ci` | existing; red today through `./le test ui`, green after phase 1 | |
| `le-forwards-to-the-test-build` | `test/ui/le-forwards-to-the-test-build.ci` | a developer types a harness command and gets its answer and exit code | |

## Subsystems changed
- `internal/le` - the root package: the command list of the second build is deleted, and the everyday list is what `cmd/le` links
- `cmd/ze` - the le personality leaves; the test build and the developer build of `ze-host` get their tags
- `cmd/le` - the new main package of `le`
- `internal/le/le` - the dispatch root serves one program name
- `internal/le/build` - the image build starts `ze-host`
- `internal/le/repo` - the exported build of `le`, the tag list
- `internal/le/linuxle` - the Linux `le` and the Ze test build beside it
- `internal/le/cli` - the command checks ask a built `ze`
- `internal/le/config` - the configuration checks ask a built `ze`
- `internal/le/doc` - the documentation checks ask a built `ze`
- `internal/le/arch` - the enumeration check asks a built `ze`
- `internal/le/plugin` - the shared builder and reader of a `ze`; the conformance check moves to the test build
- `internal/le/feature` - the feature report asks a built `ze`
- `internal/le/site` - the website facts ask a built `ze`, the demos that call Ze's code run in the test build, and the fleet demo in a build of its own with `ze_fleet_ui` added
- `internal/le/test` - commands that run Ze's code are forwarded
- `internal/le/mock` - commands that run Ze's code are forwarded
- `internal/le/chaos` - chaos runs are forwarded
- `internal/le/interoplab` - the lab images stage the test build; the lab checks that decode packets with Ze's codecs move to `internal/test`
- `internal/le/scratch` - the kernel cache names come from the leaf package
- `internal/le/rfc` - the kernel options come from the leaf package
- `internal/le/setup` - the kernel tree comes from the leaf package
- `internal/test` - the harness and its fixtures stop importing `internal/le`, and register in the test build
- `internal/appliance` - the kernel and file-system leaves; one developer command for `ze-host`
- `internal/component/bgp/reactor` - the build tag of one test seam

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | no router command or setting |
| YANG validation constraints | N-A | no leaf |
| YANG custom validators | N-A | no leaf |
| CLI commands/flags | Yes | `ze harness`, only under `ze_harness`; one `ze-host appliance` command, only under `ze_host_dev`; neither ships |
| CLI grammar (keyword before value) | Yes | `inventory <list>` follows `ai/rules/cli.md` |
| Editor autocomplete | N-A | no configuration |
| Functional test for new RPC/API | Yes | `test/ui/le-forwards-to-the-test-build.ci` |
| Pipe completeness | Yes | the checks keep answering through le's renderer |
| Env var registration | Yes | `ze.gok.debug` moves with the image build |
| Doctor check for runtime dependencies | No | developer programs only |
| Doctor code per problem class | No | no router log line or refusal |
| Prometheus counters/metrics | No | no router state |
| BGP family surface (new SAFI / capability / attribute) | N-A | none |

Discovery: the `le` row of `ai/INDEX.md` names the two programs. AC-1's test
prevents regression, the registries keep the forwarded set, and `./le help`
shows every command.

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | no operator sees the change |
| 2 | Config syntax changed? | No | none |
| 3 | CLI command added/changed? | No | `ze le` is in no shipped build |
| 4 | API/RPC added/changed? | No | none |
| 5 | Plugin added/changed? | No | none |
| 6 | Has a user guide page? | Yes | `docs/guide/appliance.md`: `./le build gokrazy` starts `ze-host` |
| 7 | Wire format changed? | No | none |
| 8 | Plugin SDK/protocol changed? | No | none |
| 9 | RFC behavior implemented, changed, or newly proven? | No | none |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md`, `docs/architecture/testing/runner-architecture.md`, `docs/architecture/testing/interop.md`, `docs/architecture/testing/qemu-integration.md`, `docs/contributing/testing.md` |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | none |
| 12 | Internal architecture changed? | Yes | `docs/architecture/le-tooling.md`, `docs/architecture/core-design.md`, `docs/architecture/system-architecture.md`, `ai/doors/system.md`, `docs/contributing/running-commands.md`, `ai/INSTRUCTIONS.md` (Programs table), and the pages that name the `ze_le` build: `docs/architecture/plugin/feature-gates.md`, `docs/architecture/overview.md`, `docs/architecture.md`, `docs/DESIGN.md`, `docs/architecture/testing/tracked-build-gate.md`, `docs/contributing/gh-pages.md`, `docs/contributing/patching-the-standard-library.md`, `docs/contributing/committing.md`, `ai/patterns/cli-command.md`, `ai/INDEX.md` |
| 13 | Route metadata keys added/changed? | No | none |
| 14 | Prometheus counters added/changed? | No | none |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | the shipped set is unchanged |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | derived in each phase with `./le spec citation anchors` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/contributing/github-notifier.md` (the build it installs), `docs/architecture/appliance/builder.md`, `docs/architecture/appliance/gokrazy-build-pins.md` |

### Public Pages (BLOCKING when an operator sees the change)
Operators see no change: no shipped program, command, setting or message
changes. The website's size map of `le` is remeasured in phase 6, because the
number it shows will be smaller.

## Design presentation

### What changes

`le` becomes a program of its own. It keeps its commands and loses the router.
When a check needs to know what Ze contains, `le` builds a `ze` and reads the
list it prints. When a test must run Ze's own code, `le` starts a Ze test build
with the same words. When you build an appliance image, `le` starts `ze-host`.

A check always asks a `ze` made from the source it judges. A check of a commit
asks a `ze` built from that commit. A check of your uncommitted work asks a
`ze` built from the working tree. Without this, a check would compare your new
page with an old `ze`.

| Program | Built from | Holds | Ships |
|---------|-----------|-------|-------|
| `ze` | `cmd/ze` | the router | yes |
| `ze-host` | `cmd/ze` | the image builder | no |
| Ze test build | `cmd/ze` | the router, the test harness, the list printer | no |
| `le` | `cmd/le` | the development commands and the shared toolbox | no |

### Before and after

1. **A commit that changes only BGP code.** Before: it can rebuild the second
   `le`, which holds all of Ze. After: no `le` is rebuilt.
2. **`./le test ui pipe-local-command`.** Before: it fails, because the everyday
   `le` has no fixture command. After phase 1: it passes.
3. **`./le cli list`.** Before: `le` reads the commands compiled into itself.
   After: it builds `ze` if needed, asks it, and prints the same table. The
   first run after a change to Ze is slower. The time is not measured yet.
4. **`./le build gokrazy`.** Before: `le` builds the image. After: `le` builds
   `ze-host` if needed and starts it. The command and the image are the same.
   `le` still does the downloads, because Ze programs never use the DNS of the
   machine they run on.
5. **`ze le help`** in a developer build. Before: it prints the help of `le`.
   After: `le` is an unknown command of `ze`. Type `./le help`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep two builds of `le` and repair the routing list | `le` still holds the router, which O-2 refuses, and the list can go wrong again |
| Generate files that list what Ze registers, and let `le` read them | the files go stale between a change and the next generation, and Thomas chose to ask a binary |
| Let `le` hold no Ze code at all | it needs its own copy of the command engine, and a third program for the YANG compiler |
| Add the lists to the shipped `ze` as commands | operators would see commands that only development needs |
| Let `ze-host` do the downloads | it would need a name server configured on the developer's machine, or the host's DNS, which Ze programs may not use |
| Make the test build and the list printer two programs | a second whole build of Ze for every run, with nothing gained once AC-4 holds |

### Documents departed from

`docs/architecture/le-tooling.md`, section "Where it sits". It says today that
`le` is a personality of `cmd/ze` and may link the product root
`internal/component/plugin/all`. After this work it says that `le` has its own
main package and links the toolbox only. The rule that a shipped `ze` never
links `internal/le` stays.

Six other pages say the same thing in their own words, and change with it:

| Page | Before | After |
|------|--------|-------|
| `docs/architecture/core-design.md`, "Command engine and composition roots" | `ze` and `le` are two forms of one program, and `ze le` gives le's commands | two programs that share one command engine; `ze le` is gone |
| `docs/contributing/running-commands.md`, "Launcher builds do not overwrite running binaries" | two builds of `le`, chosen by a list in the launcher | one build of `le`; the second directory holds the Ze test build |
| `ai/doors/system.md`, "The core knows nothing, and everything registers" | `le` may link the whole router | `le` links the shared toolbox only |
| `docs/architecture/system-architecture.md`, "Composition roots" | a build tag puts `le` inside `ze` | the tag is gone |
| `docs/architecture/testing/interop.md`, "Optional sidecars" | the lab daemon that can be made to panic is built with le's tag | the same daemon, built with the test build's tag |
| `docs/architecture/plugin/feature-gates.md`, "Committed plugin source population" | the plugin list is read as `le` links it | the list is read as the shipped `ze` links it |

### Choices for Thomas

None open. O-2 and O-3 answered the two that the design needed.

## Implementation Steps

Each phase is one commit or more, and `./le` works after each one.

1. **Phase: Wiring and the live defect** -- send every suite that uses a harness command to the build that holds it. Lands on its own
   - Tests: `TestLauncherSendsEverySuiteToABuildWithTheHarness`, `pipe-local-command`
   - Verify: red before, green after; `./le test unit` stays on the everyday build
2. **Phase: The test build** -- the tag `ze_harness`, the `ze harness` root, the inventory command; `internal/test` stops importing `internal/le`; helpers both sides use move out of `internal/le`
   - Tests: `TestInventoryMatchesTheShippedZe`, `TestNormalZeLinksNoInternalLe`
   - Verify: the test build starts and links no `internal/le`; fixtures that test `le` start it as a program
3. **Phase: Checks ask** -- one builder and reader of a `ze`; convert the checks of `arch`, `cli`, `config`, `doc`, `feature`, `plugin`, `push`, `site`; measure the added time
   - Tests: `TestCLIListReadsABuiltZe`, `TestAnEmptyInventoryIsNotAPass`, `TestTheBuiltZeMatchesTheSourceItIsAskedAbout`
   - Verify: each converted check is seen red on a planted fault; its in-process read is deleted in the same commit
4. **Phase: Tests forward** -- the harness commands, mocks and chaos runs keep their `le` registration and start the test build; the lab checks and website demos that call Ze's code move to `internal/test` and are forwarded the same way; labs, guests and containers stage the test build
   - Tests: `TestForwardedCommandKeepsWordsAndExitCode`, `TestForwardedRunHoldsOneSlot`, `le-forwards-to-the-test-build`
   - Verify: time one suite before and after (A-4). When the extra start is visible, the runner starts the test build directly for the commands it recognises
5. **Phase: Images** -- the kernel and file-system leaves leave the image builder's package; `ze-host` gets its developer command; `./le build gokrazy`, the docker-host image, the release parts list and the deployment database go through `ze-host`; the kernel source, builder image and firmware downloads run in `le` first; the QEMU tests that call the image builder (`install_config_push.go`, `hugepages.go`) get what they need from the leaves or from `ze-host`
   - Tests: `TestBuildGokrazyStartsZeHost`, `TestImageDownloadsRunInLe`
   - Verify: the store trim, the RFC kernel evidence and the guest kernel lookup start no build; a refusal that tells the developer to rebuild a kernel names a command that works on an empty cache (`runtimeKernelRebuild`)
6. **Phase: Its own program** -- `cmd/le`; the launcher, the exported build, the Linux build and the notifier installer use it; `ze_le`, `le_command_zone`, the second `le` build and `register_ze.go` are deleted
   - Tests: `TestLeHasItsOwnMainPackage`, `TestLeLinksOnlyTheToolbox`, `TestEverydayCommandsStartNoZeBuild`, `TestCommittedPluginListKeepsEveryPlugin`
   - Verify: the input key of `le` is derived from its dependency list; the size map is remeasured

Each phase edits the pages its change makes wrong in the same commit.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Correctness | No converted check can pass without having read a list |
| Data flow | No package of `le` reads a Ze registry in process |
| No layering | No in-process path stays beside the program it was replaced by |
| Shared machine | One build of `ze` serves a whole run, inside the core limits of the launcher |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `le` from its own main package | the Go build record of the newest build names `cmd/le` |
| `le` without the router | `TestLeLinksOnlyTheToolbox` |
| No `ze_le` tag | a search of the tree finds it only in historical records |
| One kind of `le` | the launcher holds no zone list |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Which program is started | `le` starts only a program it built, by absolute path, never one found through `PATH` |
| Test seams | the panic seam and the harness are in no shipped flavor (AC-9) |
| Input key | the key of `le` covers every file its build reads |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| A list differs between the test build and a shipped `ze` | A-3 is broken → DESIGN |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- A hand-written routing list in the launcher broke a suite, because nothing compared it with what each build registers.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The test build and the list printer are one program | two programs | one build of Ze per run; AC-4 proves that its lists are the shipped ones |
| Forwarded commands stay registered in `le` | the launcher or the runner sends them directly | help, completion, job admission and the runner's working-directory rule keep one source |
| Kernel cache names and kernel options are leaves, not questions to `ze-host` | ask `ze-host` | the store trim runs from everyday calls and may never wait for a build |
| Developer commands of `ze-host` sit behind their own tag | plain `ze_setup` | `ze-setup` ships with `ze_setup` |

## Known Limitations
- The YANG compiler stays in `le`, because it runs before Ze can be built. A change to it still rebuilds `le`.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints

### Goal Gates (MUST pass)
- [ ] AC-1..AC-10 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit
- [ ] Integration and Documentation checklists answered with evidence
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script

## Review Gate

### Run 1 (initial)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|
