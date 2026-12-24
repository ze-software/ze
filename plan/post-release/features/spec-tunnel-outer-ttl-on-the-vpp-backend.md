# Spec: tunnel-outer-ttl-on-the-vpp-backend

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | VPP is post-release by the owner's ruling of 2026-11-28 (`ai/META-DECISIONS.md`, Goal and scope), so this defect of the VPP interface backend holds no first release. It was owed before VPP is announced as supported |
| Scope | plugin |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-24 |

## Task

This spec held two items.

**Outer TTL on a VPP tunnel: declined.** The `ttl` leaf of a `gre`, `gretap` or
`ipip` tunnel works on the kernel backend. VPP's GRE and IPIP messages carry no
hop limit. Owner decision, 2026-09-06: "The VPP API is what it is." Ze does not
pursue parity. Commit `d4a3b84f21` marks the three leaves `ze:backend "kernel"`,
so a commit that names a `ttl` on a VPP tunnel is refused with the reason, and
nothing is silently dropped.

**An interface of an earlier Ze is made twice: fixed here (AC-1).** The item
moved in on 2026-11-28 from AC-13 of `spec-network-services-1-iface-dataplane-defects`.
VPP names an interface after its kind (`loop0`, `gre0`), so a Ze that started
beside a VPP that kept running did not know its own interfaces. It made each
loopback again, and VPP refused the tunnels as already existing. The goal: a
tunnel, dummy, VLAN or WireGuard interface that an earlier Ze made in a running
VPP is recognized, not made a second time, and a later commit can remove it.

## Required Reading

### Architecture Docs
- [ ] `docs/research/vpp-deployment-reference.md` - the design page of the VPP backend
  → Decision: Ze adopts a live VPP on the presence of its data, and the interface reconcile repairs what differs
- [ ] `docs/features/interfaces.md` - Tunnel Reload Behaviour
  → Constraint: an unchanged tunnel is left alone, and Ze does not delete a device it did not make
- [ ] `docs/guide/vpp.md` - what the operator reads about a restart

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/iface/vpp/tunnel.go` - before the change, `createGRETunnel` and `createIPIPTunnel` sent their add message on every apply, always for instance 0
- [ ] `internal/plugins/iface/vpp/vxlan.go` - `createVxlanTunnel` sent its add message on every apply
- [ ] `internal/plugins/iface/vpp/naming.go` - `nameMap` held VPP's own names after a restart, because nothing in VPP recorded Ze's
- [ ] `internal/plugins/iface/vpp/kept.go` - the file this work added

**Behavior to preserve:** a first create still gets its own VPP index with a name in both directions; an unchanged tunnel in a running Ze sends nothing.

**Behavior to change:** what Ze does with the interfaces VPP already holds when Ze connects.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The name map of the VPP backend | `internal/plugins/iface/vpp/naming.go`, `nameMap` | Maps a Ze name to a VPP index and back | Extends: `populateNameMap` (`query.go`) fills it with the names the tags record |
| The WireGuard create that looks first | `internal/plugins/iface/vpp/wireguard.go`, `ensureWireguardInterface` | Keeps the interface that holds the name | Extends: it now compares the key and port, and the tunnels look first too |
| The backend gate at commit | `internal/component/config/dataplane_verdict.go`, `refuseDataPlaneMismatches` | Refuses a `ttl` on a VPP tunnel | Does not apply to AC-1. It is the answer to the TTL item |

## Data Flow (MANDATORY)

### Entry Point
- Ze connects to VPP, at start or after it lost the connection. The first request of the interface backend reads every interface VPP holds.
- The interface configuration is applied, at start or at a commit.

### Transformation Path
1. `populateNameMap` (`query.go`) dumps the interfaces. A tag that starts with `ze:` gives the Ze name (`madeName`). `adoptKept` records how to delete the interface.
2. A tunnel create calls `keepTunnel` (`kept.go`). The name is free: create. The same kind and endpoints: keep. Other endpoints on an interface Ze made: delete, then create. Another interface that Ze did not make: refuse.
3. `finishCreate` writes the tag on a new interface. If VPP refuses the tag, Ze deletes the interface again.
4. `DeleteInterface` (`delete.go`) uses the message of the kind, then `forgetDeleted` releases the index and both name entries.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Ze ↔ VPP | GoVPP binary API: interface dump, tag, tunnel add and delete | Yes, on real VPP |

### Integration Points
- `applyConfigPass` (`internal/component/iface/config_apply.go`) - calls the creates through `iface.Backend`

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | VPP keeps the tag of an interface while Ze is away | VPP's interface tag API | Nothing is recognized | `ze-restart` on real VPP | confirmed |
| A-2 | VPP gives a tunnel the next free instance when the request says all ones | VPP's GRE and IPIP API | A second tunnel of a kind is refused | `ze-restart` makes two IPIP tunnels on real VPP | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Ze deletes an interface that somebody else made | A tunnel of another owner vanishes | `keepTunnel` deletes only what the tag says Ze made; `TestInterfaceOfSomebodyElseIsNotReplaced` |

## Wiring Test (MANDATORY)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A second Ze starts beside a running VPP, then reloads | → | `populateNameMap`, `keepTunnel`, `DeleteInterface` | `ze-restart` of `./le test deployment vpp-iface` |
| Ze starts with `interface backend vpp` | → | `populateNameMap` | `test/vpp/vpp-iface-create.ci` (existing) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | GRE, IPIP, VXLAN, dummy, VLAN and WireGuard interfaces are applied more than once on the VPP backend, also by a Ze that started after the one that made them, and are then deleted | VPP holds each interface once, under the index it had. A delete removes the interface from VPP and leaves no name on its index. A new interface still gets a fresh index and a name in both directions |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestApplyKeepsTheInterfacesOfAnEarlierZe` | `internal/plugins/iface/vpp/kept_test.go` | AC-1: a second Ze sends no create for what VPP holds | pass |
| `TestDeleteOfAKeptInterfaceUsesTheMessageOfItsKind` | `internal/plugins/iface/vpp/kept_test.go` | AC-1: each kind is deleted by its own message | pass |
| `TestReportOfADeleteKeepsTheNextInterface` | `internal/plugins/iface/vpp/kept_test.go` | AC-1: a late report of a delete does not drop the name of the next interface | pass |
| `TestInterfaceOfSomebodyElseIsNotReplaced` | `internal/plugins/iface/vpp/kept_test.go` | R-1 | pass |
| `TestKeptTunnelWithOtherEndpointsIsMadeAgain` | `internal/plugins/iface/vpp/kept_test.go` | changed endpoints | pass |
| `TestKeptWireguardTakesTheConfiguredPeersAndKey` | `internal/plugins/iface/vpp/kept_test.go` | changed key and peers | pass |
| `TestCreateFailsWhenVPPDoesNotRecordTheName` | `internal/plugins/iface/vpp/kept_test.go` | a refused tag leaves no interface behind | pass |
| `TestCreateTunnelLetsVPPChooseTheInstance` | `internal/plugins/iface/vpp/apply_test.go` | more than one tunnel of a kind | pass |
| `TestRequestsInFlightNeverShareAChannel` | `internal/plugins/iface/vpp/channels_test.go` | one request per channel | pass |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ze-restart` | `internal/le/test/deployment/vppifacerestart.go` | Ze restarts beside a real VPP, then a reload removes four of its eight interfaces: a GRE, an IPIP and a VXLAN tunnel and the WireGuard interface | pass |
| `vpp-iface-create` (existing) | `test/vpp/vpp-iface-create.ci` | Ze starts on the VPP backend and reads the interfaces of a stub VPP that holds none | not run for this closure |

The plan named another functional test, a stub-VPP script that commits one
configuration twice (`vpp-tunnel-reapply-creates-once`). It was not written, and
`ze-restart` covers it. A second Ze that applies the same configuration has no
memory of the first apply, which is harder than a second commit in one process.
Its reload then keeps the unchanged IPIP and VXLAN tunnels in one process. It
also asks a real VPP, where a stub gives only the answers its author expected.

What `ze-restart` does not show: it makes no GRETAP tunnel, which only unit
tests cover. It also runs only where Docker runs on Linux, so the unit tests are
the guard that runs on every machine.

## Files to Modify
- `internal/plugins/iface/vpp/tunnel.go`, `vxlan.go`, `wireguard.go`, `bond.go`, `ifacevpp.go` - look for a kept interface, tag a new one
- `internal/plugins/iface/vpp/query.go`, `naming.go`, `delete.go`, `monitor.go` - read the tags, release a deleted index
- `internal/component/vpp/conn.go` - the rule that a channel carries one request
- `docs/guide/vpp.md`, `docs/features/interfaces.md`, `docs/architecture/testing/interop.md`, `docs/functional-tests.md`

## Files to Create
- `internal/plugins/iface/vpp/kept.go`, `kept_test.go`, `channels.go`, `channels_test.go`
- `internal/le/test/deployment/vppifacerestart.go`, `vppifacerestart_test.go`
- `website/changes/fragments/tunnel-outer-ttl-on-the-vpp-backend.md`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema, validators, CLI, environment variables, metrics | No | No setting, command or metric changed in the five commits |
| Functional test | Yes | `ze-restart` in `internal/le/test/deployment/vppifacerestart.go` |
| Doctor check for a runtime dependency | No | The VPP API socket is the same one, and `health.go` already checks it |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | Has a user guide page? | Yes | `docs/guide/vpp.md` |
| 2 | Feature page describes the behavior? | Yes | `docs/features/interfaces.md`, Tunnel Reload Behaviour |
| 3 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md`, `docs/functional-tests.md` |
| 4 | Config syntax, CLI, API, wire format, RFC behavior changed? | No | The five commits touch no YANG file, command declaration or wire codec |
| 5 | Affects daemon comparison? | No | `website/compare/nos.md` says only that Ze has a VPP backend |
| 6 | Other design pages declared by the changed files? | No | `docs/architecture/iface/vlan-qos-map.md` describes the VLAN priority maps, which the five commits do not change |

### Public Pages
| Page | What changed |
|------|--------------|
| `docs/guide/vpp.md` | an interface Ze did not make, and a tunnel renamed while Ze is stopped |
| `docs/features/interfaces.md` | what happens to a tunnel that VPP already holds |

## Implementation Steps

1. **Phase: recognition** - tag each interface, read the tags, keep or replace (`37cdf1b538`)
2. **Phase: channels** - one VPP channel for each request in flight (`729b02cbdd`)
3. **Phase: instances** - let VPP number the GRE and IPIP tunnels (`19bc553e75`)
4. **Phase: real VPP** - the restart scenario waits for the second Ze (`91c1c8867f`), and deletes a tunnel of each kind (`3484a98d82`)

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/features/interfaces.md` | Tunnel Reload Behaviour | the `// Design:` page of `internal/plugins/iface/vpp/tunnel.go` and `vxlan.go` | Ze does not delete a device it did not create | agrees | `keepTunnel` deletes only an interface whose tag says that Ze made it, and refuses any other |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the `// Design:` page of `internal/plugins/iface/vpp/kept.go` | Form (1) adopts on the presence of data | agrees | The tags are the data that lets the interface reconcile adopt what VPP still holds |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the `// Design:` page of `internal/plugins/iface/vpp/kept.go` | VPP is post-release. | agrees | The guide, the feature page and the news say that VPP is not supported in the first release |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `identifier-reused-after-its-owner-is-gone.md` | 2026-08-19 | the VPP tunnel creates send their add message on every apply |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Write the Ze name in VPP's interface tag | A state file of Ze; matching by endpoints alone | The tag lives and dies with the interface, so it cannot disagree with VPP. A loopback and a VLAN have no endpoints to match |
| Leave an interface that was removed from the configuration while Ze was stopped | Delete every tagged interface the configuration does not name | The kernel backend does the same: Ze deletes only what a commit removes |

## Known Limitations
- An interface removed from the configuration while Ze is stopped stays in VPP. `docs/guide/vpp.md` gives the steps.
- A tunnel renamed while Ze is stopped, with the same endpoints, is refused by VPP. `docs/guide/vpp.md` gives the steps.

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1 demonstrated on real VPP and in unit tests: `./le test unit pkg path internal/plugins/iface/vpp/`
- [ ] Wiring Test table complete

### TDD
- [ ] Tests written
- [ ] Tests FAIL (with the tag recognition disabled, `ze-restart` stops at "Interface already exists (-79)")
- [ ] Tests PASS (253 unit tests, 8 of 8 real-VPP scenarios)

---

## Implementation Summary

### What Was Implemented
- Ze tags each interface it makes in VPP, reads the tags when it connects, and keeps, replaces or refuses what it finds (`37cdf1b538`).
- Each request to VPP has its own channel (`729b02cbdd`).
- VPP numbers the GRE and IPIP tunnels (`19bc553e75`).
- A real-VPP scenario restarts Ze beside a VPP that keeps running (`37cdf1b538`, `91c1c8867f`, `3484a98d82`).

### Bugs Found/Fixed
- Ze did not know the GRE, IPIP and WireGuard device names that VPP sends, so a removed one stayed in VPP: `TestDeleteOfAKeptInterfaceUsesTheMessageOfItsKind`, `ze-restart`.
- A changed WireGuard private key was ignored: `TestKeptWireguardTakesTheConfiguredPeersAndKey`.
- VPP's late report of a delete dropped the name of the next interface: `TestReportOfADeleteKeepsTheNextInterface`.
- Two requests at once took each other's replies: `TestRequestsInFlightNeverShareAChannel`.
- A second GRE or IPIP tunnel was refused: `TestCreateTunnelLetsVPPChooseTheInstance`, `ze-restart`.

### Documentation Updates
- `docs/guide/vpp.md`: two corrections at closure. The page said that Ze refuses every untagged tunnel of a configured name, but Ze keeps one with the same kind and endpoints. It did not name the rename limit. Anchor: `kept.go`.
- `docs/features/interfaces.md`, Tunnel Reload Behaviour: described only the kernel. Anchor: `keepTunnel`.
- `docs/architecture/testing/interop.md`: the scenario makes two IPIP and two VXLAN tunnels, deletes four interfaces and keeps four, since `3484a98d82`. Anchor: `vppifacerestart.go`.
- `docs/functional-tests.md`: what `vpp-iface` checks. Anchor: `vppifacerestart.go`.
- `ai/digests/vpp-dataplane.md`: the tag.
- Wiki pages left until the next wiki sync: `vpp.md` and `configuration-interfaces.md`.

### Deviations from Plan
- The code landed before this spec had a design. No design was presented to the owner and no design judge ran, so `./le spec design check` does not pass. The three rows above are the closing agent's own verdicts.
- AC-1 named only the tunnels. It now names the dummy, VLAN and WireGuard interfaces too, because all of them share the cause.
- The delete releases the name through `forgetDeleted` and `nameMap.release`, not `nameMap.Remove`, because VPP reports a delete late and by index.
- `TestVPPTunnelCreateIdempotentAndDeleteCleansNameMap` was replaced by the tests of `kept_test.go`.
- `vpp-tunnel-reapply-creates-once` was not written. The TDD plan above says why `ze-restart` covers it.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | GRE and IPIP requests asked for instance 0 | VPP takes that as the exact instance, and refuses the second tunnel | `ze-restart` on real VPP | `19bc553e75` |
| approach | The scenario replaced the configuration as soon as the second process existed | That Ze started on the new file and had nothing to delete | `ze-restart` on real VPP | `91c1c8867f` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| An interface of an earlier Ze is recognized | Done | `internal/plugins/iface/vpp/query.go` `populateNameMap`, `kept.go` `madeName` | |
| It is not made a second time | Done | `kept.go` `keepTunnel`, `ifacevpp.go` `CreateDummy`, `wireguard.go` `ensureWireguardInterface` | |
| A commit can remove it | Done | `kept.go` `adoptKept`, `delete.go` `DeleteInterface` | |
| Outer TTL on VPP | Declined by the owner, 2026-09-06 | `internal/component/iface/yang/ze-iface-conf.yang` | refused at commit since `d4a3b84f21` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `ze-restart`, `TestApplyKeepsTheInterfacesOfAnEarlierZe`, `TestDeleteOfAKeptInterfaceUsesTheMessageOfItsKind` | GRETAP: unit tests only |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestVPPTunnelCreateIdempotentAndDeleteCleansNameMap` | Changed | `internal/plugins/iface/vpp/kept_test.go` | seven tests replace it |
| `vpp-tunnel-reapply-creates-once` | Changed | `internal/le/test/deployment/vppifacerestart.go` | `ze-restart` covers it |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/plugins/iface/vpp/tunnel.go`, `vxlan.go`, `naming.go` | Done | |

### Audit Summary
- **Total items:** 8
- **Done:** 5
- **Partial:** 0
- **Skipped:** 1, the TTL parity, declined by the owner
- **Changed:** 2 (recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| An interface of an earlier Ze in a running VPP is recognized, not made twice, and can be removed | real VPP | `./le --name lab test deployment vpp-iface` at `91c1c8867f`: 8 of 8 scenarios, twice. At `3484a98d82`, where the reload also deletes an IPIP and a VXLAN tunnel: 8 of 8. With `madeName` made to answer false, the same command fails: the second Ze stops with `GreTunnelAddDel "again-gre": VPPApiError: Interface already exists (-79)`. Run by the main thread |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | The owner declined the TTL parity on 2026-09-06, so no spec owns it | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | recorded by `./le spec review record` for `tunnel-outer-ttl-on-the-vpp-backend` |
| `./le spec review check` | run after the record |
| Rounds | 1 |
| Reviewer lenses used | logic and wiring; what a restart, a late event and two requests at once do; documentation |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | ISSUE | The guide said that Ze refuses every untagged tunnel of a configured name. `keepTunnel` keeps one with the same kind and endpoints | `docs/guide/vpp.md` | corrected at closure |
| code-2 | ISSUE | The guide did not say that a tunnel renamed while Ze is stopped is refused | `docs/guide/vpp.md` | added at closure |
| code-3 | ISSUE | The feature page described only the kernel | `docs/features/interfaces.md` | added at closure |

Notes, not fixed: a commit that removes an untagged tunnel Ze kept cannot delete
it, because no deleter is recorded for it (`keepTunnel`). An operator meets this
only after making a tunnel by hand and giving it VPP's own name in Ze.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/iface/vpp/kept.go`, `kept_test.go` | yes | 205 and 268 lines (`wc -l`) |
| `internal/plugins/iface/vpp/channels.go`, `channels_test.go` | yes | 158 and 157 lines |
| `internal/le/test/deployment/vppifacerestart.go` | yes | `ls` finds it, and `git log` last names `3484a98d82` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Each create looks first | `grep keepTunnel` finds the call before the add message in `createGRETunnel`, `createIPIPTunnel` and `createVxlanTunnel` |
| AC-1 | A delete leaves no name | `forgetDeleted` calls `nameMap.release`, whose `drop` clears both directions |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| A second Ze beside a running VPP | none: real-VPP scenario `ze-restart` | `vppScenarios` holds the feature `ze-restart`, and `proveZeRestart` compares the tag and VPP index of each interface before and after |
| Ze starts with `interface backend vpp` | `test/vpp/vpp-iface-create.ci` | the file drives `populateNameMap` through the daemon on a stub VPP; it proves the start, not the recognition |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `ze-restart` passes on real VPP |
| A-2 | confirmed | `ze-restart` makes `again-ipip` and `again-ipip2` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Same endpoints: kept. Not Ze's: refused | `keepTunnel`, `isTunnelOf` | yes |
| A tunnel renamed while Ze is stopped is refused | `keepTunnel` finds no such name, so the add message goes out; real VPP answers "Interface already exists (-79)" to a second GRE tunnel with the same endpoints | yes |
| The scenario deletes four interfaces and keeps four | `restartGone` and `restartKept` in `vppifacerestart.go` | yes |
