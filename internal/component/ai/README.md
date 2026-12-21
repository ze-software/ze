# SSH-Forwarded AI Assistant (internal/component/ai)

Owns the always-on, zero-Fantasy seam for `request ai`: the nil-able `Runner`
registry (`seam.go`), the command-only (`config false`) YANG schema
(`yang/ze-ai-cmd.yang`), and the `pluginserver.RegisterRPCs` stub handler
(`register.go`). Does not own `charm.land/fantasy`, provider HTTP clients, or
the tool loop; those live in the opt-in `ze_ai` sub-package `runner/` outside
`feature-gates.txt`, linked solely by `cmd/ze/hub/register_ai.go`
(`//go:build ze_ssh && ze_ai`).

## Primary design document (read first)

- `docs/architecture/ai-assistant.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Compile-tag boundaries, single command registry, and platform rules |
| `docs/architecture/plugin/feature-gates.md` | Always-on seam (`bfd/api`) and opt-in non-discovered tag (`ze_fleet_ui`) rules |
| `docs/architecture/cli/command-verbs.md` | Canonical verb selection (`request ai`) |
| `docs/architecture/command-ownership.md` | Command registration ownership and self-containment |
| `docs/architecture/core-design.md` | Section 19 component import boundaries |
| `ai/rules/plugins.md` | Registration, YANG-per-RPC, and cross-boundary value rules |
| `ai/rules/user-facing-errors.md` | Operator-facing problem, reason, and exact fix command format |

## Packages here

| Package | Build gate | Responsibility |
|---------|------------|----------------|
| `.` | always-on | Zero-Fantasy `Runner` / `ToolBridge` / `Event` seam, `RegisterRunner` / `RegisteredRunner`, operator errors, and `ze-ai:request` / `ze-ai:chat` RPC stubs |
| `yang` | always-on | Command-only (`config false`) `ze-ai-cmd.yang` declaring `request ai prompt` (with a `ze:rest-of-line` text leaf) and `request ai chat` |
| `runner` | `ze_ai` (via `cmd/ze/hub/register_ai.go`) | Opt-in `charm.land/fantasy` runner (`openaicompat`, `openai`, `anthropic`); declares no `yang/`, RPC, plugin, or command registration |
