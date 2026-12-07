# A message the peer waits for is never sent

The session starts and nothing errors, but a message the protocol or the test
expects next never reaches the wire, so the run ends on a timeout that names
no cause.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-10-31 | route-policy-0-umbrella (found, not caused) | `test/plugin/rpki-aspa-*`, all 7, QEMU netns on `claude` | Each times out at 25s with `received messages: 0` while the test peer waits for Ze's EOR (message 1); the mock RTR and peer start and Ze logs no ERROR. Red alike at 2e08f27eb5 and at 7c45216f1e (before route policy, booted on its own 7.2.9 kernel) | fixed: `ff15eecba0` (export `final accept`) and `67ead4370a` (`match reject-asn-NO-TRANSIT`) fixed the missing export policy and retired chain syntax; all 7 verified PASS (0.3s–3.6s) in Ze 7.3.0-ze QEMU netns on 2026-12-06 |
| 2026-11-01 | - (found bumping the rustbgpd perf pin) | `le perf send --passive-listen`, `internal/perf/benchmark.go` | rustbgpd (the only passive DUT) sends its OPEN, gets none back and resets with NOTIFICATION 5/0 after 30 s, so its perf run fails the warmup. Passive mode skips `doHandshake` on the receiver and `receiveRaw` drops non-UPDATEs. Since 1427dc96cb, untested | fixed: bc5281e3a0 handshakes passive receiver in both passes; TestRunPassiveListenHandshakesReceiver passes (owner dropped live rustbgpd Docker check 2026-12-07) |
| 2026-11-01 | spec-plugin-reload-applies-or-refuses | `test/reload/bgp-role-export-reload.ci` | First red at 30ff1fce91: after changing the export set, U2 never reached B and b-first timed out despite bgp-level final accept. | fixed: current original fixture PASS (5.1 s) on 2026-11-11, retaining exact U2/U3 wire and single-session assertions (reload-five-originals.log). No producer fix in this continuation; the intervening repair was not isolated. |
