# Handover: first-release BGP and BMP, session 3 (2026-11-29, Thomas away)

Continues plan/handover/2026-11-28-first-release-bgp-bmp-2.md; items keep its numbers.

## Decisions waiting on Thomas

| # | Decision | Recommendation |
|---|----------|----------------|
| W1 | Confirm the route-selection Design decisions row (bgp-rib resolves next hops via connected without a connected { } block), committed in 8fb182740c | As written |
| W3 | Wording of the relocation exception to "no section is exempt" (ai/META-DECISIONS.md) | Show text first |
| 5a | Hold history trees (plan/learned, journal, handover, records) back from citation rewrites? | Hold back |
| R | Reload after a boot drop: chosen (from the always-starts ruling) that a reload needing the dropped plugin starts it as required and is refused if it fails again, so a BGP reload is refused while connected keeps failing | Keep |
| Q | Build the amd64 docker-host image on the server (kernel build, ~30 min, disk at 11 GB free) so the netns-only draft bgp-rib-next-hop-connected-implied can run | Needs disk first |
| D | Process-protocol Design decisions row for choice A (optional-only plugin dropped at boot) wording, committed in 8fb182740c | As written |

## Landed this session

| Commit | What |
|--------|------|
| e8d21eab93 | 38 dangling spec citations repointed (item 5b, two left: hook defect) |
| ead96bc655 | Item 2 closed: three route-server strip tests 120/120 on Linux |
| 8fb182740c | Item 1: bgp-rib loads connected; optional-only plugins never stop boot (choice A), reload after a drop, API-share ledger |
| 7513ba8d73 | Item 3: docker create --pull=never + start, own bounds, elapsed-time logs |
| 7a1286dd2b | grantcheck --pull, test fakes model create+start |
| f50e1f1427 | Four functional tests promoted (80/80 stress, red under revert each) |

## Evidence (Linux server)

- plugin/server: every new test green; remaining reds are other sessions' (bus "direction" tag, declarations, TestReloadRollbackOfLostRunningConfigReachesRestart, a test-isolation data race in TestPostStartupFailureWarnsWhileRunning vs TestRefusedRemovalKeepsPluginConfigured's post-startup goroutine).
- plugin/process, reactor TestAPISync, registry, iface, optionalboot, test plugins all: green. plugin/all and bgp/plugins/rib: only the known reds.
- config/cli TestRepositoryConfigsValidate red for login services, RFC 8212 and vpp backend corpus entries (not this work).
- show-rib-under-frr-load interop: pass (was red at HEAD before the fix). Docker timings: ze create 27.1 s, start 1.2 s.
- 127.x next-hop re-validation (item 1.6): the claim was false; no committed .ci expects a received 127.x next hop to resolve (validateNextHopAttr refuses 127/8).

## Open

1. **Item 1.2 pmacct, cause found.** FRR re-sends Ze's own path back (AS_PATH 65004 65001 65005) as a replacement after its withdraw; Ze's ingress loop check rejects the UPDATE and drops it whole, leaving FRR's previous route in the Adj-RIB-In (RFC 4271 Section 9 implicit withdraw missed). Any full ingress reject has the same defect. Fix in progress (agent): rewrite a rejected UPDATE into a withdrawal of its NLRI on the ordinary update rail; correct the false page claims ("Ze advertises no best path", "Loc-RIB omits MED"). Probe output: tmp/session/2026-11-28-235512/scratch/pmprobe-run2.txt.
2. Independent review of the boot carve-out reload restore (agent running).
3. Item 4 feature run bgp-protocol after the fix; then remove the server worktree .claude/worktrees/bgp-bmp-evidence.
4. Item 5b remainder: spec-config-yang-compiled-at-build-time pkg/yang/entry.go and cli/client/main.go (spec hook vetoes each repair because of the other path; journal row owed under guard-blocks-its-own-authors-repair). Test comment in config/yang/rfc7950_loader_test.go and rfc/corrections/rfc7950.md cite a moved spec (discrimination records may depend on the comment).
5. Item 5c, item 6 (BMP to Supported): untouched.
6. Item 3 follow-up: re-size dockerCreateTimeout/dockerStartTimeout (2 min each) from the logged timings of the next full suite.
