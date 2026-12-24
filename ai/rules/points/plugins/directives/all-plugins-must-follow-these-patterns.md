---
kind: note
level:
stage:
---
**Read the owning doc before changing plugin boundaries** (`docs/architecture/plugin/plugin-system.md`, `api/commands.md`, `plugin/feature-gates.md`, `command-ownership.md`, `api/process-protocol.md`, `ai/patterns/plugin.md`, and `pkg/plugin/rpc/bridge.go` — use DirectBridge, not EventBus, for request/response).

**Plugins own their full surface:** removing a plugin removes all its features while core and siblings keep working. Every RPC carries a YANG registration (everything with RPCs lives under `plugins/<name>/`), and cross-boundary payloads are self-contained value types with no pointers into another component's state.
