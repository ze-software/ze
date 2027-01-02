# Handover: what is left after `commit monitored`

**Spec:** none. `spec-commit-monitored` is closed in 432964f1b5.
**Branch:** main
**Goal:** finish the items that no spec owns. Each one stands alone.

## Status

Done and on `origin/main` since 2 January 2027:

| Commit | What it holds |
|--------|---------------|
| ad4957671d | `commit monitored <seconds>`, its settings, tests and pages |
| 2519e62cd6, 45cfadfea8 | The risk warning when a plain commit changes the route of your own session |
| b48e9b665d | A monitored commit always ends, and rolls back at once when the connection closes |
| ee31af7495 | The end of a commit window shows above an older error, and the `ze.conf` warning names a fix that works |
| 8b491298c6 | The record that the `environment` block is legacy |

Owned by a spec, so not in the list below:

- `commit confirmed` keeps a half-applied change until its deadline, and a panic in the
  transaction coordinator can leave a part applied:
  `plan/release/fixes/spec-commit-stopped-by-a-defect-is-undone.md` (skeleton).
- The removal of the `environment` block:
  `plan/release/fixes/spec-environment-block-removed.md` (skeleton).

## Decisions that wait for Thomas

| Decision | Recommendation |
|----------|----------------|
| Warn when a plain `commit now` gives another TCP MD5 password to the BGP peer that carries your session. Today there is no warning | Yes, and the warning never shows the password. A wrong one cuts you off |
| Repeat the network tests under load on the `claude` Linux server | Yes |
| The last line of the lockout video: "I hope you'll find this new feature of Ze useful", as in the 2:22 cut, or "Unlike me, be careful when making changes" | He watches the 2:22 cut first. The older one is 2:15 |

## Remaining work

1. **TCP MD5 password, if he says yes.** `bgpRiskLayer` in
   `internal/component/bgp/plugin/verify_risk.go` reduces the password to "set" or "not set"
   before the comparison. Compare the value there, and put no value in the warning. The secret
   case of `TestPluginRiskWarnings` in `verify_risk_test.go` demands silence, so its change goes
   to `ze-test-judge`. Remove the limit from
   `docs/architecture/config/transaction-protocol.md`, `docs/guide/config-editor.md` and
   `website/changes/fragments/commit-risk-warning-session-route.md`.
2. **Repeated runs, if he says yes.** The tests are `test/plugin/commit-monitored-*.ci`. They need
   Linux and root. `commit-monitored-quit.ci` failed once on a busy Mac, because the terminal
   joined Escape to the next letter; the script now presses Enter between them. The two tests
   with a real outage of 5 seconds, `settings` and `operator-settings`, are the most sensitive
   to a slow machine.
3. **OpenSSH itself.** The refusal of a client that is not Ze's was tested with a Go SSH client.
   The test guest has no OpenSSH.
4. **Wiki.** `editor-workflow`, `cli`, `cli-tour`, `glossary`, `comparison`, `firewall`,
   `policy-routing`, `configuration`, `configuration-reference`, `feature-inventory` and
   `command-reference` follow at the next update report.
5. **A comment.** `SessionRoute` in `pkg/plugin/rpc/types.go` does not say that an absent
   `RouteProtocol` means that nobody can tell the owner. `pkg/plugin/rpc/session_route.go` does.

## Known and left

- `ze cli` shows nothing new when a change cuts you off before the answer to the command
  arrives. The reason appears once the connection carries data again. The guide says so.
- A client that answers "not yet" just before each limit can prolong its own window by a few
  loss times after the period. Its user can do the same with `force`.
- The fix in the `ze.conf` warning ends in `cli`, also when the operator typed `ze ssh`.
- Another user whose session saw the window open reads how it ended, without the name of its
  owner.

## Then

For item 1, one job at a time:

```
./le job run label md5-risk quiet command ./le test unit pkg path ./internal/component/bgp/plugin/ run Risk
./le job run label md5-net quiet command ./le test qemu ci test test/plugin/commit-monitored-risk.ci
```

Read `1/1 PASS` in the log of the second one. Its exit status alone does not show that a test ran.
