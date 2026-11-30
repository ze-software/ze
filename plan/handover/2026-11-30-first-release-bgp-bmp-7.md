# Handover: first-release BGP and doctor specs, session 7 (2026-11-30, Linux server)

Continues plan/handover/2026-11-30-first-release-bgp-bmp-6.md. Ended on Thomas's order because tokens ran short.

## Owner rulings this session (all recorded)

| Ruling | Where |
|--------|-------|
| A mandatory plugin failing at boot leaves only the management plane (sysctl, interface, iface-dhcp, firewall) running; ze exits only if one of those fails | docs/architecture/core-design.md Design decisions, 2026-11-30 row; child 1 C-11 (081d7ffaab, f5627271f4) |
| How ze behaves when a plugin fails is post-release; ze may stop with no recovery in the first release | ai/META-DECISIONS.md "Goal and scope" (6f133f5b5e) |
| Messages to Thomas explain their terms and name the file he is asked about | ai/META-DECISIONS.md "Reports and messages" (00cf81a2a5) |
| A spec's design table carries rows only for documentation that bears on the change; the judge reads only those and the Design decisions sections | ai/META-DECISIONS.md (f534edf9c0); tooling fe0ab678c1 |
| The 18 in-process-only system plugins question is a post-release fix | plan/post-release/engineering/spec-system-plugins-in-process-only.md (583a579369) |
| BMP belongs to another session | not this line of work |
| Docker-host image and the bgp-protocol feature run wait (tokens; quiet hour) | unchanged |

## State

- The plugin-mandatory set (umbrella and children 1 to 5) moved to plan/post-release/features/spec-doctor-reports-failed-plugin-startup*.md. Its doctor ACs taken from release specs sit in the umbrella section "Moved from the release specs" (48e1611e17). No release work on it.
- Three release specs are judged APPROVED and owner-approved (Thomas ran ./le spec design approve on 2026-11-30), Status ready, ready to implement:
  - plan/release/validation/spec-doctor-coverage-6-bgp-engine.md (digest 51d9f5c434d5)
  - plan/release/validation/spec-doctor-coverage-7-bgp-plugins.md (digest 073c365f8b45)
  - plan/release/validation/spec-doctor-coverage-14-system-plugins.md (digest c05456becb07)
  The first commit carrying each spec records Design-approved.
- Snapshot-builds (plan/post-release/engineering/spec-snapshot-builds-and-built-commits.md): Facts quotes fixed (1a8bba2054), owes a judge, now cheap under the new rule. Post-release.

## Next session

1. Claim and implement the three doctor specs, one per session (./le spec claim, /ze-implement). Spec 6 is the largest.
2. spec 6 cites a web-interface.md 2026-11-30 decision row that was another session's uncommitted edit; if that row changes, spec 6 owes a new verdict row.

## Still open from session 6

- bgp-protocol feature run (./le feature run feature bgp-protocol): needs a quiet hour Thomas names. Then remove .claude/worktrees/bgp-bmp-evidence and .claude/worktrees/item1.
- amd64 docker-host image build: waits on tokens.
- TestIncomingPrivateOpenKeepsSelectedGeneration: owed -count=20 run, then a judged fix.
- spec-config-yang-compiled-at-build-time lacks nine design pages in its required reading (may be moot under the new design-table rule).
- process-protocol.md: three stale source anchors (candidateDisseminationGraphs, AddStartupSubscriptionsIn, SubscribeEvents).
- docker create took up to 1m47s under load, close to the 2-minute bound.

## Tool faults seen (not fixed)

- ./le go lint run scope "<dir>" refuses with "go list for lint flavor host returned no files inside the checkout" for internal/le/spec/design and internal/le/arch/doctorcoverage; fe0ab678c1, ffc1eb16ea and 73533a90a3 landed unlinted.
- A plain cat of tmp/spec-design/judged/... was refused by the Bash hook as a write.
- ./le spec design documents once printed another spec's header (possible shared output state).
