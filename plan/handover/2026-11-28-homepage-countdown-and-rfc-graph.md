# Handover: homepage countdown, evidence cards and the RFC history

Written 2026-11-28 and rewritten 2026-11-30 by the session that built the
homepage countdown and the evidence cards. Landed: a975b45a71 (countdown,
Subsystem rows and commit gate, scenario card, RFC card, daily test graphs),
1118c61010 (a git read that runs out of time says so, not "repair"),
ca247222f7 (the RFC history design as judged). Nothing is pushed.

## Open items

| # | Item | State and next step |
|---|------|---------------------|
| 1 | Implement plan/release/validation/spec-site-rfc-recorded-data.md | Thomas approved it from his terminal on 2026-11-30 (digest eb956189a1ed). Its Status still reads design: the main session of the implementing session sets it to ready (the spec-edit hook owes the doors and the cited source reads first, and refuses a subagent), and that commit records Design-approved. The homepage RFC card's two graph slots fill once the build publishes data/rfc/history.json (rfcHistoryArtifact, internal/le/site/home_rfc.go) |
| 2 | Post-release specs and the Subsystem row | Thomas said "Keep the subsystem row as we will be creating a new objective after the release for the next release"; the reading that post-release specs carry the row too was put to him and not confirmed |
| 3 | internal/le/site/browsertest/history_test.go has never run | The browser tests did not build while another session's L2TP authradius change broke compilation; run ./le test unit pkg path ./internal/le/site/browsertest/ once it builds |
| 4 | Hook source digest re-seal | Waits until other sessions commit their uncommitted hook sources |
| 5 | Push of main and the website publication | Needs Thomas's order (./le commit push) |
