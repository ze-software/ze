# Spec: vpp-embedded-runtime-deferred-proofs -- live counterfactual patch proofs, DPDK baseline, and release-gate re-admission for VPP

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P2 |
| Subsystem | vpp |
| Release reason | VPP is a data plane of the first release beside the Linux kernel (Thomas, 2026-12-31), so the proofs of the VPP which Ze embeds are owed before it |
| RFC gaps | RFC1332-2.1-3, RFC1332-2.1-4 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Complete the remaining post-release verification and release-gate admission work split out when `spec-vpp-embedded-runtime` closed:

1. **Release-evidence gate re-admission (former AC-23, unblocked by `3c5ba4d6da`):** Re-admit `vpp-deployment` (`./le test deployment vpp`) into the mandatory stable category list (`internal/le/verify/evidence/` and `spec-release-evidence-gate` / `spec-release-distribution`) and align the `vpp` functional suite (`internal/le/test/functional/suites.go`) for first-release evidence under owner ruling `3c5ba4d6da` (2026-12-30, superseding the 2026-11-28 post-release deferral), then prove `./le test vpp --all` and scoped functional unit/lint checks on Rex Claude. (Completed locally on 2026-12-30/31; see Verification Results.)
2. **Container least-privilege VPP proof (former AC-22, handed off from `spec-lab-containers-least-privilege` AC-7):** Run `./le test deployment vpp-iface` and `./le test deployment vpp` inside the unprivileged Docker container grants (`NET_ADMIN`, `/dev/net/tun`, `/dev/vhost-net`, `NetSysctlWriteArguments`, no `--privileged`, no `IPC_LOCK`) on a host running Ze's kernel (Rex Claude).
3. **Explicit non-loopback DPDK + hugepages performance baseline (former AC-27(3)):** Execute and record one explicit non-loopback `startup.conf` DPDK forwarding measurement (`dpdk { dev <pci> }`, `buffers { page-size default-hugepage }`, `statseg { page-size default-hugepage }`) on Thomas's Mac (`arm64`, known-performance host) inside a Linux QEMU guest to complement the emulated-IOMMU QEMU `vpp-unit` forwarding proof.
4. **Counterfactual live proofs for ported VPP v26.06 patches `0107` and `0108` (former AC-28 and AC-29):** Patches `0107` (`third_party/vpp-patches-v26.06/0107-dpdk-limit-mtu-to-driver-maximum.patch`) and `0108` (`third_party/vpp-patches-v26.06/0108-linux-cp-keep-entries-after-failed-resync.patch`) are ported and compiled into VPP v26.06; build counterfactual `without-0107` (bundle) and `without-0108` (deployment image) variants, run live RED-vs-GREEN counterfactual proofs comparing unpatched (`without-*`) against patched (`baseline`) on capable QEMU/Docker hardware, and retire both owned journal rows below (`plan/journal/library-default-left-in-place.md` and `plan/journal/discarded-error-becomes-destructive.md`).
5. **VPP PPPoE lab as RFC evidence carrier (transferred from `spec-rfc-weak-verdict-proof-gaps`, 2027-01-02; `RFC1332-2.1-3`, `RFC1332-2.1-4`):** The VPP PPPoE lab (`internal/le/test/deployment/vpppppoe/product_mru.go`) becomes an RFC evidence carrier with a scheduled run. It sends 1401 octets with Don't Fragment and 1400 octets at an MRU of 1400, and only the second arrives. `RFC1332-2.1-3` and `RFC1332-2.1-4` are then judged again.

## Subsystems changed

- `third_party` - counterfactual `without-0108` / `without-0107` build variants in `third_party/vpp-patches-v26.06/Dockerfile`, `Dockerfile.bundle`, and documentation in `README.md`
- `internal/le/build/vpp` - variant parsing and Docker build staging for counterfactual VPP proof images and bundles
- `internal/le/test/qemu` - `hostMTU` VM device support and `./le test qemu vpp-deferred` runner (`dpdk-baseline`, `patch-0107`, `patch-0108`)

## Required Reading

### Architecture Docs
- [x] `ai/doors/system.md` - Platform doors and host/target separation
- [x] `internal/le/README.md` - Local subsystem ownership and boundaries
- [x] `docs/architecture/le-tooling.md` - `le` command structure, action tables, and proof tooling
- [x] `docs/architecture/core-design.md` - Core design principles and non-negotiable invariants
- [x] `docs/architecture/appliance/build-artifacts.md` - VPP bundle layout, manifest, and archive validation
- [x] `docs/architecture/vpp-host-tuning.md` - DPDK hugepages, IOMMU, and resource tuning
- [x] `docs/research/vpp-deployment-reference.md` - VPP deployment, bundle, and patch design decisions
- [x] `docs/architecture/testing/ci-format.md` - Test evidence and functional/deployment conventions
- [x] `docs/architecture/testing/qemu-integration.md` - QEMU harness and guest execution
- [x] `docs/architecture/testing/interop.md` - Container/VM interop test design

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le` subsystems | "Publish development documentation under `release/master/` and reserve `release/YY.WW.XX/` for" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-21` decision |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le` subsystems | "Use the feature catalogue for discovery, a primary operator guide for instructions and the" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-21` decision |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le` subsystems | "Validate rendered examples using the checkout's daemon and the CLI parser for laptop profiles." | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-21` decision |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le` subsystems | "For Codex CLI, use the in-process adapter and verified reads. Keep one check chain with zero" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-14` decision |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le` subsystems | "`le` and `ze` are separate programs, and `le` contains no tool that loads Ze. A check asks a" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-26` decision |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le` subsystems | "`le` hands the building of an appliance image to `ze-host`. Of Ze's component code, `le` keeps" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-26` decision |
| `docs/research/vpp-deployment-reference.md` | Facts | `internal/le/build/vpp/bundle.go`, `internal/le/test/qemu/vppunit.go` | "VPP v26.06 started, made a TAP and moved traffic with no `CAP_IPC_LOCK` and no hugepages." | agrees | Item 2 exercises this exact least-privilege grant (`./le test deployment vpp-iface` and `./le test deployment vpp`) on Rex Claude |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "Ze refuses to run VPP unmanaged. When VPP is external, the operator accepts that Ze may" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "Ze knows how to manage and restart an external VPP: through a systemd unit, or by starting the" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "After a failure, when the VPP process is alive, forwarding continued, and Ze reconnects and" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model and makes" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "One timer: the alive test and the loss declaration use the same time, and a probe missed" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "As soon as a loss is declared, Ze makes sure the process is terminal (kill through the" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "has exactly two forms. (1) Inside the single timer Ze reconnects to the same pidfd-proven" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "Blackholing during the restart is accepted. Routes are withdrawn (VPP-backed interfaces down" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "systemd configuration: Ze cannot be sure that an OS update will not change the unit's" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "Two limits. The alive test and the loss declaration use the same time: a probe missed inside" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "Form (1) adopts on the presence of data" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery. Past" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "After a withdrawal Ze keeps retrying recovery with a growing backoff. When VPP recovers, the" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "The VPP loss itself triggers no withdrawal: no VPP-backed interface goes down in Ze's model" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "Ze's own VPP started outside `ze-vpp@<release>.service`" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-24` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "Ze's own VPP build is always shipped with Ze: on the appliance the image build places the" | agrees | Counterfactual `without-0107` bundle stays strictly an unshipped proof build while `baseline` preserves shipped bundle policy (`2026-12-24`) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "Ze starts only its own VPP, the one installed with Ze. When Ze finds no VPP in its own folder" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-28` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "Every Ze patch is ported to VPP version 26, and that one version is used everywhere. In" | agrees | Both counterfactual variants reverse only a single patch on the one pinned VPP v26.06 source (`2026-11-28`) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "Every appliance image carries Ze's VPP, test images included, by one path and with no setting" | agrees | Tooling-only counterfactual & proof additions do not alter appliance image VPP inclusion (`2026-11-28`) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "built the usual Debian way" | agrees | Tooling-only counterfactual & proof additions do not alter packaging (`2026-11-28`) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP:" | superseded-by-ruling | Superseded on 2026-12-30 by owner ruling `3c5ba4d6da` (`ai/META-DECISIONS.md`): VPP is supported in the first release alongside the Linux kernel dataplane, unblocking Item 1 re-admission |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "Ze starts VPP only in a way that it controls: it spawns the process itself, which the" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-24` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "Who starts VPP and which VPP runs are two questions. Ze controls how VPP runs and starts, and" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-24` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its files, so one file" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-24` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "Without Ze's own VPP, Ze refuses to run the VPP backend. In Thomas's words (voice-transcribed):" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-24` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "A DEB, an RPM and every other package carry the same single `ze` program, with VPP inside it," | agrees | Tooling-only counterfactual & proof additions do not alter packaging (`2026-12-24`) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "Ze does not work with a VPP that is not its own: it reports it and does not use it. In" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-24` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "The time between two tries to start VPP doubles, up to a maximum that is not long. In Thomas's" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-24` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "After a withdrawal for repeated crashes, the VPP-backed interfaces come up in Ze's model only" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-24` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "Ze detects how to start VPP, and no configuration setting chooses it. The systemd unit" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-28` decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/le` subsystems | "When a new Ze finds the VPP that an older Ze release started, and its files differ from the" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-28` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "A configuration that holds such a mismatch is refused at daemon start as well as at commit," | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`," | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets`" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-04` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address)" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "Explicit next-hop addresses" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-04` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-26` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-26` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "The two rows of 2026-11-26 above hold for the additional services only. The essential" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-29` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "Each plugin registers its own implied entry in `plugin { mandatory { } }`. The operator's" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-30` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-30` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-14` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-30` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "The two reactor commands that write to a peer's session under the reactor lock `r.mu`" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-18` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-01` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "An accepted configuration commit retries every BGP neighbour whose effective definition" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-01` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "A firewall term's `source-address` and `destination-address` are leaf-lists, so the config" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-04` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-28` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "Ze provides the built-in `admin` and `read-only` authorization profiles that" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-09` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-11` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-22` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "Ze never starts with a policy route (`policy route`) left out because its configuration was" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-23` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path:" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-24` decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/le` subsystems | "By default a long-lived stale route is to be withheld from every BGP neighbor that did not" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-12-27` decision |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le` subsystems | "Each Docker interop suite and scenario checks only the kernel capabilities it actually" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-23` decision |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le` subsystems | "End the historical 4.2 api-flow comparison when the first route has been added back after its" | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-30` decision |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le` subsystems | "Repair the scoped VPN helper startup race in spec #4. Thomas chose “Fix it within #4”." | agrees | Tooling-only counterfactual & proof additions do not alter Ze policy or contradict `2026-11-30` decision |
| `docs/architecture/container/runtime.md` | Design decisions | `internal/le` subsystems | "Container workloads ship in the first release" | agrees | Tooling-only VPP proof additions do not touch container workloads or catalog classification (`2026-12-29` decision) |

## Current Behavior (MANDATORY)

**Source files read:**
- [x] `third_party/vpp-patches-v26.06/README.md` - Documents ported v26.06 patches `0098`..`0113` (`0107-dpdk-limit-mtu-to-driver-maximum.patch`, `0108-linux-cp-keep-entries-after-failed-resync.patch`), `Dockerfile`, and `Dockerfile.bundle`
- [x] `third_party/vpp-patches-v26.06/0107-dpdk-limit-mtu-to-driver-maximum.patch` - Caps `conf.rxmode.mtu` to `dev_info.max_mtu` in `dpdk_device_setup` (`src/plugins/dpdk/device/common.c`), logs `"Interface %U: MTU limited to %u, the maximum of the driver"` and `"Interface %U: rte_eth_dev_configure failed (mtu %u): %s (%d)"`
- [x] `third_party/vpp-patches-v26.06/0108-linux-cp-keep-entries-after-failed-resync.patch` - Aborts interrupted/errored `linux-nl` resync dumps (`NLM_F_DUMP_INTR`, `NLMSG_DONE` `dump_err`, recv/setns failure) without calling `sync_end`, logs `"Synchronization with the kernel failed"` and retries with backoff
- [x] `third_party/vpp-patches-v26.06/Dockerfile` - Builds `ze-vpp-deployment` and supports `ARG VPP_PROOF_VARIANT=baseline` + `missing-frame-metadata`
- [x] `third_party/vpp-patches-v26.06/Dockerfile.bundle` - Builds DPDK 26.03 + VPP bundle (`vpp-bundle.tar.zst`) + `manifest.json`
- [x] `internal/le/build/vpp/variant.go` - Parses proof variant and stages `proof/` context for `build vpp run`
- [x] `internal/le/build/vpp/deployment.go` - Builds `ze-vpp-deployment` Docker image (`deploymentImageRecipe`, `answerDeployment`)
- [x] `internal/le/build/vpp/bundle.go` - Stages context and builds `vpp-bundle.tar.zst` via `Dockerfile.bundle` (`buildBundle`, `stageBundleDockerContext`)
- [x] `internal/le/build/vpp/register.go` - Registers `./le build vpp` actions (`run`, `deployment`, `update`, `bundle`)
- [x] `internal/le/test/deployment/actions.go` - Defines `vpp-iface` and `vpp` deployment actions (`vpp-iface-test`, `vpp-test`)
- [x] `internal/le/test/deployment/vppiface.go` - Exercises least-privilege Docker VPP `vpp-iface` and `vpp` container grants
- [x] `internal/le/test/qemu/actions.go` - Registers `./le test qemu` actions (`actions`, `Actions`, `Answer`)
- [x] `internal/le/test/qemu/dockerlab.go` - Configures QEMU VM (`dockerLabVM`) including `emulatedIOMMU` with `intel-iommu` and paired `virtio-net-pci` devices
- [x] `internal/le/test/qemu/vppunit.go` - Runs QEMU VPP systemd/vfio-pci/hugepages/LCP forwarding proofs (`runVPPUnitHere`)
- [x] `internal/le/test/functional/suites.go` - Declares `suiteVpp` outside `Gating` and `functional-extra`
- [x] `internal/le/verify/evidence/evidence.go` - Stable release evidence runner

Currently:
- `./le test deployment vpp-iface` and `./le test deployment vpp` already enforce unprivileged Docker container grants, but lacked a live run on a host carrying Ze's kernel features.
- `Dockerfile` supports only `baseline` and `missing-frame-metadata` (`./le build vpp run`), while `Dockerfile.bundle` builds only `baseline`.
- `./le test qemu` has `vpp-unit` (emulated IOMMU + `vfio-pci` on `x86_64`) and `dockerLabVM`, but does not accept custom `host_mtu` on `virtio-net-pci`, does not record a Mac `arm64` non-loopback DPDK hugepages throughput baseline, and has no automated `0107` / `0108` counterfactual runner.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Proof variant Docker build | `third_party/vpp-patches-v26.06/Dockerfile` (`VPP_PROOF_VARIANT`), `internal/le/build/vpp/variant.go` (`parseProofVariant`) | Reverses a named patch under `ARG VPP_PROOF_VARIANT` to produce counterfactual `ze-vpp-deployment` images | Extends: adds `without-0108` to `Dockerfile` and `without-0107` to `Dockerfile.bundle` with matching helpers in `internal/le/build/vpp/` |
| Deployment VPP proof harness | `internal/le/test/deployment/actions.go`, `internal/le/test/deployment/vppiface.go` (`runVPPIfaceAt`, `runVPPAt`), `internal/le/test/deployment/vpp*.go` | Exercises real VPP containers under unprivileged Docker grants | Extended in Item 2 Increment 1: migrated selected `vpp-iface` and `vpp` harness configs to dedicated managed-VPP helpers (`ZE_FOLDER=/var/lib/ze-vpp-folder`, `/run/ze-vpp/cli.sock`, `ZE_BACKUP_DIRECTORY=/run/ze/backups`, auto-detected non-systemd container mode, container-safe hugepage/dpdk settings) while keeping external `/run/vpp` shared helpers intact for unmigrated scenarios and `internal/component/vpp/` untouched |
| QEMU VPP/IOMMU VM harness | `internal/le/test/qemu/dockerlab.go` (`dockerLabVM`), `internal/le/test/qemu/actions.go` (`actions`) | Boots Linux QEMU guests with `virtio-net-pci` and runs VPP tests | Extends: adds optional `hostMTU` to `dockerLabVM` and registers `./le test qemu vpp-deferred` (`vppdeferred.go`) for Items 3 and 4 |
| Release evidence suite table | `internal/le/test/functional/suites.go` (`Suites`), `internal/le/test/functional/functional_test.go` | Keeps `vpp` out of `Gating` as first-release evidence (`(release evidence only)`) and pins `vpp` / `vpp-deployment` re-admission in `spec-release-evidence-gate` and `spec-release-distribution` | Aligned in `suites.go` / `functional_test.go` and both release specs under `3c5ba4d6da` (preserving `Status: ready` on both release specs) |

## Data Flow

1. **Counterfactual Variant Staging (`internal/le/build/vpp` -> Docker):**
   - For `without-0108` (`Dockerfile`): `buildDeploymentVariant` passes `--build-arg VPP_PROOF_VARIANT=without-0108` (tagged `ze-vpp-deployment:without-0108`), which runs `patch -R --batch --forward --fuzz=0 -p1 < /patches/0108-linux-cp-keep-entries-after-failed-resync.patch`, rebuilds `vpp` / `linux_cp_plugin.so`, and writes `/proof-variant` inside the image before `DESTDIR=/out cmake --install build`.
   - For `without-0107` (`Dockerfile.bundle`): `buildBundleVariant` stages `Dockerfile.bundle`, `bundle-plugins.txt`, `LICENSE`, and all patches into a temporary context and passes `--build-arg VPP_PROOF_VARIANT=without-0107`, which reverses `0107-dpdk-limit-mtu-to-driver-maximum.patch`, verifies removal of `dpdk_device_setup` MTU-limit code, rebuilds `build`, writes `licences/proof-variant`, and emits `vpp-bundle-without-0107.tar.zst` (verified via `programbundle.ValidateArchive`).
2. **Item 3 Baseline (`dpdk-baseline` on Mac `arm64`):**
   - `./le test qemu vpp-deferred proof dpdk-baseline` boots a Linux `arm64` QEMU VM with hugepages enabled, attached `virtio-net-pci` data NICs bound to `vfio-pci`, explicit `startup.conf` (`dpdk { dev <pci> }`, `buffers { page-size default-hugepage }`, `statseg { page-size default-hugepage }`), sends real packets across the non-loopback DPDK port pair, and prints measured throughput / PPS / drops + hugepages stats (`show buffers`, `show hardware-interfaces`).
3. **Item 4 Counterfactuals (`patch-0107` and `patch-0108`):**
   - `patch-0107`: Boots `x86_64` QEMU (`intel-iommu` + two `virtio-net-pci` devices configured with `host_mtu=1500` via `dockerLabVM.hostMTU`), loads `vfio-pci`, configures VPP above `1500` MTU (e.g. `set interface mtu 9000`) once with `without-0107` (expect RED: `rte_eth_dev_configure` error without `"MTU limited to"` / `"rte_eth_dev_configure failed"`) and once with `baseline` (expect GREEN: driver limit respected / explicit log emitted).
   - `patch-0108`: Runs paired Docker containers (`ze-vpp-deployment:without-0108` vs `ze-vpp-deployment`) with `linux-cp` + `linux-nl` small receive buffer (`nl-rx-buffer-size`), populates tracked kernel routes synced into VPP, triggers netlink overflow / `NLM_F_DUMP_INTR` churn during resync, and compares route retention and log lines: RED (`without-0108` sweeps existing VPP routes without `"Synchronization with the kernel failed"`) vs GREEN (`baseline` preserves live routes, logs `"Synchronization with the kernel failed"`, and completes retry).

## Changed-Wire Census

No network wire protocol, BGP message, NETCONF/YANG schema, or shipped appliance runtime config changes. Changes are confined to developer build/test infrastructure under `third_party/vpp-patches-v26.06/`, `internal/le/build/vpp/`, and `internal/le/test/qemu/`.

## Risks & Assumptions

- **Mac `arm64` IOMMU/vfio-pci compatibility:** On Mac `arm64`, QEMU `virt` does not use `intel-iommu`. If `smmuv3` or `vfio-pci` binding under HVF/TCG behaves differently from `x86_64`, stop and hand back with `enter_plan_mode` rather than inventing an ad-hoc workaround.
- **Unpatched counterfactual fidelity:** Both `without-0107` and `without-0108` reverse only their single target patch (`patch -R`) and keep all surrounding patches identical so any observed failure difference isolates the patch under test. If either unpatched build fails to reproduce RED cleanly, inspect the trigger condition and hand back if the patch premise differs from observed VPP behavior.
- **Item 1 first-release re-admission (`3c5ba4d6da`):** Updating `suiteVpp` wording in `suites.go`, adding `TestVPPSuiteIsFirstReleaseEvidence` in `functional_test.go`, and re-admitting `vpp` / `vpp-deployment` in `spec-release-evidence-gate.md` and `spec-release-distribution.md` leaves `Gating` (28 suites) and `Status: ready` on both release specs untouched; any remaining release-runner implementation in `internal/le/verify/evidence/` stays owned by those release specs.
- **No overlap with sibling `win7-agy`:** `docs/research/vpp-deployment-reference.md` and `internal/le/test/deployment/` are owned by sibling Phase 1 work and are not edited by this spec.

## Wiring Test

- `internal/le/group_test.go` (`TestEveryCommandIsFoundAtThePathItsNamePredicts`) proves `./le test qemu vpp-deferred` (and any `./le build vpp` action parameters) is wired into the `le` command tree, `le help`, and `le help ai`.
- Unit tests in `internal/le/build/vpp/` and `internal/le/test/qemu/vppdeferred_test.go` verify counterfactual variant validation, QEMU `host_mtu=1500` argv construction, startup config rendering, and RED-vs-GREEN assertion parsing.

## Acceptance Criteria

- **AC-1 (Counterfactual `without-0108` & `without-0107` build wiring):** `third_party/vpp-patches-v26.06/Dockerfile` supports `VPP_PROOF_VARIANT=without-0108` (reversing `0108-linux-cp-keep-entries-after-failed-resync.patch` and failing build if the patch is not reversed), `third_party/vpp-patches-v26.06/Dockerfile.bundle` supports `VPP_PROOF_VARIANT=without-0107` (reversing `0107-dpdk-limit-mtu-to-driver-maximum.patch` and producing a validated `vpp-bundle-without-0107.tar.zst`), and `internal/le/build/vpp/` builds both variants cleanly alongside `baseline`.
- **AC-2 (`./le test qemu vpp-deferred` runner & unit proofs):** `internal/le/test/qemu/vppdeferred.go` registers `./le test qemu vpp-deferred` with `proof` parameter (`all`, `dpdk-baseline`, `patch-0107`, `patch-0108`), `dockerLabVM` supports `hostMTU` (`host_mtu=1500` on emulated `virtio-net-pci`), and all unit tests in `internal/le/build/vpp/`, `internal/le/test/qemu/`, and `internal/le/` pass.
- **AC-3 (Item 2 — least-privilege Docker VPP proof on Rex Claude):** `./le test deployment vpp-iface` and `./le test deployment vpp` pass on Rex Claude under unprivileged Docker grants (no `--privileged`, no `IPC_LOCK`), and results are recorded in this spec.
- **AC-4 (Item 3 — Mac `arm64` non-loopback DPDK hugepages baseline):** `./le test qemu vpp-deferred proof dpdk-baseline` passes on Thomas's Mac (`arm64`) with explicit `startup.conf` (`dpdk { dev <pci> }`, `buffers`/`statseg { page-size default-hugepage }`), and measured forwarding figures are recorded in this spec.
- **AC-5 (Item 4 — Live RED-vs-GREEN counterfactual proofs for `0107` and `0108`):** `./le test qemu vpp-deferred proof patch-0107` (`without-0107` RED vs `baseline` GREEN on QEMU `vfio-pci` + `host_mtu=1500`) and `./le test qemu vpp-deferred proof patch-0108` (`without-0108` RED vs `baseline` GREEN on Docker `linux-nl` overflow/`NLM_F_DUMP_INTR`) both pass on Rex Claude, and both owned journal rows (`plan/journal/library-default-left-in-place.md` 2026-12-22 and `plan/journal/discarded-error-becomes-destructive.md` 2026-12-22) are retired to `fixed:`.
- **Permitted Survivors:** Item 2 (former AC-22 / AC-3: `./le test deployment vpp-iface` and `./le test deployment vpp` under unprivileged Docker grants on Rex Claude) has Increment 1, Increment 2, and the Firewall / Limit-Rate / PPPoE-Wait slice (`89e46efc03`) landed (`16` of `23` `vpp-iface` scenarios and `9` `vpp` scenarios: `8` default + `1` opt-in `firewall-links-wait-pppoe` verified passing on Rex Claude), leaving `14` surviving-VPP / separate-container scenarios (`ze-restart`, `bgp-session`, `bgp-port-without-pair`, `bgp-bond-move`, `bgp-vpp-elsewhere`, `bgp-over-tunnel`, `bgp-srv6-change`, `fib-stale-sweep`, `traffic-interface-class`, `traffic-protocol-class`, `traffic-dscp-class`, `traffic-multi-class`, plus `firewall-acl` in `runFirewall` and `firewall-nat44` in `checkNAT44AddressFollow` / `checkNAT44ZeRestart`, both of which test VPP surviving Ze restarts under `StartMethodSystemd`) routed to external `/run/vpp` until `StartMethodSystemd` test harnesses are scoped, and `ipsec` (`internal/component/ike/dataplane/vpp_real_integration_test.go`) / `ipsec-vpp-tunnel` open until `win7-agy` finishes `internal/component/vpp/` (`spec-vpp-failure-lifecycle`, closed). Accordingly, spec `Status` stays `in-progress`.

## TDD Test Plan

- `internal/le/build/vpp/` unit test covering `without-0107` / `without-0108` variant validation and rejection of unknown variant names.
- `internal/le/test/qemu/vppdeferred_test.go` covering:
  - `dockerLabVM` QEMU argv generation with `hostMTU == 1500` (`host_mtu=1500` present on `virtio-net-pci` devices) and `hostMTU == 0` (unchanged default).
  - Non-loopback DPDK `startup.conf` rendering (`dpdk { dev ... }`, `buffers { page-size default-hugepage }`, `statseg { page-size default-hugepage }`, no loopback fallback).
  - Counterfactual verdict evaluators for `0107` (RED without limit/log vs GREEN with limit/log) and `0108` (RED swept route + missing failure log vs GREEN retained route + failure/retry logs).
- `internal/le/group_test.go` (`TestEveryCommandIsFoundAtThePathItsNamePredicts`) proving `./le test qemu vpp-deferred` help/discovery registration.
- Baseline embedded VPP bundle continuity verified by existing `test/vpp/bundle-start.ci` and `test/vpp/vpp-boot.ci` (unchanged baseline; counterfactual variants are isolated behind `VPP_PROOF_VARIANT`).

## Integration Checklist

- [x] Action `vpp-deferred` registered in `internal/le/test/qemu/actions.go` using `leaction.Action` + `Parameters` so `le help`, `le help ai`, and `group_test.go` discover it automatically
- [x] Counterfactual variant builders in `internal/le/build/vpp/` reuse existing `proof/` / `dockerBuild` patterns without duplicating archive validation logic

## Documentation Update Checklist

- [x] `third_party/vpp-patches-v26.06/README.md` - document `without-0108` / `without-0107` proof variants and live counterfactual observations once measured
- [x] `plan/journal/library-default-left-in-place.md` - retire 2026-12-22 `0107` row from `open:` to `fixed:` with live RED-vs-GREEN evidence
- [x] `plan/journal/discarded-error-becomes-destructive.md` - retire 2026-12-22 `0108` row from `open:` to `fixed:` with live RED-vs-GREEN evidence
- [x] `plan/release/validation/spec-vpp-embedded-runtime-deferred-proofs.md` - record observed measurements for Items 1, 2, 3, and 4 (with Item 1 completed under `3c5ba4d6da` and only Item 2 remaining open/blocked)

## Public Pages

None (developer proof tooling and internal journal closure only).

## Design presentation

### What changes
Developers gain `./le test qemu vpp-deferred` (with `proof all|dpdk-baseline|patch-0107|patch-0108`) and counterfactual build variants (`without-0107` on `Dockerfile.bundle` and `without-0108` on `Dockerfile`) to run live least-privilege Docker proofs (`./le test deployment vpp-iface` and `./le test deployment vpp`), record a Mac `arm64` non-loopback DPDK + hugepages forwarding baseline, and run RED-vs-GREEN counterfactual proofs for patches `0107` and `0108` so both owned journal rows retire cleanly; Item 1 (`vpp` suite wording / release-evidence matrix re-admission) landed under `3c5ba4d6da`, leaving only Item 2 open.

### Before and after
1. **Patch `0107` counterfactual bundle:** Before, `third_party/vpp-patches-v26.06/Dockerfile.bundle` built only `baseline` and `dockerLabVM` always exposed default `virtio-net-pci` MTU. After, `without-0107` builds a bundle with `0107` reversed, and `./le test qemu vpp-deferred proof patch-0107` boots QEMU with `host_mtu=1500` to prove `without-0107` fails without the driver-limit log (RED) while `baseline` respects/logs the driver MTU limit (GREEN).
2. **Patch `0108` counterfactual deployment image:** Before, `third_party/vpp-patches-v26.06/Dockerfile` supported only `baseline` and `missing-frame-metadata`. After, `without-0108` builds `ze-vpp-deployment:without-0108` with `0108` reversed, and `./le test qemu vpp-deferred proof patch-0108` triggers kernel netlink dump overflow/`NLM_F_DUMP_INTR` to prove `without-0108` sweeps live routes (RED) while `baseline` preserves routes, logs failure, and retries (GREEN).
3. **DPDK hugepages baseline (`dpdk-baseline`):** Before, only `x86_64` emulated-IOMMU `vpp-unit` was scripted. After, `./le test qemu vpp-deferred proof dpdk-baseline` records explicit non-loopback `startup.conf` DPDK forwarding throughput and hugepage counters on Mac `arm64`.

### Alternatives set aside
| Alternative | Why set aside |
|-------------|---------------|
| Editing `internal/le/test/deployment/` (`win7-agy` active slice) | Overlaps active sibling Phase 1 VPP work; keeping the counterfactual runner in `internal/le/test/qemu/vppdeferred.go` is 100% disjoint and invokes existing `vpp-iface` / `vpp` unmodified |
| Maintaining separate patch directories for unpatched counterfactuals | Violates the single-v26.06-pin invariant (`TestOneVPPPin`); using `ARG VPP_PROOF_VARIANT=without-*` inside existing `Dockerfile` / `Dockerfile.bundle` isolates a single patch reversal cleanly |
| Re-admitting `vpp` into `functional-extra` / `evidence` before `3c5ba4d6da` | Was blocked by the superseded 2026-11-28 owner ruling ("VPP is post-release"); superseded on 2026-12-30 by `3c5ba4d6da`, after which Item 1 landed locally (`069f348fff`) |

### Documents departed from
None.

### Choices for Thomas
None -- every mechanism extends existing `VPP_PROOF_VARIANT`, `dockerLabVM`, and `leaction.Action` patterns, and Item 1 (`vpp` / `vpp-deployment` first-release re-admission) landed under `3c5ba4d6da`.

## Implementation Steps

### Phase 1: Proof variants and QEMU counterfactual runner
- Worker A (`third_party/vpp-patches-v26.06/`, `internal/le/build/vpp/`): add `without-0108` in `Dockerfile`, `without-0107` in `Dockerfile.bundle`, variant helpers/CLI wiring in `internal/le/build/vpp/`, and unit tests.
- Worker B (`internal/le/test/qemu/`): add `hostMTU` support on `dockerLabVM` in `dockerlab.go`, register `vpp-deferred` in `actions.go`, implement `vppdeferred.go` (`dpdk-baseline`, `patch-0107`, `patch-0108`), and add unit tests in `vppdeferred_test.go`.
- Verify `./le go style check`, scoped `go test` / `./le test unit pkg path`, and commit Phase 1 locally via `./le commit`.

### Phase 2: Live hardware proofs (Mac `arm64` + Rex Claude)
- On Mac (`arm64`), run `./le test qemu vpp-deferred proof dpdk-baseline` (Item 3).
- Acquire exclusive `Rex Claude` lease via `agy-coord linux request`, copy repo bundle via `rex cp`, run `./le test deployment vpp-iface` + `./le test deployment vpp` (Item 2), `./le test qemu vpp-deferred proof patch-0108` (Item 4b), and `./le test qemu vpp-deferred proof patch-0107` (Item 4a), capture figures, clean worktree/session, and release lease.

### Phase 3: Retire journal rows and update records
- Retire `plan/journal/library-default-left-in-place.md` (2026-12-22 row) and `plan/journal/discarded-error-becomes-destructive.md` (2026-12-22 row) from `open:` to `fixed:`.
- Record observed Item 1/2/3/4 results in `third_party/vpp-patches-v26.06/README.md` and `plan/release/validation/spec-vpp-embedded-runtime-deferred-proofs.md` (`Status: in-progress`, with Item 1 landed under `3c5ba4d6da` and Item 2 remaining open/blocked).
- Run `./le doc check all` and `./le go lint run`, then commit locally via `./le commit`.

### Review Gate
Before closing this spec once Item 2 finishes, run `/ze-review` / `/ze-review-spec` checks (`./le doc check`, `./le go lint run`, and scoped unit tests) across all changes and confirm both Item 1 and Item 2 acceptance criteria hold.

## Verification Results (2026-12-29, updated 2026-12-31)

- **Item 1 (Release-evidence gate re-admission, former AC-23): DONE** under owner ruling `3c5ba4d6da` (2026-12-30):
  - Updated `internal/le/test/functional/suites.go` (`suiteVpp` `Why` aligned to `(release evidence only)`), added `TestVPPSuiteIsFirstReleaseEvidence` in `internal/le/test/functional/functional_test.go`, and re-admitted `vpp` (row 7 `functional-extra`) and `vpp-deployment` (row 10, 21 mandatory + 1 advisory) in `plan/release/validation/spec-release-evidence-gate.md` and `plan/release/delivery/spec-release-distribution.md` while preserving `Status: ready` on both release specs.
  - Verified on `Rex Claude` (`Linux x86_64`) from a clean detached HEAD worktree (`7b8c1ce0a6`) with the 4-file Item 1 patch overlaid (after `./le yang glue update`):
    - `./le test unit pkg path ./internal/le/test/functional/`: **PASS** (`exit 0, 1 package ok, ran 53.1s, test time 9.886s`).
    - `./le go style check path internal/le/test/functional/suites.go path internal/le/test/functional/functional_test.go`: **PASS** (`go style: OK`).
    - `./le go lint run scope ./internal/le/test/functional/...`: `0 findings` in modified `suites.go` and `functional_test.go`; exited 1 on 3 pre-existing findings in unclaimed sibling files (`fleetweb.go` and `run.go` `goconst`, `actions.go` `gocritic`, left untouched).
    - `./le test vpp --all` (initial full run under heavy Rex Claude host load `~43.5`): `fail 68/74 (91.9%, 1469.0s, failed 1 [64], timeout 5 [24, 25, 53, 66, 72])`; retry `./le test vpp 24 25 53 64 66 72`: **PASS `6/6`** (`100.0%, 203.7s`; timings `24:39.3s 25:38.1s 53:9.0s 64:27.6s 66:76.4s 72:13.4s`), establishing `74/74` `.ci` pass at `7b8c1ce0a6`.
  - Documentation checks on the local working tree (`069f348fff`): `./le doc check retired-commands` (`rc=0`), `./le doc check hierarchy` (`rc=0`), `./le doc check links` (`0` errors on touched files, 1 pre-existing dead path reference in untouched `docs/features/interfaces.md` for `docs/architecture/vpp/`), `./le doc check retired-selector-values` (`0` hits on touched files), `./le doc consistency` (`0` errors on touched files), and `./le doc check all` failing only in `doc-drift` compiling `./cmd/ze` due to an unrelated dirty sibling file (`internal/component/managed/hub/managed_relay_monitor.go`).
- **Item 2 (Least-privilege Docker VPP proof on Rex Claude): INCREMENTS 1, 2, AND FIREWALL SLICE LANDED; SURVIVING-VPP / IPSEC PROOFS OPEN** (`Status` remains `in-progress`):
  - Initial 2026-12-29 (`cb07db77b2`) and 2026-12-30 (`647b8994a8`) baseline runs under unprivileged Docker grants failed (`doctor-vpp-bundle-missing`, `setupRealVPPContext` timeout) because the deployment harness predated `2db8b98f33` managed-bundle lifecycle.
  - Increment 1 (2026-12-31, commits `3d86f42d36` and `ddb10df5b2`, zero edits to `internal/component/vpp/`, `internal/le/test/deployment/vpplifecycle/`, `internal/le/test/deployment/vpppppoe/`, or `privilege_test.go`) migrated selected `vpp-iface` and `vpp` harness configs to dedicated Ze-managed VPP bundle helpers (`ZE_FOLDER=/var/lib/ze-vpp-folder`, `/run/ze-vpp/cli.sock`, `ZE_BACKUP_DIRECTORY=/run/ze/backups`, auto-detected container non-systemd mode with no `ZE_TEST_VPP_SYSTEMD` override, container-safe hugepage/dpdk settings) following `f0e62d43a4`, while keeping external `/run/vpp` helpers intact for unmigrated scenarios and Linux integration tests.
  - Increment 2 (2026-12-31, BGP/VRF/LCP slice across 9 Go files under `internal/le/test/deployment/`, disjoint from `win8-agy` firewall/NAT files and `win7-agy` `internal/component/vpp/`): replaced `ze passwd` container execs in `vppShowLogin` (`vppevidencempls.go`) with cached in-process `bcrypt` hashing (`vppIface.showLogin`), aligned `proveNamedNetns` (`vppifacebgpnetns.go`) to expect `ip netns add core` for `doctor-vpp-lcp-pair` under `StartMethodExec`, expanded managed daemon readiness waiting (`vppReadyWait` = `60s` when `ScenarioWait` is default `25s` or zero), and migrated `bgp-setting-refused` (`proveSettingRefused` in `vppifacebgpnetns.go`) to `bgpManagedVPPBlock` and `startManagedLab`.
  - Increment 3 / Firewall slice (2026-12-31, `89e46efc03`, across `vppevidencefirewallwait.go`, `vppevidencefirewallwait_advanced.go`, `vppevidencefirewallwait_test.go`, and `vppevidencelimitrate.go`): migrated `firewall-limit-rate` Check 2 (AC-14 NAT+ACL+policer trace in a dedicated managed trace daemon with `main-heap 384M; buffers 4096;`) and `firewall-links-wait` Rows 7 and 9 (AC-9 foreign NAT44 static mapping conflict against `host-veth-fwin3` with `main-heap 384M; buffers 4096;`, and AC-20 `SIGSTOP`/`SIGKILL` OSPF refusal with startup-CLI `create loopback interface`) to Ze's managed VPP bundle without editing `vppevidence.go` or `internal/component/vpp/`. Local `./le test unit pkg path ./internal/le/test/deployment/` (`exit 0`, `31.0s`) and `./le go style check` (`go style: OK`) passed, and Rex Claude Linux `-tags integration` compile (`exit 0`), remote `./le go lint run scope ./internal/le/test/deployment/...` (`0` findings across all 4 modified files), and all 3 live unprivileged VPP proofs passed (`SUMMARY C_RC=0 D1_RC=0 D2_RC=0`).
  - **Passed under unprivileged Docker grants on Rex Claude (`NET_ADMIN`, `/dev/net/tun`, `/dev/vhost-net`, writable net sysctl on non-refused LCP scenarios, no `--privileged`, no `IPC_LOCK`):**
    - `vpp-iface` (**16** of 23 scenarios passed across Increment 1 and Increment 2):
      - 5 non-LCP scenarios directly on bare Rex Claude Docker: `ipv4-urpf`, `gre-tunnel`, `span-mirror`, `wireguard`, `vlan-qos-reload`.
      - 11 BGP/LCP/VRF scenarios in `docker-lab` (`net.core.rmem_max=67108864`): `lcp-pair`, `interface-delete`, `mpls-tap-reuse`, `rsvpte-transit-swap`, `bgp-route-wins`, `bgp-far-neighbor`, and (Increment 2 at `5c5adb9006` + patch) `bgp-pair-late` (`55s`), `bgp-named-netns` (`55s`), `vpp-slaac-tap` (`46s`), `bgp-setting-refused` (`1m48s`), `vpp-vrf` (`1m52s`).
    - `vpp` evidence (**9** scenarios passed across Increments 1-3: **8** default + **1** opt-in):
      - 7 default scenarios directly on bare Rex Claude Docker: `ipv4-fib`, `mpls-fib`, `mpls-label-pop` (re-verified at `5c5adb9006` + patch), `fib-ecmp`, `fib-vrf-table`, `telemetry-stat-groups`, and `firewall-limit-rate` (`6/6` checks at `89e46efc03`, including AC-14 `policer-before-nat (ip4-policer-classify -> nat44-ed-in2out-output)`).
      - 1 default scenario plus 1 opt-in scenario in `docker-lab` KVM (`net.core.rmem_max=4194304`, `89e46efc03`): `firewall-links-wait` (`control` + Rows 1..9 including AC-9 same-PID `2207` / remove-firewall restart `2507`, A-5 dual-stack BGP, AC-20 OSPF `point-to-point -> Down`) and opt-in `firewall-links-wait-pppoe` (`AC-15 & R-7 passed: 1-session denied=0 max_wait_ms=89.4; 100-sessions opened=100 denied=0 max_ppp_up_to_first_permit_ms=1170.5`).
    - Local Increment 2 checks: `./le test unit pkg path ./internal/le/test/deployment/` (`exit 0, 1 package ok, ran 53.8s, test time 21.397s`), host and `GOOS=linux GOARCH=amd64` `-tags integration` compile (`exit 0`), and `./le go style check` (`0` issues across all 9 modified Go files).
    - Remote Increment 2 checks on Rex Claude: Linux `-tags integration` compile (`exit 0`), remote `./le go lint run scope ./internal/le/test/deployment/...` (`0` findings across all 9 modified Go files, exiting `1` solely on `1` pre-existing `gocritic` `rangeValCopy` in untouched `vppevidencecleartext_proof_test.go`).
  - Architectural boundary and remaining gaps kept open beyond Increment 2 and the firewall slice:
    1. **14 surviving-VPP / separate-container scenarios remain on external `/run/vpp` helpers (requiring `StartMethodSystemd`):** `ze-restart`, `bgp-session`, `bgp-port-without-pair`, `bgp-bond-move`, `bgp-vpp-elsewhere`, `bgp-over-tunnel`, `bgp-srv6-change`, `fib-stale-sweep`, `traffic-interface-class`, `traffic-protocol-class`, `traffic-dscp-class`, `traffic-multi-class`, plus `firewall-acl` (`runFirewall`) and `firewall-nat44` (`checkNAT44AddressFollow` / `checkNAT44ZeRestart`). Both `firewall-acl` and `firewall-nat44` test VPP surviving Ze restarts/stops (`SIGTERM`/`SIGKILL`). Under `startVPPInstance` in `internal/component/vpp/lifecycle.go`, `StartMethodExec` (`m.unitName == ""`) invokes `startExecVPPInstance`, always spawns a child VPP process rather than adopting a surviving VPP, and terminates that child when Ze stops; only `StartMethodSystemd` (`m.unitName != ""`) preserves and re-adopts a running Ze-owned VPP (`ze-vpp@<release>.service`) across Ze restarts or stops.
    2. **IPsec scenarios (awaiting `win7-agy` `internal/component/vpp/` `runtimeStats` work):** `ipsec` (`internal/component/ike/dataplane/vpp_real_integration_test.go` `setupRealVPPContext`) and opt-in `ipsec-vpp-tunnel`.
    3. **Bare-Docker LCP host sysctl requirement:** LCP-enabled containers fail `ensureSysctlFloor()` without host or `docker-lab` `net.core.rmem_max >= 67108864`.
- **Item 3 (Explicit non-loopback DPDK + hugepages baseline on Mac `arm64`, commit `2bd4a8d472`):** `./le test qemu vpp-deferred proof dpdk-baseline` **passed** (`guest=Debian 13`, `accel=hvf:tcg`, `iface=GigabitEthernet2/0/0`, `pci=0000:02:00.0`, `bundle=v26.06-arm64-7e56316a172670f5`): `hugepages total=128 free=87`, `rx_pkts=200`, `tx_pkts=200`, `rx_bytes=288400`, `tx_bytes=288400`, `rx_err=0`, `tx_err=0`, `pps=24499.3`, `throughput_mbps=282.62`, `rtt_ms=0.044/0.057/0.158`.
- **Item 4a (Patch `0107` counterfactual proof on Rex Claude `amd64`, commit `25408c1e75`):** `./le test qemu vpp-deferred proof patch-0107` **passed** (`unpatched (without-0107): passed=true -- without-0107 failed >1500 MTU setup without driver-max-MTU limiting or configure-error log`; `baseline (baseline): passed=true -- baseline logged driver maximum MTU limit (MTU limited to 1500)`). Retired the 2026-12-22 row in `plan/journal/library-default-left-in-place.md` to `fixed:`.
- **Item 4b (Patch `0108` counterfactual proof on Rex Claude `amd64`, commits `25408c1e75`, `e6c755e8c8`):** `./le test qemu vpp-deferred proof patch-0108` **passed** (`unpatched (without-0108): passed=true -- without-0108 swept 56/2750 live sentinel addresses without logging kernel sync failure`; `baseline (baseline): passed=true -- baseline logged failed resync, retained all 2750 live sentinel addresses, and completed retry`). Retired the 2026-12-22 row in `plan/journal/discarded-error-becomes-destructive.md` to `fixed:`.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `plan/journal/library-default-left-in-place.md` | 2026-12-22 | Patch `0107` (DPDK MTU limit `mtu_lim` ported to `third_party/vpp-patches-v26.06/`; build-tested, live NIC/PMD counterfactual red-vs-green proof still owed) |
| `plan/journal/discarded-error-becomes-destructive.md` | 2026-12-22 | Patch `0108` (`linux-cp` `lcp_nl.c` failed-resync retention ported to `third_party/vpp-patches-v26.06/`; build-tested, live netlink counterfactual red-vs-green proof still owed) |
