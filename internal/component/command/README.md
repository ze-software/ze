# Command Model and Pipes (internal/component/command)

Owns Ze's shared command infrastructure: command argument definitions, scanning, matching, binding, and YANG-driven validation; answer shapes, column ordering, registered table cells (`RegisterTableCells`, `ChildFieldCell`: one human cell drawn from several fields in `| text` and `| table`, searched by `| match` on a human chain), and text/record/JSON/table/stream renderers; the pipe operator catalog, pipe aliases, and tree/filter/sort/save pipeline; the protocol provider registry (`RegisterProviderCommand`, `RegisterProtocolProvider`: a command its owner opens answers for each protocol through the provider that protocol's plugin registers, keyed by command and protocol, its keys and views merged only into a line that selects it, with `| limit protocol` moved first in the canonical line), the finisher that command's owner registers to complete every provider's answer (`RegisterProviderAnswerFinisher`) and the ordered leftover-word redirects a command's owner and each provider register (`RegisterLeftoverRedirect`); local and local-data command registries; surface-availability predicates (`AnswerSurface`); CLI grammar checks (`grammar`); and root-command/commit registries (`registry`). Must remain owner-agnostic and hold no protocol- or plugin-specific commands or help text.

## Primary design document (read first)

- `docs/architecture/api/commands.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Single command registry shared across CLI, SSH, web, REST, gRPC, and MCP |
| `docs/architecture/command-ownership.md` | Rules on what shared command infrastructure may and must not carry |
| `docs/architecture/cli/output-and-pipes.md` | Data-tree output model, auto-transpose, depth summaries, and pipe operators |
| `docs/architecture/cli/command-namespacing.md` | Command path rooting and keyword-before-value grammar |
| `docs/architecture/cli/command-verbs.md` | Canonical verb set and verb-level promises |
| `docs/architecture/cli/root-namespace-grammar.md` | Grammar rules R1–R9 mechanized by `command/grammar` |
| `docs/architecture/cli/command-completion.md` | Command and argument completion contracts |
| `docs/architecture/cli/plugin-modes.md` | Plugin CLI mode declarations handled by `command/registry` |
| `docs/architecture/api/ipc_protocol.md` | Counted-document and streaming record framing |
| `docs/architecture/api/json-format.md` | JSON response envelopes and kebab-case keys |
| `docs/plugin-development/commands.md` | External plugin command, argument, and pipe-alias declarations |
| `ai/rules/cli.md` | Normative CLI grammar, pipe, and `ResponseData` rules |
| `ai/rules/user-facing-errors.md` | Structured operator error requirements for argument faults |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Command argument model, binding/validation, completion, help/usage generation, answer shapes, pipe catalog/aliases/execution, renderers, local/local-data registration, and surface predicates |
| `commandtest` | Test-only helpers for constructing command argument definitions and verifying payload/shape contracts |
| `grammar` | Pure-function CLI grammar rules (R1–R9, display gates, offline flags, token positions) shared by `./le cli grammar` and runtime checks |
| `registry` | Top-level `ze` root-command registry, plugin CLI mode flags, and daemon-owned configuration commit publication hook |
| `registrywalk` | Test-only walk of every command the composition root registers, judging once every `init()` has run what a registration cannot judge at its own time: `\| limit` key kinds, default selectors, stray words, protocol providers and leftover-word redirects |
