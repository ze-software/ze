# Spec: vpp-embedded-runtime-deferred-proofs -- live counterfactual patch proofs, DPDK baseline, and release-gate re-admission for VPP

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Post-release deferred proofs and evidence-gate re-admission split out at closure of `spec-vpp-embedded-runtime` so only unexecuted real-hardware/release-gate items remain open |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-28 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Complete the remaining post-release verification and release-gate admission work split out when `spec-vpp-embedded-runtime` closed:

1. **Release-evidence gate re-admission (former AC-23):** Re-admit `vpp-deployment` (`./le test deployment vpp`) into the mandatory stable category list (`internal/le/verify/evidence/` and `spec-release-evidence-gate` / `spec-release-distribution`) and re-admit the `vpp` functional suite into `functional-extra` (`internal/le/test/functional/suites.go`) in the release that ships Ze's VPP, and record green stable evidence on a capable host.
2. **Container least-privilege VPP proof (former AC-22, handed off from `spec-lab-containers-least-privilege` AC-7):** Run `vpp-iface-test` and `vpp-test` (`./le test deployment vpp`) inside the unprivileged Docker container grants on a host running Ze's kernel (or with the built amd64 runtime kernel cache).
3. **Explicit non-loopback DPDK + hugepages performance baseline (former AC-27(3)):** Execute and record one explicit non-loopback `startup.conf` DPDK forwarding measurement under hugepages to complement the emulated-IOMMU QEMU `vpp-unit` forwarding proof.
4. **Counterfactual live proofs for ported VPP v26.06 patches `0107` and `0108` (former AC-28 and AC-29):** Patches `0107` (`third_party/vpp-patches-v26.06/ze/0107-dpdk-cap-mtu-to-driver-max.patch`) and `0108` (`third_party/vpp-patches-v26.06/ze/0108-linux-cp-retain-netlink-state-on-failed-resync.patch`) are ported and compiled into VPP v26.06; run live red-vs-green counterfactual container/NIC proofs on capable hardware to retire the two owned journal rows below.

## Required Reading

### Architecture Docs
- [ ] `docs/research/vpp-deployment-reference.md` - VPP deployment, bundle, and patch design decisions
- [ ] `docs/architecture/vpp-host-tuning.md` - DPDK hugepages and resource warnings
- [ ] `docs/architecture/testing/ci-format.md` - Release evidence suites and deployment proof conventions

## Current Behavior (MANDATORY)

**Source files read:** (to be populated during `/ze-spec` design phase)
- [ ] `third_party/vpp-patches-v26.06/README.md` - Ported v26.06 patch series including `0107` and `0108`
- [ ] `internal/le/test/functional/suites.go` - Declares `suiteVpp` outside `Gating` and `functional-extra`
- [ ] `internal/le/verify/evidence/evidence.go` - Stable release evidence runner

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Deployment VPP proof harness | `internal/le/test/deployment/actions.go` (`TestVPPBundle` / `vpp-iface-test`) | Exercises real VPP containers on Docker | Extends: runs `vpp-iface-test`, `vpp-test`, and counterfactual `0107`/`0108` proofs on a capable host |
| Release evidence suite table | `internal/le/test/functional/suites.go` (`Suites`, `Gating`) | Defines functional suites outside first-release gates | Extends: restores `vpp` to `functional-extra` and `vpp-deployment` to release evidence |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `plan/journal/library-default-left-in-place.md` | 2026-12-22 | Patch `0107` (DPDK MTU limit `mtu_lim` ported to `third_party/vpp-patches-v26.06/`; build-tested, live NIC/PMD counterfactual red-vs-green proof still owed) |
| `plan/journal/discarded-error-becomes-destructive.md` | 2026-12-22 | Patch `0108` (`linux-cp` `lcp_nl.c` failed-resync retention ported to `third_party/vpp-patches-v26.06/`; build-tested, live netlink counterfactual red-vs-green proof still owed) |
