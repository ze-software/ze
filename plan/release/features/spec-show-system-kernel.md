# Spec: show-system-kernel

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Exposes running Linux kernel identity, security vulnerability mitigations, redacted command line, and appliance build provenance with discrepancy detection across Ze's CLI and management APIs. |
| RFC gaps | - |
| Depends | - |
| Phase | 6/6 |
| Handoff | - |
| Updated | 2026-12-25 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Provide a native, strictly read-only operational command `show system kernel` that exposes running Linux kernel metadata, vulnerability mitigations, a redacted kernel command line, and (on Ze-managed appliances) machine-readable build provenance with running-versus-installed discrepancy detection. Auditors and automation must be able to inspect the exact running kernel, identify explicit security backports, and distinguish verified facts from unavailable or unverifiable data without OS shell access and without inferring vulnerability resolution from the kernel version alone.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts for registries, process boundary, and command surfaces
  → Constraint: register commands once in YANG and `pluginserver.RegisterRPCs` plus offline data fallback so CLI, SSH, REST, gRPC, web, and MCP share one payload and schema
  → Constraint: keep shared helpers in `internal/core/` and avoid cross-plugin direct imports
- [ ] `docs/architecture/host/inventory.md` - hardware inventory component design and `Detector.Root` convention
  → Decision: extend `internal/component/host.Detector` (injectable filesystem root, stdlib only, Linux/non-Linux build-tag pairs) rather than introducing a second procfs/sysfs library
  → Constraint: non-Linux builds return `ErrUnsupported` from `_other.go` stubs
- [ ] `docs/architecture/cli/output-and-pipes.md` - one rich data tree per subject, row lists, depth limiting, and kebab-case keys
  → Decision: declare `ShapeDoc`, column orders, pipe views (`status`, `summary`, `get`, `depth`, `recursive`), and branch aliases (`runtime`, `provenance`, `mitigations`, `patches`, `verification`); emit all nested collections as arrays of row objects with identity fields
- [ ] `docs/architecture/api/commands.md` - command surface design decisions
  → Constraint: stop the command path at `show system kernel`; no subcommands for views, no `| limit` keys or default selector, and plain-English lowercase kebab-case JSON keys matching table headings
- [ ] `docs/architecture/command-ownership.md` - owning plugin layout and container-merge YANG
  → Decision: keep `show system kernel` in `internal/plugins/host-cmd/` (YANG container merge in `yang/ze-host-cmd.yang`, RPC handler and doctor check in `cmd/`) and its offline fallback in `internal/plugins/host/`
- [ ] `docs/architecture/diagnostics/procfs-diagnostics.md` - built-in `/proc` readers and Linux/non-Linux file pairs
  → Constraint: platform differences use explicit `//go:build linux` and `//go:build !linux` pairs, never runtime `GOOS` checks
- [ ] `docs/architecture/appliance/kernel-profiles.md` - runtime kernel build, `patches/series`, and `kernelSourceSHA256`
  → Constraint: `deploy/kernel/runtime/runtime.require` already mandates `CONFIG_IKCONFIG=y` and `CONFIG_IKCONFIG_PROC=y`; patches apply with `--fuzz=0`
- [ ] `docs/architecture/appliance/build-artifacts.md` - runtime kernel cache key and atomic publication
  → Constraint: `kernelbuilder.BuildSources` (`recipe.go`, `worker.go`) are hashed into the kernel cache key; keep manifest generation deterministic from verified kernel build inputs only (no repo git HEAD inside `worker.go` or `recipe.go`)
- [ ] `docs/architecture/appliance/gokrazy-build-pins.md` - `instance.Prepare` and `/etc/linux-gpl-notice` via `ExtraFileContents`
  → Decision: place `/etc/ze/kernel-manifest.json` in each A/B read-only root slot via `PackageConfig["github.com/ze-software/ze/cmd/ze"].ExtraFileContents`, the same seam as `/etc/linux-gpl-notice` and `/etc/ze/image-signing.pub`
- [ ] `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` - shared credential redaction in `internal/core/redact`
  → Constraint: keep redaction fail-closed in the leaf `internal/core/redact` package so both `show system kernel` and `show host | kernel` share one `redact.KernelCmdline` helper

### RFC Summaries (Scope: cli)
- [ ] N-A - no RFC governs Linux kernel audit commands or appliance build manifests

**Key insights:**
- Runtime facts are always read dynamically from `/proc` and `/sys`; the build manifest supplies only what the compiled kernel cannot carry (verified upstream tarball URL and SHA-256, deterministic source revision digest, ordered patch list with SHA-256 and explicit security backport headers, and expected build identity for discrepancy detection).
- Storing `/etc/ze/kernel-manifest.json` in the read-only root filesystem (via gokrazy's packer `ExtraFileContents`) binds each manifest to its A/B slot, avoiding the stale-manifest hazard of the shared `/perm` partition.
- `show host | kernel` currently returns `/proc/cmdline` unredacted; sharing `redact.KernelCmdline` closes that gap across both commands.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/host/kernel_linux.go` - `DetectKernel` reads `/proc/sys/kernel/osrelease`, `/proc/version`, unredacted `/proc/cmdline`, `/proc/stat` `btime`, `/proc/cpuinfo` `microcode`, and 7 CPU flags using `Detector.procPath` and `runtime.GOARCH`.
- [ ] `internal/component/host/inventory.go` - defines `KernelInfo`, `PlatformInfo`, `PlatformType`, and `Detector{Root string}`.
- [ ] `internal/component/host/platform_linux.go` - classifies `gokrazy`, `container`, `systemd`, and `plain-linux` using `Detector.root()`.
- [ ] `internal/component/host/show_tree.go` - defines `SectionDetector`, `EvaluateShowHost`, lazy branch collection, and `| get` traversal.
- [ ] `internal/plugins/host-cmd/cmd/show_host.go` - registers `show host` (`ze-host:show-all`), `ShapeDoc`, column order, pipe filters, and branch aliases.
- [ ] `internal/plugins/host-cmd/cmd/show_kernel_log.go` - registers `show system kernel-log` metadata beside `ze-host:show-system-kernel-log`.
- [ ] `internal/plugins/host-cmd/yang/ze-host-cmd.yang` - declares `show host`, `show host trend`, and `show system kernel-log`.
- [ ] `internal/plugins/host/host.go` and `internal/plugins/host/register.go` - register offline data fallbacks for `show host` and `show host trend` via `command.MustRegisterOfflineDataFallback`.
- [ ] `internal/core/redact/redact.go` - defines `Placeholder` (`<redacted>`), `IsPasswordHash`, `PrivateKeyPEM`, `URL`, `URLError`, `Command`, `JSON`, and `isSecretConfigKey`.
- [ ] `internal/core/kernelrelease/kernelrelease.go` - classifies release strings ending in `-ze` (`IdentityZe`, `IdentityVendor`, `IdentityUnknown`).
- [ ] `internal/appliance/kernelbuilder/worker.go` - downloads and verifies `linux-<version>.tar.xz` against `kernelSourceSHA256`, extracts source, applies `patches/series` with `--fuzz=0`, compiles `vmlinuz`/`modules`, and copies `.config`.
- [ ] `internal/appliance/kernelbuilder/recipe.go` - defines `BuildSources` and `writeProvenance`, writing flat `kernel.version` with `version`, `target`, `profile`, `arch`, `modules`, `builder`, `source-url`, `source-sha256`, and optional firmware pins.
- [ ] `internal/appliance/instance/kernelpkg.go` and `internal/appliance/instance/provenance.go` - read `kernel.version`, refuse missing source fields, and write `/etc/linux-gpl-notice` into `ExtraFileContents`.
- [ ] `internal/appliance/build_update.go` - writes `/etc/ze/image-signing.pub` into `ExtraFileContents` during named appliance builds.
- [ ] `internal/appliance/manifest.go` and `internal/appliance/cmd_build.go` - write `ze/build.json` into shared `/perm` (diagnostic aid for `ze version`, not slot-bound).
- [ ] `internal/component/authz/authz.go` - enforces RBAC profiles across management surfaces (`show` commands are read-only).

**Behavior to preserve:**
- `show host` and `show host | kernel` keep their existing command path, JSON envelope, and field names (`release`, `version`, `architecture`, `cmdline`, `boot-time`, `boot-time-unix`, `microcode-revision`, `arch-flags`).
- `show system kernel-log` and `show host trend` remain unchanged.
- `kernel.version` provenance file format and `/etc/linux-gpl-notice` generation remain intact for existing readers.
- Existing `ze` binaries on externally managed Linux hosts continue running with no required manifest file.
- Existing `ze appliance build` and `./le build gokrazy` workflows continue placing `/etc/ze/image-signing.pub` and `/etc/linux-gpl-notice` unchanged.
- Non-Linux hosts (macOS dev machines) continue compiling cleanly with `_other.go` stubs returning `ErrUnsupported`.

**Behavior to change:**
- Add `show system kernel` (`ze-host:show-system-kernel`) across YANG, daemon RPC, offline fallback, and all daemon-backed management APIs (CLI, SSH, REST, gRPC, Web, MCP).
- Redact sensitive values in `/proc/cmdline` through one shared `redact.KernelCmdline` helper used by both `show system kernel` and `show host | kernel`.
- Emit `kernel-manifest.json` during appliance runtime kernel builds and place `/etc/ze/kernel-manifest.json` into each A/B root slot via `ExtraFileContents`.
- Register a `DoctorPhasePreConfig` `ze doctor` check in `internal/plugins/host-cmd/cmd` (matching `storageGrownDoctorCheck` so it runs in both local `ze doctor` and daemon `show doctor`) reporting malformed manifests or running-versus-manifest discrepancies on appliances.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Runtime kernel collector | `internal/component/host/kernel_linux.go` `Detector.DetectKernel`; `internal/component/host/inventory.go` `KernelInfo` | Reads `/proc/sys/kernel/osrelease`, `/proc/version`, unredacted `/proc/cmdline`, `/proc/stat`, `/proc/cpuinfo`, and `runtime.GOARCH` via injectable `Detector.Root` | Extends: shares `redact.KernelCmdline` with `DetectKernel` and adds `DetectKernelAudit` and `EvaluateShowSystemKernel` on the same `Detector` |
| Host command YANG and RPCs | `internal/plugins/host-cmd/yang/ze-host-cmd.yang`; `internal/plugins/host-cmd/cmd/show_host.go` | Owns `show host` (`ze-host:show-all`) and `show system kernel-log` (`ze-host:show-system-kernel-log`) with `ShapeDoc`, column orders, pipes, and aliases | Extends: adds `show system kernel` (`ze-host:show-system-kernel`) in the same module and command package |
| Offline data fallback | `internal/plugins/host/register.go`; `internal/plugins/host/host.go` | Registers `command.MustRegisterOfflineDataFallback` for `show host` and `show host trend` using the shared evaluator | Extends: registers the offline fallback for `show system kernel` calling `host.EvaluateShowSystemKernel` |
| Platform classifier | `internal/component/host/platform_linux.go` `DetectPlatform` | Classifies `gokrazy`, `container`, `systemd`, `plain-linux`, `darwin` | Extends (uses): distinguishes Ze appliance roots from externally managed Linux systems |
| Kernel release classifier | `internal/core/kernelrelease/kernelrelease.go` `Classify`, `IsZe` | Classifies Linux kernel release strings ending in `-ze` as `IdentityZe` vs `IdentityVendor` vs `IdentityUnknown` | Extends (uses): feeds `installation-mode` and discrepancy classification without duplicating the `-ze` suffix |
| Credential redactor | `internal/core/redact/redact.go` `Placeholder`, `IsPasswordHash`, `PrivateKeyPEM`, `URL`, `isSecretConfigKey` | Leaf redaction helpers for commands, JSON, URLs, password hashes, and PEM keys | Extends: adds `KernelCmdline` reusing the same placeholder, hash, URL, PEM, and secret-key predicates |
| Runtime kernel builder and provenance | `internal/appliance/kernelbuilder/worker.go` `RunWorker`; `internal/appliance/kernelbuilder/driver.go` `Build`; `internal/appliance/kernelbuilder/recipe.go` `writeProvenance` | Builds pinned `linux-7.4` with `--fuzz=0` patches, enforces `CONFIG_IKCONFIG`/`CONFIG_IKCONFIG_PROC`, deletes `workspace` on `RunWorker` return, then `Build` writes flat `kernel.version` (the completion marker read by `runtimekernel_publish.go`) | Extends: `RunWorker` extracts `kernel.release`, `compile.h`, `vmlinux` ELF build-id, `.config` SHA-256, `vmlinuz` SHA-256, and ordered patch metadata before deleting `workspace` (writing a build-metadata staging file in `OutputDir`); `driver.go` `Build` combines those facts with `backend` and `target` to publish `kernel-manifest.json`, then writes `kernel.version` last so the atomic completion marker stays intact |
| Root-slot file placement | `internal/appliance/instance/kernelpkg.go` `addLinuxNotice`; `internal/appliance/build_update.go` `setExtraFileContent` | Places `/etc/linux-gpl-notice` and `/etc/ze/image-signing.pub` in the read-only root filesystem via `ExtraFileContents` | Extends: places `/etc/ze/kernel-manifest.json` through the same `ExtraFileContents` seam, refusing collisions or missing/malformed manifests |
| Doctor pre-config check registry | `internal/plugins/host-cmd/cmd/register_doctor_codes.go`; `internal/plugins/host-cmd/cmd/storage_grown_doctor.go` `storageGrownDoctorCheck`; `internal/core/diagnostic/doctor_registry.go` | Registers host-cmd `DoctorPhasePreConfig` checks (reading host/disk state directly without config, running in both local `ze doctor` and daemon `show doctor`) and diagnostic codes | Extends: registers the `DoctorPhasePreConfig` kernel provenance/discrepancy check and its two diagnostic codes |
| RBAC authorization | `internal/component/authz/authz.go` `Store.Authorize` | Treats `show` commands as read-only and applies built-in `read-only`/`admin` and custom profiles across every management surface | Does not apply (reused unchanged): `show system kernel` inherits read-only RBAC automatically |
| Shared `/perm/ze/build.json` and host SBOM | `internal/appliance/manifest.go` `BuildManifest`; `internal/appliance/sbom.go` `writeImageSBOM` | Writes image identity into shared `/perm` (survives A/B switch) and host-side `<img>.spdx.json` | Does not apply for on-device slot provenance: `/perm` is shared across A/B slots and would report stale provenance after rollback |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A command is declared once and reaches every interface." | agrees | `show system kernel` is declared once in `ze-host-cmd.yang`, registered via `pluginserver.RegisterRPCs` and `MustRegisterOfflineDataFallback`, and reaches CLI, SSH, web, REST, gRPC, and MCP unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "The pipe wins: a command path names the subject and stops" | agrees | The command path stops at `show system kernel`; views (`status`, `summary`, `runtime`, `provenance`, `mitigations`, `patches`, `verification`) are pipes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "A pipe operation works on the answer of the command before it." | agrees | Declared views and aliases project or summarize the `show system kernel` document without changing what the command reads. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "When BGP graceful restart is enabled, reserve storage for its restart marker" | agrees | This spec does not touch BGP graceful restart or restart-marker storage. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | `show system kernel` returns structured records with scalar keys and nested row arrays; generic pipe table rendering formats them as ruled. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | This spec does not touch BGP commands or `show bgp` pipe boundaries. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative" | agrees | This spec adds only a read-only `show` command and touches no interface mutations. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | This spec does not touch `ze interface` shell commands. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "Each operational subject owns one rich, logically nested data tree." | agrees | `show system kernel` owns one document tree with `runtime`, `provenance`, `verification`, and `unavailable` branches and lazy/projected aliases. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "`\| status` and `\| summary` are standard pipe commands across subjects." | agrees | `show system kernel` declares `\| status` and `\| summary` and no path-baked `status`/`summary`/`detail` subcommands. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | Rendering delegates entirely to the shared pipe formatter; structured JSON/YAML payloads never change shape with terminal width. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | Every nested collection (`mitigations`, `patches`, `security-backports`, `checks`, `discrepancies`, `unavailable`) is a JSON array of row objects with an explicit identity field. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | This spec does not touch BGP peer-row commands. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "Uniform route payload shape and pipe lookup: every BGP route row" | agrees | This spec does not touch BGP route rows. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "Every command that has `\| limit` keys declares one default selector" | agrees | `show system kernel` declares zero `\| limit` keys and no default selector. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "When the one word typed after a command names a view that command registers" | agrees | Registered view aliases (`runtime`, `provenance`, `mitigations`, `patches`, `verification`, `status`, `summary`) work via the standard dispatcher rewrite with no child commands beneath `show system kernel`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "A word left over after a command's declared grammar, and after the view-word or default-selector rewrite, is refused" | agrees | `show system kernel` registers `RegisterChildBoundary` and lets the dispatcher refuse unknown leftover words. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | `show system kernel` has no `\| limit` keys. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family" | agrees | This spec does not touch `show bgp` or `show bgp rib`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | `show system kernel` is new with no legacy aliases or retired-spelling redirects. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | `show system kernel` has no child commands, so no view alias can collide with a child. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "A configured object whose name is the word of a child command" | agrees | `show system kernel` selects no configured object. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | This spec does not touch `show bgp rib` or `show rib`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "`\| limit` is pre-processing: it narrows the command's own data, in the daemon or the plugin" | agrees | `show system kernel` declares no `\| limit` keys; generic post-processing `\| where` filters its row lists. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "The BGP peers are their own subject, `show bgp peer`, singular" | agrees | This spec does not touch `show bgp peer`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "`show bgp peer` answers the peer rows themselves, a list" | agrees | This spec does not touch `show bgp peer`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "`show bgp \| summary` answers the BGP summary as the summary command" | agrees | This spec does not touch `show bgp \| summary`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "the state cell of each peer of `show bgp \| summary` takes the Junos `State\|#Active/Received/Accepted/Damped` form" | agrees | This spec does not touch `show bgp \| summary`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | This spec does not touch `show bgp peer \| history`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected" | agrees | Every field in `KernelAudit`, `kernel-manifest.json`, and column orders uses lowercase kebab-case with no display-only heading overrides. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "On `show bgp peer`, the default key is `name`." | agrees | This spec does not touch `show bgp peer`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "we also want to be able to filter per the destination ip (ip)" | agrees | This spec does not touch `show bgp peer`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "On `show bgp peer`, `\| limit asn 65001` selects peers in remote AS 65001." | agrees | This spec does not touch `show bgp peer`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "On `show bgp peer`, `name` selects a configured name only." | agrees | This spec does not touch `show bgp peer`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/host-cmd/cmd` | "A named commit holds announcements through its own action" | agrees | This spec does not touch BGP announcements or commit announce. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/core/redact` | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze install, updates it" | agrees | Placing `/etc/ze/kernel-manifest.json` in the read-only root slot keeps `/perm` untouched across updates and rollbacks. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/core/redact` | "The ext4 format of the persistent partition carries metadata checksums (`metadata_csum`)" | agrees | This spec does not modify the `/perm` ext4 format or store kernel manifests in `/perm`. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/core/redact` | "Every Ze installer (the ISO, PXE and ONIE installers) installs the A/B layout" | agrees | Putting `/etc/ze/kernel-manifest.json` inside each root slot matches the A/B layout so rollbacks keep slot-matched provenance. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/core/redact` | "An installer never reformats the persistent partition without telling the operator first." | agrees | This spec does not modify installer reformat behavior. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/core/redact` | "The partition table of an appliance disk is grown in an order that leaves the kernel a table to read" | agrees | This spec does not touch GPT growth ordering. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `internal/core/redact` | "The appliance persistent partition (/perm) is formatted at image build on the build host" | agrees | This spec does not change `/perm` formatting. |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/core/redact` | "A Ze release is named YY.WW.DR: the two-digit ISO 8601 week-numbering year" | agrees | This spec does not change Ze release naming; kernel upstream versions retain Linux kernel.org strings. |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/core/redact` | "R in YY.WW.DR is the build's number within its UTC day" | agrees | This spec does not change Ze nightly or release numbering. |
| `docs/architecture/resolve.md` | Design decisions | `internal/core/redact` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | This spec does not read or write `resolv.conf`. |
| `docs/architecture/resolve.md` | Design decisions | `internal/core/redact` | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | This spec performs no DNS lookups. |
| `docs/architecture/resolve.md` | Design decisions | `internal/core/redact` | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | This spec adds no DNS configuration file or option. |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/host` | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | This spec does not modify managed hub TLS reload behavior. |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/host` | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | This spec does not modify fleet web configuration editing. |
| `docs/architecture/appliance/build-artifacts.md` | The runtime kernel the appliance image boots | `internal/appliance/kernelbuilder` | "The kernel cache variant hashes the inputs that decide a kernel's bytes, and nothing else." | agrees | `kernel-manifest.json` derives strictly from verified kernel build inputs (`kernel.release`, `compile.h`, `vmlinux`, `.config`, `vmlinuz`, `kernelSourceSHA256`, `patches/series`); no unrelated checkout commit is hashed in. |
| `docs/architecture/appliance/gokrazy-build-pins.md` | GPLv2 source offer for the shipped kernel | `internal/appliance/instance` | "gokrazy copies only `lib/modules` from a kernel package into the root, so the kernel package cannot carry it." | agrees | `instance.Prepare` places `/etc/ze/kernel-manifest.json` via `ExtraFileContents` beside `/etc/linux-gpl-notice` and `/etc/ze/image-signing.pub`, never relying on the kernel package directory copy. |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Decisions | `internal/core/redact` | "Four shapes of input, four entry points, and each surface asks the one that fits it." | departs | Adds a fifth leaf entry point (`redact.KernelCmdline`) in `internal/core/redact` with additional Linux kernel command-line secret keys (`passwd`, `cryptkey`, `luks.*`, `systemd.credential*`, `sshkey`) beyond `isSecretConfigKey`/`isCredentialKey`, reusing `Placeholder`, `IsPasswordHash`, `PrivateKeyPEM`, `URL`, and `isSecretConfigKey`. See `### Documents departed from`. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- **Build time:** `kernelbuilder.RunWorker` receives `linux-<version>.tar.xz`, resolved config fragments, and `deploy/kernel/runtime/patches/series`, extracts `kernel.release`, `compile.h`, `vmlinux` ELF `NT_GNU_BUILD_ID`, `.config` SHA-256, `vmlinuz` SHA-256, and ordered patch metadata before deleting `workspace`, and writes that fragment to `OutputDir`. `driver.go` `Build` then adds `backend` and `target` to publish `kernel-manifest.json`, and writes `kernel.version` last so `runtimekernel_publish.go`'s completion marker stays intact.
- **Image assembly:** `instance.Prepare` reads `<kernel-tree>/kernel-manifest.json`, validates schema and digest fields, and writes it to `/etc/ze/kernel-manifest.json` via `PackageConfig["github.com/ze-software/ze/cmd/ze"].ExtraFileContents`.
- **Runtime:** Operator or API client executes `show system kernel` (with optional pipe operations) via CLI, SSH, REST, gRPC, Web, or MCP; offline CLI invokes the registered fallback in `internal/plugins/host`.

### Transformation Path
1. `authz` checks read-only access for `show system kernel` (same path as every `show` command).
2. Daemon RPC (`ze-host:show-system-kernel`) or offline fallback (`internal/plugins/host`) parses pipe operations (`status`, `summary`, `get`, `depth`, `recursive`, and branch aliases) and calls `host.EvaluateShowSystemKernel(detector, req)`.
3. `Detector.DetectKernelAudit()` reads live kernel facts dynamically via `Detector.Root`:
   - `/proc/sys/kernel/osrelease` (`release`), `/proc/version` (`version`, parsed `build-date` and `compiler`), `runtime.GOARCH` (`architecture`), and Linux `uname` machine string (`machine`).
   - `/sys/kernel/notes` parsed by a pure-Go bounded ELF note reader (64 KiB cap) for `NT_GNU_BUILD_ID` (`build-id`).
   - `/proc/config.gz` decompressed with a bounded reader (4 MiB cap) and hashed with SHA-256 (`config-sha256`).
   - `/proc/cmdline` passed through `redact.KernelCmdline` (`command-line`, `command-line-redacted`).
   - `/proc/sys/kernel/tainted` (`tainted`) and `/proc/cpuinfo` (`microcode-revision`, filtered `arch-flags`).
   - `/sys/devices/system/cpu/vulnerabilities/*` enumerated dynamically (no hardcoded list), mapping each entry to `name`, normalized `status` (`not-affected`, `mitigated`, `vulnerable`, `unknown`), and verbatim `detail`.
4. `Detector.DetectKernelAudit()` reads `/etc/ze/kernel-manifest.json` (bounded to 1 MiB) and records `provenance.status` as `present`, `absent`, or `malformed` (with parse reason).
5. Installation mode is classified from `DetectPlatform()` and `kernelrelease.Classify(release)`: `appliance` when running on `gokrazy` or when a Ze manifest is present or `kernelrelease.IsZe(release)` on read-only root; otherwise `host-managed`.
6. Verification compares:
   - `manifest-release`, `manifest-architecture`, `manifest-build-id`, and `manifest-config-sha256` between `runtime` and `provenance` (when `provenance.status` is `present`; `unverifiable` when `absent`; `mismatch` when `malformed` or any field differs).
   - `installed-modules` comparing `runtime.release` against directories under `/lib/modules/`.
   - `installed-boot-image` comparing `runtime.release` (and image SHA-256 when comparable) against readable kernel artifacts under `/boot/` when mounted; explicitly `unavailable` when `/boot` is unmounted or absent (never reported as `match` and never opening raw block devices).
7. Every missing, unreadable, or unverifiable item is added to `unavailable[]` with `item` and `reason`.
8. `DetectKernel()` (backing `show host | kernel`) routes its `/proc/cmdline` string through the same `redact.KernelCmdline` helper.
9. The `DoctorPhasePreConfig` `ze doctor` check in `internal/plugins/host-cmd/cmd` (matching `storageGrownDoctorCheck`, running in both local `ze doctor` and daemon `show doctor`) calls `DetectKernelAudit()` and emits `doctor-host-kernel-manifest-malformed` when `provenance.status` is `malformed`, or `doctor-host-kernel-discrepancy` when `verification.status` is `mismatch`.

### Typed Schema (`KernelAudit`)

| Field | Type | Description |
|-------|------|-------------|
| `installation-mode` | string | `appliance` or `host-managed` |
| `runtime` | object (`KernelRuntime`) | Live facts collected dynamically from `/proc`, `/sys`, and `uname` |
| `runtime.release` | string | Kernel release from `/proc/sys/kernel/osrelease` (for example `7.4.0-ze`) |
| `runtime.version` | string | Full banner from `/proc/version` |
| `runtime.architecture` | string | Go architecture name (`amd64`, `arm64`) |
| `runtime.machine` | string | Kernel `utsname.machine` (`x86_64`, `aarch64`) |
| `runtime.build-id` | string (optional) | Lowercase hex `NT_GNU_BUILD_ID` from `/sys/kernel/notes`; omitted when unavailable |
| `runtime.build-date` | string (optional) | Build timestamp parsed from `/proc/version` (RFC 3339 UTC when parseable, else verbatim string) |
| `runtime.compiler` | string (optional) | Compiler and toolchain string parsed from `/proc/version` |
| `runtime.config-sha256` | string (optional) | Lowercase hex SHA-256 of decompressed `/proc/config.gz`; omitted when unavailable |
| `runtime.command-line` | string | `/proc/cmdline` after `redact.KernelCmdline` |
| `runtime.command-line-redacted` | bool | True when redaction replaced one or more tokens |
| `runtime.tainted` | uint64 (optional) | Kernel taint bitmask from `/proc/sys/kernel/tainted` |
| `runtime.microcode-revision` | string (optional) | First `microcode` value from `/proc/cpuinfo` |
| `runtime.security-flags` | array of string | Sorted security-relevant CPU flags from `/proc/cpuinfo` (existing `show host \| kernel` keeps `arch-flags` for compatibility) |
| `runtime.mitigations` | array of `KernelMitigation` | Dynamic rows from `/sys/devices/system/cpu/vulnerabilities/*` (`name`, `status`, `detail`) |
| `provenance` | object (`KernelProvenance`) | Build manifest data (distinct from `runtime`) |
| `provenance.status` | string | `present`, `absent`, or `malformed` |
| `provenance.manifest-path` | string | `/etc/ze/kernel-manifest.json` |
| `provenance.reason` | string (optional) | Populated when `status` is `absent` or `malformed` |
| `provenance.schema-version` | int (optional) | Manifest schema version (`1`) when `present` |
| `provenance.kernel-release` | string (optional) | Expected kernel release (`include/config/kernel.release`) |
| `provenance.architecture` | string (optional) | Build target architecture (`amd64`, `arm64`) |
| `provenance.build-id` | string (optional) | Expected `NT_GNU_BUILD_ID` extracted from `vmlinux` |
| `provenance.build-date` | string (optional) | Build timestamp from `include/generated/compile.h` (`UTS_VERSION`) |
| `provenance.compiler` | string (optional) | Compiler/toolchain from `include/generated/compile.h` (`LINUX_COMPILER`) |
| `provenance.config-sha256` | string (optional) | Lowercase hex SHA-256 of resolved `.config` |
| `provenance.vmlinuz-sha256` | string (optional) | Lowercase hex SHA-256 of built `vmlinuz` |
| `provenance.upstream-version` | string (optional) | Pinned Linux upstream version (for example `7.4`) |
| `provenance.source-url` | string (optional) | Verified kernel.org tarball URL |
| `provenance.source-sha256` | string (optional) | Verified tarball SHA-256 |
| `provenance.source-revision` | string (optional) | Deterministic digest: `v<upstream>+sha256:<hex>` computed over `source-sha256` and ordered patch digests |
| `provenance.builder` | string (optional) | Build backend (`docker` or `qemu`) |
| `provenance.profile` | string (optional) | Kernel profile (`runtime`) |
| `provenance.patches` | array of `KernelPatch` | Ordered patch rows (`name`, `sha256`, `subject`, `security-backports`) |
| `provenance.security-backports` | array of `KernelSecurityBackport` | Explicit rollup rows (`id`, `patch`, `upstream-commit`, `description`), never inferred from version |
| `verification` | object (`KernelVerification`) | Comparison between `runtime`, `provenance`, and installed artifacts |
| `verification.status` | string | `verified`, `mismatch`, or `unverifiable` |
| `verification.checks` | array of `KernelCheck` | Rows with `name`, `status` (`match`, `mismatch`, `unavailable`, `unverifiable`), `runtime`, `expected`, `detail` |
| `verification.discrepancies` | array of `KernelDiscrepancy` | Rows with `field`, `runtime`, `expected`, `detail` |
| `unavailable` | array of `KernelUnavailable` | Rows with `item` and `reason` for every missing or unverifiable fact |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Kernel build worker → cache entry | JSON file `kernel-manifest.json` written beside `vmlinuz` and `kernel.version` | No |
| Cache entry → gokrazy root slot | `instance.Prepare` validates and copies content into `ExtraFileContents["/etc/ze/kernel-manifest.json"]` | No |
| Running Linux kernel → `host.Detector` | Read-only `/proc`, `/sys`, `/lib/modules`, optional mounted `/boot`, and `uname` syscall | No |
| Daemon / offline CLI ↔ management APIs | Shared `host.EvaluateShowSystemKernel`, registered via `ze-host-cmd.yang`, `pluginserver.RegisterRPCs`, and `MustRegisterOfflineDataFallback` | No |
| Caller ↔ authorization | `authz` read-only RBAC check on `show system kernel` across every transport | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/component/host/`, `internal/plugins/host-cmd/`, `internal/plugins/host/`, `internal/appliance/kernelbuilder/`, `internal/appliance/instance/`, `internal/core/redact/`, `test/parse/`, `test/plugin/`, and `test/appliance/` for `show-system-kernel`, `kernel-manifest`, `KernelCmdline`, and `DetectKernel`. Positive control matched `ze-host:show-system-kernel-log` in `internal/plugins/host-cmd/yang/ze-host-cmd.yang` (`container kernel-log`), `internal/plugins/host-cmd/cmd/show_kernel_log_linux.go` (`init`), `internal/plugins/host-cmd/cmd/show_kernel_log_other.go` (`init`), and `test/plugin/system-kernel-log-show.ci` (header), plus `DetectKernel` in `internal/component/host/kernel_linux.go` (`Detector.DetectKernel`), `internal/component/host/show_tree.go` (`detectSingleBranch`, `collectOverviewInventory`), and `internal/component/host/inventory.go` (`Detector.Detect`).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `ze-host:show-system-kernel` JSON response | writer | `internal/plugins/host-cmd/cmd/` (new `handleShowSystemKernel`) and `internal/plugins/host/` (new offline fallback) | New command; no prior writers found by search | Add: both paths call `host.EvaluateShowSystemKernel` for identical JSON output |
| `ze-host:show-system-kernel` JSON response | reader | CLI, SSH, REST, gRPC, Web, MCP generic command dispatchers and `test/plugin/` functional test | Generic registry dispatch via `ze-host-cmd.yang` (same path as `ze-host:show-system-kernel-log`) | Preserve generic dispatch; add new `.ci` functional test |
| `ze-host:show-all` `kernel.cmdline` field | writer | `internal/component/host/kernel_linux.go` `Detector.DetectKernel` | Search matched `Detector.DetectKernel`; currently reads raw `/proc/cmdline` | Change: pass `/proc/cmdline` through `redact.KernelCmdline` so secrets cannot leak via `show host \| kernel` |
| `ze-host:show-all` `kernel.cmdline` field | reader | `internal/component/host/show_tree.go`, `internal/plugins/host-cmd/cmd/show_host.go`, `internal/plugins/host/host.go`, `test/parse/cli-host-kernel-show.ci` | Search matched `detectSingleBranch`, `collectOverviewInventory`, and `Detector.Detect` | Preserve field name and non-sensitive tokens; verify `cli-host-kernel-show.ci` stays green |
| `kernel-manifest.json` | writer | `internal/appliance/kernelbuilder/worker.go` (extracts tree metadata before deleting `workspace`) and `internal/appliance/kernelbuilder/recipe.go` / `driver.go` (new `writeKernelManifest`, called before `writeProvenance`) | New artifact; no prior writers found by search | Add: emitted beside `kernel.version` on every runtime kernel build (amd64 and arm64), keeping `kernel.version` written last |
| `kernel-manifest.json` | reader | `internal/appliance/instance/kernelpkg.go` (new validator + `ExtraFileContents` writer) and `internal/component/host/` (new `readKernelManifest`) | New artifact; no prior readers found by search | Add: image assembly refuses missing/malformed manifest; runtime marks missing as `absent` and malformed/oversized as `malformed` |

### Integration Points
- `internal/core/redact` - adds `KernelCmdline(string) (string, bool)` reusing `Placeholder`, `IsPasswordHash`, `PrivateKeyPEM`, `URL`, and `isSecretConfigKey`.
- `internal/core/kernelrelease` - reused directly to detect Ze runtime kernels (`-ze`).
- `internal/component/host` - adds `KernelAudit` types, `DetectKernelAudit()`, `EvaluateShowSystemKernel()`, and `SectionDetector` compatibility (or dedicated `KernelAuditDetector` interface so existing `SectionDetector` mocks do not break).
- `internal/plugins/host-cmd/yang/ze-host-cmd.yang` - container-merges `show system kernel` beside `show system kernel-log`.
- `internal/plugins/host-cmd/cmd/` - registers RPC `ze-host:show-system-kernel`, `ShapeDoc`, column orders, pipe filters, aliases, examples, and `DoctorPhasePreConfig` doctor check with diagnostic codes.
- `internal/plugins/host/` - registers offline data fallback calling `host.EvaluateShowSystemKernel`.
- `internal/appliance/kernelbuilder/` - emits `kernel-manifest.json` from verified build artifacts inside `BuildSources`.
- `internal/appliance/instance/` - validates `kernel-manifest.json` and places it at `/etc/ze/kernel-manifest.json` via `ExtraFileContents` in `Prepare`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Both RPC and offline fallback delegate to `host.EvaluateShowSystemKernel`; redaction goes through `internal/core/redact`. |
| No unintended coupling (components stay isolated) | Yes | `internal/core/redact` remains stdlib-only; `internal/component/host` imports `internal/core/kernelrelease` and `internal/core/redact`; `kernelbuilder` does not import `host`. |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends `host.Detector`, `redact`, `host-cmd`, `plugins/host`, `kernelbuilder`, and `instance/kernelpkg.go`; reuses `kernelrelease.Classify`. |
| Zero-copy preserved where applicable (refs, not copies) | Yes | On-demand operator command, not on packet/BGP hot path; hashes `/proc/config.gz` and `vmlinuz` via streaming `io.Copy` into `sha256.New()`. |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. | Yes | Command registers via YANG + `pluginserver.RegisterRPCs` + `MustRegisterOfflineDataFallback`; doctor check via `diagnostic.RegisterDoctorCheck`; vulnerability mitigations enumerate `/sys/devices/system/cpu/vulnerabilities/` dynamically. |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. | Yes | Searched `internal/component/api/`, `internal/component/mcp/`, `internal/component/web/`, and `internal/component/authz/`; none enumerate `show system` commands, and all discover `show system kernel` from the command registry and YANG schema. |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|------------|--------------------------------|----------|--------------|--------|
| A-1 | Linux 7.4 runtime kernels built by `kernelbuilder` carry an ELF `NT_GNU_BUILD_ID` note in `vmlinux` and expose it at `/sys/kernel/notes` at runtime | Standard Linux kernel build (`CONFIG_BUILDID` default y on amd64 and arm64) | `build-id` would be absent from both manifest and runtime | Confirmed in QEMU on Ze's `7.4.0-ze` `arm64` runtime kernel (`/sys/kernel/notes` 84 bytes, `ze show system kernel \| json` extracted `build-id: 971a865555e2c02af1642834f1d31313e54f7bd7`) | confirmed |
| A-2 | Decompressed `/proc/config.gz` bytes match the SHA-256 of the build tree's resolved `.config` | `deploy/kernel/runtime/runtime.require` mandates `CONFIG_IKCONFIG=y` and `CONFIG_IKCONFIG_PROC=y`; `kernel/configs.c` embeds `.config` | `manifest-config-sha256` check would produce false mismatch | Confirmed in QEMU on Ze's `7.4.0-ze` `arm64` runtime kernel (`sha256sum tmp/kernel/build/config`, `zcat /proc/config.gz \| sha256sum`, and `ze show system kernel \| json` `runtime.config-sha256` all matched `5f1846d92f83ca4f31de38591717993cced5032487a28f31e7fe03816f3dbe7d` bit-for-bit) | confirmed |
| A-3 | Existing patches under `deploy/kernel/runtime/patches/` carry no structured CVE/backport headers today, so `security-backports` starts empty until annotated | Read all 18 patch headers under `deploy/kernel/runtime/patches/*.patch` (`Subject:` only, zero `CVE:`/`Upstream-Commit:`/`Security-Backport:` headers) | Parser would need to handle an existing header format | Audited all patch headers via `grep -iE 'CVE-\|Upstream-Commit\|Security-Backport' deploy/kernel/runtime/patches/*.patch` (no matches) | confirmed |
| A-4 | On gokrazy appliances, `/boot` (partition 1) is unmounted during normal runtime | `docs/architecture/appliance/gokrazy-build-pins.md` Facts (`reboot_amd64.go` mounts boot partition on demand) | If mounted, `installed-boot-image` reads it normally | Confirmed from `gokrazy-build-pins.md` and live QEMU boot (`/boot` absent/unmounted; `installed-boot-image` reported `unavailable` in both `verification.checks[]` and `unavailable[]`) | confirmed |
| A-5 | `include/generated/compile.h` (and `utsversion.h` where `UTS_VERSION` lives in newer Kbuild) exists in the kernel build tree on both `amd64` and `arm64` after `make` finishes | Linux Kbuild generates `compile.h`/`utsversion.h` during `vmlinux` compilation | Manifest would fall back to `kernel.release` without `compiler`/`build-date` | Confirmed: live `7.4.0-ze` `arm64` `/proc/version` embeds both compiler (`gcc (Debian 12.2.0-14+deb12u1) 12.2.0, GNU ld (GNU Binutils for Debian) 2.40`) and build date (`2026-12-23T03:55:51Z`), and `readCompileMetadata` reads both `compile.h` and `utsversion.h` (verified in `TestWriteKernelManifestMatchesBuildArtifacts`) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Malformed, truncated, or oversized `/etc/ze/kernel-manifest.json` causes panic or false `absent` | Parse error or oversized file (> 1 MiB) | Bounded read (1 MiB), fail safe to `provenance.status = "malformed"` with error reason and `verification.status = "mismatch"`; surface via `ze doctor` |
| R-2 | Sensitive value in `/proc/cmdline` leaks via `show system kernel` or `show host \| kernel` | Secret token visible in JSON or CLI output | Single fail-closed `redact.KernelCmdline` scrubbing `password`, `passwd`, `secret`, `token`, `passphrase`, `psk`, `md5`, `*-password`, `*-secret`, `*-passphrase`, `*-key`, `cryptkey`, `luks.*`, `systemd.credential*`, `sshkey`, URL userinfo, password hashes, and PEM blocks; negative unit and `.ci` leakage tests |
| R-3 | Running kernel mismatches root-slot manifest after rollback or partial update | `release`, `build-id`, or `config-sha256` differs | Explicit `verification.status = "mismatch"` and populated `discrepancies[]`; `doctor-host-kernel-discrepancy` warning |
| R-4 | `/proc/config.gz` missing, unreadable, or corrupt on host-managed Linux | Open/gzip error | Bound decompressed read to 4 MiB; omit `config-sha256` and record explicit `unavailable[]` entry with reason |
| R-5 | `/sys/kernel/notes` missing, unreadable, or lacking `NT_GNU_BUILD_ID` | Read error or empty note search | Pure-Go bounded ELF note parser (64 KiB cap); record `build-id` in `unavailable[]` with reason |
| R-6 | Unmounted `/boot` on gokrazy causes false `match` after `ze appliance push --no-reboot` | Operator assumes staged boot image matched | Explicitly report `installed-boot-image` as `unavailable` when `/boot` is unmounted or unreadable; never infer `match` |
| R-7 | Non-Linux builds fail to compile | `go test` or `./le go vet-platforms` error | Keep Linux syscalls/procfs in `*_linux.go` and clean `*_other.go` stubs returning `ErrUnsupported` |
| R-8 | Formatting drift between `compile.h` and `/proc/version` causes false compiler/build-date discrepancies | Discrepancy on freshly built matching image | Compare authoritative exact fields (`release`, `architecture`, `build-id`, `config-sha256`) for `verification.status`; display both runtime and manifest `compiler`/`build-date` and pin parser against real `amd64` and `arm64` samples |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | `show system kernel` or `show host \| kernel` could misreport or fail; `ze appliance build` could fail if `kernel-manifest.json` validation rejects a cached kernel built before this change (until rebuilt with explicit cache cleanup instructions). |
| How is it reverted? | Single commit revert; `/etc/ze/kernel-manifest.json` is ignored by older binaries, and `kernel.version` remains unchanged. |
| Who else touches this path? | `internal/plugins/host-cmd`, `internal/plugins/host`, `internal/component/host`, `internal/appliance/kernelbuilder`, `internal/appliance/instance`, and `internal/core/redact`. Existing `show host` tests run with the redacted cmdline reader. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `show system kernel` (daemon RPC) | → | `ze-host:show-system-kernel` → `handleShowSystemKernel` → `host.EvaluateShowSystemKernel` → `Detector.DetectKernelAudit` | `test/plugin/system-kernel-show.ci` |
| `show system kernel` (offline CLI) | → | `internal/plugins/host` fallback → `host.EvaluateShowSystemKernel` | `TestOfflineShowSystemKernelMatchesDaemonShape` |
| `show host \| kernel` | → | `Detector.DetectKernel` → `redact.KernelCmdline` | `TestDetectKernelRedactsCmdlineSecrets` |
| `ze appliance kernel --target runtime` | → | `kernelbuilder.RunWorker` → `writeKernelManifest` | `TestWriteKernelManifestMatchesBuildArtifacts` |
| `ze appliance build` | → | `instance.Prepare` → `addKernelManifest` → `ExtraFileContents["/etc/ze/kernel-manifest.json"]` | `TestPrepareEmbedsKernelManifestInRootSlot` |
| `ze doctor` | → | `checkKernelAudit` → `doctor-host-kernel-manifest-malformed` / `doctor-host-kernel-discrepancy` | `TestKernelAuditDoctorCheck` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Operator runs `show system kernel \| json` on a running Linux host or appliance | Returns typed JSON containing `installation-mode`, `runtime` (`release`, `version`, `architecture`, `machine`, `command-line`, `command-line-redacted`, `mitigations`), `provenance`, `verification`, and `unavailable`; `runtime.release` matches `/proc/sys/kernel/osrelease` | Optional runtime fields whose backing files are absent (`build-id`, `config-sha256`, `tainted`, `microcode-revision`) may be omitted only when listed in `unavailable[]` with a reason |
| AC-2 | Operator runs `show system kernel` with pipe views (`\| status`, `\| summary`, `\| runtime`, `\| provenance`, `\| mitigations`, `\| patches`, `\| verification`) and `\| yaml` / `\| table` | All views project from one document payload and render consistently across CLI, SSH, REST, gRPC, Web, and MCP; unknown trailing words are refused by the dispatcher | None; every declared view must match the single `KernelAudit` payload |
| AC-3 | Running kernel exposes `/sys/kernel/notes` with `NT_GNU_BUILD_ID` and `/proc/config.gz` | `runtime.build-id` matches the ELF GNU build-id hex string and `runtime.config-sha256` matches the SHA-256 of the decompressed `.config` | When `/sys/kernel/notes` or `/proc/config.gz` is absent or unreadable, omission is permitted only with a matching `unavailable[]` row |
| AC-4 | Running kernel exposes `/sys/devices/system/cpu/vulnerabilities/*` (including a newly added synthetic file name) | `runtime.mitigations[]` lists every file dynamically with `name`, normalized `status`, and verbatim `detail`; adding a new file adds a row with zero code change | Unrecognized kernel strings normalize to `unknown` while preserving verbatim `detail` so no data is lost |
| AC-5 | `/proc/cmdline` contains sensitive parameters (`password=`, `token=`, `secret=`, `passphrase=`, `psk=`, `*-key=`, `cryptkey=`, `systemd.credential=`, URL with userinfo, bcrypt/SHA-crypt hash, or PEM private key) | Both `show system kernel` and `show host \| kernel` replace every sensitive value with `<redacted>` and `show system kernel` sets `command-line-redacted` to `true`, while preserving non-sensitive parameters (`root=`, `console=`, `panic=`, `oops=`) | Non-sensitive boot parameters remain visible so operators can still diagnose boot configuration |
| AC-6 | Appliance runtime kernel build completes for `amd64` or `arm64` | Writes `kernel-manifest.json` beside `vmlinuz`, `config`, and `kernel.version` with matching `kernel-release`, `architecture`, `build-id`, `build-date`, `compiler`, `config-sha256`, `vmlinuz-sha256`, `upstream-version`, `source-url`, `source-sha256`, deterministic `source-revision`, ordered `patches[]`, and explicit `security-backports[]` | `security-backports[]` is empty when no patch file carries an explicit security backport header; nothing is inferred from the kernel version |
| AC-7 | Patch file in `deploy/kernel/runtime/patches/` carries explicit `CVE:`, `Upstream-Commit:`, or `Security-Backport:` headers | `kernel-manifest.json` records those headers verbatim on the patch row and in `provenance.security-backports[]`; unannotated patches record no backport entry | Unannotated feature/fix patches remain in `patches[]` with `name`, `sha256`, and `subject` only |
| AC-8 | `instance.Prepare` assembles an appliance image with a valid `kernel-manifest.json` | Places the manifest bytes at `/etc/ze/kernel-manifest.json` via `ExtraFileContents` (bound to the root slot) and refuses missing, malformed, or colliding pre-existing entries with an actionable error naming the cache cleanup or config edit | Existing `/etc/linux-gpl-notice` and `/etc/ze/image-signing.pub` entries remain untouched |
| AC-9 | Running appliance kernel matches `/etc/ze/kernel-manifest.json` and `/lib/modules/<release>` | `installation-mode` is `appliance`, `provenance.status` is `present`, `verification.status` is `verified`, `discrepancies[]` is empty, and `installed-boot-image` is `unavailable` when `/boot` is unmounted | `installed-boot-image` may remain `unavailable` on gokrazy when `/boot` is not mounted, because the command stays read-only and unprivileged-safe |
| AC-10 | Running kernel differs from `/etc/ze/kernel-manifest.json` (by `release`, `architecture`, `build-id`, or `config-sha256`) or from `/lib/modules/` (simulated upgrade or rollback) | `verification.status` is `mismatch`, `discrepancies[]` lists each mismatching field with `runtime` and `expected`, and `ze doctor` reports `doctor-host-kernel-discrepancy` | Matching checks still report `match` alongside the failing check(s) so auditors see exactly what diverged |
| AC-11 | `/etc/ze/kernel-manifest.json` is malformed JSON or exceeds 1 MiB | Command succeeds safely without panicking, sets `provenance.status` to `malformed` with `provenance.reason`, sets `verification.status` to `mismatch`, and `ze doctor` reports `doctor-host-kernel-manifest-malformed` | Runtime facts from `/proc` and `/sys` remain populated so auditors can still identify the running kernel |
| AC-12 | Ze runs on an externally managed Linux host (no `/etc/ze/kernel-manifest.json`) | `installation-mode` is `host-managed`, `provenance.status` is `absent` with explicit reason, `verification.status` is `unverifiable`, all available runtime facts and `/lib/modules` or mounted `/boot` checks still run, and missing items appear in `unavailable[]` | `ze doctor` emits no manifest-missing warning on `host-managed` hosts, because host-managed systems do not ship a Ze kernel manifest |
| AC-13 | Read-only RBAC user calls `show system kernel` across CLI, SSH, REST, gRPC, Web, or MCP; unauthorized user calls it | Read-only user succeeds with identical typed output; unauthorized user is denied by `authz` before the handler runs; no state is written | None; existing `authz` rules govern all `show` commands |
| AC-14 | No file, socket, or state mutation occurs during `show system kernel` | Handler opens only read-only descriptors and performs no writes or external binary executions | None; the command is strictly read-only |
| AC-15 | Both `amd64` (`x86_64`) and `arm64` (`aarch64`) runtime builds and runtime parses are tested, plus non-Linux compilation | Unit tests cover both `amd64` and `arm64` ELF notes, `compile.h`, `/proc/version`, and manifest round-trip; `_other.go` compiles and returns `ErrUnsupported` | Live native kernel builds remain host-arch-only per `ai/rules/platform-linux.md` |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Security auditor runs `show system kernel \| json` via SSH/REST/MCP on a Ze appliance | `authz` → `ze-host:show-system-kernel` → `host.EvaluateShowSystemKernel` → `/proc`+`/sys` + `/etc/ze/kernel-manifest.json` | `test/plugin/system-kernel-show.ci` |
| 2 | Operator runs `show system kernel \| mitigations \| where status == vulnerable` | shared pipe projection → generic `\| where` over row array | `TestShowSystemKernelPipeContract` |
| 3 | Operator runs `show system kernel` offline while daemon is stopped | `internal/plugins/host` offline fallback → `host.EvaluateShowSystemKernel` | `TestOfflineShowSystemKernelMatchesDaemonShape` |
| 4 | Appliance rolls back root slot or mismatches running kernel | `DetectKernelAudit` compares `runtime` vs `/etc/ze/kernel-manifest.json` → `mismatch` + `ze doctor` warning | `TestDetectKernelAuditReportsDiscrepancy` + `TestKernelAuditDoctorCheck` |
| 5 | Operator runs Ze on Debian/Ubuntu/Rocky Linux | `DetectKernelAudit` reports `host-managed`, `provenance.status = "absent"`, live mitigations and `/lib/modules` check | `TestDetectKernelAuditHostManaged` |
| 6 | Release pipeline builds `amd64` and `arm64` appliance images | `kernelbuilder.RunWorker` emits `kernel-manifest.json` → `instance.Prepare` embeds `/etc/ze/kernel-manifest.json` | `TestWriteKernelManifestMatchesBuildArtifacts` + `TestPrepareEmbedsKernelManifestInRootSlot` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestKernelCmdlineRedactsSecrets` | AC-5: redacts secret keys, `*-key`, `cryptkey`, `luks.*`, `systemd.credential*`, `sshkey`, URL userinfo, password hashes, and PEM keys while keeping normal boot flags | |
| `TestDetectKernelRedactsCmdlineSecrets` | AC-5: `show host \| kernel` shares `redact.KernelCmdline` | |
| `TestParseELFBuildID_AMD64AndARM64` | AC-3, AC-15: parses `NT_GNU_BUILD_ID` notes for amd64 and arm64 and handles missing/truncated/oversized notes | |
| `TestParseProcVersion_AMD64AndARM64` | AC-1, AC-15: extracts `build-date` and `compiler` from real amd64 and arm64 `/proc/version` banners | |
| `TestDetectKernelAuditMitigationsDynamic` | AC-4: discovers arbitrary `/sys/devices/system/cpu/vulnerabilities/*` files and normalizes status while preserving verbatim `detail` | |
| `TestDetectKernelAuditMissingConfigAndNotes` | AC-3, AC-12: missing/corrupt `/proc/config.gz` and `/sys/kernel/notes` populate `unavailable[]` instead of empty strings | |
| `TestDetectKernelAuditApplianceVerified` | AC-9: matching manifest and `/lib/modules` report `verified`, with unmounted `/boot` reported `unavailable` | |
| `TestDetectKernelAuditReportsDiscrepancy` | AC-10: mismatches in `release`, `architecture`, `build-id`, or `config-sha256` and `/lib/modules` populate `discrepancies[]` | |
| `TestDetectKernelAuditMalformedAndOversizedManifest` | AC-11: corrupt JSON and oversized (> 1 MiB) manifests fail safe to `malformed` / `mismatch` | |
| `TestDetectKernelAuditHostManaged` | AC-12: absent manifest on non-appliance reports `host-managed`, `absent`, `unverifiable` | |
| `TestWriteKernelManifestMatchesBuildArtifacts` | AC-6, AC-7: emits complete `kernel-manifest.json` from `compile.h`, `vmlinux`, `.config`, `vmlinuz`, and `patches/series` with explicit CVE/backport headers only | |
| `TestPrepareEmbedsKernelManifestInRootSlot` | AC-8: validates manifest, writes `/etc/ze/kernel-manifest.json` via `ExtraFileContents`, refuses missing/malformed/colliding entries | |
| `TestShowSystemKernelPipeContract` | AC-2: `commandtest.AssertCommandPayloadContract` over `show system kernel` and all declared views/aliases | |
| `TestOfflineShowSystemKernelMatchesDaemonShape` | AC-2: offline fallback returns identical JSON payload shape as daemon RPC | |
| `TestKernelAuditDoctorCheck` | AC-10, AC-11, AC-12: warns on `malformed` and `mismatch`, stays silent on `verified` and `host-managed` | |
| `TestKernelAuditRBAC` | AC-13: `read-only` allowed, unauthorized denied, zero writes | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Manifest file size | 1..1048576 bytes | 1048576 | 0 (`malformed`) | 1048577 (`malformed`) |
| `/sys/kernel/notes` size | 1..65536 bytes | 65536 | 0 (`unavailable`) | 65537 (`unavailable`) |
| Decompressed `/proc/config.gz` size | 1..4194304 bytes | 4194304 | 0 (`unavailable`) | 4194305 (`unavailable`) |
| `tainted` mask | 0..uint64 max | `0` | negative (`unavailable`) | non-numeric / overflow (`unavailable`) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `system-kernel-show` | `test/plugin/system-kernel-show.ci` | Runs `show system kernel`, `\| status`, `\| mitigations`, and `\| json`; verifies release, schema keys, and no secret leakage | |
| `cli-host-kernel-show` | `test/parse/cli-host-kernel-show.ci` | Existing `show host \| kernel` test continues passing with shared cmdline redaction | |
| QEMU runtime kernel proof | `./le test qemu` on Ze's runtime kernel | Confirms `runtime.build-id` matches `vmlinux`, `runtime.config-sha256` matches `.config`, and appliance manifest verifies against booted kernel | |

### Interop Tests (Scope: cli)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N-A | - | - | No wire protocol or routing peer interaction changes; operational command only | N-A |

## Subsystems changed
- `internal/core/redact` - Shared fail-closed kernel command-line redactor (`KernelCmdline`).
- `internal/component/host` - Typed `KernelAudit` schema, dynamic procfs/sysfs collector, ELF note parser, manifest reader, discrepancy verifier, `EvaluateShowSystemKernel`, and shared cmdline redaction in `DetectKernel`.
- `internal/plugins/host-cmd/cmd` - `show system kernel` RPC handler (`ze-host:show-system-kernel`), pipe metadata/aliases/examples, and `DoctorPhasePreConfig` doctor check with diagnostic codes.
- `internal/plugins/host-cmd/yang` - YANG schema declaration for `show system kernel` and self-containment test update.
- `internal/plugins/host` - Offline data fallback for `show system kernel`.
- `internal/appliance/kernelbuilder` - Build-time `kernel-manifest.json` generation inside `BuildSources` (`worker.go`, `recipe.go`).
- `internal/appliance/instance` - Validation and root-slot placement of `/etc/ze/kernel-manifest.json` via `ExtraFileContents`.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/plugins/host-cmd/yang/ze-host-cmd.yang` adds read-only `show system kernel` (`ze:command "ze-host:show-system-kernel"`) |
| YANG validation constraints | N-A | `show system kernel` takes no config leaves or command arguments |
| YANG custom validators | N-A | No input arguments; view selection uses declared pipes |
| CLI commands/flags | Yes | `show system kernel` via YANG + RPC + offline fallback; zero offline flags |
| CLI grammar (keyword before value) | Yes | Stops at subject `show system kernel`; all views are pipes (`\| status`, `\| summary`, `\| runtime`, `\| provenance`, `\| mitigations`, `\| patches`, `\| verification`) |
| Editor autocomplete | Yes | Automatic from `ze-host-cmd.yang` and `command.RegisterPipeFilters`/`RegisterAliases` |
| Functional test for new RPC/API | Yes | `test/plugin/system-kernel-show.ci` |
| Pipe completeness | Yes | Routes through standard `ResponseData` / `ApplyPipes` pipeline with `ShapeDoc`, column orders, and row arrays |
| Env var registration | N-A | Reuses `host.Detector.Root`; no new environment variable |
| Doctor check for runtime dependencies | Yes | `DoctorPhasePreConfig` check in `internal/plugins/host-cmd/cmd` (matching `storageGrownDoctorCheck`) reading `/etc/ze/kernel-manifest.json` vs running kernel in both local `ze doctor` and daemon `show doctor` |
| Doctor code per problem class | Yes | `doctor-host-kernel-manifest-malformed` and `doctor-host-kernel-discrepancy` registered in `internal/plugins/host-cmd/cmd/register_doctor_codes.go` |
| Prometheus counters/metrics | N-A | On-demand read-only audit snapshot; no new counter requested |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP family, capability, or attribute changes |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/host-inventory.md` |
| 2 | Config syntax changed? | N-A | Read-only operational command and build artifact only; no config syntax change |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` |
| 5 | Plugin added/changed? | N-A | Extends existing `host-cmd` and `host` plugins; no new plugin |
| 6 | Has a user guide page? | Yes | `docs/guide/appliance.md` and `docs/guide/production-diagnostics.md` |
| 7 | Wire format changed? | N-A | No routing protocol wire format changes |
| 8 | Plugin SDK/protocol changed? | N-A | No changes under `pkg/plugin/` |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | No RFC changes |
| 10 | Test infrastructure changed? | N-A | Reuses existing `.ci` and `go test` harnesses |
| 11 | Adds, completes or removes something a comparison with other router software lists? | N-A | Not listed in comparison matrices |
| 12 | Internal architecture changed? | Yes | `docs/architecture/host/inventory.md`, `docs/architecture/appliance/build-artifacts.md`, `docs/architecture/appliance/gokrazy-build-pins.md` |
| 13 | Route metadata keys added/changed? | N-A | No route metadata changes |
| 14 | Prometheus counters added/changed? | N-A | No Prometheus metric changes |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `internal/plugins/host-cmd/yang/self_containment_test.go`, `internal/component/plugin/all/testdata/wire-methods.snapshot`, `docs/guide/command-reference.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le spec citation anchors` reported 16 declared docs and 30 mentioning docs (unaffected unless behavior changes): updated pages are `docs/architecture/host/inventory.md`, `docs/architecture/appliance/build-artifacts.md`, `docs/architecture/appliance/gokrazy-build-pins.md`, `docs/architecture/ssh/fixit-bcrypt-hash-credential.md`, `docs/architecture/api/commands.md`, `docs/guide/command-reference.md`, `docs/guide/appliance.md`, `docs/guide/production-diagnostics.md`, and `features/host-inventory.md`; remaining derived pages (`docs/architecture/host/observability.md`, `smart.md`, `tuning.md`, `fleet-config.md`, `on-device-installer.md`, `system-update.md`, `resolve.md`, `decisions/001-pull-model-metrics.md`, `docs/features/ai-first.md`, `docs/architecture/overview.md`, `docs/architecture/command-ownership.md`, `docs/architecture/cli/output-and-pipes.md`, `docs/architecture/diagnostics/procfs-diagnostics.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/appliance/builder.md`, `docs/architecture/appliance/kernel-profiles.md`) are unaffected because their anchored symbols stay intact |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verify `show host \| kernel` examples in `docs/guide/command-reference.md` and `docs/guide/appliance.md` against redacted cmdline output |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/host-inventory.md` | Missing `show system kernel`, manifest provenance, and doctor codes | Phase 6 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/command-reference.md`, `docs/guide/appliance.md`, `docs/guide/production-diagnostics.md` | Missing `show system kernel` usage, pipe views, manifest location, and cmdline redaction note | Phase 6 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: grep -rnil 'show host\|show system kernel\|kernel-log' website/` | Existing hits are historical release posts and `website/data/features.json` (generated) | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: grep -rnil 'show system kernel\|kernel manifest' docs/comparison.md website/compare/` | No comparison row covers kernel audit provenance | - |
| Wiki (`grep -il "kernel" ../wiki/*.md`) | `none: ../wiki/*.md absent in this checkout` | Synced from `docs/` at update-report time | wiki sync |

## Design presentation

### What changes

Ze gains a strictly read-only operational command `show system kernel` (served by both the daemon across CLI, SSH, REST, gRPC, Web, and MCP and an offline CLI fallback) that separates dynamically collected runtime kernel facts from build-time provenance in `/etc/ze/kernel-manifest.json`. Appliance builds generate `kernel-manifest.json` from verified kernel build inputs and place it in each read-only A/B root slot through gokrazy's `ExtraFileContents`. Both `show system kernel` and `show host | kernel` pass `/proc/cmdline` through one fail-closed `redact.KernelCmdline` helper, and `ze doctor` warns on malformed manifests or running-versus-manifest discrepancies on appliances. Externally managed Linux hosts work identically without a manifest, reporting `installation-mode: host-managed`, `provenance.status: absent`, and `verification.status: unverifiable` alongside all available runtime facts and explicit `unavailable` entries.

### Before and after

1. **Before:** Operators only had `show host | kernel`, which returned raw unredacted `/proc/cmdline` and lacked build ID, config SHA-256, build date, compiler, vulnerability mitigations, patch list, or discrepancy detection.
   **After:** `show system kernel` (and `| status`, `| summary`, `| runtime`, `| provenance`, `| mitigations`, `| patches`, `| verification`, `| json`, `| yaml`, `| table`) returns structured runtime facts, explicit build provenance, verification checks, discrepancies, and unavailable items; `show host | kernel` also redacts sensitive tokens in `cmdline` using `<redacted>`.
2. **Before:** Appliance runtime kernel builds emitted only flat `kernel.version` (version, arch, builder, source URL/SHA-256) and never placed build provenance inside each A/B root slot.
   **After:** Appliance runtime builds emit `kernel-manifest.json` (release, arch, `build-id`, `build-date`, `compiler`, `config-sha256`, `vmlinuz-sha256`, `upstream-version`, `source-url`, `source-sha256`, deterministic `source-revision`, ordered `patches[]`, and explicit `security-backports[]`) and place it at `/etc/ze/kernel-manifest.json` inside each A/B root slot so upgrades and rollbacks track their own slot's manifest.
3. **Before:** Nothing flagged a mismatch between the running kernel and the installed root slot or a corrupted manifest.
   **After:** `show system kernel` reports `verification.status: mismatch` with exact `discrepancies[]`, and `ze doctor` emits `doctor-host-kernel-manifest-malformed` or `doctor-host-kernel-discrepancy` on appliances (never warning on `host-managed` hosts).

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Compile manifest into `vmlinux` via a custom kernel patch | Adds patch-maintenance cost across kernel bumps, increases kernel attack surface, and prevents detecting a root-slot-versus-running-kernel mismatch on rollback |
| Store manifest in `/perm/ze/build.json` and create a standalone plugin | `/perm` is shared across A/B slots so rollbacks report stale provenance; a new plugin duplicates `host.Detector` and fragments kernel inspection |
| Place manifest under `/lib/modules/<release>/kernel-manifest.json` | Requires scanning arbitrary module directories when releases differ; `/etc/ze/kernel-manifest.json` matches `/etc/ze/image-signing.pub` and `/etc/linux-gpl-notice` at a fixed path |
| Read raw FAT partition 1 block device at runtime for `--no-reboot` detection | Breaks unprivileged read-only safety on `show` commands; unmounted `/boot` is explicitly reported as `unavailable` |

### Documents departed from

| Document | Section | Binding statement | After this work |
|----------|---------|-------------------|-----------------|
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Decisions | "Four shapes of input, four entry points, and each surface asks the one that fits it." | Updates the table and residual-exposure note to list a fifth entry point, `redact.KernelCmdline`, in `internal/core/redact` for Linux `/proc/cmdline` parameters (`passwd`, `cryptkey`, `luks.*`, `systemd.credential*`, `sshkey` in addition to `isSecretConfigKey`/`isCredentialKey`), shared by `show system kernel` and `show host \| kernel`. |

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Plan bucket | `plan/release/features/` vs `plan/post-release/features/` vs `plan/proposals/` | Approved `plan/release/features/spec-show-system-kernel.md` ("Now") |
| C-2 | Relation to `show host \| kernel` | Add `show system kernel` + shared redacted reader vs retire `show host \| kernel` vs extend in place | Approved adding `show system kernel` and sharing `redact.KernelCmdline` with `show host \| kernel` |
| C-3 | Spec structure | One spec vs split runtime/build | Approved single spec |
| C-4 | Discrepancy detection when `/boot` is unmounted | Read-only + mark `installed-boot-image` unavailable vs raw block-device read | Approved read-only + mark unmounted `/boot` unavailable |
| C-5 | Doctor check | Register `ze doctor` check vs `show system kernel` only | Approved registering `DoctorPhasePreConfig` `ze doctor` check (`doctor-host-kernel-manifest-malformed`, `doctor-host-kernel-discrepancy`) |
| C-6 | Information retrieval & manifest placement | Dynamic `/proc` + `/sys` for runtime + `/etc/ze/kernel-manifest.json` via gokrazy packer `ExtraFileContents` vs `/lib/modules/<release>/` vs runtime-only | Approved dynamic `/proc` + `/sys` + `/etc/ze/kernel-manifest.json` via gokrazy packer beside `/etc/ze/image-signing.pub` |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- declare `show system kernel` in `internal/plugins/host-cmd/yang/ze-host-cmd.yang`, regenerate YANG bindings via `./le repo update`, add stub RPC handler (`ze-host:show-system-kernel`) and offline fallback (`internal/plugins/host`), and write failing wiring tests (`test/plugin/system-kernel-show.ci`, `TestOfflineShowSystemKernelMatchesDaemonShape`).
   - Tests: `test/plugin/system-kernel-show.ci`, `TestOfflineShowSystemKernelMatchesDaemonShape`, `TestShowSystemKernelPipeContract`
   - Verify: entry point resolves from CLI, daemon RPC, and offline fallback; fails because stub returns placeholder/unimplemented data.
2. **Phase: Shared cmdline redaction (`internal/core/redact` + `DetectKernel`)** -- implement `redact.KernelCmdline(string) (string, bool)` reusing `Placeholder`, `IsPasswordHash`, `PrivateKeyPEM`, `URL`, and `isSecretConfigKey`; route `host.Detector.DetectKernel()` through it.
   - Tests: `TestKernelCmdlineRedactsSecrets`, `TestDetectKernelRedactsCmdlineSecrets`
   - Verify: tests fail before implementation, pass after; `test/parse/cli-host-kernel-show.ci` stays green.
3. **Phase: Runtime collector, manifest reader, and verifier (`internal/component/host`)** -- implement `KernelAudit` types, Linux reader (`_linux.go`) with bounded ELF note parser, bounded `/proc/config.gz` SHA-256, `/proc/version` parser, dynamic `/sys/devices/system/cpu/vulnerabilities/*` walk, `/etc/ze/kernel-manifest.json` parser, discrepancy checker (`/lib/modules` + mounted `/boot`), `!linux` stub (`_other.go`), and `EvaluateShowSystemKernel`.
   - Tests: `TestParseELFBuildID_AMD64AndARM64`, `TestParseProcVersion_AMD64AndARM64`, `TestDetectKernelAuditMitigationsDynamic`, `TestDetectKernelAuditMissingConfigAndNotes`, `TestDetectKernelAuditApplianceVerified`, `TestDetectKernelAuditReportsDiscrepancy`, `TestDetectKernelAuditMalformedAndOversizedManifest`, `TestDetectKernelAuditHostManaged`
   - Verify: unit tests pass on host and Linux/QEMU runtime kernel proof validates `build-id` and `config-sha256`.
4. **Phase: Build-time manifest and root-slot placement (`internal/appliance/kernelbuilder` + `internal/appliance/instance`)** -- in `RunWorker` (`worker.go`), extract `kernel.release`, `compile.h`, `vmlinux` ELF build-id, `.config` SHA-256, `vmlinuz` SHA-256, ordered patches, and explicit CVE/backport headers before `defer os.RemoveAll(workspace)` deletes the build tree, writing the build-metadata fragment to `OutputDir`; in `driver.go` `Build` / `recipe.go`, combine that fragment with `backend` and `target` to emit `kernel-manifest.json` before `writeProvenance` writes `kernel.version` last (preserving `runtimekernel_publish.go`'s completion marker); validate and place `/etc/ze/kernel-manifest.json` via `ExtraFileContents` in `instance/kernelpkg.go` and `prepare.go`.
   - Tests: `TestWriteKernelManifestMatchesBuildArtifacts`, `TestPrepareEmbedsKernelManifestInRootSlot`
   - Verify: existing cache-key guard (`TestKernelCacheKeyCoversEveryBuildInput`) passes and manifest matches built artifacts.
5. **Phase: Daemon handler, pipe metadata, RBAC, and doctor check (`internal/plugins/host-cmd/cmd`)** -- wire `handleShowSystemKernel` and offline fallback to `EvaluateShowSystemKernel`, register `ShapeDoc`, column orders, pipe views/aliases, and examples, update `self_containment_test.go`, and register `DoctorPhasePreConfig` doctor check (matching `storageGrownDoctorCheck`) with `doctor-host-kernel-manifest-malformed` and `doctor-host-kernel-discrepancy`.
   - Tests: `TestShowSystemKernelPipeContract`, `TestOfflineShowSystemKernelMatchesDaemonShape`, `TestKernelAuditDoctorCheck`, `TestKernelAuditRBAC`, `test/plugin/system-kernel-show.ci`
   - Verify: CLI, daemon RPC, offline fallback, RBAC, and doctor checks all pass.
6. **Phase: Documentation and QEMU verification** -- update every page in `### Public Pages` and `### Documentation Update Checklist`, run `./le doc check all` and scoped tests, and verify on Ze's runtime kernel in QEMU (`amd64` or native host arch).
   - Tests: QEMU runtime kernel check + doc consistency checks.
   - Verify: all ACs satisfied with no stale docs.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-15 has implementation at exact file:line and passing test |
| Feature completeness | All 6 user stories pass end-to-end across daemon, offline fallback, and build pipeline |
| Correctness | `source-revision` and `vmlinuz-sha256` match build artifacts; `runtime` and `provenance` are never conflated; `security-backports` never infers from kernel version |
| Naming | Every JSON key and column order entry is lowercase kebab-case; no display-only column overrides |
| Data flow | `show system kernel` and `show host \| kernel` share `redact.KernelCmdline`; RPC and offline fallback share `EvaluateShowSystemKernel` |
| Operator errors and doctor codes | `instance.Prepare` refusals name the cache directory or config entry to fix; `doctor-host-kernel-manifest-malformed` and `doctor-host-kernel-discrepancy` carry `Fix` instructions |
| Rule: `ai/rules/cli.md` | No `\| limit` keys or default selector; no subcommands for views; `\| json`, `\| yaml`, `\| table` render one structured payload |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| `redact.KernelCmdline` shared by both commands | `go test ./internal/core/redact/... ./internal/component/host/...` |
| `show system kernel` YANG, RPC, and offline fallback | `test/plugin/system-kernel-show.ci` and `TestShowSystemKernelPipeContract` |
| `kernel-manifest.json` generation and `/etc/ze/kernel-manifest.json` placement | `TestWriteKernelManifestMatchesBuildArtifacts` and `TestPrepareEmbedsKernelManifestInRootSlot` |
| Doctor check and diagnostic codes | `TestKernelAuditDoctorCheck` |
| Documentation updated across all listed public pages | `./le doc check all` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Command-line redaction | Fail-closed matching for secret keys, hashes, URLs, and PEM blocks; no partial leak across truncation |
| Unbounded reads / DoS | Explicit byte caps on `/etc/ze/kernel-manifest.json` (1 MiB), `/sys/kernel/notes` (64 KiB), and decompressed `/proc/config.gz` (4 MiB) |
| Authorization | Inherits `authz` read-only RBAC on `show`; verify unauthorized denial across transports |
| Read-only guarantee | Zero file writes, zero block-device opens, zero external command execution |
| Input validation | Reject malformed patch series names or colliding `ExtraFileContents["/etc/ze/kernel-manifest.json"]` at build time |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read producing code in Current Behavior; if misunderstood, return to RESEARCH |
| Lint failure | Fix inline; if architectural, return to DESIGN |
| Functional test fails | Check AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP, report all 3 approaches, and ask the user |

## Design Insights

- Placing `/etc/ze/kernel-manifest.json` via gokrazy's `ExtraFileContents` binds each manifest to its read-only A/B root slot with zero post-build filesystem injection and zero custom kernel patches.
- `internal/appliance/kernelbuilder.BuildSources` must remain pure over kernel build inputs so adding manifest generation does not couple kernel cache invalidation to unrelated Ze commits.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Dynamic `/proc` + `/sys` for runtime + `/etc/ze/kernel-manifest.json` via gokrazy packer `ExtraFileContents` | Embedded in `vmlinux`; `/perm/ze/build.json`; `/lib/modules/<release>/kernel-manifest.json`; runtime-only | Zero custom kernel patches, fixed path beside `/etc/ze/image-signing.pub`, per-A/B-slot binding for rollback detection |
| Single `redact.KernelCmdline` in `internal/core/redact` shared by `show system kernel` and `show host \| kernel` | Redact only in `show system kernel` | Eliminates duplicate redactors and closes existing unredacted cmdline exposure in `show host \| kernel` |
| Deterministic `source-revision` from verified tarball + ordered patches | Embed Ze git HEAD inside `worker.go` | Keeps the 30-minute kernel cache valid and ties provenance strictly to the kernel bytes built |
| Read-only `/boot` check marking unmounted boot partition `unavailable` | Read raw FAT partition 1 block device | Keeps `show system kernel` strictly read-only and unprivileged-safe; never reports unverified state as `match` |
| Explicit patch headers only for `security-backports` | Infer CVE fixes from kernel version string | Never infers vulnerability resolution from version numbers alone |

## Known Limitations

- On gokrazy appliances, `/boot` (partition 1) is unmounted during normal runtime, so after `ze appliance push --no-reboot` (before reboot), `installed-boot-image` reports `unavailable` rather than detecting the newly staged `vmlinuz` in the unmounted boot partition.
- Existing patches in `deploy/kernel/runtime/patches/` carry no CVE headers today, so `provenance.security-backports` is empty until a security backport patch is annotated with explicit headers.
- Host-managed Linux distributions that disable `CONFIG_IKCONFIG_PROC` cannot report `runtime.config-sha256`; it appears in `unavailable[]` with reason.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-15 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Scoped package tests and functional suites pass in the main checkout
- [ ] Feature code integrated (`internal/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script

---

## Implementation Summary

### What Was Implemented
- **Shared Linux command-line redaction (`internal/core/redact`):** Added `redact.KernelCmdline` (`internal/core/redact/cmdline.go`) reusing `Placeholder`, `IsPasswordHash`, `PrivateKeyPEM`, `URL`, and `isSecretConfigKey` plus Linux boot/initramfs/systemd credential parameter names (`passwd`, `cryptkey`, `luks.*`, `rd.luks.*`, `systemd.credential*`, `systemd.set_credential*`, `sshkey`, `plaintext-*`, and hyphen/underscore/dot secret suffixes). Wired both `Detector.DetectKernel` (`internal/component/host/kernel_linux.go`) and `collectKernelProcBasics` (`internal/component/host/kernel_audit.go`) through it.
- **Runtime kernel audit collector, manifest reader, verifier, and evaluator (`internal/component/host`):** Added `KernelAudit` and its sub-types, bounded read-only `/proc` and `/sys` readers (`detectKernelAuditFromRoot`, `parseELFBuildID` 64 KiB cap, `hashKernelConfigGZ` 4 MiB cap, `parseProcVersion`, dynamic `readKernelMitigations`, `normalizeMitigationStatus`), bounded manifest parser (`readKernelManifest` 1 MiB cap), running-versus-installed verifier (`verifyKernelAudit`, `/lib/modules` check, read-only mounted `/boot` probe without opening raw block devices), Linux/`!linux` `Detector.DetectKernelAudit` build-tag pair (`kernel_audit_linux.go`, `kernel_audit_other.go`), and `EvaluateShowSystemKernel` (`show_system_kernel.go`).
- **Command surface, offline fallback, RBAC, and doctor check (`internal/plugins/host-cmd`, `internal/plugins/host`):** Declared `show system kernel` (`ze-host:show-system-kernel`) in `internal/plugins/host-cmd/yang/ze-host-cmd.yang`, added `ze-host:show-system-kernel` to `internal/component/plugin/all/testdata/wire-methods.snapshot`, registered `ShapeDoc`, child boundary, lowercase kebab-case `ColumnOrder`s, pipe filters (`status`, `summary`, `get`, `depth`, `recursive`, zero `| limit` keys), branch aliases (`runtime`, `provenance`, `mitigations`, `patches`, `verification`), examples, and `handleShowSystemKernel` (`internal/plugins/host-cmd/cmd/show_system_kernel.go`), registered offline fallback `runShowSystemKernelOffline` (`internal/plugins/host/kernel_audit.go`, `register.go`), and registered pre-config doctor check `host-kernel-audit` (`kernel_audit_doctor.go`, `register_doctor_codes.go`) with `doctor-host-kernel-manifest-malformed` and `doctor-host-kernel-discrepancy`.
- **Appliance build manifest and root-slot placement (`internal/appliance/kernelbuilder`, `internal/appliance/instance`):** Added `writeWorkerManifestMetadata` and `writeKernelManifest` (`internal/appliance/kernelbuilder/manifest.go`), included `"manifest.go"` in `BuildSources` (`recipe.go`), invoked metadata staging inside `RunWorker` (`worker.go`) before workspace cleanup, published `kernel-manifest.json` in `Build` (`driver.go`) before `writeProvenance` writes `kernel.version` last, and validated/embedded `/etc/ze/kernel-manifest.json` via `ExtraFileContents` in `addKernelManifest` (`instance/kernelpkg.go`, `instance/manifest.go`, `instance/prepare.go`).
- **Functional and unit test suites:** Added all 16 planned unit tests (plus boundary coverage), updated runtime kernel test fixtures (`internal/appliance/instance/kernelpkg_test.go`, `internal/appliance/runtimekernel_test.go`, `internal/le/build/gokrazy/gokrazy_test.go`), and promoted `test/plugin/system-kernel-show.ci`.

### Bugs Found/Fixed
- **Phase 5 follow-up fixes:** `checkKernelViewConflicts` (`internal/plugins/host-cmd/cmd/show_system_kernel.go`) and `checkOfflineKernelViewConflicts` (`internal/plugins/host/kernel_audit.go`) return `command.TwoViewsFault` when both `status` and `summary` reach the handler directly; `newShowSystemKernelTestDispatcher` (`show_system_kernel_test.go`) mirrors `pluginserver.NewServer` builtin `ReadOnly` registration for `TestKernelAuditRBAC`; `TestOfflineShowSystemKernelMatchesDaemonShape` (`internal/plugins/host/kernel_audit_test.go`) verifies both pre-pipe raw envelopes and post-pipe `| json` unwrapping parity.
- **Main-thread diff review:** Normalized `"aarch64"` to `"arm64"` in `workerGOARCH` (`internal/appliance/kernelbuilder/recipe.go`) and resolved 10 `golangci-lint` findings (`gocritic`, `modernize`, `misspell` on Linux sysfs `spectre_*` filenames).
- **Closure Review Gate Run 1 (`code-1`, `code-2`, `code-3`):** Fixed compound-guard style violation in `workerGOARCH` (`internal/appliance/kernelbuilder/recipe.go`); unexported 7 internal-only symbols in `internal/component/host` (`parseELFBuildID`, `parseProcVersion`, `normalizeMitigationStatus`, `bootImageProbe`, `bootImageEntry`, `readKernelManifest`, `verifyKernelAudit`), split `detectKernelAuditFromRoot` + `DetectKernelAuditFromRootForTest` for cross-package macOS fixture tests, and deleted unused package-level `DetectKernelAudit()`; hardened `parseBuildDate` (`internal/appliance/kernelbuilder/manifest.go`) to convert named timezones to UTC only when UTC/GMT or non-zero offset; cleaned two `.md`-suffixed spec comments (`cmdline_test.go`, `kernel_linux_test.go`).

### Documentation Updates
- `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` (approved departure): updated `## Decisions` to five input shapes (`redact.KernelCmdline`), `PrivateKeyPEM` callers, and residual-exposure note with source anchors (`internal/core/redact/cmdline.go -- KernelCmdline, isKernelCmdlineSecretKey`; `internal/component/host/kernel_linux.go -- Detector.DetectKernel`).
- `docs/architecture/host/inventory.md`: added `## Kernel audit and build provenance` and source anchors (`kernel_audit.go`, `kernel_audit_verify.go`, `kernel_audit_linux.go`, `kernel_audit_other.go`, `show_system_kernel.go`, `host-cmd`, `plugins/host`).
- `docs/architecture/appliance/build-artifacts.md`: documented `kernel-manifest.json` worker staging, atomic publication before `kernel.version`, and `BuildSources` determinism (`manifest.go`, `driver.go`, `recipe.go`, `manifest_test.go`).
- `docs/architecture/appliance/gokrazy-build-pins.md`: added `## Root-slot kernel build manifest` with source/test anchors (`instance/manifest.go`, `instance/kernelpkg.go`, `instance/prepare.go`, `instance/manifest_test.go`).
- `docs/architecture/doctor-and-health-checks.md`: added `## Appliance kernel provenance and discrepancy check` (`kernel_audit_doctor.go`, `register_doctor_codes.go`, `kernel_audit_doctor_test.go`).
- `docs/architecture/api/commands.md`: added `show system kernel` to `## Command Categories`, offline data fallbacks, and the WireMethod table (`ze-host:show-system-kernel`).
- `features/host-inventory.md`: added `internal/core/redact` to `Components`, `test/plugin/system-kernel-show.ci` to `Real-path tests`, updated `Doc review` (`2026-12-25`), and added kernel audit description and source anchors.
- `docs/guide/command-reference.md`: added `show system kernel` under `### ze show system`, dedicated `### show system kernel` reference, and `<redacted>` note on `show host | kernel` (shared checkout carries 4 unrelated concurrent doc hunks in already-landed sections).
- `docs/guide/appliance.md`: added `### Kernel build provenance and audit`.
- `docs/guide/production-diagnostics.md`: added Quick Reference entry, `## Kernel Audit and Build Provenance`, and `kernel` in `## Platform Notes` (shared checkout carries 2 unrelated concurrent doc hunks anchoring already-landed `session_multicast_prefix.go` and VRRP `filters-waiting`).
- `website/changes/fragments/show-system-kernel.md`: added operator-facing news fragment naming `feature: host-inventory`, `pages: docs/guide/command-reference.md, docs/guide/appliance.md, docs/guide/production-diagnostics.md`, and `compare: none` backed by grep search.
- `./le doc check all`, `./le feature check`, `./le doc ste check`, and `./le doc pages list`: all ran in main thread after Run 1 anchor updates (`./le doc ste check`: OK across all 10 changed docs; `./le feature check`: 0 findings for `features/host-inventory.md` after updating `test/parse/cli-host-bogus-show.ci` -> `test/ui/cli-host-bogus-show.ci`; `./le doc check all`: 0 broken source anchors across all spec-touched files).
- Wiki pages left behind until next `/ze-doc-update` sync: wiki pages mirroring `docs/guide/command-reference.md`, `docs/guide/appliance.md`, and `docs/guide/production-diagnostics.md` (`./le doc pages list` ran outside sandbox and reported 0 declared wiki follow-ties; check `wiki=` line from `./le commit create`).

### Deviations from Plan
- `DetectKernelAuditFromRoot` was split into unexported `detectKernelAuditFromRoot` and cross-package test helper `DetectKernelAuditFromRootForTest`, and internal helpers (`parseELFBuildID`, `parseProcVersion`, `normalizeMitigationStatus`, `bootImageProbe`, `bootImageEntry`, `readKernelManifest`, `verifyKernelAudit`) were kept unexported so `./le repo check` reports zero unwired-export issues on new code.
- `ze-host-cmd.yang` omits `ze:category` on `container kernel` because `ze-extensions.yang` defines no `category` extension.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Internal kernel-audit helpers in `internal/component/host` were initially exported without cross-package non-test callers, and `workerGOARCH` used a compound `if a \|\| b` guard after a post-Phase-4 tweak | `./le repo check` requires exported symbols to have cross-package non-test callers (or `*ForTest` suffix for cross-package test helpers), and `./le go style check` rejects splittable compound `if a \|\| b` guards | Run 1 closure pre-checks (`./le repo check`, `./le go style check`) | Unexported internal helpers, renamed cross-package test helper to `DetectKernelAuditFromRootForTest`, deleted unused package-level `DetectKernelAudit()`, switched `workerGOARCH` to `switch`, updated doc anchors, and handed back for main-thread tests + independent Run 2 |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Native strictly read-only operational command `show system kernel` | Done | `internal/plugins/host-cmd/yang/ze-host-cmd.yang` `container kernel`, `internal/plugins/host-cmd/cmd/show_system_kernel.go` `registerShowSystemKernel` / `handleShowSystemKernel`, `internal/plugins/host/kernel_audit.go` `runShowSystemKernelOffline` | Reaches CLI, SSH, REST, gRPC, Web, MCP, and offline fallback; zero writes |
| Expose live Linux kernel metadata and dynamically discovered vulnerability mitigations | Done | `internal/component/host/kernel_audit.go` `detectKernelAuditFromRoot`, `collectKernelProcBasics`, `readKernelBuildID`, `readKernelConfigSHA256`, `readKernelMitigations` | Bounded read-only `/proc` and `/sys` readers; dynamic walk over `/sys/devices/system/cpu/vulnerabilities/*` |
| Redact sensitive parameters in `/proc/cmdline` across `show system kernel` and `show host \| kernel` | Done | `internal/core/redact/cmdline.go` `KernelCmdline`, `internal/component/host/kernel_linux.go` `Detector.DetectKernel`, `internal/component/host/kernel_audit.go` `collectKernelProcBasics` | Single fail-closed helper in `internal/core/redact` |
| Machine-readable appliance build provenance bound to A/B root slots with explicit-only security backports | Done | `internal/appliance/kernelbuilder/manifest.go` `writeWorkerManifestMetadata` / `writeKernelManifest` / `parsePatchHeaders`, `internal/appliance/instance/kernelpkg.go` `addKernelManifest`, `internal/appliance/instance/manifest.go` `readKernelManifest` | `/etc/ze/kernel-manifest.json` embedded via `ExtraFileContents`; never infers backports from kernel version |
| Running-versus-installed discrepancy detection and `ze doctor` warnings on appliances | Done | `internal/component/host/kernel_audit_verify.go` `readKernelManifest` / `verifyKernelAudit`, `internal/plugins/host-cmd/cmd/kernel_audit_doctor.go` `checkKernelAudit`, `internal/plugins/host-cmd/cmd/register_doctor_codes.go` `init` | Emits `doctor-host-kernel-manifest-malformed` and `doctor-host-kernel-discrepancy` on appliances; silent on verified appliances and `host-managed` hosts |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `internal/component/host/kernel_audit.go` `detectKernelAuditFromRoot`, `test/plugin/system-kernel-show.ci` (46/46 PASS in QEMU), `TestShowSystemKernelPipeContract` | Typed JSON keys and `unavailable[]` reporting verified |
| AC-2 | Done | `internal/plugins/host-cmd/cmd/show_system_kernel.go` `registerShowSystemKernel`, `internal/component/host/show_system_kernel.go` `EvaluateShowSystemKernel`, `TestShowSystemKernelPipeContract`, `TestOfflineShowSystemKernelMatchesDaemonShape`, `test/plugin/system-kernel-show.ci` | All views/aliases/renderers project from one document; unknown words refused |
| AC-3 | Done | `internal/component/host/kernel_audit.go` `parseELFBuildID` / `hashKernelConfigGZ`, `TestParseELFBuildID_AMD64AndARM64`, `TestDetectKernelAuditMissingConfigAndNotes`, live QEMU `7.4.0-ze` arm64 proof | Live `build-id` and `config-sha256` matched built artifacts bit-for-bit |
| AC-4 | Done | `internal/component/host/kernel_audit.go` `readKernelMitigations` / `normalizeMitigationStatus`, `TestDetectKernelAuditMitigationsDynamic` | Dynamic discovery verified with synthetic `new_future_vuln_2099` and 19 live QEMU entries |
| AC-5 | Done | `internal/core/redact/cmdline.go` `KernelCmdline`, `TestKernelCmdlineRedactsSecrets`, `TestDetectKernelRedactsCmdlineSecrets`, `test/parse/cli-host-kernel-show.ci` | Both `show system kernel` and `show host \| kernel` scrub secrets to `<redacted>` |
| AC-6 | Done | `internal/appliance/kernelbuilder/manifest.go` `writeWorkerManifestMetadata` / `writeKernelManifest`, `worker.go` `RunWorker`, `driver.go` `Build`, `recipe.go` `BuildSources`, `TestWriteKernelManifestMatchesBuildArtifacts` | Deterministic `source-revision`; `kernel-manifest.json` written before `kernel.version` |
| AC-7 | Done | `internal/appliance/kernelbuilder/manifest.go` `parsePatchHeaders` / `buildPatchBackports`, `TestWriteKernelManifestMatchesBuildArtifacts` | Records explicit `CVE:`, `Upstream-Commit:`, `Security-Backport:` headers only |
| AC-8 | Done | `internal/appliance/instance/kernelpkg.go` `addKernelManifest`, `instance/manifest.go` `readKernelManifest` / `validateKernelManifest`, `instance/prepare.go` `Prepare`, `TestPrepareEmbedsKernelManifestInRootSlot` | Verbatim root-slot placement via `ExtraFileContents` and `opererr` refusals |
| AC-9 | Done | `internal/component/host/kernel_audit_verify.go` `verifyKernelAudit`, `TestDetectKernelAuditApplianceVerified`, live QEMU proof | Verified appliance reports `verified`, empty `discrepancies[]`, unmounted `/boot` `unavailable` |
| AC-10 | Done | `internal/component/host/kernel_audit_verify.go` `verifyKernelAudit`, `internal/plugins/host-cmd/cmd/kernel_audit_doctor.go` `checkKernelAudit`, `TestDetectKernelAuditReportsDiscrepancy`, `TestKernelAuditDoctorCheck` | Reports mismatched fields and emits `doctor-host-kernel-discrepancy` |
| AC-11 | Done | `internal/component/host/kernel_audit_verify.go` `readKernelManifest`, `internal/plugins/host-cmd/cmd/kernel_audit_doctor.go` `checkKernelAudit`, `TestDetectKernelAuditMalformedAndOversizedManifest`, `TestKernelAuditDoctorCheck` | Fails safe to `malformed`/`mismatch`, preserves `runtime`, emits `doctor-host-kernel-manifest-malformed` |
| AC-12 | Done | `internal/component/host/kernel_audit.go` `classifyKernelInstallMode`, `internal/plugins/host-cmd/cmd/kernel_audit_doctor.go` `checkKernelAudit`, `TestDetectKernelAuditHostManaged`, `TestKernelAuditDoctorCheck` | Reports `host-managed`/`absent`/`unverifiable`; zero doctor warnings |
| AC-13 | Done | `internal/plugins/host-cmd/cmd/show_system_kernel.go` `registerShowSystemKernel`, `TestKernelAuditRBAC` | `read-only` and `admin` get identical payloads; denied/unassigned rejected before handler runs |
| AC-14 | Done | `internal/component/host/kernel_audit.go`, `kernel_audit_verify.go`, `TestKernelAuditRBAC` (`snapshotDirTree`) | Strictly read-only file opens; zero mutations |
| AC-15 | Done | `internal/component/host/kernel_audit_other.go` `Detector.DetectKernelAudit`, `TestParseELFBuildID_AMD64AndARM64`, `TestParseProcVersion_AMD64AndARM64`, `TestWriteKernelManifestMatchesBuildArtifacts` | Both `amd64` and `arm64` ELF notes and headers tested; non-Linux stub returns `ErrUnsupported` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestKernelCmdlineRedactsSecrets` | Done | `internal/core/redact/cmdline_test.go` | Exact name match |
| `TestDetectKernelRedactsCmdlineSecrets` | Done | `internal/component/host/kernel_linux_test.go` | Exact name match (`//go:build linux`, passed in QEMU) |
| `TestParseELFBuildID_AMD64AndARM64` | Done | `internal/component/host/kernel_audit_test.go` | Exact name match (includes 0, 65536, 65537 boundary tests) |
| `TestParseProcVersion_AMD64AndARM64` | Done | `internal/component/host/kernel_audit_test.go` | Exact name match |
| `TestDetectKernelAuditMitigationsDynamic` | Done | `internal/component/host/kernel_audit_test.go` | Exact name match |
| `TestDetectKernelAuditMissingConfigAndNotes` | Done | `internal/component/host/kernel_audit_test.go` | Exact name match (includes config.gz 0/4MiB/4MiB+1 and tainted boundary tests) |
| `TestDetectKernelAuditApplianceVerified` | Done | `internal/component/host/kernel_audit_test.go` | Exact name match |
| `TestDetectKernelAuditReportsDiscrepancy` | Done | `internal/component/host/kernel_audit_test.go` | Exact name match |
| `TestDetectKernelAuditMalformedAndOversizedManifest` | Done | `internal/component/host/kernel_audit_test.go` | Exact name match (includes 0, 1048576, 1048577 boundary tests) |
| `TestDetectKernelAuditHostManaged` | Done | `internal/component/host/kernel_audit_test.go` | Exact name match |
| `TestWriteKernelManifestMatchesBuildArtifacts` | Done | `internal/appliance/kernelbuilder/manifest_test.go` | Exact name match |
| `TestPrepareEmbedsKernelManifestInRootSlot` | Done | `internal/appliance/instance/manifest_test.go` | Exact name match |
| `TestShowSystemKernelPipeContract` | Done | `internal/plugins/host-cmd/cmd/show_system_kernel_test.go` | Exact name match |
| `TestOfflineShowSystemKernelMatchesDaemonShape` | Done | `internal/plugins/host/kernel_audit_test.go` | Exact name match |
| `TestKernelAuditDoctorCheck` | Done | `internal/plugins/host-cmd/cmd/kernel_audit_doctor_test.go` | Exact name match |
| `TestKernelAuditRBAC` | Done | `internal/plugins/host-cmd/cmd/show_system_kernel_test.go` | Exact name match |
| `test/plugin/system-kernel-show.ci` | Done | `test/plugin/system-kernel-show.ci` | Promoted after 46/46 PASS in QEMU |
| `test/parse/cli-host-kernel-show.ci` | Done | `test/parse/cli-host-kernel-show.ci` | Passed 1/1 in QEMU |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/core/redact/{cmdline.go,cmdline_test.go,redact.go}` | Done | Under declared subsystem `internal/core/redact` |
| `internal/component/host/{kernel_audit.go,kernel_audit_verify.go,kernel_audit_linux.go,kernel_audit_other.go,kernel_audit_test.go,show_system_kernel.go,kernel_linux.go,kernel_linux_test.go,show_tree.go}` | Done | Under declared subsystem `internal/component/host` |
| `internal/plugins/host-cmd/cmd/{show_system_kernel.go,show_system_kernel_test.go,kernel_audit_doctor.go,kernel_audit_doctor_test.go,register.go,register_doctor_codes.go}` | Done | Under declared subsystem `internal/plugins/host-cmd/cmd` |
| `internal/plugins/host-cmd/yang/{ze-host-cmd.yang,self_containment_test.go}` | Done | Under declared subsystem `internal/plugins/host-cmd/yang` |
| `internal/plugins/host/{kernel_audit.go,kernel_audit_test.go,register.go}` | Done | Under declared subsystem `internal/plugins/host` |
| `internal/appliance/kernelbuilder/{manifest.go,manifest_test.go,driver.go,recipe.go,worker.go}` | Done | Under declared subsystem `internal/appliance/kernelbuilder` |
| `internal/appliance/instance/{manifest.go,manifest_test.go,kernelpkg.go,kernelpkg_test.go,prepare.go}` | Done | Under declared subsystem `internal/appliance/instance` |
| `internal/appliance/runtimekernel_test.go`, `internal/le/build/gokrazy/gokrazy_test.go`, `internal/component/plugin/all/testdata/wire-methods.snapshot` | Done | Planned test fixture updates + wire-methods golden snapshot |
| `test/plugin/system-kernel-show.ci` | Done | Promoted functional test |
| `features/host-inventory.md`, `docs/architecture/{api/commands.md,appliance/build-artifacts.md,appliance/gokrazy-build-pins.md,doctor-and-health-checks.md,host/inventory.md,ssh/fixit-bcrypt-hash-credential.md}`, `docs/guide/{appliance.md,command-reference.md,production-diagnostics.md}`, `website/changes/fragments/show-system-kernel.md` | Done | Documentation updates and news fragment |

### Audit Summary
- **Total items:** 49 (5 task requirements, 15 ACs, 18 tests, 11 file groups)
- **Done:** 49
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (unexported internal helpers + `DetectKernelAuditFromRootForTest`, omitted nonexistent `ze:category` extension in YANG; recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Expose running Linux kernel metadata, mitigations, and redacted command line via strictly read-only `show system kernel` | Functional `.ci` + QEMU live kernel + unit tests | `test/plugin/system-kernel-show.ci` (46/46 PASS on live `7.4.0-ze` arm64 runtime kernel in QEMU: live `build-id` `971a865555e2c02af1642834f1d31313e54f7bd7`, live `config-sha256` `5f1846d92f83ca4f31de38591717993cced5032487a28f31e7fe03816f3dbe7d`, 19 dynamic CPU mitigations); `TestShowSystemKernelPipeContract`; `TestOfflineShowSystemKernelMatchesDaemonShape`; `TestKernelAuditRBAC` (zero writes via `snapshotDirTree`) |
| Scrub sensitive `/proc/cmdline` parameters across both `show system kernel` and `show host \| kernel` | Negative security unit tests + functional `.ci` | `TestKernelCmdlineRedactsSecrets`, `TestDetectKernelRedactsCmdlineSecrets` (PASS on Linux arm64), `test/parse/cli-host-kernel-show.ci` (PASS), `test/plugin/system-kernel-show.ci` (zero secret leakage) |
| Emit deterministic machine-readable appliance build provenance in each A/B root slot with explicit-only security backports | Unit tests covering `amd64` + `arm64` ELF notes and image assembly | `TestWriteKernelManifestMatchesBuildArtifacts` (`PT_NOTE`, `SHT_NOTE`, `compile.h`/`utsversion.h`, explicit `CVE:`/`Upstream-Commit:`/`Security-Backport:` only, manifest before `kernel.version`), `TestPrepareEmbedsKernelManifestInRootSlot` (verbatim `/etc/ze/kernel-manifest.json` in `ExtraFileContents`, `opererr` refusals), `TestKernelCacheKey` |
| Detect running-versus-installed discrepancies and surface appliance faults in `ze doctor` without false warnings on `host-managed` hosts | Unit + boundary + doctor runner tests | `TestDetectKernelAuditApplianceVerified`, `TestDetectKernelAuditReportsDiscrepancy`, `TestDetectKernelAuditMalformedAndOversizedManifest`, `TestDetectKernelAuditHostManaged`, `TestKernelAuditDoctorCheck` (`doctor-host-kernel-manifest-malformed`, `doctor-host-kernel-discrepancy`, `doctor.Answer` gokrazy vs plain-linux gating) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All in-scope ACs (AC-1..AC-15), wiring tests, unit/boundary/functional tests, and docs are implemented | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/show-system-kernel-28307254-5f5b-4f3a-8b26-22faf8523c66.md` |
| `./le spec review check` | PASS (36 code files, clean, hashes match `tmp/review/show-system-kernel-28307254-5f5b-4f3a-8b26-22faf8523c66.md`) |
| Rounds | 2 (Run 1 found 1 BLOCKER + 1 ISSUE + 1 NOTE, all fixed; independent `ze-read` Run 2 reported CLEAN: 0 BLOCKER, 0 ISSUE, 0 new NOTE) |
| Reviewer lenses used | Run 1 (`ze-work`): wiring+repo-check+style-pass, security+edge-cases+logic, spec-completeness+design-documents+public-pages; Run 2 (independent `ze-read`): prior-findings resolution, 7-question style pass, news fragment, feature declaration, spec closure |

### Run 1 Findings (2026-12-25)
- **`code-1` (BLOCKER, Style Gate):** `internal/appliance/kernelbuilder/recipe.go` (`workerGOARCH`) had splittable compound guard `if arch == archARM64 || arch == archAArch64 { return archARM64 }`, failing `./le go style check` (`[compound-guard]`).
- **`code-2` (ISSUE, Wiring / `./le repo check`):** 7 new exported symbols in `internal/component/host` had no cross-package non-test callers (`DetectKernelAuditFromRoot`, `ParseELFBuildID`, `ParseProcVersion`, `NormalizeMitigationStatus` in `kernel_audit.go`; `BootImageProbe`, `ReadKernelManifest`, `VerifyKernelAudit` in `kernel_audit_verify.go`), plus unused package-level `DetectKernelAudit()` and internal-only `BootImageEntry`.
- **`code-3` (NOTE):** `internal/core/redact/cmdline_test.go` and `internal/component/host/kernel_linux_test.go` wrote `spec-show-system-kernel.md` instead of bare `spec-show-system-kernel` in `// VALIDATES:` comments; `parseBuildDate` (`internal/appliance/kernelbuilder/manifest.go`) converted any parsed `MST` zone without checking UTC/GMT/non-zero offset like `parseProcVersionBuildDate`.
- **Style pass (7 questions):** Checked all 22 non-test and 12 test Go files; zero peer-reachable `panic()` calls (all `panic("BUG: ...")` sites sit on closed internal enums, validated branch constants, `init()` registration, or non-`opererr` invariant after `EvaluateShowSystemKernel`); all file/note/config/manifest/patch reads are explicitly size-bounded.
- **Design documents lens:** Verified all 47 decision rows across derived pages and the 1 approved `departs` row (`docs/architecture/ssh/fixit-bcrypt-hash-credential.md`, `## Decisions`), whose page is updated in this diff.

### Fixes applied (Run 1)
- **`code-1` `[source]`:** Replaced compound `if` in `workerGOARCH` (`internal/appliance/kernelbuilder/recipe.go`) with a `switch` over `archARM64, archAArch64`.
- **`code-2` `[source]`:** Unexported `parseELFBuildID`, `parseProcVersion`, `normalizeMitigationStatus`, `bootImageProbe`, `bootImageEntry`, `readKernelManifest`, `verifyKernelAudit`, and `detectKernelAuditFromRoot`; exposed `DetectKernelAuditFromRootForTest` for cross-package macOS fixture tests; deleted unused package-level `DetectKernelAudit()`; updated internal tests, cross-package tests (`internal/plugins/host-cmd/cmd/show_system_kernel_test.go`, `internal/plugins/host/kernel_audit_test.go`), and source anchors (`docs/architecture/host/inventory.md`, `docs/guide/appliance.md`, `docs/guide/command-reference.md`, `docs/guide/production-diagnostics.md`, `features/host-inventory.md`, `docs/architecture/doctor-and-health-checks.md`).
- **`code-3` `[source]`:** Hardened `parseBuildDate` (`internal/appliance/kernelbuilder/manifest.go`) with UTC/GMT/non-zero-offset check; stripped `.md` suffix in `// VALIDATES:` comments in `internal/core/redact/cmdline_test.go` and `internal/component/host/kernel_linux_test.go`.

### Run 2 (2026-12-25, independent `ze-read`)
- **Verdict:** CLEAN (0 BLOCKER, 0 ISSUE, 0 new NOTE).
- **`code-1` (BLOCKER) — RESOLVED:** Verified `internal/appliance/kernelbuilder/recipe.go` (`workerGOARCH`) uses `switch arch { case archARM64, archAArch64: ... }` and `BuildSources` lists `"manifest.go"`, `"recipe.go"`, `"worker.go"`.
- **`code-2` (ISSUE) — RESOLVED:** Verified `internal/component/host/kernel_audit.go` and `kernel_audit_verify.go` unexported internal helpers (`detectKernelAuditFromRoot`, `parseELFBuildID`, `parseProcVersion`, `normalizeMitigationStatus`, `bootImageProbe`, `bootImageEntry`, `readKernelManifest`, `verifyKernelAudit`), exposed only `DetectKernelAuditFromRootForTest` for cross-package tests (`internal/plugins/host-cmd/cmd/show_system_kernel_test.go`, `internal/plugins/host/kernel_audit_test.go`), kept `(*Detector).DetectKernelAudit` (`kernel_audit_linux.go`, `kernel_audit_other.go`) as the sole production entry point, removed dead package-level `DetectKernelAudit()`, and aligned all doc anchors across `docs/` and `features/host-inventory.md`.
- **`code-3` (NOTE) — RESOLVED:** Verified `parseBuildDate` (`internal/appliance/kernelbuilder/manifest.go`) checks UTC/GMT/non-zero offset and `// VALIDATES:` comments in `cmdline_test.go` and `kernel_linux_test.go` use bare `spec-show-system-kernel`.
- **Additional checks:** 7-question style pass clean across all Run 1 edited Go files (0 peer-reachable `panic()`, all reads size-bounded); `website/changes/fragments/show-system-kernel.md` conforms to `website/changes/fragments/README.md`; `features/host-inventory.md` (`test/ui/cli-host-bogus-show.ci`, `test/plugin/system-kernel-show.ci`) and `wire-methods.snapshot` verified.

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| `code-1` | BLOCKER | Compound guard `if arch == archARM64 \|\| arch == archAArch64` failed `./le go style check` | `internal/appliance/kernelbuilder/recipe.go` `workerGOARCH` | Run 1 fix; verified resolved in independent Run 2 |
| `code-2` | ISSUE | 7 new exported symbols in `internal/component/host` had no cross-package non-test caller (`./le repo check`) plus unused `DetectKernelAudit()` | `internal/component/host/kernel_audit.go`, `kernel_audit_verify.go` | Run 1 fix; verified resolved in independent Run 2 |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| All 19 new files (`cmdline.go`, `cmdline_test.go`, `kernel_audit*.go`, `show_system_kernel*.go`, `kernel_audit_doctor*.go`, `manifest*.go`, `test/plugin/system-kernel-show.ci`) + `website/changes/fragments/show-system-kernel.md` | Yes | Verified via `git status --porcelain` and direct `read_file` of every file |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-15 | Every AC maps to a verified producing symbol and passing test | Post-Run-1-fix main-thread runs: `./le test unit pkg` PASS on `internal/core/redact`, `internal/component/host`, `internal/plugins/host-cmd/cmd`, `internal/plugins/host`, `internal/appliance/kernelbuilder`, `internal/appliance/instance` (`TestPrepareEmbedsKernelManifestInRootSlot`), `internal/appliance` (`TestKernelCacheKey`); `./le go style check` OK on all 10 edited Go files; `./le go lint run` 0 issues on `GOOS=linux` and 0 issues in spec files on host; live `7.4.0-ze` arm64 QEMU proof (46/46 `system-kernel-show.ci`, 1/1 `cli-host-kernel-show.ci`, Linux `host.test` PASS) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `show system kernel` (daemon RPC) | `test/plugin/system-kernel-show.ci` | Read in full: exercises `show system kernel \| json`, `\| status`, `\| summary`, `\| runtime`, `\| mitigations`, unknown-word refusal, and secret non-leakage (46/46 PASS in QEMU) |
| `show host \| kernel` | `test/parse/cli-host-kernel-show.ci` | Passed 1/1 in QEMU with shared `redact.KernelCmdline` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Live `7.4.0-ze` arm64 QEMU run parsed `/sys/kernel/notes` (84 bytes) to `build-id: 971a865555e2c02af1642834f1d31313e54f7bd7` |
| A-2 | confirmed | Live QEMU run matched `sha256sum tmp/kernel/build/config`, `zcat /proc/config.gz \| sha256sum`, and `runtime.config-sha256` (`5f1846d92f83ca4f31de38591717993cced5032487a28f31e7fe03816f3dbe7d`) |
| A-3 | confirmed | Audited all 18 `deploy/kernel/runtime/patches/*.patch` files: zero `CVE:`/`Upstream-Commit:`/`Security-Backport:` headers |
| A-4 | confirmed | Live QEMU boot confirmed `/boot` unmounted and `installed-boot-image` reported `unavailable` in both `verification.checks[]` and `unavailable[]` |
| A-5 | confirmed | Live `7.4.0-ze` arm64 `/proc/version` embeds both compiler and build date; `readCompileMetadata` reads both `compile.h` and `utsversion.h` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature declaration, CLI reference, appliance guide, diagnostics guide, API commands, architecture docs, approved departure (`fixit-bcrypt-hash-credential.md`), news fragment | Main-thread checks post-Run-1: `./le doc ste check` OK across all 10 changed docs; `./le feature check` 0 findings on `features/host-inventory.md`; `./le doc check all` 0 broken source anchors across all spec-touched docs; `./le doc pages list` verified `docs/guide/command-reference.md`, `docs/guide/appliance.md`, `docs/guide/production-diagnostics.md` | Yes |
