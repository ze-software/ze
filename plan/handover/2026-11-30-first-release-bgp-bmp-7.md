# Handover: first-release BGP and doctor specs, session 7 (2026-11-30, Linux server)

Continues plan/handover/2026-11-30-first-release-bgp-bmp-6.md. Ended on Thomas's order because tokens ran short.

## Owner rulings this session (all recorded)

| Ruling | Where |
|--------|-------|
| A mandatory plugin failing at boot leaves only the management plane (sysctl, interface, iface-dhcp, firewall) running; ze exits only if one of those fails | docs/architecture/core-design.md Design decisions, 2026-11-30 row; child 1 C-11 (081d7ffaab, f5627271f4) |
| Messages to Thomas explain their terms and name the file he is asked about | ai/META-DECISIONS.md "Reports and messages" (00cf81a2a5) |
| A spec's design table carries rows only for documentation that bears on the change; the judge reads only those and the Design decisions sections | ai/META-DECISIONS.md (f534edf9c0); tooling fe0ab678c1 |
| BMP belongs to another session | not this line of work |
| Docker-host image and the bgp-protocol feature run wait (tokens; quiet hour) | unchanged |

## State

- Three release specs are judged APPROVED and owner-approved (Thomas ran ./le spec design approve on 2026-11-30), Status ready, ready to implement:
  - `spec-doctor-coverage-6-bgp-engine` (digest 51d9f5c434d5)
  - plan/release/validation/spec-doctor-coverage-7-bgp-plugins.md (digest 073c365f8b45)
  - plan/release/validation/spec-doctor-coverage-14-system-plugins.md (digest c05456becb07)
  The first commit carrying each spec records Design-approved.

## Next session

1. Claim and implement the three doctor specs, one per session (./le spec claim, /ze-implement). Spec 6 is the largest.
2. spec 6 cites a web-interface.md 2026-11-30 decision row that was another session's uncommitted edit; if that row changes, spec 6 owes a new verdict row.

## Still open from session 6

- bgp-protocol feature run (./le feature run feature bgp-protocol): needs a quiet hour Thomas names. Then remove .claude/worktrees/bgp-bmp-evidence and .claude/worktrees/item1.
- amd64 docker-host image build: waits on tokens.
- TestIncomingPrivateOpenKeepsSelectedGeneration: verified 20/20 PASS under `-race` on 2026-12-03 (`50.6s`).
- process-protocol.md: three stale source anchors (`candidateDisseminationGraphs`, `AddStartupSubscriptionsIn`, `SubscribeEvents`) — already resolved.
- docker create took up to 1m47s under load, close to the 2-minute bound.

## Tool faults seen

- ./le go lint run scope "<dir>" bare checkout-relative path bug (`go list for lint flavor host returned no files inside the checkout`): fixed in `internal/le/go/lint/verifylint.go` (`normalizeScopePatterns` + `TestScopedPlanNormalizesBareCheckoutPaths`), and `internal/le/spec/design/specfile.go` `prealloc` lint fixed.
- A plain cat of tmp/spec-design/judged/... was refused by the Bash hook as a write.
- ./le spec design documents once printed another spec's header (code inspected: `actions.go` and `documents.go` hold no shared mutable output state).
