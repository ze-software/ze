# Spec: BGP profiling follow-ups

| Field | Value |
|-------|-------|
| Status | done |
| Scope | tooling |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | Restore the wire and event proof for BGP family import and measure daemon startup allocation from built-in command registration. |
| RFC gaps | - |
| Depends | `df85f3c2b5` (UPDATE storage) and `519cb7e04b` (ingress-denial withdrawals) |
| Phase | 1/1 |
| Handoff | - |
| Updated | 2026-12-01 |

## Task

Complete the two checks from the BGP profiling session. In the family import
fixture, prove that both filter transports publish a withdrawal for each refused
IPv6 prefix and forward the exact accepted IPv4 frames. Measure the allocation
cost of the pending incremental command index against the prior full rebuild
with otherwise identical idle starts. The owner authorized both checks on
2026-12-01.

## Required Reading

- [ ] `ai/doors/le-tooling.md` and `test/draft/README.md` — test workflow.
  → Constraint: Draft the fixture, prove it under load, and then promote it.
- [ ] `docs/architecture/core-design.md` — ingress filter pipeline.
  → Constraint: A denied replacement and a denied subset each publish withdrawals on the ordinary UPDATE rail.
- [ ] `docs/architecture/api/json-format.md` — Operation Format.
  → Constraint: Match the IPv6 family, the delete action, and each expected prefix.
- [ ] `ai/owner/machines.md` — measuring performance.
  → Constraint: Take allocation figures on Linux and startup timing on the Mac.

## Current Behavior

At the start of this work, the fixture counted withdrawals as forwards and
the dispatcher rebuilt the command index after each registration.

## Existing Mechanisms

| Mechanism | Where | Current behavior | Use |
|-----------|-------|------------------|-----|
| Family-filter transport proof | `test/plugin/filter-wire-intree-forked.ci` | A peer checks exact forwarded IPv4 frames and counts each filter transport. | Keep those assertions and give the two refused routes distinct IPv6 prefixes. |
| Parsed event observer | `internal/test/fixture/plugin_fixture_filter_wire_transports.go` `filterWireTransports` | Forwards every non-EOR source UPDATE and counts its cached forward. | Keep the cached forward and count the two identified withdrawals separately. |
| Built-in command index | `internal/component/plugin/server/command.go` `updateSortedKeys` | The baseline rebuilds the index on every registration. The incremental version adds each new key to the existing index. | Compare both versions across matched daemon starts. |
| Daemon readiness file | `cmd/ze/hub/main.go` `writeReadyFile` | The hub writes the file named by `ZE_READY_FILE` after plugin startup completes. | Use a fresh file in each run to detect readiness for both measurements. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/core-design.md` | Ingress Filter Pipeline | Family import fixture | after the accepted subset, the refused routes are withdrawn for every source peer | agrees | The test checks that event for both a mixed UPDATE and a fully denied UPDATE. |
| `docs/architecture/api/json-format.md` | Operation Format | Parsed BGP fixture | "del" (withdraw) | agrees | The observer checks the family, action, and prefix. |
| `docs/functional-tests.md` | Choosing functional tests | Functional runner | A positional name selects that exact test | agrees | Run the named family-filter scenario. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | A commit fails when it configures a feature that programs only the Linux kernel | agrees | Both test configurations use the existing backend defaults. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | A configuration that holds such a mismatch is refused | agrees | The profiles and fixture use valid configurations. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | The VPP firewall verifier | agrees | The test declarations concern only BGP peers and filter transports. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | Every data-plane selector names the plane it programs | agrees | Both test configurations use the existing backend defaults. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | BGP egress next-hop rewriting belongs exclusively in the export filter chain | agrees | The destination still compares the exact IPv4 frames, including next hop. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | Egress export chains configure next-hop rewriting through one underlying | agrees | The destination keeps the existing export chain and golden frames. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | are BGP engine steps compiled into | agrees | The destination keeps the existing export chain and golden frames. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | use standard last-write-wins folding | agrees | The destination keeps the existing export chain and golden frames. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | Explicit next-hop addresses in | agrees | Both IPv4 next hops remain covered by the golden frames. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | applies only to forwarded routes and preserves | agrees | The two golden frames are forwarded announcements. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | Every automatic filter-chain member Ze inserts | agrees | The fixture declares its import filter explicitly. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | Ze always starts | agrees | The probe waits for readiness with a valid idle configuration. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | is superseded for the start | agrees | The probe and fixture use valid configurations. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | The two rows of 2026-11-26 above hold for the additional services only | agrees | The fixture requires established BGP sessions. The profile requires a successful boot with no BGP configuration. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | fails at boot, ze keeps only the management plane running | agrees | The fixture establishes both BGP sessions. A startup failure invalidates the profile, including a boot limited to the management plane. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | reaches the peers without the reactor lock | agrees | The fixture uses the normal peer sessions and event delivery. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | An incomplete BGP peer definition | agrees | The fixture supplies complete source and destination definitions. |
| `docs/architecture/core-design.md` | Design decisions | Fixture and startup profile | An accepted configuration commit retries every BGP neighbour | agrees | The fixture opens both peers during ordinary startup. |

## Data Flow

| Entry | Producer and consumer | Observable outcome |
|-------|-----------------------|--------------------|
| Three source UPDATEs and an EOR across each filter transport | Import policy, cache, parsed event observer, destination peer | Two exact IPv4 announcement frames and one IPv6 withdrawal event per denied prefix. |
| Fresh daemon process with no BGP configuration | Dispatcher registration, readiness file and heap profile | Each index variant reaches the same readiness boundary with the same build tags and config. |

## Risks & Assumptions

| ID | Assumption / risk | Basis / early signal | Validation / mitigation |
|----|-------------------|----------------------|-------------------------|
| A-1 | The IPv4 destination sees the permitted IPv4 frame from the mixed input. | Existing peer configuration and frame assertions. | Keep the frame assertions and inspect the separate IPv6 withdrawal on the event rail. |
| R-1 | Counting UPDATEs alone can hide a missing or duplicate withdrawal. | Both withdrawn routes are published as ordinary UPDATE events. | Use distinct prefixes and require one observation per prefix before the source EOR fence completes. |
| R-2 | Different runtime code, feature tags, or startup conditions obscure the index delta. | Other startup and YANG changes are in flight. | Compare builds from the same checkout state with only the index method and its call differing. Separate allocation sampling from timing. |

## Wiring Test

| Entry Point | Producer | Test |
|-------------|----------|------|
| BGP UPDATE from a running peer | Family import filter and parsed event dispatch | `filter-wire-intree-forked` |
| Daemon startup | Built-in dispatcher registration | Matched idle starts with an allocation profile at the first observation of `ZE_READY_FILE` |

## Acceptance Criteria

| AC ID | Input / condition | Expected behavior |
|-------|-------------------|-------------------|
| AC-1 | An ordinary IPv4 input, a denied IPv6 input, and a mixed input, with the family filter internal and forked | Each run forwards the two permitted IPv4 announcements byte for byte, because both IPv4 routes pass policy. The observer sees exactly one delete for `2001:db8::/32` and `2001:db9::/32`, because the corresponding IPv6 routes fail policy. Keep the per-transport invocation counts. |
| AC-2 | Matched idle starts with rebuild and incremental command indexes, using a config with only `environment hide-version` set to `true` and fresh state directories | Both variants complete startup and create the ready file. On Linux, record cumulative allocated bytes at first observation of the file for the registration stack and the whole process. On the Mac, time process launch to the same boundary in separate runs with profiling off, or record the condition that prevented the timing run. |

## Files to Modify

- `internal/test/fixture/plugin_fixture_filter_wire_transports.go` — observe the two expected withdrawals separately from cached IPv4 forwards.
- `test/plugin/filter-wire-intree-forked.ci` — use distinct refused prefixes in the family-import fixture.

## Design presentation

### What changes

The observer checks the two withdrawal events separately and retains its exact announcement and transport assertions. The startup measurement isolates the already proposed index change.

### Before and after

The old fixture counts four source UPDATEs against a target of two. The corrected fixture verifies two IPv4 forwards and both IPv6 withdrawals by prefix. The original idle profile reported 3.4 MiB in the rebuild path. The paired measurement determines its current delta.

### Alternatives set aside

Raising the expected count to four would let the test pass with an unexpected UPDATE in place of a required withdrawal. Checking the exact prefixes preserves that proof.

### Documents departed from

None.

### Choices for Thomas

None.

## Implementation Steps

1. Run the corrected fixture as a draft, then stress it before promotion. Run `./le test bgp plugin filter-wire-intree-forked` on the promoted test.
2. Build both index variants from the same source snapshot, toolchain, and feature tags. Alternate which variant runs first in each pair. Give each process its own state directory and ready file. Collect heap profiles with allocation sampling enabled for every allocation, and record the configuration, source delta, build tags, sample counts, and spread. Record startup timings from separate runs with profiling off.

## Evidence so far

Three fresh no-BGP starts per build on Linux amd64, Go 1.27.4, with the same
functional-runner build tags and `GODEBUG=memprofilerate=1`. Each run used its
own configuration and state directory. The sample is cumulative allocation
space from the heap profile at the daemon readiness signal.

| Historical build | Bytes in the index update stack in each run | Median whole-process allocated bytes |
|------------------|---------------------------------------------|--------------------------------------|
| Rebuild, based on `05385efaf6c5` | 2,987,400 | 67,508,256 |
| Insert, based on `41dc408aaeed` | 18,800 | 72,447,000 |

The builds used different working-tree snapshots. The index-stack comparison
shows a difference of 2,968,600 bytes on those builds. The whole-process
numbers cannot isolate the index change.

## Matched startup measurement

Both comparisons built with Go 1.27.4 and `CGO_ENABLED=0`, `-trimpath`,
and `-buildvcs=false`. The tags were `ze_core`, `ze_distro`, and every
feature tag derived from `feature-gates.txt`. The compiler overlay changed
only `internal/component/plugin/server/command.go`, using the
[index patch](../../records/command-index-startup.patch). Each run used the
same peer-free configuration, with only `environment hide-version true`,
and a fresh `ZE_CONFIG_DIR` and `ZE_READY_FILE`.

The Linux amd64 comparison built both variants from the shared working tree
at `fb1c42ccb3`. The build checked the manifest of 8,442 active Go, native,
and embedded inputs across both variants. The manifest included 220 active
paths absent from that commit, so Git alone cannot reconstruct that exact
Linux snapshot. The manifest check establishes that the variants used the
same active inputs outside the index overlay.

Five Linux pairs of fresh starts alternated run order. After first observing
the readiness file, the driver requested `/debug/pprof/heap?gc=1` from a
loopback listener, with `GODEBUG=memprofilerate=1` in the daemon. The figures
are cumulative bytes from `go tool pprof -top -cum -sample_index=alloc_space -unit=bytes`,
using the whole profile and the cumulative `Dispatcher.updateSortedKeys` stack.

| Linux pair | Rebuild whole-process bytes | Insert whole-process bytes |
|------------|-----------------------------|----------------------------|
| 1 | 62,371,560 | 59,131,328 |
| 2 | 62,170,632 | 59,135,608 |
| 3 | 62,147,128 | 59,243,336 |
| 4 | 62,193,296 | 59,160,264 |
| 5 | 62,107,016 | 59,124,664 |

| Matched Linux build | Index stack bytes in each run | Median whole-process allocated bytes | Whole-process range |
|---------------------|-------------------------------|--------------------------------------|---------------------|
| Rebuild | 2,987,400 | 62,170,632 | 62,107,016–62,371,560 |
| Insert | 18,800 | 59,135,608 | 59,124,664–59,243,336 |

The index stack allocated 2,968,600 fewer bytes. Median whole-process
cumulative allocation at readiness fell by 3,035,024 bytes (4.9%).

The Mac timing comparison used an Apple M4 Max on Darwin arm64, with profiling
off. Both binaries came from `c76477ad63` with the full daemon feature tags.
The insert build applied only the index patch recorded in `7b4b9d6739`.
Twenty measured starts per variant alternated order after three warmup pairs.
Each start used fresh state and measured from process launch to the ready file.

| Matched Mac build | Median startup | Observed range |
|-------------------|----------------|----------------|
| Rebuild | 177.48 ms | 168.12–200.86 ms |
| Insert | 173.39 ms | 160.88–189.73 ms |

The insert build was faster in 15 of 20 pairs. Its startup median was 4.08 ms
lower (2.3%). The ranges overlap and the host's recent load was high after
building both binaries. The run is inconclusive for a startup speedup. The
measured workload is a peer-free start.

The incremental index passed the focused race-enabled dispatcher tests.
These cover registration and duplicate-name refusal, case-insensitive
dispatch, longest-prefix selection, and builtin path shadowing. The source
patch matches the variant used in the startup comparison.

The family-import fixture passed as a draft. All 80 stress invocations
passed with eight concurrent runs and two CPU burners. The promoted fixture
passed on both transports, alongside `filter-wire-inprocess-import` and
`filter-wire-set-actions`. A further targeted run passed after the observer
was tightened to reject unexpected address families.

Thomas waived the reviewer model requirement for this spec on 2026-12-01.
An independent Codex reviewer approved the design at
`187449c1a69d9248d3deb105e08b79842e6ede7a`. The reviewer confirmed that the
peer-free profile uses the daemon ready file to trigger capture and that the
fixture preserves both exact IPv4 frames and the IPv6 withdrawal checks for each
filter transport. All 18 derived decision citations matched their source.
This verdict is recorded here. The native judge command lacks support for Codex
read records, so its check still requires a compatible record for owner approval.

## Review Gate

Round 1 covers the committed family-import fixture, the startup measurements
and their pinned input patch, and the shipped command-index implementation.

Round 2 covers the two comment corrections in the fixture and dispatcher
benchmark, the startup build and measurement provenance, and the distinction
between the comparison scope and the independently landed index change.

| Run | Result | Evidence |
|-----|--------|----------|
| 1 | Findings corrected | Fixed the fixture and dispatcher benchmark comments. Clarified the Linux snapshot, captured all five allocation pairs, qualified the Mac timing, and stated how the pinned patch relates to the independently landed index change. |
| 2 | Clean, 0 blockers and 0 issues | The independent code and measurement reviewers verified the fixes. `./le spec review check` matched all four code and fixture files to `tmp/review/bgp-profile-followups-01a23227-b684-7321-8eae-cb2c9aafdb61.md`. |
| Mechanical checks | Pass within review scope | `./le test weakened check base origin/main` passed for 510 tests. Both Go comment style checks passed. `./le repo check` reported 33 diagnostics outside the reviewed change set. |

## Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Family-import fixture for both filter transports | Run `./le test bgp plugin filter-wire-intree-forked` on the promoted fixture. Check both success markers and the two exact frame matches in each transport. |
| Matched Linux allocation profiles and Mac readiness timings | Compare the two variants using the pinned index patch. Check the sample counts, allocation totals, readiness boundary, and timing ranges recorded in `32b25df090`. |
| Measured source confirmed against the landed command index | Compare the stable patch IDs of the independent command-index change in `f1d6999c6a` and the comparison input in `7b4b9d6739`. Check the focused race-enabled dispatcher results from `f1d6999c6a`. |

## Security Review Checklist

| Check | Evidence to inspect |
|-------|---------------------|
| Parsed event input | `filterWireTransports` restricts the count to received source events and reports unexpected family operations or repeated IPv6 withdrawals as fixture failures. |
| Command key collision and authorization | `Dispatcher.RegisterWithOptions` refuses an occupied case-insensitive key before updating the index. `Dispatcher.matchBuiltinTokens` still resolves the longest prefix and refuses to swallow a registered child. `Dispatcher.dispatchLine` still checks authorization for the selected handler. |
| Profile isolation | Each startup used fresh private state and a separate readiness file. Linux profiling used a loopback listener. Mac timing ran with profiling off. |

## Documentation Update Checklist

| Category | Update | Source evidence |
|----------|--------|-----------------|
| Feature declaration, user guide, configuration, CLI, and comparison | No | The code change in `command.go` changes only the index used to look up existing commands. `RegisterWithOptions` keeps the same names, arguments, and collision behavior. |
| API/RPC, plugin SDK, wire format, and RFC coverage | No | `filterWireTransports` consumes the existing parsed event format. The family fixture adds inputs and assertions for existing filtering behavior. No RFC-tagged test or requirement mapping changed. |
| Test infrastructure | No | `filter-wire-intree-forked.ci` uses the existing peer driver, registered observer, and test selection. |
| Architecture, route metadata, counters, and discovery | No | `Dispatcher.matchBuiltinTokens` preserves longest-prefix routing. The fixture reads existing transport counters through `filterWireTransportsCounts`. No registry surface changed. |

## Implementation Summary

### What Was Implemented

- `fb1c42ccb3` promoted the family-import fixture. The two transports use separate daemon runs. The observer checks each IPv6 withdrawal and the destination checks the two surviving IPv4 frames.
- `7b4b9d6739` pinned the command-index patch as a comparison input. `32b25df090` recorded five Linux allocation profiles and twenty uninstrumented Mac timings per variant.
- `f1d6999c6a` independently shipped the profiled index. The review compared that change to the measurement input. `Dispatcher.RegisterWithOptions` inserts each new command key into the existing longest-first index.

### Bugs Found/Fixed

The family fixture previously counted denied-route withdrawals as if they
were forwarded announcements. `filterWireTransports` now counts the IPv6
withdrawal events separately and waits for both of them.

The final review corrected two stale comments. `filterWireFamilyWithdrawal`
explains the separate observer and receiver assertions without describing the
destination's negotiated families. `BenchmarkMatchBuiltinTokens` explains
that the whole-match measurement includes walking the builtin key index.
Both comment-only Go style checks passed.

### Documentation Updates

The measurement input patch and results are preserved in git. The existing
contracts for import filtering, parsed events, and command selection still
apply. The source anchor search under `docs/` found no reference to the test
fixture or `updateSortedKeys`. The anchored descriptions of
`RegisterWithOptions` and `matchBuiltinTokens` in
`docs/architecture/api/commands.md` still agree with the code.

### Deviations from Plan

The startup task was to compare the two index variants. The reviewed product
change in `f1d6999c6a` landed independently. Its review confirms that it matches
the measured source. The fixture and measurements had landed when the
independent review began.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | The historical allocation profiles used distinct working-tree snapshots. | Whole-process allocation required builds with identical active inputs outside the index patch. | Compared the historical build inputs. | Measured five matched Linux pairs and checked 8,442 active inputs. |

## Implementation Audit

### Requirements from Task

| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Check family import on both filter transports. | Done | `filterWireTransports`, `filter-wire-intree-forked.ci` | The receiver acknowledges both exact IPv4 frames. The observer requires each IPv6 withdrawal and checks the transport counters. |
| Compare rebuild and insertion during idle startup. | Done | `Dispatcher.updateSortedKeys`, `writeReadyFile` | The input patch is in `7b4b9d6739`. Results and run conditions are in `32b25df090`. |

### Acceptance Criteria

| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `filter-wire-intree-forked` | 80 draft stress invocations passed. The named promoted case passed both transports. |
| AC-2 | Done | Matched Linux profiles and Mac timing runs | Linux median total allocation fell 4.9%. The Mac result is inconclusive for a speedup because the timing ranges overlap and the host's recent load was high. |

### Tests from TDD Plan

| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `filter-wire-intree-forked` | Done | `test/plugin/filter-wire-intree-forked.ci` | The named promoted test and its two neighboring filter fixtures passed. |
| Focused dispatcher tests | Done | `internal/component/plugin/server/command_test.go` and adjacent dispatcher tests | `f1d6999c6a` records the race-enabled dispatcher pass. |

### Files from Plan

| File | Status | Notes |
|------|--------|-------|
| `internal/test/fixture/plugin_fixture_filter_wire_transports.go` | Done | `filterWireFamilyWithdrawal` matches the family, `del` action, and individual prefixes. |
| `test/plugin/filter-wire-intree-forked.ci` | Done | The internal and forked cases use distinct denied prefixes and unchanged expected IPv4 frames. |

### Audit Summary

Eight items verified across the task, acceptance criteria, tests, and planned
files. The review also checked that the independently landed command-index
implementation matches the recorded comparison patch.

## Goal Validation

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Prove family import preserves permitted frames and reports denied routes. | Functional test | `fb1c42ccb3` records 80 passing stress invocations and the promoted fixture pass. The internal and forked observers each require a single `del` for `2001:db8::/32` and `2001:db9::/32` as well as the destination acknowledgment. |
| Measure the effect of incremental command indexing at startup. | Matched profiles and timings | `32b25df090` records five Linux pairs and twenty measured Mac pairs. The index allocated 2,968,600 fewer bytes in each Linux pair. |

## Work Not Done

None within the task.

## Pre-Commit Verification

### Files Exist (ls)

| File | Exists | Evidence |
|------|--------|----------|
| `test/plugin/filter-wire-intree-forked.ci` | Yes | `ls` found the promoted test and `fb1c42ccb3` carries both cases. |
| `internal/test/fixture/plugin_fixture_filter_wire_transports.go` | Yes | `ls` found the observer that `register_filter_wire_transports.go` registers. |
| `plan/records/command-index-startup.patch` | Yes | `ls` found the patch committed in `7b4b9d6739`. |

### AC Verified (grep/test)

| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Exact IPv4 bytes, exactly one event for each denied IPv6 prefix, and exact transport counts | Read both receiver blocks and the observer's event, count, and acknowledgment checks. The promoted pass is recorded in `fb1c42ccb3`. |
| AC-2 | Comparable allocations and readiness timings for both variants | The pinned patch and the shipped command-index diff have stable patch ID `9a65adad9b0738633d8ea03e012682dd732b6170`. `32b25df090` records both matched runs, their sample counts, and ranges. |

### Wiring Verified (end-to-end)

| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Incoming BGP UPDATE | `test/plugin/filter-wire-intree-forked.ci` | Both configurations start real source and destination sessions and connect the registered observer. |
| Peer-free daemon startup | Matched measurement run recorded in `32b25df090` | The hub's `writeReadyFile` creates the readiness marker after service setup. Before that point, dispatcher registration reaches `updateSortedKeys`. |

### Assumptions Resolved

| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | Confirmed | The destination checks the exact IPv4 frame from the mixed UPDATE before sending its acknowledgment. Both transport cases passed. |

### Documentation Verified

| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Ingress filtering and parsed events | `docs/architecture/core-design.md`, “Ingress Filter Pipeline”, describes withdrawal publication for denied routes. `docs/architecture/api/json-format.md`, “Operation Format”, defines `action: del`. | Yes |
| Builtin command selection | `docs/architecture/api/commands.md`, “A parent command never swallows a registered child”, matches `Dispatcher.matchBuiltinTokens`. Case-insensitive registration collision behavior still matches `Dispatcher.RegisterWithOptions`. | Yes |
