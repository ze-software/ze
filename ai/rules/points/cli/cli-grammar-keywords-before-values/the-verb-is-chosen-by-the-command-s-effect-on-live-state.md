---
kind: note
level:
stage:
---
**Choose the verb by its effect on live state, and keep selectors unambiguous.**
- **Read-only:** `show` (snapshot) or `monitor` (stream). Display commands stop at the subject, narrow via `| limit <key> <val>` (`PipeFilter.Keys`) or `| extensive`, and enumerate without `list`/`detail` subcommands (where a separate enumeration sibling is needed, spell it `list`, never `ls`/`dir`/`all`, and never share a slot with a positional selector per `R11`).
- **Operational actions:** `request`, `clear`, `create`, `set`, `delete`, `update`, `cache` — keeping their mandatory positional or typed selector before the pipe (keywords before values; no `selector` operator keyword). Config-tree objects stay under `set`/`delete`, never mirrored as RPCs.
- **Outbound message / perturbation:** `send <protocol> <selector> <form>` sends an operator-supplied message; `debug` (double-gated by authz and fail-closed runtime enablement) perturbs live behavior.
- **Explicit everything selector:** destructive or set-wide commands (`clear`, `delete`, `flush`, `reset`, `withdraw`, `update`, `refresh`, `restart`, `disconnect`) refuse a bare prefix and require explicit `all` or typed wildcard (e.g., `peer *`), naming valid forms in the refusal. Owner exception (2026-11-14): bare `delete agent skill` acts on every harness found (same as `agent all`).

The R1–R11 grammar rules live once in `internal/component/command/grammar` and are checked by `./le cli grammar` (`docs/architecture/cli/root-namespace-grammar.md`, `docs/architecture/cli/command-verbs.md`). Replace unreleased grammar outright instead of aliasing it, and find every programmatic sender before renaming a path.
