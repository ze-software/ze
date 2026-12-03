# Handover: fixes from the review of the 2026-11-22 unpushed commits

Thomas asked for a review of the 28 unpushed commits (79c6a40ecb..808ee06cfb),
then ordered the findings fixed. No spec was opened: the fixes were ordered
directly. All eight fixes are committed. Nothing is pushed.

## Landed

| Fix | Commit |
|-----|--------|
| LLGR stale routes across a second restart (RFC 9494 4.2) | 26d70dfa0d |
| Config transaction: rollback ends on shutdown, commit has its own bound | 47dc081099 |
| Website: assertions 770170950a changed are restored | 2c7795a098 |
| MCP: tool scope decided on the command line that runs | 4de9d23137 |
| Rules, skills and gates after the rules split | dc9a814656 |
| MRT dump subtype follows what the route is (RFC 8050) | 381e927417 |
| NTP and DDoS detect answer a removal bye within its grace | c34f34b877 |
| NOTIFICATION size capped by the peer's capability (RFC 8654), three RFC rows | 562bc0139d |
| gNMI exposure rule, IPv6 listener addresses, per-user web sessions | d794af6e2a |

Each commit body names the tests that passed and what it did not do.

## Still owed

- `./le rfc check` is red tree-wide (420 violations, 221 stale audit verdicts
  when it ran), nearly all from other work. The 21 verdicts these commits made
  stale were re-judged by independent audit agents and stamped: RFC9494-4.2-1
  to 4.2-5, RFC4724-4-2, 4.2-3, 4.2-4, 4.2-7, 4.2-11, RFC8050-4.1-1, 4.2-1,
  RFC6396-4.2-2, RFC8955-7.1-2, RFC4271-4.2-1, 4.4-1, 5-3, 5-4, 6.2-9, 6.2-10,
  6.3-8. Three came back weak: RFC9494-4.2-4, RFC9494-4.2-5 and RFC4724-4.2-11
  (see "Found and not fixed").
- `./le site build` and `./le site check` to regenerate `../gh-pages` for
  2c7795a098.
- `./le doc check all` for the moved source anchors.
- `./le test functional plugin --pattern mgmt-guard` for d794af6e2a.
- Lint ran on the changed mcp, transaction, gr, mrt, network, gnmi, ntp and
  ddos packages. The two findings these commits introduced in editable code
  are fixed in a follow-up commit. Three sit in RFC-tagged mrt tests and were
  left, because editing a tagged unit stales its proof record:
  `deprecatedComment` and `appendCombine` in `rfc6396_invariants_test.go`,
  `tparallel` in `rfc8050_dump_addpath_test.go`. The other findings predate
  this work. Lint was not run on reactor, rib, config, web, aaa, authz, ssh,
  `cmd/ze/hub` or `internal/le`.

## Open findings, second round

Thomas ordered the ten open findings closed. Eight are closed in code (commits `21587224da`, `fe57accc2f`, `e0fa3307fc`, `e5302c6d4b`, plus `1ddca03a66` for the 11 `TestConfiguredPluginConformance*` tests and `36a009db93` for the homepage RFC card test). The RFC 9234 6-1 and RFC 4360 7-1/7-2 `{not-applicable}` rows are also landed in `standards/rfc/short/`.

Still open, each waiting on a decision of Thomas's:

| Finding | Where it is homed | The decision |
|---------|-------------------|--------------|
| RFC 9494 4.2 synchronization when the Selection_Deferral_Timer expires (helper side) | `plan/post-release/features/spec-gr-advanced.md` Q-1; journal `plan/journal/state-released-only-by-a-message-the-peer-may-never-send.md` | Which local bound: FRR and BIRD differ |
| The refusal-advice commit gate matches message wording | its replacement (typed fix lines judged by the guards themselves) needs a spec, likely an amendment to `spec-gates-share-one-semantic-population.md` | Delete the wording gate now or after the spec; whether the retired-names sweep counts as a check of what a thing is |

The two root-only key-file tests skip without root and were not run.

## For Thomas

| Question | What each answer changes |
|----------|--------------------------|
| May a subagent run `gopls check`? | The ze-work definition says yes; META-DECISIONS says subagents run no code |
| Which VPP throughput statement is true? | The performance page says throughput backs the guide's numbers; 770170950a had said this lab does not benchmark it |
| The two update-report summaries exceed the 108-character budget | 2026-10-12 (about 165) and 2026-10-25 (about 152) are in your wording, for you to shorten |
| Nine other statements disagree between website pages | The earlier text is restored in each |
