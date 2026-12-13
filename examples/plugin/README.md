# External Plugin Examples (examples/plugin)

Owns runnable reference external Ze plugins in Go (`go/`, built on `pkg/plugin/sdk`) and Python (`python/`, speaking the process wire protocol directly with no Go SDK), demonstrating twin YANG config modules, custom commands, and checked parameters. Does not own the public plugin SDK (`pkg/plugin/`), daemon plugin host (`internal/component/plugin/`), or internal test fixtures (`internal/test/`).

## Primary design document (read first)

- `docs/architecture/plugin/plugin-system.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Third-party external plugin contract, process boundary, and public `pkg/` API |
| `docs/architecture/api/process-protocol.md` | Wire framing, 5-stage startup handshake, declare mode, and JSON event format |
| `docs/plugin-development/README.md` | External plugin development guide |
| `docs/plugin-development/commands.md` | Declaring custom external plugin commands in YANG |
| `docs/plugin-development/schema.md` | Declaring external plugin YANG configuration modules |
| `docs/plugin-development/protocol.md` | External wire protocol and Stage 1 conformance rules |
| `examples/plugin/python/README.md` | Walkthrough of the Python external plugin example |
| `ai/rules/plugins.md` | External plugin ownership, declare-mode purity, and YANG-per-RPC rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `go` | Reference external Ze plugin in Go (standalone `go.mod`) built on `pkg/plugin/sdk` with YANG config and command modules |
| `python` | Reference external Ze plugin in Python (`acme_monitor.py`, `ze_plugin.py`) speaking the process protocol directly without the Go SDK (non-Go) |
