# Deactivate / Activate

## Meta

| Field | Value |
|-------|-------|
| Name | Deactivate / Activate |
| Page | docs/guide/config-deactivate.md |
| Kind | daemon |
| Subsystem | config-cli |
| Scope | complete |
| Level | experimental |
| Components | internal/component/config/parser.go, internal/component/config/prune.go, internal/component/config/cli/cmd_deactivate.go |
| Real-path tests | test/parse/cli-config-deactivate-container.ci, test/parse/cli-config-deactivate-leaf.ci, test/parse/cli-config-activate.ci |
| Docs | docs/guide/config-deactivate.md |
| Doc review | 2026-11-28: `PruneInactive` removes marked nodes at apply. `Editor.applyNodeActivation` refuses individual all-leaf positional list entries, the exception identified in the operator guide. |
| Defect review | 2026-10-07: open: plan/release/fixes/spec-peer-deactivate-and-bulk-route-purge.md (a deactivated peer is removed rather than paused) |
| Extra criteria | supported: deactivate then activate a peer on a running daemon keeps its identity = none yet |

## Description

The `inactive:` prefix preserves a leaf, container, list entry or leaf-list value in the file and skips it at apply. For positional all-leaf list entries such as `nlri`, deactivate the parent container. CLI: `ze config deactivate/activate <file> <path>`. TUI: `deactivate <path>` / `activate <path>`. Engine-level, no schema annotation required. <!-- source: internal/component/config/parser.go -- applyInactive dispatch --> <!-- source: internal/component/config/prune.go -- PruneInactive removes inactive subtrees and leaves --> <!-- source: internal/component/config/cli/cmd_deactivate.go -- one-shot CLI verb -->
