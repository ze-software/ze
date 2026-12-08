# Operator configuration workflow tests: what remains

Thomas asked for tests that prove an operator can safely edit, commit, roll
back, confirm, discard, create and delete editing sessions, and cancel and
restore work, then approved the plan ("Ok please implement it"). The work is
ordered, not spec-owned. Five commits have landed:

| Commit | What |
|--------|------|
| e3bdadf591 | Shell rollback and numbered diff of a stored config publish through the store; archive refuses a trailing file; file-mode rollback refused inside the editor's confirmed window; `disconnect` drops only the named session; file-mode commit with nothing pending answers "no changes to commit"; session adoption restored (`adopt <id>`, `adopt all`); `cli.NewSessionEditor` shared with the test harness; `confirm.StagedReloadRevert` shared by daemon and harness; session edits refuse an unreadable committed config |
| 2173dda88d | Headless editor harness mirrors production session editors (simulated daemon, confirm window, out-of-band commit, fixed session ids) and 244 `.et` scenarios green |
| 79fec564ba | Shell rollback chain `.ci` through the real binary (red proven by mutation) |
| 3f5d027373 | A leaf committed twice is written once in the config file (`buildCommitMeta`) |
| 5c7f7d3774 | SSH session-editor driver holds several live sessions (`open`, `@name`, `hold`, `no-daemon`) and 12 live-daemon `.ci` scenarios (stress-repro 40 invocations, no failure) |

## Items still open

| # | Item | State |
|---|------|-------|
| 1 | `ze config set`, `deactivate`, `activate` on a stored config | Done in 9434d2e3d1 (publish through the store); `ze config edit -f` of a stored name refuses (ed0cc94222, Thomas's ruling) |
| 2 | Web editor scenarios end to end | Done: fe377e711a (after a restart the web review and pending count showed 0 while commit applied the resumed changes; fixed) and 75c4f401d5 (confirmed-commit timeout, restart resume, change-file recovery, browser bar journey; stressed) |
| 3 | `startEphemeralDaemon` (`internal/component/config/cli/cmd_edit.go`) appends `ZE_CONFIG_DIR=` to the environment without removing an existing spelling; check whether an operator's own `ZE_CONFIG_DIR` or `ze.config.dir` overrides the store the editor chose | Not investigated |
| 4 | The four session-adoption choices | Thomas accepted them; recorded as Design decisions rows of `docs/architecture/config/yang-config-design.md` (ed0cc94222) |
| 5 | The SSH driver's `wait` has no bound of its own, so a wait that never matches hangs until the runner's 3-minute kill with no transcript | Not started |

## Known reds met, not caused by this work

- `TestCIAcceptOnlyLint` flags `test/plugin/doctor-bgp-session-stuck.ci` (unchanged in HEAD).
- The full `internal/component/cli` and `internal/component/config/cli` package runs exceed the 20-minute test timeout on the shared machine; scoped runs of every changed area were green.
