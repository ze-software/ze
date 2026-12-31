# Pipe Output Limiting

## Meta

| Field | Value |
|-------|-------|
| Name | Pipe Output Limiting |
| Kind | daemon |
| Subsystem | config-cli |
| Scope | complete |
| Level | experimental |
| Components | internal/component/command/pipe.go |
| Real-path tests | test/plugin/test-pipe-first-last.ci, test/plugin/rib-pipe-filter.ci |
| Docs | docs/features/pipe-operators.generated.md |
| Doc review | 2026-12-31: the `pipe` metadata is a list in chain order (`pipeChainMeta`), which the description now says, and `applyTake` and the RIB `firstFilter` match the rest. Earlier, 2026-11-28: The pipe catalog describes first and last as row operators. `applyFirst`, `applyLast` and `collectPipeMeta` implement the row limits and report the requested bounds. |
| Defect review | 2026-10-07: audit found no open immediate spec against first and last; journal rows naming a Component, not each re-verified here: blanket-mechanism-hid-missing-cases.md:9, declared-format-contradicts-payload.md:25, declared-format-contradicts-payload.md:28, documentation-shows-config-the-parser-refuses.md:18, green-that-could-not-have-been-red.md:238, guard-message-teaches-the-violation.md:11, silent-fall-through.md:55 |
| Extra criteria | supported: each journal row naming a Component re-verified as fixed or not a defect = none yet |

## Description

`\| first N` and `\| last N` pipe operators bound output to the first or last N ROWS. They act on rows, so a command whose answer has none refuses them by name rather than truncating a document; otherwise the engine cuts the answer, on every surface. Commands that declare them as overrides (e.g. RIB) get early termination in the handler: `\| first N` stops the iterator at N, saving both iteration and serialization cost. `\| last N` keeps a trailing window. JSON output includes a `"pipe"` list that names, in chain order, each operator that selected rows. <!-- source: internal/component/command/pipe.go -- pipeFirst, pipeLast, applyFirst, applyLast, collectPipeMeta -->
