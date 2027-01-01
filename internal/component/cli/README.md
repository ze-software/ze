# CLI and Config Editor (internal/component/cli)

Owns Ze's interactive terminal UI and YANG-driven configuration editor (`Model`, `Editor`, candidate diffs, draft/resume, history, completion, dashboard/ping/traceroute views, and session transcripts), the `ze cli` client (`client`), the shared SSH exec/interactive client (`sshclient`), the shared editor commit contract (`contract`), the drill-down terminal launcher (`menu`), and the headless `.ci` editor test harness (`testing`). Does not own the command model and pipe engine (`internal/component/command`), the SSH server (`internal/component/ssh`), or daemon command dispatch (`internal/component/plugin/server`).

## Primary design document (read first)

- `docs/architecture/cli/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Single-schema, single-command-registry, and platform boundaries |
| `ai/digests/cli-editor.md` | Traced SSH session, keystroke, completion, dispatch, and commit flow |
| `docs/architecture/cli/command-completion.md` | Schema-driven and plugin-command interactive Tab completion |
| `docs/architecture/cli/error-surface.md` | Error framing, message lines, and refusal rendering across CLI surfaces |
| `docs/architecture/cli/color-system.md` | Terminal color and styling rules for the TUI, help, and monitors |
| `docs/architecture/cli/tui-launcher.md` | Shared drill-down terminal menu used by `ze` and `le` |
| `docs/architecture/api/commands.md` | Command dispatch keys, local-data routing, and answer shapes |
| `docs/architecture/api/ipc_protocol.md` | Streaming answer framing read by `cli/client` and `cli/sshclient` |
| `docs/architecture/config/yang-config-design.md` | YANG tree editing, validation, and candidate commit pipeline |
| `docs/architecture/config/change-file-structural-ops.md` | Structural change-file operations, draft recovery, and pending diffs |
| `docs/architecture/testing/ci-format.md` | `.ci` editor test syntax and headless daemon fixture semantics |
| `docs/guide/config-editor.md` | Operator-facing config editor workflows, commit confirmed, and history |
| `ai/rules/cli.md` | CLI grammar, output format, and non-TTY/error contracts |
| `ai/rules/user-facing-errors.md` | Plain-language problem, reason, and fix command requirements |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Interactive TUI `Model`, YANG config `Editor`, candidate diff/draft/resume/history, schema and command completer, views, and transcript recording |
| `client` | `ze cli` and `ze ssh` client entrypoints, local-data routing, streaming answer printing, verb-tree merging, and completion injection |
| `contract` | Editor-neutral commit grammar, conflict, lifecycle, and option types shared by the TUI, web, and API editors without `web` or `api` importing `cli` |
| `localclient` | Shared local-render interactive `cli.Model` runner over the `ze-cli` SSH subsystem (`ze cli` and live stored `ze config edit`) |
| `menu` | Drill-down interactive terminal menu and value prompt shared by `ze` and `le` |
| `protocol` | Transport-agnostic `ze-cli` v1 bounded framing, delta diff/patch, and `ClientSession`/`ServerSession` |
| `sshclient` | SSH exec, `ze-cli` subsystem opener, reverse AI relay, interactive terminal client, and the heartbeat requests of `commit monitored` with the client's end of them |
| `testing` | Headless `.ci` editor test runner, parser, input driver, expectation checker, and simulated daemon fixture |
