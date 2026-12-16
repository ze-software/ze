# Public Plugin SDK and Wire RPC (pkg/plugin)

Owns the public Go SDK (`sdk`), shared wire RPC and answer protocol codec (`rpc`), and streaming record producer types (`.`) imported by both internal and third-party external Ze plugins. Does not own the daemon-side plugin host, process supervisor, or composition root (`internal/component/plugin/`), and stays generic with no plugin-specific logic.

## Primary design document (read first)

- `docs/architecture/plugin/plugin-system.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Public `pkg/` contract rules, process boundary invariants, and generic-SDK requirement |
| `docs/architecture/api/process-protocol.md` | Wire framing, 5-stage startup handshake, declare mode, runtime RPCs, and event delivery |
| `docs/architecture/api/ipc_protocol.md` | Width-framed answer wire grammar and streaming record protocol |
| `docs/architecture/api/commands.md` | `PipeDecl`, command execution envelopes, and unified command contract |
| `docs/architecture/plugin/component-boundaries.md` | Boundaries between `pkg/plugin`, `pkg/ze`, and `internal/component/plugin` |
| `docs/plugin-development/README.md` | External plugin author contract and SDK guide |
| `docs/plugin-development/protocol.md` | External wire protocol and Stage 1 conformance rules |
| `docs/plugin-development/schema.md` | External YANG schema declaration rules |
| `ai/digests/plugin-transport.md` | Event-down, RPC-up, and `DirectBridge` transport flow |
| `ai/rules/plugins.md` | Declare-mode purity, cross-boundary value types, and plugin ownership rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Streaming record producer types (`Row`, `Record`, `Records`) shared between plugin command handlers and the answer protocol |
| `rpc` | Wire RPC envelopes, capability/schema declarations, Stage 1 declaration types and their message-only checks (commands, pipes, protocol providers, leftover-word redirects), width-framed answer writer, and buffered record collapse helpers |
| `sdk` | Public Go plugin SDK hiding internal vs external process transport (`Plugin`, lifecycle callbacks, state store RPCs, command and event handlers) |
