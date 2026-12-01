# Spec: BGP profiling follow-ups

| Field | Value |
|-------|-------|
| Status | design |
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

The matched Linux comparison used the working tree at `fb1c42ccb3`. Both
binaries used the same full daemon feature tags. The build checked that
8,442 active Go, native, and embedded inputs remained the same across both
builds. The [index patch](../../records/command-index-startup.patch) was the
only compiler overlay difference. Five fresh starts per variant alternated
order and captured the allocation profile at the ready file.

| Matched Linux build | Index stack bytes in each run | Median whole-process allocated bytes | Whole-process range |
|---------------------|-------------------------------|--------------------------------------|---------------------|
| Rebuild | 2,987,400 | 62,170,632 | 62,107,016–62,371,560 |
| Insert | 18,800 | 59,135,608 | 59,124,664–59,243,336 |

The index stack allocated 2,968,600 fewer bytes. Median whole-process
cumulative allocation at readiness fell by 3,035,024 bytes (4.9%).

The Mac timing comparison used an Apple M4 Max and Go 1.27.4, with profiling
off. Both binaries came from `c76477ad63` with the full daemon feature tags.
The insert build applied only the index patch recorded in `7b4b9d6739`.
Twenty measured starts per variant alternated order after three warmup pairs.
Each start used fresh state and measured from process launch to the ready file.

| Matched Mac build | Median startup | Observed range |
|-------------------|----------------|----------------|
| Rebuild | 177.48 ms | 168.12–200.86 ms |
| Insert | 173.39 ms | 160.88–189.73 ms |

The insert build was faster in 15 of 20 pairs. Its startup median was 4.08 ms
lower (2.3%). The distributions overlap and the host's recent load was high
after building both binaries. The measured workload is a peer-free start.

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

| Run | Result | Evidence |
|-----|--------|----------|
