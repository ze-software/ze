# Spec: onie-7 -- A QEMU proof that a relocated appliance boots, updates, recovers and grows

| Field | Value |
|-------|-------|
| Status | design |
| Scope | cli |
| Priority | P3 |
| Subsystem | appliance |
| Release reason | Sharing a disk with other partitions is added platform support; every device installed today owns its whole disk and is unaffected. |
| RFC gaps | - |
| Depends | spec-onie-6-relative-runtime (the patched runtime, the re-targeted boot code, growth's entry number), spec-onie-2-relative-partitions (placement of a first install, over a lone boot partition included), spec-onie-4-update-in-place (the update and the reformat) and spec-onie-5-stopped-install-recovery (the resume of a stopped install): each leg of the proof exercises one of them. spec-appliance-perm-grows-at-install phases 4 to 6: every image the proof places is built after phase 4, so its persistent superblock carries `metadata_csum`, and the growth leg runs the `request system storage grow` phase 6 writes |
| Phase | DESIGN |
| Handoff | - |
| Design tier | strongest tier |
| Updated | 2026-11-29 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent: `spec-onie-0-umbrella.md` (owner decision D-4). One of five children cut from the former onie-2 on 2026-11-29 (`spec-onie-2-relative-partitions.md` names all five). AC, test, assumption and user story ids are the former spec's.

## Task

The four other children of this set change how a Ze appliance lives on its disk: the running system finds its partitions relative to its boot partition (spec-onie-6), and placement lays, updates and recovers a run after another system's partitions (spec-onie-2, spec-onie-4, spec-onie-5). Their unit tests prove each piece. This spec proves the chain on a real boot: one new QEMU installer proof, `./le test qemu installer-relocated`, places an image after two foreign partitions of the types ONIE gives a BIOS machine, boots it under BIOS and under UEFI, pushes a newer image to it, test-boots, grows it, and leaves the foreign partitions byte for byte. Its further legs update the installed run in place, resume a first install stopped before its last write, install over the boot partition ONIE's uninstall leaves, and refuse then accept the reformat of a persistent partition that cannot be used. Its `.ci` carrier runs it under `./le test functional installer`.

The proof boots the image's own kernel, so it needs no installer kernel, and it skips, with one SKIP line naming the cause, when QEMU, the UEFI firmware (for its UEFI leg), the image-build tools, or the cached runtime kernel the image embeds is absent. The existing installer and push proofs are rerun as the regression evidence for whole-disk devices.

The proof against ONIE itself, a disk whose entry 1 is ONIE's EFI system partition holding ONIE's loader, is `spec-onie-3-installer.md`'s.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `ai/doors/le-tooling.md`
  → Constraint: an action stays callable as Go and answers through the shared renderer; areas register.
- [ ] `docs/architecture/core-design.md`, "Command engine and composition roots"
  → Constraint: "Keep each action callable as Go."
- [ ] `docs/architecture/testing/qemu-integration.md`, `docs/architecture/testing/ci-workflows.md`, `docs/architecture/appliance/installer-initrd.md`, `docs/functional-tests.md`
  → Constraint: a skip is not a pass; `appliance-ota` is a manual appliance-delivery proof.

**Key insights:**
- The proof is one `leaction.Action` of the `test qemu` table, as `appliance-ota` is, so no switch over installer proof kinds learns it.
- `buildImage` answers a missing runtime kernel with an error, so the proof checks for it itself before it builds, or the carrier would turn red on a machine that never built one.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/test/qemu/actions.go`, `internal/le/test/qemu/register.go` - each proof is one `leaction.Action` of the `test qemu` table, with a `Verb`, the area's `Does`, a `Summary`, a `Why` and an `Answer` that is a Go function; `register.go` declares the whole area heavy (`leroot.RegisterHeavy`) and its answer shape once.
- [ ] `internal/le/test/qemu/install.go`, `internal/le/test/qemu/install_boot.go` - `InstallKind` names the four installer proofs, with three switches over it and one wrapper per kind in `actions.go`.
- [ ] `internal/le/test/qemu/install_iso.go` - `assertInstallGPT` compares the first four entries by index, through `installGPTEntries`, which `installPerm` (`internal/le/test/qemu/install_storage.go`) and `dockerLabImageBoot` (`internal/le/test/qemu/dockerlab_command.go`) also read.
- [ ] `internal/le/test/qemu/install_build.go`, `internal/le/test/qemu/appliance_kernel.go` - `buildImage` answers an error, not a skip, when the runtime kernel an image embeds is not in the cache (`requireCachedRuntimeKernel`).
- [ ] `internal/le/test/qemu/install_ota.go` - `executeApplianceOTA`: the manual proof that builds two images, pushes one onto the other, reboots and checks previous-slot recovery.
- [ ] `internal/le/test/qemu/install_storage_grow.go` - the `appliance-storage` proof, registered with its body owed by `spec-appliance-perm-grows-at-install`.
- [ ] `test/install/qemu-iso.ci` - runs `./le test qemu installer-iso` in the foreground under `./le test functional installer`, expecting exit 0 and `INSTALL-ISO-QEMU: (PASS|SKIP)`.

**Behavior to preserve:**
- The four existing installer proofs and `appliance-ota` run as before.

**Behavior to change:**
- `assertInstallGPT` compares Ze's run wherever it starts, and `installPerm` takes the persistent entry's number.
- A fifth installer proof, `installer-relocated`, is added.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The push proof | `internal/le/test/qemu/install_ota.go` `executeApplianceOTA` (`./le test qemu appliance-ota`) | Proves a real push, reboot and previous-slot recovery on a whole-disk device | extends: it is the regression evidence for AC-1, and the relocated proof reuses its push and test-boot steps |
| The growth proof | `internal/le/test/qemu/install_storage_grow.go` (`./le test qemu appliance-storage`) | Registered; its body is owed by `spec-appliance-perm-grows-at-install` | does not change it: the relocated proof has no installer step, so its growth leg runs `request system storage grow` on the booted device, which that spec writes |
| Installed-layout assertion | `install_iso.go` `assertInstallGPT`, over `installGPTEntries` | Compares entries 1 to 4 by index | extends: compares Ze's run wherever it starts, given the entry the run starts at |
| The harness's other readers of an image's entries | `install_storage.go` `installPerm`; `dockerlab_command.go` `dockerLabImageBoot` | `installPerm` copies the fourth entry as the persistent partition; `dockerLabImageBoot` takes the first entry of the docker-host lab image | `installPerm` extends: it takes the persistent entry's number, so the update leg hashes the right partition, and the whole-disk proofs pass `gptdisk.PersistentPartition`. `dockerLabImageBoot` does not apply: it reads an image the packer wrote |
| Installer proof kinds | `install.go` `InstallKind`, its three switches, and one wrapper per kind in `actions.go` | Names the four installer proofs as an enumeration | does not apply: the enumeration is read by more than switches (`kernelSkipReason`, `toolSkip`, `install_boot.go`'s boot arguments, and the appliance-delivery actions seed their options with `InstallKindHTTP`), and the relocated proof needs none of those per-kind facts. It is its own action, as `appliance-ota` is: it seeds its options with `DefaultInstallOptions(InstallKindHTTP)` for the shared build steps and runs its own steps, so no switch over kinds learns it |
| The `.ci` carrier of a QEMU installer proof | `test/install/qemu-iso.ci` | Runs a proof under `./le test functional installer`, expecting its pass or skip line | extends by use: `test/install/qemu-relocated.ci` is shaped the same; no runner, option or `.ci` primitive is added |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Before you write code in a subsystem | the door every change reads | "3. Grep for the pattern that already exists before you design one" | agrees | The proof is one more row of the existing action table, shaped as `appliance-ota` |
| `ai/doors/le-tooling.md` | Where it sits | the door covering the `internal/le/test/qemu` files | "A tool is one package under `internal/le/` that calls" | agrees | The proof is one more action of the existing `test qemu` tool, registered as `appliance-ota` is, and it edits no switch over installer proof kinds |
| `docs/architecture/testing/qemu-integration.md` | The two entry points | `// Design:` page of `install_iso.go`, `install_storage.go`; a page this spec modifies | "The own-system command carrier can run a whole population in one VM. These" | agrees | The relocated proof is one more installer proof run by the same harness under Ze's own kernel; the page gains its description |
| `docs/architecture/appliance/installer-initrd.md` | What is proven and what is not | anchored to `install_iso.go`, `actions.go`; a page this spec modifies | "The QEMU install gates self-skip without an operator-supplied installer kernel" | departs | The sentence covers every QEMU install gate. The relocated proof is one, and it boots the image's own kernel, so it does not skip for a missing `ZE_INSTALL_KERNEL`. A skip is still not a pass: it is listed with no recorded pass until one is run. See "Documents departed from" |
| `docs/architecture/appliance/iso-installer.md` | Decisions | anchored to `install_iso.go`, `actions.go` | "Disk safety, checksum validation, and success marking are shared concerns." | agrees | The proof changes nothing the ISO mode writes; its layout assertion still checks the ISO install at entry 1 |
| `docs/architecture/core-design.md` | Command engine and composition roots | `// Design:` page of `actions.go` | "Keep each action callable as Go." | agrees | The proof is one `leaction.Action` added to the `test qemu` table, and nothing outside that package is edited for it. Its `Answer` is a Go function that runs the proof and returns its report; the area's shared renderer prints it. It declares a `Summary` of at most 60 characters, "test an appliance boots beside other partitions", and a `Why` that names its legs and its skip causes. `register.go` declares the whole area heavy, so the dispatcher takes one job slot for it as for its siblings |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Why a module cache is checked in | anchored to `actions.go` | | silent | The proof builds images from the module cache spec-onie-6 checks in and patches; this spec changes nothing the page describes |
| `docs/architecture/testing/ci-workflows.md` | Where each suite runs | anchored to `actions.go`; a page this spec modifies | "`./le test qemu appliance-ota` is a manual appliance-delivery proof, outside" | agrees | This set changes the appliance update path, so that proof is run and is AC-1's evidence, as the page says. The relocated proof is not manual: like `installer-iso`, its `.ci` carrier under `test/install/` runs under `./le test functional installer`, wherever that suite runs. The page's table has no row for that suite, so the page gains one paragraph beside the `appliance-ota` one. The proof checks for the cached runtime kernel itself before it builds |
| `docs/architecture/testing/interop.md` | The suites, one per protocol area | anchored to `actions.go` | | silent | The page covers the Docker interop suites; this spec adds a QEMU installer proof and no interop scenario |
| `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` | Why the codec was written from the RFC tables alone | anchored to `actions.go` | | silent | The page covers VRRP; it is linked only through the shared QEMU action table |
| `docs/functional-tests.md` | Install Tests (`test/install/`) | a page this spec modifies | "The QEMU actions self-skip with one visible line when the operator-supplied" | departs | The relocated proof is listed with the other installer proofs, and it does not skip for a missing installer kernel, which the section's sentence says of all of them. See "Documents departed from" |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP. Two host-side uses stay accepted, so that mixed setups remain possible once VRFs are added: a `fib kernel` block beside a `fib vpp` block, which programs the Linux route table for the router's own traffic, and `sysctl`, which sets the Linux kernel's own tunables. A `fib kernel` block with no `fib vpp` block beside it is refused, for now." | agrees | This spec configures no feature, programs no data plane and touches no filter chain; it reaches this page only because it adds a proof to le's QEMU action table |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | The same: no feature is configured |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP. The `ze:backend` annotation of `flow-offload` is deleted with theirs; `flow-offload` stays refused on VPP because VPP has no flowtable and the `flowtable` list keeps its `ze:backend "kernel"` annotation." | agrees | The same: no feature is configured |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`, `firewall backend` and `traffic control backend` take `kernel` where they took `netlink`, `nft` and `tc`, and each defaults to `kernel`; the `fib` blocks already name `kernel` and `vpp`. The plane a registration declares and the value a `ze:backend` annotation names are the same word. A second implementation on the same plane, such as eBPF, takes a value of its own when it exists. In Thomas's words (voice-transcribed): "should tc and netfilter be renamed to kernel? so we have vpp and kernel?", then "please do it"." | agrees | The same: no data-plane selector is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`). Ze automatically appends `next-hop auto` at the end of the export chain when no earlier export filter has already set a next-hop outcome (`self`, `unchanged`, or an explicit address), so ordinary eBGP rewrites to self while iBGP and route-server clients preserve the received next hop. In Thomas's words (voice-transcribed): "I would think that all the rewrite should be in the prefix export and not under configuration. I believe we should automatically add to the export prefix list the auto at the end of the list if not defined with something else. So if no one, for example, used a self or unchanged, we should automatically change it on eBGP. Because otherwise we have two ways to modify packets on the way out to the peer.", then "Unify into the export chain it is the way I want it."" | agrees | The same: no filter chain is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms: `policy { modify <name> { set { next-hop self \| unchanged \| auto \| <ip>; } } }` for matched/conditional rules, and built-in chain references `next-hop:self`, `next-hop:unchanged`, and `next-hop:auto` for peer-wide policy without a wrapper `modify` block. Selected by Thomas on 2026-11-23 ("Option A: Extend policy modify (self\|unchanged\|auto\|<ip>) AND provide built-in next-hop:self / next-hop:unchanged / next-hop:auto chain refs")." | agrees | The same: no filter chain is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`), never external plugin RPCs or a `pkg/plugin/rpc.FilterInsertion` tail extension. Config loading appends `next-hop:auto` at the tail of every export chain unless an unconditional `next-hop:self`, `next-hop:unchanged`, or `next-hop:auto` is already present, leaving `Policy.Configured()` false for unconfigured chains; operators override via `next-hop:unchanged`, and `inactive:next-hop:auto` is refused. Selected by Thomas on 2026-11-23 ("Option A: Built-in BGP engine step appended at config compile time (like loop-detection; zero RPC; override via next-hop:unchanged, no inactive:next-hop:auto)")." | agrees | The same: no filter chain is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding while the auto-appended trailing `next-hop:auto` acts only when next-hop is still unset. For a whole-UPDATE raw override (`wireOverride`), Ze compares each emitted next-hop field against the received UPDATE (matching `forward_med.go` provenance): trailing `auto` is skipped only when the raw override changed the next-hop bytes or an earlier chain member already selected `unchanged`/`self`/explicit. Selected by Thomas on 2026-11-23 ("Option A: Provenance check on raw overrides (like MED): skip trailing auto only when the raw override changed the next-hop bytes or an earlier member set unchanged/self")." | agrees | The same: no filter chain is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Explicit next-hop addresses in `policy { modify <name> { set { next-hop <ip>; } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH (through `NextHopProfile` and `ValidatePeerGlobalNextHop`) on both export and import chains. Egress-only next-hop modes (`self`, `unchanged`, `auto`), whether written as built-in `next-hop:*` refs or inside `policy { modify }`, are refused on import chains at config load. Selected by Thomas on 2026-11-23 ("Option A: Support IPv4 + IPv6/MP_REACH for explicit next-hop on both export and import; refuse self/unchanged/auto on import at config load")." | agrees | The same: no filter chain is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes (static config routes, ExaBGP `announce`, API announcements). Explicit export-chain next-hop actions (`next-hop:self`, `modify { set { next-hop ... } }`) apply uniformly to both forwarded and locally originated routes. Selected by Thomas on 2026-11-23 ("Option A: Trailing next-hop:auto applies to forwarded routes only (preserves static/ExaBGP/API explicit next-hop); explicit next-hop:self / modify next-hop applies to both forwarded and originated routes")." | agrees | The same: no filter chain is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam carrying direction, position, reference and `implied-by` reason so `\| implied` displays every extra chain member alongside the operator's written filter list. In Thomas's words (2026-11-23): "Can you make sure that \| implied show the extra chain members when it displays the filter ?"." | agrees | The same: no filter chain is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it." | agrees | This set adds no service configuration. Its one new failure, a boot ID no disk carries (AC-11 of spec-onie-6), happens in the runtime before `ze start` exists as a process and already stops the boot today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration, by the same verdict as before. Thomas was asked whether the rule that ze always starts replaces the refusal at start, "(a) yes, ze starts, that feature stays off and ze doctor reports the mismatch, while commit and reload still refuse it; (b) no", and answered "2a" (voice-transcribed). The reason is the one of the row above: a daemon that does not start brings up no networking, so the operator cannot reach the box to correct the mismatch." | agrees | This spec configures no feature, programs no data plane and touches no filter chain |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires (`Suite.KernelCapabilities` unioned with selected `ScenarioPlan.KernelCapabilities`); suites whose selected scenarios require none run without unrelated kernel features (such as SRv6 or IPsec)" | agrees | The relocated proof is a QEMU installer proof, not a Docker interop suite, and it declares no kernel capability |
| `docs/architecture/appliance/onie-installer.md` | Facts | an unverified fact the design rests on (A-3, AC-3) | "UEFI firmware on the Dell switches boots the removable-media path from an EFI system partition that is not the first GPT entry." | agrees | On a UEFI disk that ONIE laid out, Ze's boot partition is a second system partition at entry 3 or later, and the relocated image boots only if the firmware starts the loader there. The UEFI leg proves it for QEMU's firmware only. Quoted under "Choices for Thomas"; A-3 stays unvalidated until that leg passes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le test qemu installer-relocated`, or its `.ci` carrier under `./le test functional installer`.

### Transformation Path
1. The proof checks its prerequisites first: QEMU, the UEFI firmware for the UEFI leg, the image-build tools, and the cached runtime kernel the image embeds. A missing one prints one SKIP line naming it, and the proof stops; the carrier expects the pass line or that skip line.
2. It seeds its options with `DefaultInstallOptions(InstallKindHTTP)` and builds images with the shared build steps, every one after phase 4 of `spec-appliance-perm-grows-at-install`, so each persistent superblock carries `metadata_csum`.
3. It lays a disk with two foreign entries of the GRUB-BOOT and ONIE-BOOT types (the layout ONIE gives a BIOS machine, rows of `onie-installer.md`, "Facts", cited in spec-onie-2) and places the image after them with spec-onie-2's placing operation, the EFI System boot type, and the image's boot code re-targeted by the run's shift (spec-onie-6) written to the first sector. It hashes the foreign partitions.
4. The BIOS leg boots the disk under legacy BIOS and the UEFI leg under QEMU's UEFI firmware, where Ze's boot partition at entry 3 is the disk's one EFI system partition; each checks the persistent partition is mounted from the fourth of the run and that `show version` answers over SSH.
5. The push leg pushes a newer image with `ze-host appliance push` and reboots, checking that the boot code on disk names sectors inside Ze's boot partition; the test-boot leg pushes with test-boot, reboots twice without confirmation, and checks the device returned to the old slot. The growth leg runs `request system storage grow` on the booted device and checks the persistent partition grew to the disk's last usable sector.
6. The update leg places a newer image built under another hostname on the installed disk, performs the plan, boots, checks the device boots from the IDs its disk had, and reads back a file written to the persistent partition before the update; the persistent superblock it reads is one the kernel wrote again at the device's read-write mount.
7. The stopped-install leg, on a fresh disk, performs a first placement's plan up to but not including its last copy, runs placement again, performs that plan whole and boots the result.
8. The uninstalled leg deletes the entries of the run's two root slots and its persistent partition, leaving its boot partition as ONIE's uninstall does, places the image again and boots the result.
9. The reformat leg zeroes the superblock sector of an installed run's persistent partition, places the image with the refusing answer and sees the refusal and the disk unchanged, then with the accepting answer performs the plan, boots, and finds the persistent partition holding the image's filesystem.
10. After every leg the foreign partitions hash as before. The proof prints one pass line with each leg's evidence.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Harness ↔ QEMU guest | the disk image, the serial console and SSH | No |
| Harness ↔ device | `ze-host appliance push` over the push protocol | No |

### Changed-Wire Census

**Search evidence:** the wire this spec touches is the on-disk GPT as the harness writes and reads it. `installGPTEntries` was searched in `internal`: three callers outside tests, `assertInstallGPT`, `installPerm`, `dockerLabImageBoot`. The name `appliance-ota` was searched in the Go under `internal/` and `cmd/` and in `.github/workflows`: only the area's action table, `install_ota.go` and two of its tests name it. Positive control: `assertInstallGPT` in `install_iso.go`. The product's wires are the other children's censuses.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| GPT | writer | the relocated proof's disk, which lays two foreign entries and calls placement (new) | new | new: a test disk only |
| GPT | reader | `assertInstallGPT` | `install_iso.go`: compares indexes 0 to 3 | changed: takes the entry Ze's run starts at; the whole-disk proofs pass today's value |
| GPT | reader | `installPerm` | `install_storage.go`: takes index 3 | changed: takes the persistent entry's number; the whole-disk proofs pass `gptdisk.PersistentPartition` |
| GPT | reader | `dockerLabImageBoot` | `dockerlab_command.go`: takes index 0 | preserved: it reads the packer's own lab image |

### Integration Points
- The proof calls spec-onie-2's placing operation and copy, spec-onie-6's re-target function, and the push and growth commands as a user runs them.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The proof reaches placement and the runtime through the functions and commands their callers use |
| No unintended coupling (components stay isolated) | Yes | The proof is le code; shipped code never imports it |
| No duplicated functionality (extends existing, does not recreate) | Yes | It reuses `appliance-ota`'s push and test-boot steps and the shared build steps |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No wire encoding path is touched |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | The proof is one `leaction.Action` of the `test qemu` table, which the area registers with `leroot.RegisterActions` (AC-12) |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | The search for `appliance-ota` found only the area's own table and files, so the new action is one row; its `.ci` carrier is found by the functional runner's directory listing |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-3 | UEFI firmware boots the removable-media path from a system partition that is not the first GPT entry | One unverified fact, a row of `onie-installer.md`, "Facts", quoted under "Choices for Thomas". The UEFI specification's section on removable media was not read (uefi.org refused the fetch on 2026-11-28) and no Dell unit was tried | A UEFI device needs a firmware boot entry, which `spec-onie-3-installer` writes in any case | The UEFI leg, for the firmware QEMU runs, on a disk whose foreign entries are of the GRUB-BOOT and ONIE-BOOT types; a disk whose entry 1 is ONIE's EFI system partition, and a UEFI install on the S5232F-ON, are `spec-onie-3-installer.md`'s | unvalidated |

### Risks
The risks of what the proof exercises are the other children's (R-1 to R-3, R-6, R-8 and R-11 in spec-onie-6; R-4, R-14 and R-15 in spec-onie-2; R-7, R-9, R-12 and R-17 in spec-onie-4; R-5, R-10 and R-16 in spec-onie-5). A skip is not a pass: the pages list the proof with no recorded pass until one is run (Documents departed from).

| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A proof that cannot go red, or one that is red for a harness reason; no shipped behaviour |
| How is it reverted? | A commit revert |
| Who else touches this path? | Every QEMU installer proof in `internal/le/test/qemu`, and the `installer` functional suite |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A relocated image boots under BIOS | → | patched `rootdev`, re-targeted boot code | `./le test qemu installer-relocated` (BIOS leg) |
| A relocated image boots under UEFI | → | patched `rootdev` | `./le test qemu installer-relocated` (UEFI leg) |
| `ze-host appliance push` to a relocated device | → | the patched `/update/mbr` and `/update/root` handlers | `./le test qemu installer-relocated` (push leg) |
| The proof's carrier under the functional runner | → | the `installer-relocated` action | `test/install/qemu-relocated.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A whole-disk device built from this work | It boots, mounts the persistent partition and answers `show version` over SSH (`./le test qemu installer`, `installer-iso`); it takes a push, reboots into the new image and recovers its previous slot (`./le test qemu appliance-ota`); and the re-targeting the push handler applies to it is the identity (`TestRetargetIsIdentityAtZeroShift`, spec-onie-6) | All of today's behaviour survives, because the base is entry 1, the shift is zero and every derived number equals today's |
| AC-2 | An image placed, with the EFI System boot type, after two foreign partitions of the GRUB-BOOT and ONIE-BOOT types (21686148-6449-6E6F-744E-656564454649 and 7412F7D5-A156-4B13-81DC-867174929325, the layout ONIE gives a BIOS machine), booted under legacy BIOS | The device boots, mounts the persistent partition from the fourth of its run, and answers `show version` over SSH | The two foreign partitions survive byte for byte, which is the purpose |
| AC-3 | The same disk booted under UEFI, where Ze's boot partition at entry 3 is the disk's one EFI system partition, since neither foreign entry is of that type | Same outcome as AC-2: QEMU's UEFI firmware starts the removable-media loader of an EFI system partition that is not the first entry, and the patched runtime finds the run from entry 3. This proves A-3 for QEMU's firmware only; a disk as ONIE lays it under UEFI, whose entry 1 is ONIE's own EFI system partition, is `spec-onie-3-installer.md`'s | Same |
| AC-4 | A push of a newer image to the relocated BIOS device, then a reboot | The device boots the pushed root, and the boot code on disk names sectors inside Ze's boot partition | The foreign partitions, the disk signature and the partition table survive, as the push contract requires. The first sector's 440 bytes of boot code do not: a push rewrites them, as it does today |
| AC-5 | A push with test-boot to a relocated device, then a second reboot without confirmation | The device boots the new slot once and returns to the old slot, as a whole-disk device does | The old root slot survives until the switch is confirmed |
| AC-12 | The relocated proof is added to the QEMU harness | It is its own registered `test qemu` action, one row of the area's table with a Go function as its answer, a summary of at most 60 characters and a long text, and it edits no switch or branch over installer proof kinds and no file outside its package | The four existing installer proofs survive and run as before |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Boots a device whose disk holds other partitions first | firmware -> boot code or loader -> kernel -> patched runtime -> persistent mount -> SSH | `./le test qemu installer-relocated` |
| 2 | Pushes a new image to such a device | `appliance push` -> update handlers -> re-targeted boot code -> reboot | `./le test qemu installer-relocated` (push leg) |
| 3 | Keeps using a whole-disk device, including pushing to it | unchanged | `./le test qemu installer`, `./le test qemu installer-iso`, `./le test qemu appliance-ota` |
| 4 | Installs a newer image over a Ze that shares its disk, and keeps the configuration | placement, update in place -> boot and roots written -> boot -> persistent mount | `./le test qemu installer-relocated` (update leg) |
| 5 | Runs the install again after a first attempt lost power | placement finds the run and this disk's in-progress mark -> all four written, the superblock sector last -> boot | `./le test qemu installer-relocated` (stopped-install leg) |
| 6 | Installs again after ONIE's uninstall removed Ze | placement finds the lone boot partition -> drops it, lays the four entries from its first sector, writes all four, the superblock sector last -> boot | `./le test qemu installer-relocated` (uninstalled leg) |
| 7 | Installs over a Ze whose persistent partition cannot be used, once with the refusing answer and once with the accepting one | refusing: the typed refusal, nothing written -> accepting: a plan that records the reformat and what was found -> the mark, then all four written -> boot | `./le test qemu installer-relocated` (reformat leg) |

## 🧪 TDD Test Plan

### Unit Tests
Every unit test of the set belongs to the child whose code it proves; this spec adds only the functional proof below.

| Test | File | Validates | Status |
|------|------|-----------|--------|

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| summary length of the new action, in characters | 1 to 60 | 60 | N/A | 61 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `installer-relocated` | `internal/le/test/qemu/install_relocated.go` (a new installer proof) | An image laid, with the EFI System boot type, after two foreign partitions of the GRUB-BOOT and ONIE-BOOT types boots under BIOS and under UEFI (AC-2, AC-3), takes a push, test-boots, grows, and leaves the foreign partitions byte for byte. A second placement of a newer image built under another hostname updates it in place: the device boots from the IDs its disk had, and a file written to the persistent partition before the update is read back after it (AC-8, AC-23 of spec-onie-4). A stopped-install leg performs a first placement's plan up to but not including its last copy, runs placement again, performs that plan whole and boots the result (AC-14 of spec-onie-5). An uninstalled leg deletes the entries of the run's two root slots and its persistent partition, places the image again and boots the result (AC-25 of spec-onie-2). A reformat leg zeroes the superblock sector, sees the refusing answer refused and the disk unchanged, then performs the accepting answer's plan and boots with the image's filesystem (AC-28 of spec-onie-4). Every image is built after phase 4 of `spec-appliance-perm-grows-at-install`, and the update leg's placement reads a superblock the kernel wrote again at the device's read-write mount as a finished install | |
| `qemu-relocated` | `test/install/qemu-relocated.ci` | The `.ci` carrier, shaped as `test/install/qemu-iso.ci`: it runs `./le test qemu installer-relocated` and expects the proof's pass line, or its skip line naming one of the skip causes of the `ci-workflows.md` row | |

### Interop Tests (Scope: protocol)
N-A: no wire protocol with a peer. The proof against ONIE itself belongs to `spec-onie-3-installer.md`.

## Files to Modify
- `internal/le/test/qemu/install_iso.go`, `internal/le/test/qemu/install_storage.go`, `internal/le/test/qemu/actions.go` - the layout assertion compares Ze's run wherever it starts and `installPerm` takes the persistent entry's number; the relocated proof's action is registered beside `appliance-ota`. `install.go`, `install_boot.go` and `dockerlab_command.go` are not changed
- `docs/architecture/testing/ci-workflows.md` - the relocated proof beside `appliance-ota`, as a proof `./le test functional installer` runs through its `.ci` carrier
- `docs/architecture/appliance/installer-initrd.md` - the relocated proof among those with no recorded pass; the sentence that the QEMU install gates skip without an installer kernel is narrowed to the gates that boot the installer
- `docs/functional-tests.md` - the fifth installer action and the same narrowing
- `docs/architecture/testing/qemu-integration.md` - the new proof

## Files to Create
- `internal/le/test/qemu/install_relocated.go` - the relocated proof
- `test/install/qemu-relocated.ci` - the `.ci` carrier that runs the relocated proof under `./le test functional installer`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No config and no RPC |
| YANG validation constraints | N-A | Same |
| YANG custom validators | N-A | Same |
| CLI commands/flags | No | `./le test qemu installer-relocated` is a test action of le, not a `ze` command |
| CLI grammar (keyword before value) | N-A | No `ze` command |
| Editor autocomplete | N-A | No config |
| Functional test for new RPC/API | N-A | No RPC; the QEMU proof is the functional evidence |
| Pipe completeness | N-A | No command output |
| Env var registration | No | None added |
| Doctor check for runtime dependencies | No | A test harness, no shipped dependency |
| Doctor code per problem class | N-A | The proof's failures are its report, not a shipped problem class |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | |
| 2 | Config syntax changed? | No | |
| 3 | CLI command added/changed? | No | |
| 4 | API/RPC added/changed? | No | |
| 5 | Plugin added/changed? | No | |
| 6 | Has a user guide page? | No | |
| 7 | Wire format changed? | No | |
| 8 | Plugin SDK/protocol changed? | No | |
| 9 | RFC behavior implemented, changed, or newly proven? | No | |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md`, `docs/architecture/testing/qemu-integration.md`, `docs/architecture/testing/ci-workflows.md`, `docs/architecture/appliance/installer-initrd.md` |
| 11 | Affects daemon comparison? | No | |
| 12 | Internal architecture changed? | No | |
| 13 | Route metadata keys added/changed? | No | |
| 14 | Prometheus counters added/changed? | No | |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | A le action, not a `ze` command |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors`; the pages of row 10 |
| 17 | Existing docs show config/CLI/API examples for this area? | No | |

## Design presentation

### What changes

One new QEMU proof, `./le test qemu installer-relocated`, shows a Ze appliance working beside another system's partitions: placed after two partitions of the types ONIE uses, it boots under BIOS and UEFI, takes a push, test-boots, grows, updates in place keeping its configuration, resumes an install that lost power, installs again after ONIE's uninstall, and reformats a broken persistent partition only when told it may. A `.ci` file runs it with the other installer proofs, and it needs no installer kernel, so it runs on machines where the four other proofs skip.

### Before and after

1. `./le test functional installer` on a machine without an installer kernel. Before: the four QEMU installer proofs print their SKIP lines. After: they still do, and the relocated proof runs, printing its pass line or a SKIP line naming QEMU, the UEFI firmware, the image-build tools or the cached runtime kernel.
2. `./le test qemu installer-relocated`. Before: unknown action. After: the proof runs its legs and prints one pass line with each leg's evidence.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Add the relocated proof as a fifth `InstallKind` | The enumeration is read by more than switches, and the proof needs none of the per-kind facts; one action, as `appliance-ota` is, makes no switch learn it |
| Prove the relocated layout with unit tests only | A unit test cannot show that the firmware, the boot code, the kernel and the patched runtime find a relocated run together |

### Documents departed from

1. `docs/architecture/appliance/installer-initrd.md`, "What is proven and what is not". Before: "The QEMU install gates self-skip without an operator-supplied installer kernel (`ZE_INSTALL_KERNEL`)", said of every QEMU install gate. After: the gates that boot the installer (`installer`, `installer-iso`, `installer-scenarios`, `installer-ventoy`) self-skip without that kernel. `installer-relocated` boots no installer: it places an image on a disk and boots the image's own kernel, so it runs without `ZE_INSTALL_KERNEL`, and self-skips without QEMU, the UEFI firmware for its UEFI leg, the image-build tools, or the cached runtime kernel. A skip is still not a pass. What a developer sees: the relocated proof runs on a machine that has no installer kernel.

2. `docs/functional-tests.md`, "Install Tests (`test/install/`)". Before: "The QEMU actions self-skip with one visible line when the operator-supplied installer kernel or a required host tool is unavailable", said of the four actions the section lists. After: the section lists `./le test qemu installer-relocated` as a fifth, and the sentence says the four that boot the installer self-skip without the installer kernel, while every one of the five self-skips when a host tool it needs is unavailable. What a developer sees: the same as item 1.

### Choices for Thomas

No choice of this spec is open. One cited fact is unverified, a row of `onie-installer.md`, "Facts", and A-3 rests on it.

| Unverified fact | Page | What settles it | If it is wrong |
|-----------------|------|-----------------|----------------|
| UEFI firmware on the Dell switches boots the removable-media path from an EFI system partition that is not the first GPT entry. | `docs/architecture/appliance/onie-installer.md` | The UEFI leg of the relocated proof for QEMU's firmware; a UEFI install on the S5232F-ON for the Dell firmware (`spec-onie-3-installer.md`) | A UEFI switch needs a firmware boot entry that names Ze's loader, which `spec-onie-3-installer.md` writes in any case (A-3) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the action is registered and its carrier exists, red at its first leg
   - Tests: `./le test qemu installer-relocated`, `test/install/qemu-relocated.ci`
   - Files: `install_relocated.go`, `actions.go`, `qemu-relocated.ci`
   - Verify: the action lists in `./le test qemu` and no switch over installer kinds changed
2. **Phase: The legs and the harness** -- each leg, the layout assertion and `installPerm`, the pages
   - Tests: every leg of the proof; `./le test qemu installer`, `installer-iso` and `appliance-ota` as regression
   - Files: `install_relocated.go`, `install_iso.go`, `install_storage.go`, `docs/functional-tests.md`, `qemu-integration.md`, `ci-workflows.md`, `installer-initrd.md`
   - Verify: runs after the four other children (Depends); `rg` for the literal 4 as a partition number in `internal/le/test/qemu` finds none

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N and every leg has an implementation at file:line |
| Feature completeness | The seven user stories each have a passing proof |
| Correctness | Every leg hashes the foreign partitions before and after; the update leg reads back a file written before the update |
| Data flow | The proof reaches placement and the runtime only through the functions and commands their callers use |
| Rule: a skip is not a pass | The proof prints one SKIP line naming the missing prerequisite, and the pages list it with no recorded pass until one is run |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The relocated proof | `./le test qemu installer-relocated` passes on amd64 under BIOS and UEFI |
| No regression | `./le test qemu installer`, `./le test qemu installer-iso` and `./le test qemu appliance-ota` pass |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Test isolation | The proof writes only disk images it created, in its own scratch, and removes only what it made |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The relocated proof is its own `test qemu` action | A fifth `InstallKind` | No switch over kinds learns it, and it needs none of their per-kind facts |

## Known Limitations
- The UEFI leg proves QEMU's firmware only; the Dell firmware and a disk whose entry 1 is ONIE's EFI system partition are `spec-onie-3-installer.md`'s.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: no protocol)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove` the spec's path only, in the same `./le commit create` script
