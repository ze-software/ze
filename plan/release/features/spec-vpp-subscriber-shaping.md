# Spec: vpp-subscriber-shaping

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | plugin |
| Priority | P2 |
| Subsystem | forwarding |
| Release reason | VPP is a data plane of the first release beside the Linux kernel (Thomas, 2026-12-31), and subscriber sessions on it need their rate limits |
| RFC gaps | - |
| Depends | spec-pppoe-vpp-dataplane |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

This document holds the full design for `vpp-subscriber-shaping`, settling the
four owner choices (`C-1(a)`..`C-4(a)` approved 2026-12-31) and incorporating
Step 1 VPP/kernel lab validation (`A-1`..`A-4` and `A-6`).

**Clean room.** Whoever implements or reviews this spec MUST NOT open or inspect
the source or git history of osvbng, VyOS, or accel-ppp-ng. Work rests solely
on this spec, Ze's source, and FD.io VPP v26.06 (`c3200b88dc`) source and
documents.

## Task

On VPP, Ze limits a subscriber's download by dropping every packet above the
rate (`policer-output`). That hurts TCP: throughput oscillates, and the customer
rarely gets the rate they pay for. On the Linux kernel plane Ze queues the
packets briefly in `tbf` instead.

The goal: with the VPP backend, a subscriber's download for `mode tbf` is
**queued and sent at the subscriber's rate** by a custom VPP output-feature
shaper plugin (`ze_shaper_plugin.so`). Upload stays policed (`policer_plugin.so`),
and `mode policer` keeps both directions policed. Both planes share one named
policy (`policy shaper <name> { mode tbf; download-rate ...; upload-rate ...; }`,
referenced from `pppoe` and `l2tp` per `plan/records/ruling-policy-shaper-subscriber-rates.md`)
and one unified short burst calculation (`C-2(a)`).

Out of scope: `htb` on VPP (stays refused at commit and CoA), classes and
priorities, port-level or group shaping, and active queue management algorithms
(RFC 8289, RFC 8290). The VPP rate model leaves room for them.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform registration, plugin boundaries, and compile-tag gates (`ze_vpp`, `ze_l2tp`)
  -> Constraint: All VPP code compiles cleanly under `!ze_vpp`; plugin boundaries cross only via typed commands/events, never borrowed pointers.
- [ ] `docs/architecture/l2tp/bng-5-pppoe.md` - PPPoE VPP session lifecycle, Form 1/Form 2 recovery, and `C-1` subscriber rate policy decision
  -> Decision: `bng-5-pppoe.md` C-1 explicitly anticipates `spec-vpp-subscriber-shaping` enabling `mode tbf` on VPP while keeping `htb` refused; Form 1 retains/reconciles exact owned VPP objects by pidfd lease + ownership token, and Form 2 retires objects upon process exit.
- [ ] `docs/architecture/l2tp/subscriber-session-model.md` - Shared `subscriber.Rates`, `LocalRatePolicy`, `RateTransaction`, and `show subscriber detail` enrichment
  -> Constraint: Download + upload changes prepare, apply, commit, and roll back atomically inside the session-owned local controller (`request pppoe rate`).
- [ ] `docs/architecture/vpp-host-tuning.md` - VPP buffer sizing and runtime host resource checks (2026-11-23 owner ruling)
  -> Constraint: Host memory/buffer estimates warn and still start VPP (with calculated needed buffers and silence/override path) rather than refusing boot; YANG leaves enforce syntactic/numeric ranges at commit.
- [ ] `docs/research/vpp-deployment-reference.md` - VPP startup.conf emission, `RegisterStartupFeature`, and bundle runtime
  -> Constraint: Load `ze_shaper_plugin.so` only when PPPoE VPP access is configured, via `RegisterStartupFeature`, with binary API message validation at startup.
- [ ] `ai/META-DECISIONS-SITUATIONAL.md` ("Third-party dependencies and licensing") - Patch licensing rules
  -> Decision: New VPP C plugin code under `third_party/vpp-patches-v26.06` uses VPP's Apache-2.0 licence (`C-4(a)`), while Ze's Go packages keep Ze's licence.

## Current Behavior

**Source files read:**
- [ ] `internal/core/shaper/shaper.go` - Parses and stores named `policy shaper <name>` entries (`ModeTBF`, `ModeHTB`, `ModePolicer`; default `tbf`, optional `upload-rate` defaulting to `download-rate`).
- [ ] `internal/component/l2tp/subscriber/rate_policy.go` - Defines sealed `Rates` (`Download()`, `Upload()`), `RateTransaction`, `RateController`, `LocalRatePolicy`, `RemoteRatePolicy`, and `ValidateRatePolicy`; `Rates` does not yet carry `coreshaper.Mode`.
- [ ] `internal/component/l2tp/pppoe/backend_gate.go`, `subsystem.go`, `rate_transaction.go` and `internal/component/l2tp/plugins/authradius/coa.go` - Enforce `policer`-only gating for VPP PPPoE (`validatePPPoEPolicyMode`, `resolveLocalSessionRates`, `prepareRateLocked`, `validateCoAShaperMode`), refusing `tbf` and `htb` with commit errors or CoA-NAK Error-Cause `407`.
- [ ] `internal/component/l2tp/pppoe/dataplane/vpp/rate_policy.go`, `rate_owner.go`, `rate_transaction.go`, `policer_api.go`, `rate_features.go`, `session.go`, `factory.go`, `reconcile.go` - Own two directional VPP policers (`rx` upload, `tx` download) using `traffic.PolicerBurstBytes` (100 ms burst window, 2048 B floor), with generation-bound cleanup, Form 1 reconciliation, and `Close()` quarantine before session delete.
- [ ] `internal/component/l2tp/plugins/pppoe-vpp/startup.go` - Registers `pppoe_plugin.so` and `policer_plugin.so` via `vppcomp.RegisterStartupFeature` and their doctor codes.
- [ ] `internal/component/traffic/model.go` and `internal/plugins/traffic/netlink/translate_linux.go` - `PolicerBurstBytes` uses a 100 ms window (2048 B floor); `QdiscTBF` in `translate_linux.go` hardcodes a 125 ms burst (`max(rate/8, 2048)`) and 1 s limit (`max(rate, 2048)`).
- [ ] `internal/component/vpp/config.go`, `startupconf.go`, `yang/ze-vpp-conf.yang` - Manages `vpp memory buffers` (default `128000`, refusing `0`), CPU workers, and `startup.conf` plugin loading.
- [ ] `internal/le/build/vpp/api.go`, `third_party/vpp-patches-v26.06/bundle-plugins.txt`, `README.md` - Build VPP v26.06 Docker/bundle artifacts and generate GoVPP `binapi` packages from patched `.api.json` definitions.

**Behavior to preserve:**
- `mode policer` on VPP PPPoE keeps two-direction `policerRates` (both upload and download policed).
- `mode htb` stays refused on VPP PPPoE at commit (`validatePPPoEPolicyMode`), session install, local rate transaction, and RADIUS CoA (`407`).
- Linux kernel L2TP/PPPoE `tbf`, `htb`, and `policer` co-exist on the same router as VPP PPPoE (`AC-26` from `ruling-policy-shaper-subscriber-rates.md`), and `htb`/`policer` behavior on kernel other than the shared short `tbf` burst (`C-2(a)`) is unchanged.
- Upload stays policed via `policer_plugin.so` on VPP (`ip4-unicast`, `ip6-unicast`, `ip4-multicast`, `ip6-multicast`, `device-input`).
- Worker barrier + generation-counter + Form 1/Form 2 ownership-token session lifecycle (`policer_api.go`, `reconcile.go`, `ze/0103`).

**Behavior to change:**
- Enable `mode tbf` on VPP PPPoE (and make `tbf` the fallback mode when unconfigured direct RADIUS attributes omit an explicit policy) using `ze_shaper_plugin.so` for download queueing alongside `policer_plugin.so` for upload policing.
- Align both kernel `tbf` (`translate_linux.go`) and VPP `tbf` on a single shared short burst calculation (`traffic.ShaperBurstBytes(rateBps)`, `10 ms` window with `2048`-byte floor) per `C-2(a)`.
- Add `vpp shaper` YANG knobs (`queue-time` default `50 ms`, `buffer-share` default `25%`) per `C-1(a)` and `C-3(a)`, commit/startup buffer adequacy warning per `vpp-host-tuning.md`, `show subscriber | extensive` shaper stats enrichment, and aggregate-only Prometheus metrics.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Named subscriber shaper policies | `internal/core/shaper/shaper.go` (`Policy`, `ModeTBF`, `ModeHTB`, `ModePolicer`, `Lookup`) | Stores parsed `policy shaper <name>` policies and resolves transport/per-interface/RADIUS references | Applies unchanged as the shared config source; VPP gate accepts `ModeTBF` beside `ModePolicer` |
| Sealed subscriber rate ownership & transaction | `internal/component/l2tp/subscriber/rate_policy.go` (`Rates`, `LocalRatePolicy`, `RateTransaction`), `internal/component/l2tp/pppoe/rate_transaction.go`, `internal/component/l2tp/plugins/authradius/coa.go` | Carries download/upload rates through `request pppoe rate` into session-local atomic `Prepare` / `Apply` / `Commit` / `Rollback` | Extends `Rates` to carry `coreshaper.Mode` so VPP selects download shaper + upload policer for `tbf` and two policers for `policer` |
| VPP PPPoE rate owner & ownership tokens | `internal/component/l2tp/pppoe/dataplane/vpp/rate_owner.go` (`policerRates`), `rate_transaction.go`, `policer_api.go`, `third_party/vpp-patches-v26.06/ze/0103-pppoe-owned-reconciliation.patch` | Owns indexed VPP policer objects with name/token verification, Form 1 reconciliation, and Form 2 exit retirement | Extends with a VPP shaper owner beside `policerRates` (both coordinated under one `RateTransaction`) and extends `ze` ownership tokens to `ze_shaper_plugin.so` |
| Single burst sizing helper | `internal/component/traffic/model.go` (`PolicerBurstBytes`) | Single source of truth for kernel and VPP policer burst sizes (`100 ms`, `2048 B` floor) | Extends with sibling `ShaperBurstBytes` (`10 ms`, `2048 B` floor) used by both `internal/plugins/traffic/netlink` (`QdiscTBF`) and VPP `tbf` under `C-2(a)` |
| Dynamic VPP startup feature registration | `internal/component/vpp/startup_feature.go` (`RegisterStartupFeature`), `internal/component/l2tp/plugins/pppoe-vpp/startup.go` (`registerPolicerStartup`) | Loads `pppoe_plugin.so` and `policer_plugin.so` in `startup.conf` when PPPoE VPP is configured and verifies API messages with `ze doctor` | Extends with `RegisterStartupFeature("pppoe-shaper", ...)` loading `ze_shaper_plugin.so` and registering `doctor-vpp-pppoe-shaper-plugin` |
| VPP host resource check & warning | `docs/architecture/vpp-host-tuning.md`, `internal/component/vpp/doctor_linux.go` | Evaluates host resources against VPP `buffers` and warns (never refuses VPP start), honoring host override/silence rules | Extends with `doctor-vpp-shaper-buffers` warning when configured `buffers` falls below `output_rate * queue_time / 1500 / buffer_share` |
| Subscriber show enricher & metrics | `internal/component/l2tp/subscriber/cmd/subscriber.go` (`enrichSubscriberDetail`), `internal/component/l2tp/subscriber/metrics.go` | Enriches `show subscriber detail` (`cos`, `radius`) and exports aggregate subscriber Prometheus counters | Extends with a `"shaper"` detail enricher for per-session VPP shaper stats and aggregate shaper Prometheus counters (no customer labels) |
| VPP patch & binapi generation pipeline | `third_party/vpp-patches-v26.06/`, `internal/le/build/vpp/api.go`, `bundle_plugins_test.go` | Applies Apache-2.0 patches to VPP v26.06, builds `bundle-plugins.txt`, and generates GoVPP `binapi/` bindings | Extends to compile `ze_shaper_plugin.so`, list it in `bundle-plugins.txt`, and generate its Go `binapi` package |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | covering door (`pkg cmd internal`) | "Always-on code MUST NOT import a gated package." | agrees | `ze_vpp` shaper code stays inside `pppoe/dataplane/vpp`, `plugins/pppoe-vpp`, and `component/vpp`, preserving `!ze_vpp` builds |
| `ai/doors/system.md` | A plugin can run in another process | covering door (`pkg cmd internal`) | "What crosses a boundary is a self-contained value." | agrees | `authradius` sends typed rate/mode fields across `request pppoe rate`, and `show subscriber detail` enriches read-only snapshots |
| `ai/doors/system.md` | One schema, one command registry, every interface | covering door (`pkg cmd internal`) | "Every message a user sees names the problem, why, and the exact fix" | agrees | `ModeHTB` refusals and `doctor-vpp-shaper-*` findings report problem, cause, and exact `set` / `ze` fix |
| `ai/META-DECISIONS-SITUATIONAL.md` | Third-party dependencies and licensing | `third_party/vpp-patches-v26.06` | "A patch to Apache-2.0 code is Apache-2.0, so upstream can take it." | agrees | Under `C-4(a)`, new VPP shaper C plugin code carries Apache-2.0 while Ze Go controllers keep Ze's licence |
| `docs/architecture/le-tooling.md` | Design decisions | docs/architecture/le-tooling.md (2026-12-21) | "for each release. Project pages showcase the latest features." | agrees | Keeps le/ze binary separation and generated binapi/bundle tooling under internal/le/build/vpp unchanged |
| `docs/architecture/le-tooling.md` | Design decisions | docs/architecture/le-tooling.md (2026-12-21) | "Use the feature catalogue for discovery, a primary operator guide fo" | agrees | Keeps le/ze binary separation and generated binapi/bundle tooling under internal/le/build/vpp unchanged |
| `docs/architecture/le-tooling.md` | Design decisions | docs/architecture/le-tooling.md (2026-12-21) | "Validate rendered examples using the checkout's daemon and the CLI p" | agrees | Keeps le/ze binary separation and generated binapi/bundle tooling under internal/le/build/vpp unchanged |
| `docs/architecture/le-tooling.md` | Design decisions | docs/architecture/le-tooling.md (2026-12-14) | "For Codex CLI, use the in-process adapter and verified reads. Keep o" | agrees | Keeps le/ze binary separation and generated binapi/bundle tooling under internal/le/build/vpp unchanged |
| `docs/architecture/le-tooling.md` | Design decisions | docs/architecture/le-tooling.md (2026-12-26) | "built from the same commit and reads the list it prints. A test that" | agrees | Keeps le/ze binary separation and generated binapi/bundle tooling under internal/le/build/vpp unchanged |
| `docs/architecture/le-tooling.md` | Design decisions | docs/architecture/le-tooling.md (2026-12-26) | "keeps only the shared toolbox: the code that reads commands and prin" | agrees | Keeps le/ze binary separation and generated binapi/bundle tooling under internal/le/build/vpp unchanged |
| `docs/architecture/le-tooling.md` | Design decisions | docs/architecture/le-tooling.md (2026-12-31) | "When a child spec closes, a page corrected in a commit of its own um" | agrees | Keeps le/ze binary separation and generated binapi/bundle tooling under internal/le/build/vpp unchanged |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | docs/architecture/vpp-host-tuning.md (2026-11-23) | "When Ze does not believe the host has enough resources for VPP to re" | agrees | AC-13 warns with calculated buffers needed and honors host-tuning silence/override rules without blocking VPP start |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-23) | "Ze refuses to run VPP unmanaged. When VPP is external, the operator" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-23) | "Ze knows how to manage and restart an external VPP: through a system" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-23) | "After a failure, when the VPP process is alive, forwarding continued" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-23) | "When VPP could have crashed or stopped forwarding, Ze reflects it in" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-23) | "One timer: the alive test and the loss declaration use the same time" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-23) | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-23) | "has exactly two forms. (1) Inside the single timer Ze reconnects to" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-23) | "Blackholing during the restart is accepted. Routes are withdrawn (VP" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-23) | "systemd configuration: Ze cannot be sure that an OS update will not" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-23) | "Two limits. The alive test and the loss declaration use the same tim" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-23) | "). Inside the reconnect-and-verify limit, the same pidfd-proven proc" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-23) | "A recovery deadline and a crash-loop limit (N restarts inside a wind" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-23) | "After a withdrawal Ze keeps retrying recovery with a growing backoff" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-23) | "The VPP loss itself triggers no withdrawal: no VPP-backed interface" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-12-24) | "We should report but not refuse if the customers have changed the so" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-12-24) | "Ze's own VPP build is always shipped with Ze: on the appliance the i" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-28) | "Ze starts only its own VPP, the one installed with Ze. When Ze finds" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-28) | "Every Ze patch is ported to VPP version 26, and that one version is" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-28) | "Every appliance image carries Ze's VPP, test images included, by one path and with no setting that leaves it out. In Thomas's words (voice-transcribed), asked whether every image carries VPP, test images included, (a) yes, one path and no setting, or (b) a field in the appliance config leaves it out:" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-28) | "changes, (A) nFPM stays, the package follows Debian Policy for file" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-11-28) | "VPP is post-release. The first release ships the Linux kernel data p" | agrees | Superseded by Thomas's ruling that VPP is supported in the first release (ai/META-DECISIONS.md); this spec targets release 1 under plan/release/features/ |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-12-24) | "Ze starts VPP only in a way that it controls: it spawns the process" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-12-24) | "Who starts VPP and which VPP runs are two questions. Ze controls how" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-12-24) | "program carries Ze's VPP and the hashes of its files, so one file is" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-12-24) | "Without Ze's own VPP, Ze refuses to run the VPP backend. In Thomas's" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-12-24) | "program, with VPP inside it, and the install steps of the package se" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-12-24) | "Ze does not work with a VPP that is not its own: it reports it and d" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-12-24) | "The time between two tries to start VPP doubles, up to a maximum tha" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-12-24) | "After a withdrawal for repeated crashes, the VPP-backed interfaces c" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-12-28) | "reports the method in use. Thomas selected this among three options" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-12-28) | "When a new Ze finds the VPP that an older Ze release started, and it" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/research/vpp-deployment-reference.md` | Design decisions | docs/research/vpp-deployment-reference.md (2026-12-31) | "if there is developement tools to be installed they should be instal" | agrees | Loads ze_shaper_plugin.so via RegisterStartupFeature inside Ze v26.06 Apache-2.0 VPP bundle using managed lifecycle |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | docs/architecture/l2tp/bng-5-pppoe.md (2026-11-23) | "D-1, a VPP API loss with the process alive, is resolved by the VPP l" | agrees | Follows BNG PPPoE Form 1/Form 2 lifecycle, ownership tokens, and C-1 enabling mode tbf on VPP while keeping htb refused |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | docs/architecture/l2tp/bng-5-pppoe.md (2026-11-23) | "When Ze adopts the VPP, retained owners are read back by exact ident" | agrees | Follows BNG PPPoE Form 1/Form 2 lifecycle, ownership tokens, and C-1 enabling mode tbf on VPP while keeping htb refused |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | docs/architecture/l2tp/bng-5-pppoe.md (2026-11-23) | "Adoption happens only inside the single VPP loss timer: a reconnect" | agrees | Follows BNG PPPoE Form 1/Form 2 lifecycle, ownership tokens, and C-1 enabling mode tbf on VPP while keeping htb refused |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | docs/architecture/l2tp/bng-5-pppoe.md (2026-11-23) | "D-1 (a VPP API loss with the process alive) resolves on the VPP life" | agrees | Follows BNG PPPoE Form 1/Form 2 lifecycle, ownership tokens, and C-1 enabling mode tbf on VPP while keeping htb refused |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | docs/architecture/l2tp/bng-5-pppoe.md (2026-12-30) | "E-1 (unknown-outcome PPPoE session creation during a Form 1 reconnec" | agrees | Follows BNG PPPoE Form 1/Form 2 lifecycle, ownership tokens, and C-1 enabling mode tbf on VPP while keeping htb refused |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | docs/architecture/l2tp/bng-5-pppoe.md (2026-12-30) | "C-1 (configured subscriber rate for PPPoE on VPP and kernel): PPPoE" | agrees | Follows BNG PPPoE Form 1/Form 2 lifecycle, ownership tokens, and C-1 enabling mode tbf on VPP while keeping htb refused |
| `docs/architecture/fleet-config.md` | Design decisions | docs/architecture/fleet-config.md (2026-11-23) | "A reload that changes the certificate a serving hub's managed listen" | agrees | Leaves fleet managed-listener and config-rollout design untouched |
| `docs/architecture/fleet-config.md` | Design decisions | docs/architecture/fleet-config.md (2026-11-25) | "Thomas chose “Allow first provisioning and later edits from the devi" | agrees | Leaves fleet managed-listener and config-rollout design untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | docs/architecture/hub-architecture.md (2026-12-13) | "Start interfaces first, then configured SSH independently of BGP, th" | agrees | Preserves hub boot apply order, startup readiness, and earlier-accepted configuration rescue rules untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | docs/architecture/hub-architecture.md (2026-12-13) | "Start eligible routing protocols in ascending order of configured" | agrees | Preserves hub boot apply order, startup readiness, and earlier-accepted configuration rescue rules untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | docs/architecture/hub-architecture.md (2026-12-13) | "Start configured SSH without waiting for VPP firewall programming. E" | agrees | Preserves hub boot apply order, startup readiness, and earlier-accepted configuration rescue rules untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | docs/architecture/hub-architecture.md (2026-12-13) | "Stagger eligible routing protocol starts by one second, starting the" | agrees | Preserves hub boot apply order, startup readiness, and earlier-accepted configuration rescue rules untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | docs/architecture/hub-architecture.md (2026-12-14) | "The three ordering decisions of 2026-12-13 govern configuration appl" | agrees | Preserves hub boot apply order, startup readiness, and earlier-accepted configuration rescue rules untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | docs/architecture/hub-architecture.md (2026-12-14) | "Order BGP in the routing configuration apply sequence by" | agrees | Preserves hub boot apply order, startup readiness, and earlier-accepted configuration rescue rules untouched |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-08-21) | "The pipe wins: a command path names the subject and stops; scope, pr" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-11-30) | "A pipe operation works on the answer of the command before it. It ma" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-01) | "When BGP graceful restart is enabled, reserve storage for its restar" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-06) | "output, a record holding scalar keys beside a nested list renders it" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-08) | "'s declared pipes away from sibling" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-06) | "), MTU, MAC address, and interface/IP migration are declarative thro" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-08) | "stay: they change the machine's state directly, in place of the Unix" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-07) | "Each operational subject owns one rich, logically nested data tree." | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-07) | "are standard pipe commands across subjects. Server-side indexed narr" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-07) | ") fits the terminal horizontally. Ze uses horizontal columns when th" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-08) | "or anywhere in Ze. Every operational answer uses lists of rows carry" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-11-24) | "peer-row commands: Carry both fields with distinct meanings on all f" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-17) | ") nested attribute lookup. Amended 2026-12-17 by spec-show-rib-5-bgp" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-09) | "key types). The plugin declares it where it registers its pipe filte" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-09) | ", and each gives the same answer as its pipe form. The word is judge" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-09) | "groups: the dispatcher recognises a modifier group's words from the" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-10) | "keys, the type of the key's value, and has its default key: a word t" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-10) | "are accepted nowhere and named by no message (the 2026-12-13 row on" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-13) | "Before the first release Ze owes no backward compatibility to its ow" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-10) | "A command may not register a view (a pipe operation or a pipe alias" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-11) | "runs the RIB command. It is a warning and never a refusal: the confi" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-12) | "is an IP form and only an IP form, as on other routers, where the wo" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-12) | "limit family ipv4/unicast .. the status output would be passed to li" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-14) | "itself becomes a branch whose words are only its child subjects, so" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-14) | "answers the whole BGP data (the speaker figures and the rest of the" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-14) | "on Junos, IOS XR, EOS, FRR and the others): the speaker header (the" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-14) | "; when it is established, that peer's active, received, accepted and" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-15) | ", as the peer rows do under the second 2026-12-14 row above. Shown a" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-17) | ", and offline CLI tables) print those exact keys rather than renamin" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-19) | ". This supersedes the key spelling in the two 2026-12-14 decisions a" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-19) | "Thomas said (voice-transcribed) “we also want to be able to filter p" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-19) | ". This clarifies the first decision of this date. Thomas said (voice" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-19) | "selects a configured name only. A remote address, list or address pa" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/architecture/api/commands.md` | Design decisions | docs/architecture/api/commands.md (2026-12-21) | ". This is an agent's design, made under Thomas's order to fix the re" | agrees | Enriches show subscriber extensive output with kebab-case fields while keeping all command grammar and pipe rules intact |
| `docs/research/l2tpv2-ze-integration.md` | Design decisions | docs/research/l2tpv2-ze-integration.md (2026-12-24) | "The rate of a subscriber has one setting for every backend. In Thoma" | agrees | Subscriber rates remain in shared policy shaper policies across backends; global vpp shaper bounds match VPP buffer sizing |
| `docs/research/l2tpv2-ze-integration.md` | Design decisions | docs/research/l2tpv2-ze-integration.md (2026-12-30) | ", and commit verification checks each consumer's referenced mode aga" | agrees | Subscriber rates remain in shared policy shaper policies across backends; global vpp shaper bounds match VPP buffer sizing |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | docs/architecture/cli/command-namespacing.md (2026-12-08) | "The token-position rule for operational commands stays unchanged. BG" | agrees | Adds no CLI command verb or keyword changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | docs/architecture/cli/command-namespacing.md (2026-12-01) | "The BGP Egress Peer Engineering and link-state exporter configuratio" | agrees | Adds no CLI command verb or keyword changes |
| `docs/architecture/l2tp/bng-1-radius-attributes.md` | Design decisions | docs/architecture/l2tp/bng-1-radius-attributes.md (2026-12-30) | "(Vendor 14122, Type 8) VSAs. Unknown policy names, backend-incompati" | agrees | Keeps RADIUS Access-Accept/CoA policy/rate precedence while admitting mode tbf alongside policer and refusing htb with 407 |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-01) | "we should use/store the hash of the yang we pre-compiled and check a" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-01) | "A fresh download generates the built-in YANG cache on its first buil" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-02) | "The interactive CLI and config editor follow shell key conventions:" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-10-12) | "The settings a client gives feature X (the BFD timers or the BFD pro" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-11-24) | "): Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-11-24) | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Sta" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-08) | ". The offer never blocks on a yes/no prompt. Anything else declines:" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-08) | "The adoption offer is by identity (account and origin). It does not" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-08) | "permission, the one typing the same changes needs; a user whose prof" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-08) | "Only the sessions of the same user and the same origin are offered f" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-09) | "), because editing sessions come from SSH, web and local origins. In" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-11) | "The allow and deny source lists of a service are checked by the serv" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-11) | "wireguard should allow this rule and merge it with the firewall if t" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-11) | "is Ze's one named list of addresses and prefixes. Every config leaf" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-11) | "Refuse the commit: a deny, drop or reject rule that names an empty a" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-11) | "is a group deliberately holding nobody. An empty list or an empty gr" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-11) | "is explicit, so the operator said nobody on purpose, for example as" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-11) | "is: the group says nobody on purpose. Only a group holding nothing a" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "from any firewall table, service or protocol, and the firewall build" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "policy { address-group noc { cidr [ 198.51.100.0/24 192.0.2.7 ]; } a" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "without editing the rule. This qualifies the earlier empty-group ref" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`," | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "A nonempty group with no address of the table’s family is refused ev" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | ". A host allow overrides a broader deny and a host deny overrides a" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "Equal-length matches on both service lists deny access. This applies" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "A management access change that would lock out the committing sessio" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "root against data-plane pruning at startup. Refuse startup if that p" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "Investigate chained set lookups and XFRM marks before setting any ex" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | ". A placeholder has none. Members of a bracketed match list are alte" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "accepts HTTP and HTTPS without a scheme warning. HTTPS verifies the" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | "modifier for the complement of membership. The default is ordinary m" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-12) | ". Empty or unavailable source data must never yield a universal matc" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-14) | "matches every packet on an empty set and has no packet-path check fo" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-18) | "policy { address-pair-group <name> { pair <id> { source <cidr" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-18) | "refused at commit, prefix-only readers refused, and live elements pr" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-20) | "The two 2026-12-18 rows above are superseded where they add" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-21) | "When the same YANG structure or type is needed in two places, factor" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-21) | "for IS-IS and OSPF key references. Thomas wrote “Use TCP-MSS.” and “" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-22) | ", which lets the operating system choose. Ze refuses the configurati" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-22) | "The source address of the row above is set on each server, not once" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-22) | "Ze has no built-in server. It contacts no outside service, a DNS or" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-22) | ", and Ze refuses the peer when neither is written. Asked exactly tha" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-22) | "Completion lists the well-known public DNS servers (Google, Cloudfla" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-24) | "so better if we express the concept and the logic of us, wanting to" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-24) | ". When data-plane pruning or a post-parse refusal inside a policy ro" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-27) | "The shared draft of the session editor keeps the full text of every" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-27) | "to a marker in the user's pending-change file, and yes to the shared" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-27) | "When Ze cannot tell what the operator meant, or a commit would overr" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-27) | "An entry renamed, saved, and renamed again shows as two pending chan" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-27) | "When you delete an entry in which a colleague had saved an edit, the" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-27) | "clears a shared draft that Ze cannot read. It names the users who wo" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-27) | "works the same way and that the web shows the same message with a ch" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md (2026-12-27) | ". Told that the alternative was to refuse the resume until one side" | agrees | Adds only validated numeric YANG leaves under vpp shaper following standard YANG reuse and tree validation |
| `docs/architecture/api/process-protocol.md` | Design decisions | docs/architecture/api/process-protocol.md (2026-11-23) | "with a reason, and a plugin identity is authorized by a profile comp" | agrees | Preserves bus delivery, optional plugin failure handling, and authenticated plugin IPC boundaries |
| `docs/architecture/api/process-protocol.md` | Design decisions | docs/architecture/api/process-protocol.md (2026-11-25) | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Preserves bus delivery, optional plugin failure handling, and authenticated plugin IPC boundaries |
| `docs/architecture/api/process-protocol.md` | Design decisions | docs/architecture/api/process-protocol.md (2026-11-28) | "At boot, a plugin that only an optional dependency edge loads (one t" | agrees | Preserves bus delivery, optional plugin failure handling, and authenticated plugin IPC boundaries |
| `docs/architecture/api/process-protocol.md` | Design decisions | docs/architecture/api/process-protocol.md (2026-12-06) | "external endpoint, so only migrated ExaBGP scripts may originate RFC" | agrees | Preserves bus delivery, optional plugin failure handling, and authenticated plugin IPC boundaries |
| `docs/architecture/aaa-tacacs.md` | Design decisions | docs/architecture/aaa-tacacs.md (2026-12-22) | "A RADIUS or TACACS+ server that stops answering is handled as Nokia" | agrees | Keeps AAA server failover and internal-command exclusion untouched |
| `docs/architecture/aaa-tacacs.md` | Design decisions | docs/architecture/aaa-tacacs.md (2026-12-31) | "Nothing goes to a TACACS+ server for a command that no operator gave" | agrees | Keeps AAA server failover and internal-command exclusion untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "A commit fails when it configures a feature that programs only the L" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "A configuration that holds such a mismatch is refused at daemon star" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "annotation names are the same word. A second implementation on the s" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "I would think that all the rewrite should be in the prefix export an" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-04) | "policy { statement <name> { rule <name> { when { ... } set { next-ho" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "Option A: Built-in BGP engine step appended at config compile time (" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "Option A: Provenance check on raw overrides (like MED): skip trailin" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-04) | ", are refused on import chains at config load. Selected by Thomas on" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "Option A: Trailing next-hop:auto applies to forwarded routes only (p" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-23) | "displays every extra chain member alongside the operator's written f" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-26) | "entry with no certificate to present, and a looking-glass address li" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-26) | "(voice-transcribed). The reason is the one of the row above: a daemo" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-29) | "The two rows of 2026-11-26 above hold for the additional services on" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-30) | "is accepted, with a doctor warning about the risk. Each essential pl" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-30) | "with its fixes; a commit of the corrected config brings ze into serv" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-14) | "Keep existing plugin failure handling. This supersedes both plugin p" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-30) | ". A peer added after the load is safe: it starts with its watermark" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-18) | ") choose their peers under the lock, release it, and then write. Thi" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-01) | "An incomplete BGP peer definition, an undecodable peer family or a d" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-01) | "An accepted configuration commit retries every BGP neighbour whose e" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-04) | "), and a single member is still written bare. This was chosen over c" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-11-28) | ") when the resolved next hop matches the advertising peer (RFC 5036" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-09) | "may name them with no definition. An operator profile with the same" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-11) | "bounds, or matches its exact length when neither is set, and a group" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-22) | ", which names both neighbors and the fix. Approved by Thomas in answ" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-23) | ") left out because its configuration was refused, and refusing to st" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-24) | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (2026-12-27) | "By default a long-lived stale route is to be withheld from every BGP" | agrees | Preserves core plane selector naming (kernel vs vpp), registration over hardcoding, and daemon start guarantees |
| `docs/architecture/vpp-direct-start.md` | Design decisions | docs/architecture/vpp-direct-start.md (2026-12-31) | "Ze starts VPP directly from the bytes in the ze binary. In Thomas's" | agrees | Leaves direct-start memfd wrapper and binary packaging untouched; VPP shaper compiles into existing VPP bundle |
| `docs/architecture/vpp-direct-start.md` | Design decisions | docs/architecture/vpp-direct-start.md (2026-12-31) | "A preloaded wrapper answers the file calls of a program that starts" | agrees | Leaves direct-start memfd wrapper and binary packaging untouched; VPP shaper compiles into existing VPP bundle |
| `docs/architecture/vpp-direct-start.md` | Design decisions | docs/architecture/vpp-direct-start.md (2026-12-31) | "zig cc would be used to compile everything - so no need to install a" | agrees | Leaves direct-start memfd wrapper and binary packaging untouched; VPP shaper compiles into existing VPP bundle |
| `docs/architecture/vpp-direct-start.md` | Design decisions | docs/architecture/vpp-direct-start.md (2026-12-31) | "you can have two services but one binary, you can not have ze-vpp an" | agrees | Leaves direct-start memfd wrapper and binary packaging untouched; VPP shaper compiles into existing VPP bundle |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | docs/architecture/plugin/plugin-system.md (2026-12-01) | "With no daemon running, a command that parses a config starts each d" | agrees | Preserves single-process plugin boundaries, registration discovery, and non-daemon validate paths |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | docs/architecture/plugin/plugin-system.md (2026-12-25) | ") runs as one VRF-aware process serving all network instances (Optio" | agrees | Preserves single-process plugin boundaries, registration discovery, and non-daemon validate paths |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | docs/architecture/diagnostics/production-diagnostics.md (2026-12-31) | "Proactive dataplane drift sweep interval is configured by YANG leaf" | agrees | Follows diagnostic code registration and CLI/MCP consistency for new doctor-vpp-shaper-* checks |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | docs/architecture/diagnostics/production-diagnostics.md (2026-12-31) | "(storing compact intended MPLS/VPP forwarding specs and comparing no" | agrees | Follows diagnostic code registration and CLI/MCP consistency for new doctor-vpp-shaper-* checks |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | docs/architecture/diagnostics/production-diagnostics.md (2026-12-31) | "), reporting IP and MPLS findings under the owning FIB subsystem rat" | agrees | Follows diagnostic code registration and CLI/MCP consistency for new doctor-vpp-shaper-* checks |
| `standards/rfc/short/rfc2516.md` | Compliance Checklist | `internal/component/l2tp/pppoe` | "[RFC2516-x-9] [MUST NOT] The Maximum-Receive-Unit (MRU) option MUST NOT be negotiated to a larger size than 1492. (§7)" | agrees | Subscriber shaping preserves LCP/PPPoE MRU ceiling 1492 and subtracts exact `save_rewrite_length` before byte accounting |
| `standards/rfc/short/rfc5176.md` | Compliance Checklist | `internal/component/l2tp/plugins/authradius` | "[RFC5176-2.3-6] [MUST] State changes resulting from a CoA-Request MUST be atomic: if the CoA-Request is successful for all matching sessions, the NAS MUST send a CoA-ACK in reply, and all requested authorization changes MUST be made. If the CoA-Request is unsuccessful for any matching sessions, the NAS MUST send a CoA-NAK in reply, and the requested authorization changes MUST NOT be made for any of the matching sessions. Similarly, a state change MUST NOT occur as a result of a Disconnect-Request that is unsuccessful with respect to any of the matching sessions; a NAS MUST send a Disconnect-NAK in reply if any of the matching sessions cannot be successfully terminated. (§2.3)" | agrees | Dual-direction download shaper + upload policer CoA applies and commits atomically or rolls back both directions before CoA-ACK/CoA-NAK |

## Analysis

### What VPP already gives

| Fact | Where in VPP v26.06 | What it means for the design |
|------|---------------------|------------------------------|
| No software shaper exists | search of `src/` | Ze must add one |
| A hardware shaping interface exists (`src/vnet/tm/`), marked `development`. No driver in the tree registers with it | `src/vnet/tm/FEATURE.yaml`, `tm.c` | Not usable now. The rate model must not prevent its use later |
| PPPoE packets do pass the output features: the PPPoE adjacency is a "midchain", and `ip4-midchain` and `ip6-midchain` start the `ip4-output` and `ip6-output` feature arcs (`vnet_feature_arc_start_w_cfg_index`) before dispatching to `"tunnel-output"` (`adj-midchain-tx`) | `src/plugins/pppoe/pppoe.c` (`pppoe_update_adj`, `vnet_pppoe_add_del_session`), `src/vnet/ip/ip4_forward.c` (`ip4_rewrite_inline`), `src/vnet/ip/ip6_forward.c` (`ip6_rewrite_inline`), `src/vnet/adj/adj_midchain_node.c` (`tunnel_output`) | The shaper can be an output feature on `ip4-output` and `ip6-output` (`A-1` validated). This also settles, by reading and trace, the open point of the policer design |
| At that place the packet already has its Ethernet, optional VLAN, and PPPoE/PPP headers (`vnet_buffer(b)->ip.save_rewrite_length` = 22 bytes untagged, 26 bytes with 802.1Q VLAN) | `src/plugins/pppoe/pppoe.c` (`pppoe_build_rewrite`), `src/vnet/ip/ip4_forward.c` (`ip4_rewrite_inline`), `src/plugins/policer/police_inlines.h` (`policer_police`) | Subtract `vnet_buffer(b)->ip.save_rewrite_length` so the shaper counts IP bytes and matches kernel `pppN` `tbf` (`A-6` validated); without subtracting it, `policer-output` charges 70 B for a 48 B IPv4 packet and 86 B for a 64 B IPv6 packet |
| VPP can hand packets to another worker, and drops them when that worker is behind | `vlib_buffer_enqueue_to_thread`; the policer already does it (`policer_node.h`, `policer_handoff`) | One worker can own a subscriber, with no locks |
| A node can ask to run at a given time, in steps of 10 microseconds, on any worker | `vlib_node_schedule` in `node_funcs.h`; `VLIB_TW_TICKS_PER_SECOND` in `tw_funcs.h` | No work at all when nothing is queued |
| VPP's own delay simulator holds packets and sends them later | `src/plugins/nsim/` | Holding packets outside a node is an accepted pattern |
| Each held packet occupies one buffer of 2048 bytes, whatever its size. Ze's default is 128,000 for each NUMA node | `ze-vpp-conf.yang`, leaf `buffers` | Queues can starve all forwarding. See below |
| **Ending a PPPoE session does not delete its interface.** VPP sets it down under `vlib_worker_thread_barrier_sync`, resets its L3 output node, hides it, and gives its `hw_if_index`/`sw_if_index` to the next customer (`pppoe_ze_retire_interface` detaches Ze-managed features/policers). No "interface deleted" event fires on the normal path | `src/plugins/pppoe/pppoe.c` (`vnet_pppoe_add_del_session`, `free_pppoe_session_hw_if_indices`), `src/vlibapi/api_shared.c` (`msg_handler_internal`), `src/vlib/cli.c`, `src/vlib/main.c` (`vlib_main_or_worker_loop`) | A cleanup that waits for a delete event never runs; the next customer would inherit the queue and the rate. Also, handoff frames enqueued before the worker barrier remain in `vlib_frame_queue_t` and drain after barrier release, so the per-shaper generation counter is mandatory (`A-2` validated with barrier-handoff caveat) |
| A held packet stores the number of its adjacency (`vnet_buffer(b)->ip.adj_index[VLIB_TX]`) and takes no reference. IPv4 and IPv6 hold separate adjacencies, and withdrawing the last IPv6 route/address while the session stays UP frees the IPv6 adjacency under `adj_last_lock_gone` (`vlib_worker_thread_barrier_sync`), allowing another session to reuse that `adj_index` | `src/vnet/adj/adj_midchain_node.c` (`adj_midchain_tx_inline`), `src/vnet/fib/fib_path.c`, `src/vnet/adj/adj.c` (`adj_last_lock_gone`) | Interface `"down"` alone does NOT protect held IPv6 packets when a live dual-stack session drops IPv6 (`A-3` invalidated). The shaper must also purge queued packets when an adjacency is deleted (for example via an `adj_delegate` deleted callback or family teardown flush) |

### How much memory the queues need

A subscriber with a full queue is sending at their full rate. So all full queues
together send no more than the box can send, and:

**buffers needed = output rate x queue time / packet size**

| Output of the box | Queue of 1 second | 100 ms | 50 ms |
|-------------------|-------------------|--------|-------|
| 10 Gbit/s | 833,334 | 83,334 | 41,667 |
| 25 Gbit/s | 2,083,334 | 208,334 | 104,167 |

These are buffers, for packets of 1500 bytes. Packets of 100 bytes need fifteen
times more.

Ze's kernel shaper allows one second of queue
(`internal/plugins/traffic/netlink/translate_linux.go`). On VPP that needs more
than six times the default buffers at 10 Gbit/s. **So the VPP queue cannot copy
the kernel's one second.** It needs a limit in time, a limit in packets, and a
limit for all queues together.

## High-level design

### The path of a download packet

    core side                                            subscriber side
    worker A                       worker B (owns this subscriber)
    +-------------+  hand over   +----------------------------------+
    | IP forward, |------------->| shaper, last output feature      |
    | other output|              |                                  |
    | features    |              |  rate allows, queue empty?       |
    +-------------+              |    yes --> send now              |---> PPPoE
                                 |    no  --> queue                 |     session
                                 |            |                     |
                                 |  timer --> send what is due -----|--->
                                 +----------------------------------+

### The parts

| Part | Design | Why |
|------|--------|-----|
| Place | The last feature of `ip4-output` and `ip6-output`, on shaped sessions only. IPv4 and IPv6 share one queue and one rate | Filters and NAT have already run, so a packet that will be dropped does not use the rate |
| Owner | Each subscriber belongs to one worker for the whole session. Ze spreads subscribers over the workers | One writer for the queue and the rate: no locks, and packets stay in order |
| Fast path | Queue empty and rate available: the packet goes on at once | Most subscribers are below their rate most of the time |
| Queue | One first-in first-out queue for each subscriber | Same as kernel `tbf`. Later work can put several queues in its place |
| Rate | A token bucket that counts bytes of the IP packet (`vlib_buffer_length_in_chain(vm, b) - vnet_buffer(b)->ip.save_rewrite_length`). A packet may take the bucket below zero, and the next one waits longer | Matches kernel `tbf` IP-byte accounting on `pppN` (subtracts the 22 B untagged or 26 B VLAN-tagged PPPoE rewrite already prepended before `ip4-output` / `ip6-output`). A packet larger than the bucket can never block the queue for good |
| Timer | Each worker keeps its waiting subscribers ordered by the time of their next packet, in a VPP timer wheel. One timed node runs at the earliest time, sends what is due up to a fixed number of packets, and asks to run again | Cost follows the number of waiting subscribers, not the number of subscribers |
| Limits | For each subscriber: queue time in milliseconds, and a number of packets. For each worker: a share of VPP's buffers. Beyond any limit the new packet is dropped | Protects forwarding for everyone else |
| Counters | Sent, and dropped for each cause: queue full, share used up, worker behind. Current and highest queue | An operator must see why a customer loses packets |

### The life of a shaped session

| Step | What happens | What it must guarantee |
|------|--------------|------------------------|
| Start | Create the session, install the shaper and the upload policer, then acknowledge the customer | No unshaped packet |
| Rate change (CoA) | Update rate, burst and limits on the owner worker, and compute the next send time again. The queue stays. Download and upload change together or not at all | No gap, no lost packet, and rollback restores both rates |
| End | 1. Switch the feature off. 2. Free the queued packets and cancel the timer. 3. Remove the policer. 4. Delete the session | No held packet outlives its session |
| Packets still between two workers at the end | Each shaper has a number that changes at every start and end. A packet that arrives with an old number is dropped | The next customer on the same interface gets nothing of the last one |
| Ze is not there at the end | The plugin cleans up when the interface goes **down**, which VPP does under worker barrier sync before freeing/hiding the session, AND cleans up queued packets for an adjacency when that adjacency is deleted (e.g. live IPv6 withdrawal while IPv4 stays up via `adj_last_lock_gone` / `adj_delegate` or family flush). It MUST NOT rely on a delete event | Safe when another client deletes the session or withdraws one address family on a live session |
| VPP restarts | The queues are lost. Ze installs the shapers again with the sessions | See `spec-vpp-failure-lifecycle` |

### What Ze's side needs

| Piece | Change |
|-------|--------|
| Rate policy (`internal/component/l2tp/subscriber/rate_policy.go`) | A second controller beside `policerRates`: download on the shaper, upload on the policer, one transaction for both |
| Data plane (`internal/component/l2tp/pppoe/dataplane/vpp/`) | Calls to enable, update, disable and list, each with Ze's ownership token as in patch `ze/0103` |
| Capability check | The VPP provider says that it can do `tbf` for download. `htb` stays refused at commit |
| VPP build (`third_party/vpp-patches-v26.06/`) | The plugin, its bindings and its place in the image |
| Commit check | Refuse, or warn, when the buffers are too few for the queue time and the output rate (the formula above) |
| Show and metrics | The counters for one session in `show`. Totals only in metrics, with no customer labels |

## Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep the policer with a larger burst | It still drops instead of queueing |
| Give each packet a departure time and keep one timer wheel of packets | Less code and no queue for each subscriber. But a rate change cannot move packets already placed, and priorities or short queues could not follow. It is the fallback if the chosen design proves too slow |
| Split the rate over the workers | One download on one worker would get only a part of the rate |
| One shared queue with a lock | Every worker would wait for the others |
| A node that polls all the time, as VPP's delay simulator does | It costs time on every loop. It is the fallback if the timed node is not even enough |
| Send downloads through the Linux kernel shaper | It removes the reason to use VPP |
| The hardware interface of VPP | No driver supports it yet |
| Carry another project's plugin | Clean room, Thomas, 2026-12-29 |

## Data Flow

### Entry Point
- Config/policy: `policy { shaper <name> { mode tbf | policer; download-rate <rate>; upload-rate <rate>; } }` referenced by `pppoe { shaper <name>; interface <if> { shaper <name> | none; } }`, plus `vpp { shaper { queue-time <ms>; buffer-share <percent>; } }` (`queue-time` default `50`, `buffer-share` default `25`).
- Dynamic RADIUS auth/CoA: Access-Accept (`AuthMetadata` in `internal/component/l2tp/session_metadata.go`) or CoA (`internal/component/l2tp/plugins/authradius/coa.go`) carrying `Filter-Id` (`shaper:<name>` or `rate:...`), `Mikrotik-Rate-Limit`, or `WISPr-Bandwidth-Max-Down` / `WISPr-Bandwidth-Max-Up`.

### Transformation Path
1. Commit/startup check: `validateBackendGate` / `validateRateSupportGate` (`internal/component/l2tp/pppoe/backend_gate.go`) accepts `ModeTBF` and `ModePolicer` on VPP while refusing `ModeHTB`; `internal/component/vpp` parses `vpp.shaper` bounds (`5..500 ms`, `5..75 %`), enables `ze_shaper_plugin.so` via `RegisterStartupFeature("pppoe-shaper", ...)` when PPPoE VPP is active, passes global `queue-time` / `buffer-share` to VPP, and warns if `vpp memory buffers` is below `output_rate * queue_time / 1500 / buffer_share`.
2. Session bring-up / CoA: `pppoe` resolves effective rates + `Mode` into sealed `subscriber.Rates` (`ModeTBF` installs download VPP shaper + upload VPP policer; `ModePolicer` installs two VPP policers). CoA invokes `request pppoe rate` -> `prepareRateLocked` -> `policer` / `shaper` dual owner `Prepare`, `Apply`, `Commit` (or atomic `Rollback` restores prior rates on both objects).
3. Packet forwarding (VPP `ip4-output` / `ip6-output`): Core worker hands packet via `vlib_buffer_enqueue_to_thread` with shaper generation stamped if cross-worker; owning worker runs `ze_shaper_output`, subtracts `vnet_buffer(b)->ip.save_rewrite_length`, checks FIFO + token bucket (`ShaperBurstBytes(rate)`), and either sends immediately to `tunnel-output` or queues against per-session (`queue-time`, max packets) and per-worker (`buffer-share`, default `25%` of VPP buffers) limits; timed wheel node releases due packets to `vnet_feature_get_end_node` (`tunnel-output`).
4. Teardown / failure / observability: Session end (or interface admin down / `adj_delegate_adj_deleted` on single-family withdrawal) advances generation, stops features, frees queued packets, and deletes owned objects; `show subscriber | extensive` reads per-session counters through `"show subscriber detail"` enricher, and Prometheus exports aggregate totals only.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Ze daemon <-> VPP process | GoVPP Unix binary API socket (`ze_shaper.api` + `policer.api` + `feature.api`) + `startup.conf` / API configure + `SO_PEERPIDFD` lease | Yes |
| `authradius` plugin <-> `pppoe` subsystem | Authenticated CLI/JSON dispatch command `request pppoe rate` with mode + rate pair + rollback | Yes |
| `pppoe` session <-> `show subscriber detail` | In-process `show.MustRegister("show subscriber detail", "shaper", ...)` read-only enricher | Yes |

### Changed-Wire Census

**Search evidence:** Searched `internal/` for `PolicerAdd|PolicerUpdate|request pppoe rate|show subscriber detail|RegisterStartupFeature|startup.conf` (`rg -n`, positive control: `internal/component/l2tp/pppoe/dataplane/vpp/policer_api.go` and `internal/component/l2tp/pppoe/rate_transaction.go`); confirmed this feature adds no external network protocol wire format (`Scope: plugin`) and changes only the internal VPP binary API, `startup.conf`, internal `request pppoe rate` JSON command, `show subscriber detail` enrichment map, and netlink TBF burst consumer.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| VPP shaper binary API (`ze_shaper.api`) | writer / reader | `internal/component/l2tp/pppoe/dataplane/vpp/` (GoVPP client + generated `binapi/`) <-> `third_party/vpp-patches-v26.06/` (`ze_shaper_plugin.so` C handlers) | Follows `policer_api.go` + `ze/0103` ownership-token + targeted dump pattern | Add versioned `ze_shaper` API messages + CRC check in `RegisterStartupFeature` |
| `startup.conf` `plugins` / shaper config | writer / reader | `internal/component/vpp/startupconf.go` (`GenerateStartupConf`) -> `ze_shaper_plugin.so` plugin startup in `third_party/vpp-patches-v26.06/` | `startupconf.go` renders `plugins { plugin ... { enable } }` from `RegisterStartupFeature` | Add `ze_shaper_plugin.so` entry gated on PPPoE VPP activation (`pppoe-shaper`) |
| Internal `request pppoe rate` JSON payload | writer / reader | `internal/component/l2tp/plugins/authradius/coa.go` (writer) -> `internal/component/l2tp/pppoe/rate_transaction.go` (`prepareRateLocked`, reader) | Confirmed in `coa.go` (`validateCoAShaperMode`) and `pppoe/rate_transaction.go` | Preserve existing JSON keys; relax `prepareRateLocked` and `coa.go` to admit `mode=tbf` alongside `policer` |
| `show subscriber detail` JSON enrichment | writer / reader | `internal/component/l2tp/pppoe/dataplane/vpp/` (`show.MustRegister`) -> `internal/component/l2tp/subscriber/cmd/subscriber.go` (`show.Enrich`) -> CLI/REST/MCP/web | Confirmed in `subscriber.go` (`enrichSubscriberDetail`) | Additive optional `"shaper"` sub-object on `| extensive` output for shaped VPP sessions |
| Netlink `RTM_NEWQDISC` (`TCA_TBF_PARMS`) | writer / reader | `internal/plugins/traffic/netlink/translate_linux.go` (`translateQdisc`) -> Linux kernel `sch_tbf` | Confirmed in `translate_linux.go` (`QdiscTBF`, `burstTicks`) | Switch kernel TBF burst calculation to shared `traffic.ShaperBurstBytes` (`10 ms`, `2048 B` floor) per `C-2(a)` |

### Integration Points
- `internal/core/shaper` (`Policy`, `Lookup`) -> supplies configured `ModeTBF` / `ModePolicer`, `DownloadRate`, `UploadRate` without adding any new policy config syntax (`ruling-policy-shaper-subscriber-rates.md`).
- `internal/component/l2tp/subscriber` (`Rates`, `NewRates`, `NewDirectionalRates`) -> carries `coreshaper.Mode` into `LocalRatePolicy.Prepare`.
- `internal/component/l2tp/pppoe/dataplane/vpp` (`factory.go`, `session.go`, `rate_owner.go`, `rate_transaction.go`, `reconcile.go`) -> adds `shaperOwner` alongside `policerRates`, sharing the captured VPP generation, ownership token, `Close()` quarantine, Form 1 reconciliation, and Form 2 exit retirement.
- `internal/component/vpp` (`yang/ze-vpp-conf.yang`, `config.go`, `startup_feature.go`, `doctor_linux.go`) -> adds `vpp.shaper` knobs (`queue-time`, `buffer-share`), `doctor-vpp-shaper-buffers` sizing warning, and plugin startup loading.
- `internal/component/traffic` & `internal/plugins/traffic/netlink` -> adds `traffic.ShaperBurstBytes` and updates kernel `QdiscTBF` burst sizing per `C-2(a)`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Both config commit (`backend_gate.go`), session bring-up (`subsystem.go`), and RADIUS CoA (`coa.go` -> `request pppoe rate`) flow through `subscriber.Rates` and `LocalRatePolicy.Prepare` |
| No unintended coupling (components stay isolated) | Yes | VPP shaper plugin stays isolated inside `third_party/vpp-patches-v26.06` and `pppoe/dataplane/vpp`; `internal/component/l2tp/subscriber` imports only `internal/core/shaper` and `internal/component/traffic` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `policy shaper`, `LocalRatePolicy`, `request pppoe rate`, `RegisterStartupFeature`, `ze/0103` ownership tokens, and `ShaperBurstBytes` single declaration |
| Zero-copy preserved where applicable (refs, not copies) | Yes | VPP packet path passes `vlib_buffer_t *` indices across handoff rings and timer wheels with zero packet byte copies |
| Registration over hardcoding, outbound | Yes | VPP shaper startup uses `vppcomp.RegisterStartupFeature("pppoe-shaper", ...)`; doctor checks use `diagnostic.Register`; show uses `show.MustRegister`; metrics use `metrics.Registry` |
| Registration over hardcoding, inbound | Yes | Searched `internal/component/l2tp`, `internal/component/vpp`, `internal/component/traffic`; only explicit policy mode validation (`validatePPPoEPolicyMode`, `validateCoAShaperMode`, `resolveLocalSessionRates`, `prepareRateLocked`) switches on `coreshaper.ModeTBF`/`ModePolicer` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|-----------|-------|----------|--------------|--------|
| A-1 | Output features run for traffic to a `pppoe_session` interface | Confirmed in `ip4_rewrite_inline` / `ip6_rewrite_inline` (`vnet_feature_arc_start_w_cfg_index`) and `pppoe_update_adj` after 22 B (or 26 B VLAN) rewrite advance | Another place in the path | Lab: `af-packet-input` -> `ip4-midchain`/`ip6-midchain` -> `policer-output` -> `tunnel-output` trace (156 B for 48 B IP4 + 64 B IP6 + 2x22 B) | validated |
| A-2 | At the end of a session VPP signals "down" before it frees the session, while the workers are stopped | Confirmed in `vnet_pppoe_add_del_session`, `is_mp_safe == 0` handlers (`api_shared.c`, `cli.c`), and `vlib_worker_thread_barrier_check` (`main.c`); pre-barrier handoff frames in `vlib_frame_queue_t` still drain after barrier release, requiring the generation counter | Ze's order at the end and the generation counter are the protection | Source read plus 25-cycle 2-worker VPP churn under cross-worker IPv4 load (same PID, zero crash, clean `sw_if_index` reuse) | validated |
| A-3 | The adjacency of a session stays the same while the session lives | **False for per-family withdrawal**: IPv4 and IPv6 use distinct midchain adjacencies, and deleting the last IPv6 route/address while `pppoe_session` stays UP frees the IPv6 `adj_index` (`adj_last_lock_gone`), which can be immediately reused by another session (`[@6]` freed on `pppoe_session0`, reused by `pppoe_session1`, new `[@7]` on re-add) | Empty/purge queued packets for that `adj_index` when the adjacency is deleted (e.g. `adj_delegate` / family teardown), not only on interface `"down"` | `adj.c`, `fib_path.c` plus live `pppoe_session0`/`pppoe_session1` `disable-fib` IPv6 withdrawal and re-add lab | invalidated |
| A-4 | A packet released later can go straight to the last step of the output path | Confirmed: `vnet_pppoe_add_del_session` calls `vnet_set_interface_l3_output_node(..., "tunnel-output")`, so `vnet_feature_get_end_node` returns `tunnel-output` (`adj-midchain-tx`), NOT `interface-output`; `tunnel-output` needs only live `ip.adj_index[VLIB_TX]` after `ip4-midchain`/`ip6-midchain` prepended and fixed up the header | Timed release node must enqueue via `vlib_node_add_next` to `vnet_feature_get_end_node` (`tunnel-output`), verifying session generation and live adjacency first | `interface.c`, `feature.c`, `config.c`, `adj_midchain_node.c` plus live IPv4 and IPv6 `show trace` | validated |
| A-5 | Steps of 10 microseconds, and the time of one worker loop, are even enough | Not measured | Poll, or send small groups | Measurement on a known host (Step 5) | unvalidated |
| A-6 | The kernel `tbf` on a `pppN` interface counts the bytes of the IP packet | Confirmed on `ppp0` (`PPPIOCNEWUNIT`, `addr_len 0`, `translate_linux.go` unpadded `netlink.Tbf`): `tc -s qdisc` counts exact IP packet bytes for IPv4 (48 B, 32 B, 1400 B) and IPv6 (64 B) with zero PPP/PPPoE overhead | Count what the kernel counts | Linux `7.4.0-ze` kernel lab (`800 kbit/s` `tbf`: exact 48.000, 32.000, 64.000, and 1400.000 B/pkt; 807.0 to 808.7 kbps IP rate) | validated |
| A-7 | Handing over between workers does not lose packets at normal load | VPP drops when the other worker is behind | Larger hand-over queue, or a better spread | Load test with one busy subscriber on each worker (Step 5) | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Adjacency deletion during live dual-stack IPv6 withdrawal (`A-3` invalidated) leaves stale `adj_index` on queued packets and misdelivers after index reuse | IPv6 route withdrawal test sees packets leak to wrong session or `show errors` drops | Register `adj_delegate` deleted callback + explicit per-family flush in `ze_shaper_plugin.so` and check generation + live adjacency validity before release to `tunnel-output` |
| R-2 | Pre-barrier cross-worker handoff frames drain into deleted/reused `sw_if_index` (`A-2` caveat) | Old subscriber traffic bursts onto new subscriber after churn | Stamp monotonic per-shaper generation counter in buffer opaque metadata before handoff and drop mismatches on the owner worker |
| R-3 | Small-packet floods exhaust VPP buffer pool when `buffers` is under-provisioned | `ze doctor` warning `doctor-vpp-shaper-buffers` or `share_used_up` drops increment | Enforce BOTH per-subscriber (`queue-time` + packet count cap) and per-worker buffer share (`25%` default under `C-3(a)`), plus commit/startup sizing warnings |
| R-4 | Partial CoA failure between download shaper and upload policer leaves asymmetric rates | `Apply` returns error on second object | Two-phase `Prepare` -> `Apply` -> `Commit`/`Rollback` restores both previous rate plans atomically and retains unconfirmed cleanups under Form 1 |
| R-5 | Reducing kernel `tbf` burst (`125 ms` -> `10 ms` per `C-2(a)`) breaks existing unit tests asserting `rate/8` | `internal/plugins/traffic/netlink/tbf_linux_test.go` fails | Update `tbf_linux_test.go` and `docs/guide/traffic-control.md` atomically in the `C-2(a)` commit; keep `2048 B` minimum floor for sub-1.6 Mbit/s links |
| R-6 | Timed worker wheel introduces micro-burst jitter on very high rates (`A-5`) | Measured throughput dips below tolerance at Step 5 known-host load test | Adjust timed release batching or fall back to adaptive pacing/polling only if Step 5 measurement fails tolerance |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Subscriber download traffic drops silently, out-of-order packets occur under cross-worker handoff, stale IPv6 packets reach a recycled adjacency (`A-3`), or buffer pool exhaustion starves other VPP forwarding |
| How is it reverted? | Remove `pppoe-shaper` plugin startup registration + VPP `tbf` mode enablement (`validatePPPoEPolicyMode` falls back to `policer`-only), and revert the C patch in `third_party/vpp-patches-v26.06`; zero on-disk state persists across restart |
| Who else touches this path? | `internal/component/l2tp/pppoe/dataplane/vpp` (session lifecycle & policers), `internal/component/vpp` (`buffers` / `startup.conf`), `internal/plugins/traffic/netlink` (kernel `tbf`), and `internal/component/l2tp/plugins/authradius` (CoA dispatch) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|----|--------------|------|
| `pppoe` / `vpp.shaper` config verify (`validateRateSupportGate`) | -> | Admits `mode tbf` and `mode policer` on VPP while refusing `mode htb`, warns on under-sized `vpp memory buffers` | `TestVPPSubscriberShaperCommitGatesAndBufferWarning` |
| `vppcomp.RegisterStartupFeature("pppoe-shaper", ...)` | -> | Emits `ze_shaper_plugin.so` in `startup.conf` when VPP PPPoE is active and checks APIs in `ze doctor` | `TestPPPoEVPPShaperStartupFeatureAndDoctor` |
| `openWithOps` + `onSessionIPAssigned` (`mode tbf`) | -> | Installs download VPP shaper (`ze_shaper`) + upload VPP policer (`policerRates`) before forwarding opens | `TestVPPShaperSessionLifecycleAndAtomicRollback` |
| `authradius` CoA -> `request pppoe rate` (`prepareRateLocked`) | -> | Applies download shaper + upload policer change atomically or rolls back both on partial failure | `TestCoAShaperModeTBFTransactionAndRollback` |
| Adjacency deletion / interface down / cross-worker handoff | -> | Flushes queued packets on `adj_delegate` delete & admin-down and drops stale generation frames | `test_ze_shaper_adj_delete_and_generation_isolation` |
| `show subscriber <id> \| extensive` | -> | Invokes `"show subscriber detail"` `"shaper"` enricher to render per-session queued/sent/drop counters | `TestSubscriberDetailShaperEnricherAndAggregateMetrics` |

## Lab validation (Step 1: A-1 to A-4 and A-6)

Step 1 was executed on `Rex Claude` (`Linux 7.4.0-ze x86_64`) against FD.io VPP `v26.06-release` (`c3200b88dc46bd380f00a49ca3392a102cc1980b`) with all `third_party/vpp-patches-v26.06/` root and `ze/` patches applied cleanly (`--fuzz=0`), using unprivileged `NET_ADMIN` Docker containers (`ze-vpp-deployment`) and `/dev/ppp`. No product code was modified.

### A-1: Output features on `pppoe_session` (`validated`)

- **Source (`src/vnet/ip/ip4_forward.c`, `src/vnet/ip/ip6_forward.c`, `src/plugins/pppoe/pppoe.c`, `src/plugins/policer/policer_node.c`, `src/plugins/policer/police_inlines.h`):** `pppoe_update_adj` installs midchain adjacencies built by `pppoe_build_rewrite` (14 B Ethernet + optional 4 B 802.1Q VLAN tag + 6 B PPPoE + 2 B PPP protocol = 22 B untagged or 26 B tagged) with `pppoe_fixup` and stacks them on `interface_tx_dpo_add_or_lock` for `encap_if_index`. Before `ip4_rewrite_inline` (`ip4-midchain`) or `ip6_rewrite_inline` (`ip6-midchain`) writes the rewrite, it advances `current_data` back by `-rw_len`, records `vnet_buffer(b)->ip.save_rewrite_length = rw_len`, sets `vnet_buffer(b)->sw_if_index[VLIB_TX]`, and calls `vnet_feature_arc_start_w_cfg_index` on `ip4-output` / `ip6-output`. When `policer-output` runs, `policer_police` measures `vlib_buffer_length_in_chain(vm, b)` (`policer_l2_overhead` returns `0` on `VLIB_TX`).
- **Live trace (`show trace` and `show policer`):** Injecting one 48 B IPv4 UDP packet and one 64 B IPv6 UDP packet over `host-veth-core` (`af-packet-input`) to `pppoe_session0` with `policer output name dl` enabled produced:
  - IPv4: `af-packet-input -> ethernet-input -> ip4-input -> ip4-lookup -> ip4-midchain -> policer-output -> tunnel-output -> host-veth-dp-output -> host-veth-dp-tx` (`length 70`).
  - IPv6: `af-packet-input -> ethernet-input -> ip6-input -> ip6-lookup -> ip6-midchain -> policer-output -> tunnel-output -> host-veth-dp-output -> host-veth-dp-tx` (`length 86`).
  - `show policer` counted `conform 2 packets, 156 bytes` (`70 + 86 = 156`), confirming both families hit `ip4-output`/`ip6-output` with the 22 B rewrite already accounted in buffer length.
- **Design implication:** The shaper must subtract `vnet_buffer(b)->ip.save_rewrite_length` (never a fixed constant `22`, because VLAN-tagged access adds 4 bytes) when charging the token bucket so IP-layer shaping matches the Linux kernel `tbf` plane.

### A-2: `"down"` before free under worker barrier (`validated`, handoff caveat confirmed)

- **Source (`src/plugins/pppoe/pppoe.c`, `src/vlibapi/api_shared.c`, `src/vlib/cli.c`, `src/vnet/interface.c`, `src/vlib/main.c`, `src/vlib/threads.h`):** In `vnet_pppoe_add_del_session` (delete branch), VPP runs `pppoe_ze_retire_interface` (detaching features and policer bindings), `pppoe_ze_routes_forget`, `vnet_reset_interface_l3_output_node`, and `vnet_sw_interface_set_flags(vnm, t->sw_if_index, 0)` (which clears `VNET_SW_INTERFACE_FLAG_ADMIN_UP` and runs `admin_up_down_function` callbacks inside `vnet_sw_interface_set_flags_helper`) BEFORE setting `VNET_SW_INTERFACE_FLAG_HIDDEN`, pushing `t->hw_if_index` onto `free_pppoe_session_hw_if_indices`, clearing `session_index_by_sw_if_index`, removing the session FIB route, and returning `t` via `pool_put`. Both `pppoe` and `pppoe_ze_*` API handlers register with `is_mp_safe = 0`, so `msg_handler_internal` holds `vl_msg_api_barrier_sync()` -> `vlib_worker_thread_barrier_sync()` across the delete (CLI commands likewise hold worker barrier sync). Note that `vnet_pppoe_del_session` (unused patch `0013` auto-discovery path) deletes the HW interface instead of recycling `free_pppoe_session_hw_if_indices`, also after `"down"`.
- **Handoff interaction (`vlib_main_or_worker_loop` / `vlib_worker_thread_barrier_check`):** Workers check the barrier flag at the top of the main loop before calling `vlib_frame_queue_dequeue`. Frames already queued to another worker via `vlib_buffer_enqueue_to_thread` before the barrier stay in the lockless ring until after barrier release. Therefore, the worker barrier makes `"down"` + cleanup atomic with active nodes, while the per-shaper generation counter remains necessary to drop stale handoff frames after barrier release.
- **Live 2-worker churn (`workers 2`):** Under continuous IPv4 flood across `host-veth-c0` (`vpp_wk_0`) and `host-veth-c1` (`vpp_wk_1`), 25 `create pppoe session` / `policer output` / `down` / `unapply` / `del` cycles plus a delete with `policer-output` still attached kept `vpp_main` PID `85` unchanged, exercised `policer-output-handoff` (`1216` vectors on `vpp_wk_0`), `policer-output` (`2436` vectors on `vpp_wk_1`), and `tunnel-output` (`1765` vectors on `vpp_wk_1`), policed `1714` conform (`209,108` B) and `722` violate (`88,084` B) packets (122 B/pkt = 100 B IP + 22 B rewrite), and reused `sw_if_index 5` cleanly for the next session with zero residual output features.

### A-3: Live session adjacency stability (`invalidated`)

- **Source (`src/vnet/fib/fib_path.c`, `src/vnet/adj/adj.c`, `src/vnet/adj/adj_nbr.c`, `src/vnet/adj/adj_midchain_node.c`):** Because `pppoe_hw_class` sets `VNET_HW_INTERFACE_CLASS_FLAG_P2P`, `fib_path.c` maps both interface routes and explicit-next-hop routes via `pppoe_session` to a single zero-NH adjacency per `(proto, link, sw_if_index)` via `adj_nbr_add_or_lock(..., &zero_addr, sw_if_index)`, then immediately calls `adj_unlock(ai)`. IPv4 and IPv6 maintain independent `adj_index` allocations (`VNET_LINK_IP4` vs `VNET_LINK_IP6`). When all routes and addresses for one family are withdrawn while the session stays UP (as in `session_routes.go` `RemoveAddress` / `withdrawFamily`), `fib_node_unlock` drops locks to zero and `adj_last_lock_gone` calls `adj_delegate_adj_deleted(adj)`, acquires `vlib_worker_thread_barrier_sync`, and frees that `adj_index`.
- **Live lab (`pppoe_session0` with `disable-fib`, matching `session.go`):** With IPv4 (`10.0.0.2/32`) and IPv6 (`2001:db8:1::2/128` plus `2001:db8:abcd::/48 via fe80::2`), `pppoe_session0` held IPv4 `[@5]` and IPv6 `[@6]`. Deleting `2001:db8:abcd::/48` left `[@6]` active. Deleting the last IPv6 route (`2001:db8:1::2/128`) while `pppoe_session0` remained UP freed `[@6]` (`[@5]` stayed active). Creating `pppoe_session1` and adding `2001:db8:9::2/128` immediately reused **`[@6]`** for `pppoe_session1`. Re-adding `2001:db8:1::2/128` on still-live `pppoe_session0` allocated a new index **`[@7]`**. (Changing MTU `9000 -> 1400` and bouncing underlay `host-veth-dp` down/up preserved `[@5]` and `[@7]`.)
- **Design implication:** Flushing queues only on interface `"down"` is insufficient for dual-stack sessions. If `pppoe_session0` drops IPv6 while IPv4 stays up, held IPv6 packets in the shaper queue retain `adj_index = 6` and, if `pppoe_session1` claims `[@6]`, would transmit to `pppoe_session1`. The shaper plugin must also invalidate/flush queued buffers for a deleted `adj_index` (for example via an `adj_delegate_adj_deleted` / adjacency-deletion hook synchronized across workers, or explicit family flush before FIB route removal).

### A-4: Direct dispatch from delayed release node (`validated` with `tunnel-output` target)

- **Source (`src/vnet/ip/ip4_forward.c`, `src/vnet/ip/ip6_forward.c`, `src/vnet/interface.c`, `src/vnet/feature/feature.c`, `src/vnet/config.c`, `src/vnet/adj/adj_midchain_node.c`):** Although `VNET_FEATURE_ARC_INIT` for `ip4-output` and `ip6-output` declares `.last_in_arc = "interface-output"`, `vnet_pppoe_add_del_session` calls `vnet_set_interface_l3_output_node(vnm->vlib_main, sw_if_index, (u8 *) "tunnel-output")`, overriding the per-interface end node to `"tunnel-output"` (sibling of `"adj-midchain-tx"`). Calling `vnet_feature_get_end_node(arc_index, sw_if_index)` therefore returns `"tunnel-output"` while the session is active (until `vnet_reset_interface_l3_output_node` restores `"interface-output"` on delete). Both `ip4-midchain` and `ip6-midchain` have already prepended the rewrite, set `sw_if_index[VLIB_TX]`, and executed `pppoe_fixup` before `ip4-output`/`ip6-output` features run. `adj_midchain_tx_inline` (`tunnel-output`) reads only `vnet_buffer(b)->ip.adj_index[VLIB_TX]`, stacks onto `adj->sub_type.midchain.next_dpo`, and updates `VNET_INTERFACE_COUNTER_TX` for `adj->rewrite_header.sw_if_index`.
- **Live trace:** Both IPv4 and IPv6 traces stepped directly from `policer-output` (`next 2`) into `tunnel-output` and then `host-veth-dp-output`, never entering `interface-output`. Because the timed release node runs outside the output feature arc's feature-to-feature config table, it maps the node index returned by `vnet_feature_get_end_node` (namely `tunnel-output`) via `vlib_node_add_next` and verifies both session generation (`A-2`) and live adjacency validity (`A-3`) before enqueuing.

### A-6: Kernel `tbf` on `pppN` byte accounting (`validated`)

- **Ze source (`internal/plugins/traffic/netlink/translate_linux.go`) and kernel lab (`Linux 7.4.0-ze x86_64`, `ppp0` via `/dev/ppp` `PPPIOCNEWUNIT`, `addr_len 0`, `mtu 1500`):** Ze installs an unpadded root `netlink.Tbf` (`Rate = RateBps/8`, `Limit = max(rate, 2048)`, 125 ms `Buffer`) with no link-layer `overhead`. Across four fresh `tc qdisc add dev ppp0 root tbf rate 800kbit burst 1600 limit 400000` trials:
  - IPv4 48 B (`N = 2000`, 20 B IP4 + 8 B UDP + 20 B payload): `tc -s qdisc` reported `Sent 96000 bytes 2000 pkt` (`48.000 bytes/pkt`, `0.9514 s`, effective IP rate `807.3 kbps`).
  - IPv4 32 B (`N = 3000`, 20 B IP4 + 8 B UDP + 4 B payload): `Sent 96000 bytes 3000 pkt` (`32.000 bytes/pkt`, `0.9497 s`, effective IP rate `808.7 kbps`).
  - IPv6 64 B (`N = 2000`, 40 B IP6 + 8 B UDP + 16 B payload): `Sent 128000 bytes 2000 pkt` (`64.000 bytes/pkt`, `1.2688 s`, effective IP rate `807.0 kbps`).
  - IPv4 1400 B (`N = 100`, 20 B IP4 + 8 B UDP + 1372 B payload): `Sent 140000 bytes 100 pkt` (`1400.000 bytes/pkt`, `1.3854 s`, effective IP rate `808.4 kbps`).
- **Design implication (`Choices for Thomas` C-1 to C-4):** Subtracting `vnet_buffer(b)->ip.save_rewrite_length` in VPP matches Linux kernel `pppN` `tbf` IP-byte accounting cleanly across both IPv4 and IPv6, keeping C-2's cross-plane burst semantics consistent; C-1, C-3, and C-4 are settled alongside C-2 in `Choices for Thomas`.

## Acceptance Criteria
| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A TCP download far above a rate of 20 Mbit/s | The customer receives the rate, measured over 10 seconds, within the tolerance set at design | A burst up to the configured burst |
| AC-2 | A short burst above the rate that fits in the queue | Every packet arrives, later | None: a drop here is policing |
| AC-3 | More traffic than the queue holds | New packets are dropped and counted as "queue full". The delay stays below the queue time | Excess tail packets beyond `queue-time` or per-session packet cap are dropped |
| AC-4 | One flow, received by several workers | Packets arrive in the order they were sent | None: all packets for a subscriber serialize through one owning worker |
| AC-5 | IPv4 and IPv6 together | Both share one rate | None: both address families feed the session's single download token bucket |
| AC-6 | A CoA halves the rate during a download | The new rate holds within the queue time. No packet is lost by the change | Drops because the shorter queue is full |
| AC-7 | A CoA fails for upload after download was applied | Both old rates are active again, and the CoA is refused | None: failed partial apply rolls back both directions before committing |
| AC-8 | A session ends with a full queue, and the next customer gets the same interface | The next customer receives no packet of the first, and has only their own rate | None: queued packets flush under barrier sync and late handoff frames mismatch generation |
| AC-9 | Many sessions come and go under load | VPP keeps its process ID. Every buffer comes back | None: zero buffer leaks across repeated churn cycles |
| AC-10 | Many full queues, more than the buffer share allows | Drops are counted as "share used up". Customers below their rate, and other traffic, lose nothing | Tail drops on full-queue flows exceeding `buffer-share` (`25%` default) |
| AC-11 | 10,000 idle shaped sessions | Forwarding throughput and worker CPU utilization match 10,000 unshaped sessions, with idle subscribers unscheduled on the timing wheel and zero measurable extra worker load | None: unqueued sessions remain unscheduled in the timed wheel |
| AC-12 | `htb` with the VPP backend | Refused at commit (`validatePPPoEPolicyMode`), session install, and RADIUS CoA (`407`), naming the backend and `tbf`/`policer` | `tbf` and `policer` remain accepted |
| AC-13 | `vpp memory buffers` too few for configured `queue-time`, `buffer-share`, and expected output rate | Commit and `ze doctor` (`doctor-vpp-shaper-buffers`) emit a warning naming the exact calculated buffer count needed (`set vpp memory buffers <N>`), while VPP still starts and honors `vpp-host-tuning.md` override/silence rules; `buffers == 0` stays refused at commit | Explicitly silenced/overridden host-tuning warnings stay suppressed per `docs/architecture/vpp-host-tuning.md` |
| AC-14 | `mode tbf` configured at the same rate on kernel and VPP | Both planes derive the identical shared short burst from `traffic.ShaperBurstBytes(rateBps)` (`10 ms` window, `2048 B` minimum floor) | None: zero burst divergence between planes |
| AC-15 | Dual-stack session drops IPv6 routes while IPv4 stays UP (`A-3`) and another session reuses the freed IPv6 `adj_index` | Held IPv6 packets for the withdrawn adjacency are flushed immediately via `adj_delegate` before the `adj_index` is recycled; IPv4 shaping continues undisturbed | Already-transmitted packets in hardware NIC queues |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures `policy shaper sub-20m { mode tbf; download-rate 20mbit; upload-rate 5mbit; }` on VPP PPPoE | Commit gate -> `vpp-pppoe` startup loads `ze_shaper_plugin.so` + `policer_plugin.so` -> `ze_shaper` queues download and `policer` polices upload | `test/vpp/vpp-subscriber-shaping.ci` |
| 2 | Sends RADIUS CoA changing download/upload rate (or selects incompatible `htb`) | `authradius` -> `request pppoe rate` -> dual `Apply`/`Commit` or atomic `Rollback`; `htb` returns `CoA-NAK` `407` | `test/pppoe/pppoe-vpp-shaper-commit-gates.ci` |
| 3 | Inspects `show subscriber <id> \| extensive` and Prometheus metrics | `"shaper"` enricher adds per-session queued/sent/drop counters; Prometheus exposes aggregate counters with no subscriber labels | `TestSubscriberDetailShaperEnricherAndAggregateMetrics` |

## TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestVPPSubscriberShaperCommitGatesAndBufferWarning` (`internal/component/l2tp/pppoe`, `internal/component/vpp`) | `mode tbf` and `mode policer` accepted, `mode htb` refused, out-of-range `queue-time`/`buffer-share` refused, under-sized `buffers` emits exact `doctor-vpp-shaper-buffers` warning without blocking VPP start | |
| `TestPPPoEVPPShaperStartupFeatureAndDoctor` (`internal/component/l2tp/plugins/pppoe-vpp`, `internal/le/build/vpp`) | `RegisterStartupFeature("pppoe-shaper", ...)` enables `ze_shaper_plugin.so`, checks API messages, and `TestBundlePluginListMatchesDeclarations` passes | |
| `TestVPPShaperSessionLifecycleAndAtomicRollback` (`internal/component/l2tp/pppoe/dataplane/vpp`, `internal/component/l2tp/subscriber`) | Session open creates download shaper + upload policer (`tbf`), Form 1 reconciles owned indices, Form 2 retires exited VPP, close quarantines features before delete | |
| `TestCoAShaperModeTBFTransactionAndRollback` (`internal/component/l2tp/plugins/authradius`, `internal/component/l2tp/pppoe`) | `request pppoe rate` carries `ModeTBF` cleanly, rolls back download shaper when upload policer fails, refuses `ModeHTB` with `407` | |
| `TestSharedShortShaperBurstMatchesAcrossPlanes` (`internal/component/traffic`, `internal/plugins/traffic/netlink`, `internal/component/l2tp/pppoe/dataplane/vpp`) | Kernel `QdiscTBF` and VPP `tbf` consume identical `traffic.ShaperBurstBytes(rateBps)` (`10 ms` window, `2048 B` floor) | |
| `TestSubscriberDetailShaperEnricherAndAggregateMetrics` (`internal/component/l2tp/pppoe/dataplane/vpp`) | `show subscriber <id> \| extensive` returns per-session shaper stats; Prometheus registers aggregate counters only | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `vpp.shaper.queue-time` | `5..500 ms` (default `50`) | `500 ms` | `4 ms` refused | `501 ms` refused |
| `vpp.shaper.buffer-share` | `5..75 %` (default `25`) | `75 %` | `4 %` refused | `76 %` refused |
| `ShaperBurstBytes(rateBps)` | `>= 2048 B` (`10 ms` window) | `< math.MaxUint32` | `0` returns `2048 B` floor | `>= math.MaxUint32` rejected |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| Commit gates, CoA `htb` refusal, and buffer warning | `test/pppoe/pppoe-vpp-shaper-commit-gates.ci` | Verifies `tbf` accepted on VPP PPPoE, `htb` refused at commit and CoA, `vpp shaper` YANG bounds, and `ze doctor` warning on small `vpp memory buffers` | |
| VPP subscriber download shaping & lifecycle | `test/vpp/vpp-subscriber-shaping.ci` | Real VPP PPPoE session with `mode tbf` verifies download TCP throughput shaping, upload policing, CoA rate change/rollback, adjacency-delete safety, `show subscriber \| extensive`, and clean teardown | |
| Real VPP plugin C unit suite & known-host perf | `third_party/vpp-patches-v26.06/` + `./le test deployment vpp-pppoe` | VPP test framework proves rate, order, generation isolation, buffer-share cap, `adj_delegate` flush; known-host load test validates `A-5`, `A-7`, and `AC-11` (10,000 idle sessions) | |

### Interop Tests (Scope: plugin)
None (internal VPP dataplane mechanism; PPPoE/RADIUS wire protocols follow existing `pppoe` interop suite).

## Subsystems changed
- `third_party` - Apache-2.0 (`C-4(a)`) VPP subscriber download shaper plugin (`ze_shaper_plugin.so` under `third_party/vpp-patches-v26.06`) with ownership token (`ze/0103`), `ip4-output`/`ip6-output` hooks subtracting `save_rewrite_length`, `tunnel-output` timed release, admin-down + `adj_delegate` flush, generation counter, `bundle-plugins.txt`, Dockerfiles, and `README.md`.
- `internal/le/build/vpp` - Register `ze_shaper` API JSON in `binapi-generator` pipeline (`api.go`, `api_recipe.go`) and update bundle plugin verification.
- `internal/component/l2tp/pppoe/dataplane/vpp` - Generated shaper `binapi/`, shaper API client, unified download-shaper + upload-policer owner/transaction beside `policerRates`, Form 1/Form 2 reconciliation, `"show subscriber detail"` `"shaper"` enricher, and aggregate metrics.
- `internal/component/l2tp/plugins/pppoe-vpp` - Register `pppoe-shaper` startup feature (`ze_shaper_plugin.so`) and `doctor-vpp-pppoe-shaper-plugin`.
- `internal/component/l2tp/pppoe` - Admit `ModeTBF` beside `ModePolicer` on VPP (keeping `ModeHTB` refused) in commit gate, session rate install, and local rate transaction.
- `internal/component/l2tp/plugins/authradius` - Admit `ModeTBF` beside `ModePolicer` for `request pppoe rate` in `coa.go` (keeping `ModeHTB` refused with `407`).
- `internal/component/l2tp/subscriber` - Carry `coreshaper.Mode` on sealed `Rates` in `rate_policy.go`.
- `internal/component/traffic` - Add shared `ShaperBurstBytes(rateBps uint64) uint64` (`10 ms`, `2048 B` floor) in `model.go` under `C-2(a)`.
- `internal/plugins/traffic/netlink` - Update kernel `QdiscTBF` in `translate_linux.go` to call `traffic.ShaperBurstBytes` under `C-2(a)`.
- `internal/component/vpp` - Add `vpp { shaper { queue-time; buffer-share; } }` in `ze-vpp-conf.yang` (`50 ms` / `25%` defaults per `C-1(a)`, `C-3(a)`), parser, startup forwarding, and `doctor-vpp-shaper-buffers` warning honoring `vpp-host-tuning.md`.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/vpp/yang/ze-vpp-conf.yang` (`container shaper { leaf queue-time; leaf buffer-share; }`) |
| YANG validation constraints | Yes | `range "5..500"` on `queue-time` (default `50`), `range "5..75"` on `buffer-share` (default `25`) in `ze-vpp-conf.yang` |
| YANG custom validators | No | Existing `validateRateSupportGate` (`pppoe`) and VPP config validator suffice; no new leaf completion needed |
| CLI commands/flags | Yes | Reuses `show subscriber \| extensive` via existing `"show subscriber detail"` enricher (`internal/component/l2tp/subscriber/cmd/subscriber.go`) |
| CLI grammar (keyword before value) | N-A | No new CLI command verb or syntax added |
| Editor autocomplete | Yes | Automatic for new numeric YANG leaves under `vpp shaper` |
| Functional test for new RPC/API | Yes | `test/pppoe/pppoe-vpp-shaper-commit-gates.ci` and `test/vpp/vpp-subscriber-shaping.ci` |
| Pipe completeness | N-A | `show subscriber` already routes through daemon pipeline and `show.Enrich` |
| Env var registration | N-A | No new environment variable added; reuses `vpp-host-tuning.md` override semantics |
| Doctor check for runtime dependencies | Yes | `doctor-vpp-pppoe-shaper-plugin` (`internal/component/l2tp/plugins/pppoe-vpp/startup.go`) and `doctor-vpp-shaper-buffers` (`internal/component/vpp/register_doctor_codes.go`) |
| Doctor code per problem class | Yes | Missing/incompatible `ze_shaper_plugin.so` and under-sized VPP buffers each get dedicated registered doctor codes |
| Prometheus counters/metrics | Yes | Aggregate shaper counters (packets sent, drops by cause: queue-full, share-used-up, handoff-behind; zero per-subscriber labels) via `metrics.Registry` |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP family change |

### Documentation Update Checklist
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/pppoe-access.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/vpp.md`, `docs/guide/configuration.md` (`vpp shaper` leaves) |
| 3 | CLI command added/changed? | No | `show subscriber \| extensive` gains optional fields; documented in `docs/guide/pppoe.md` / `docs/guide/vpp.md` |
| 4 | API/RPC added/changed? | No | Internal `request pppoe rate` admits `tbf` cleanly without new public RPC syntax |
| 5 | Plugin added/changed? | Yes | `docs/guide/vpp.md` (`ze_shaper_plugin.so`), `docs/guide/pppoe.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/pppoe.md`, `docs/guide/vpp.md`, `docs/guide/l2tp.md`, `docs/guide/traffic-control.md` (kernel TBF burst update) |
| 7 | Wire format changed? | No | Scope is `plugin`; internal VPP binary API only |
| 8 | Plugin SDK/protocol changed? | No | Uses existing internal `request pppoe rate` and VPP binary API patterns |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | Not an RFC protocol change |
| 10 | Test infrastructure changed? | Yes | `internal/le/test/deployment/vpppppoe/` (`product-shaper` action if added) |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Checked `docs/comparison.md` and `website/compare/`; no row changes |
| 12 | Internal architecture changed? | Yes | `docs/architecture/l2tp/bng-5-pppoe.md`, `docs/architecture/l2tp/subscriber-session-model.md`, `docs/architecture/vpp-host-tuning.md`, `third_party/vpp-patches-v26.06/README.md` |
| 13 | Route metadata keys added/changed? | N-A | No route metadata change |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md`, `docs/architecture/l2tp/l2tp-10-metrics.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | Update `vpp shaper` / `pppoe-shaper` inventories in docs if listed |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Checked via `./le spec citation anchors`: update affected pages `features/pppoe-access.md`, `docs/guide/{pppoe,vpp,l2tp,traffic-control}.md`, `docs/architecture/{l2tp/bng-5-pppoe,l2tp/subscriber-session-model,vpp-host-tuning}.md`, and `third_party/vpp-patches-v26.06/README.md`; other shared-directory anchors (`traffic/`, `vpp/`, `api/`, `core-design.md`) remain unaffected |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/pppoe.md` and `docs/guide/vpp.md` currently say PPPoE VPP supports `mode policer` only and refuses `tbf` |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/pppoe-access.md` | Currently states VPP PPPoE limits rates only with policers and refuses `mode tbf` | Phase 5: Docs |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/pppoe.md`, `docs/guide/vpp.md`, `docs/guide/l2tp.md`, `docs/guide/traffic-control.md` | `pppoe.md`/`vpp.md`/`l2tp.md` state VPP PPPoE only runs `mode policer` and refuses `tbf`; `traffic-control.md` references old `125ms` kernel `tbf` burst | Phase 5: Docs |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: rg -n 'shaper\|tbf\|policer' website/` | Website guides link only to `pppoe/` overview (`website/guides/index.md` checked) | N-A |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: rg -n 'shaper\|tbf\|policer' docs/comparison.md website/compare/` | No comparison row names VPP subscriber shaping vs policing | N-A |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `none: ls ../wiki/ checked (no pppoe/vpp shaper wiki page)` | No wiki page affected | N-A |

## Design presentation

### What changes

VPP PPPoE subscribers configured with `policy shaper <name> { mode tbf; ... }`
(or receiving direct RADIUS speeds without an explicit `mode policer` policy)
now get queued download shaping at the subscriber's rate via a new Apache-2.0
VPP output-feature plugin (`ze_shaper_plugin.so`) running on `ip4-output` and
`ip6-output`, while keeping upload policed by `policer_plugin.so` and keeping
`mode policer` available when policing in both directions is requested. Both
kernel `tbf` and VPP `tbf` share one short burst function (`ShaperBurstBytes`,
10 ms window with a 2048-byte floor), and VPP bounds queue memory using operator-configurable
`vpp shaper queue-time` (default 50 ms) and `buffer-share` (default 25%).

### Before and after

1. **VPP subscriber download rate (`mode tbf`):**
   - Before: Commit and RADIUS CoA refuse `mode tbf` on VPP PPPoE; `policer-output` drops excess download bursts instead of queueing them, degrading TCP throughput.
   - After: Commit and CoA accept `mode tbf` (while still refusing `mode htb`); `ze_shaper_plugin.so` queues short bursts on the subscriber's owning worker, releases due packets from a timed wheel straight to `tunnel-output`, flushes safely on interface admin-down or adjacency deletion (`A-3`), and drops cross-worker late frames by generation counter (`A-2`).
2. **Cross-plane TBF burst consistency (`C-2(a)`):**
   - Before: Kernel `QdiscTBF` used a 125 ms burst while VPP policers used 100 ms (`PolicerBurstBytes`).
   - After: Both kernel `tbf` and VPP `tbf` share `traffic.ShaperBurstBytes(rateBps)` (10 ms window, 2048-byte floor).
3. **Buffer protection & diagnostics (`C-1(a)`, `C-3(a)`):**
   - Before: No VPP queue budget existed.
   - After: `vpp shaper` defaults (`50 ms` queue time, `25%` buffer share) cap queue growth so unshaped and below-rate customers never starve; insufficient `vpp memory buffers` triggers `doctor-vpp-shaper-buffers` warnings with the calculated requirement while still starting VPP (`docs/architecture/vpp-host-tuning.md`).

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep the policer with a larger burst | It still drops instead of queueing |
| Give each packet a departure time and keep one timer wheel of packets | Less code and no queue for each subscriber. But a rate change cannot move packets already placed, and priorities or short queues could not follow. It is the fallback if the chosen design proves too slow |
| Split the rate over the workers | One download on one worker would get only a part of the rate |
| One shared queue with a lock | Every worker would wait for the others |
| A node that polls all the time, as VPP's delay simulator does | It costs time on every loop. It is the fallback if the timed node is not even enough |
| Send downloads through the Linux kernel shaper | It removes the reason to use VPP |
| The hardware interface of VPP | No driver supports it yet |
| Carry another project's plugin | Clean room, Thomas, 2026-12-29 |

### Documents departed from

none

### Choices for Thomas
| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Queue time | (a) 50 ms by default, set by the operator (`vpp shaper queue-time`, range `5..500`); (b) 100 ms; (c) one second as on the kernel, which needs far more buffers | **Option (a) chosen** (Thomas approval, 2026-12-31) |
| C-2 | Burst | (a) One short value (`ShaperBurstBytes`, `10 ms` window with `2048 B` floor) shared by both kernel `tbf` and VPP `tbf`; (b) 125 ms as on the kernel today, which sends large bursts to the access network | **Option (a) chosen** (Thomas approval, 2026-12-31) |
| C-3 | Share of buffers for all queues | (a) One quarter (`25%`) by default, set by the operator (`vpp shaper buffer-share`, range `5..75`); (b) one half | **Option (a) chosen** (Thomas approval, 2026-12-31) |
| C-4 | Licence of the plugin | (a) VPP's Apache-2.0 licence (`third_party/vpp-patches-v26.06/LICENSE`), so it can be offered to FD.io; (b) Ze's licence | **Option (a) chosen** (Thomas approval, 2026-12-31) |

## Implementation Steps

1. **Phase: Shared Policy, Mode Gating, Burst Helper & `vpp shaper` Config Wiring (MANDATORY FIRST)**
   - Add `traffic.ShaperBurstBytes` (`10 ms`, `2048 B` floor) and update kernel `QdiscTBF`; extend `subscriber.Rates` with `coreshaper.Mode`; add `vpp { shaper { queue-time; buffer-share; } }` in `ze-vpp-conf.yang`, `config.go`, and `doctor-vpp-shaper-buffers`; admit `ModeTBF` in `pppoe` (`backend_gate.go`, `subsystem.go`, `rate_transaction.go`) and `authradius` (`coa.go`), keeping `ModeHTB` refused; register `"pppoe-shaper"` (`ze_shaper_plugin.so`) in `pppoe-vpp/startup.go` and `bundle-plugins.txt`.
   - Tests: `TestVPPSubscriberShaperCommitGatesAndBufferWarning`, `TestPPPoEVPPShaperStartupFeatureAndDoctor`, `TestSharedShortShaperBurstMatchesAcrossPlanes`, `test/pppoe/pppoe-vpp-shaper-commit-gates.ci`.
2. **Phase: Apache-2.0 VPP Plugin (`ze_shaper_plugin.so`) & GoVPP `binapi` Generation**
   - Build VPP plugin (single-worker FIFO token bucket, `save_rewrite_length` subtraction, timed wheel dispatch to `vnet_feature_get_end_node` `tunnel-output`, `queue-time` + packet limit + per-worker `buffer-share` cap, per-shaper generation counter, `admin_up_down_function` + `adj_delegate_adj_deleted` flush, ownership token matching `ze/0103`), add `workers` cross-worker handoff (`vlib_buffer_enqueue_to_thread`), update `third_party/vpp-patches-v26.06/` + `internal/le/build/vpp`, and generate `binapi/`.
   - Tests: VPP plugin C unit tests covering rate, FIFO order, limits, session teardown, generation check, and `adj_delegate` deletion (`A-3`).
3. **Phase: VPP Dataplane Owner, Atomic Dual Transaction, Show & Aggregate Metrics**
   - Add Go shaper client + rate owner beside `policerRates` in `internal/component/l2tp/pppoe/dataplane/vpp`, wire atomic dual `Prepare`/`Apply`/`Commit`/`Rollback` for `mode tbf` alongside existing `policer` pair, add Form 1 reconciliation + Form 2 exit retirement, register `"show subscriber detail"` `"shaper"` enricher, and export aggregate Prometheus counters (no customer labels).
   - Tests: `TestVPPShaperSessionLifecycleAndAtomicRollback`, `TestCoAShaperModeTBFTransactionAndRollback`, `TestSubscriberDetailShaperEnricherAndAggregateMetrics`.
4. **Phase: Live VPP Integration, Known-Host Load Proof & Docs**
   - Run `test/vpp/vpp-subscriber-shaping.ci` and Rex Claude real-VPP PPPoE lab proving AC-1..AC-15 (including `A-5`, `A-7`, and `AC-11` 10,000 idle sessions).
   - Update `features/pppoe-access.md`, `docs/guide/{pppoe,vpp,l2tp,traffic-control}.md`, `docs/architecture/{l2tp/bng-5-pppoe,l2tp/subscriber-session-model,vpp-host-tuning}.md`, and `third_party/vpp-patches-v26.06/README.md`; run `./le doc check all`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Clean-room compliance | Zero non-VPP/non-Ze external implementation influence; Apache-2.0 headers on new VPP C files |
| `A-3` adjacency safety | Both interface down and `adj_delegate` deletion flush held packets so IPv6 withdrawal on live session never hits a recycled adjacency |
| `A-2` handoff safety | Generation counter checked on owner worker drops pre-barrier cross-worker handoff frames on recycled `sw_if_index` |
| Two-direction atomicity | Failed upload policer rolls back download shaper (and vice versa); CoA leaves prior rates active |
| `vpp-host-tuning.md` alignment | Insufficient `vpp memory buffers` warns (`doctor-vpp-shaper-buffers`) with needed count and never refuses VPP start |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Shared Go packages (`traffic`, `netlink`, `subscriber`, `pppoe`, `pppoe-vpp`, `authradius`, `vpp`) | `./le test unit pkg path ./internal/component/traffic path ./internal/plugins/traffic/netlink path ./internal/component/l2tp/subscriber path ./internal/component/l2tp/pppoe path ./internal/component/l2tp/plugins/pppoe-vpp path ./internal/component/l2tp/plugins/authradius path ./internal/component/vpp` |
| VPP patch bundle, `binapi`, and Go dataplane | `./le test unit pkg path ./internal/le/build/vpp path ./internal/component/l2tp/pppoe/dataplane/vpp` + Rex Claude VPP build & plugin tests |
| Functional & deployment proofs | `test/pppoe/pppoe-vpp-shaper-commit-gates.ci`, `test/vpp/vpp-subscriber-shaping.ci`, and Rex Claude real-VPP deployment proof (`AC-1..AC-15`) |
| Documentation | `./le doc check all` |
