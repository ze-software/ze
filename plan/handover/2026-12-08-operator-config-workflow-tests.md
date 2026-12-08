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
| 1 | `ze config set`, `deactivate`, `activate` on a stored config | Done in 9434d2e3d1 (publish through the store). Left: `ze config edit -f` of a name the store also holds still records the loose file in the stored history; Thomas to say whether `-f` should refuse such a name |
| 2 | Web editor scenarios end to end | Uncommitted: fixtures `internal/test/fixture/ui_fixture_web_*.go` and `register_web_session_fixtures.go`; the web test helper in `internal/component/web/editor_commit_window_test.go` now calls `confirm.StagedReloadRevert` (web unit tests green); drafts `test/draft/ui/web-confirmed-commit-timeout.ci` and `test/draft/web/confirmed-commit-timeout-bar.wb` green; `test/draft/ui/web-resume-after-restart.ci` red (the fixture expects an empty commit-bar string) and `test/draft/ui/web-recover-change-file.ci` red (the other account's pending change shows 0 after recovery: either unsaved web changes do not survive a restart, recovery drops other accounts' work, or the fixture reads the wrong review). An agent was diagnosing both on 2026-12-08. Then stress, promote, commit |
| 3 | `startEphemeralDaemon` (`internal/component/config/cli/cmd_edit.go`) appends `ZE_CONFIG_DIR=` to the environment without removing an existing spelling; check whether an operator's own `ZE_CONFIG_DIR` or `ze.config.dir` overrides the store the editor chose | Not investigated |
| 4 | Thomas to confirm the four session-adoption choices built in e3bdadf591: the opening screen offers, a command adopts; no check that the earlier session is still connected; permission `config set`; only the same user@origin. Once confirmed, record them as a `## Design decisions` row of `docs/architecture/config/yang-config-design.md` | Waiting on Thomas |
| 5 | The SSH driver's `wait` has no bound of its own, so a wait that never matches hangs until the runner's 3-minute kill with no transcript | Not started |

## Known reds met, not caused by this work

- `TestCIAcceptOnlyLint` flags `test/plugin/doctor-bgp-session-stuck.ci` (unchanged in HEAD).
- The full `internal/component/cli` and `internal/component/config/cli` package runs exceed the 20-minute test timeout on the shared machine; scoped runs of every changed area were green.
