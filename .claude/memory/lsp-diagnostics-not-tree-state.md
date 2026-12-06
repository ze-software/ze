---
name: lsp-diagnostics-not-tree-state
description: Pushed new-diagnostics compile errors in ze main include tmp/ worktrees and other sessions' edits; never evidence the shared tree is broken
metadata:
  type: project
---

The `new-diagnostics` compile errors pushed into a ze session come from gopls, which also loads throwaway worktrees under `tmp/session/*/` and other sessions' half-finished edits. On 2026-10-31 they twice sent an agent to fix a build break that did not exist.

**Why:** many sessions and agents share one `main` checkout, so a diagnostic names neither the tree nor its owner.

**How to apply:** before telling anyone the shared tree is broken, run `go vet -tags <tag> ./<pkg>/` in `main` (GOOS=linux for linux-only files) and check `git status`. Journal class: `plan/journal/editor-diagnostics-read-as-tree-state.md`.
