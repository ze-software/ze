# le doc check (internal/le/doc/check)

Owns the `le doc check` area (Go package `doccheck`): the documentation gates
`links`, `all`, `templ-output`, `retired-commands`, `retired-selector-values`
and `hierarchy`. It walks the tracked files to resolve links and citations,
finds lines that still name a retired build tag, harness file name, harness
variable or data-plane selector value, and judges every le command a line
cites against what le holds, a former spelling of a command included. It does
not own the retired tooling names (`internal/le/le/retired`), the citation
resolver (`internal/le/le/root`) or the wiring gates it calls
(`internal/le/doc/wiring`).

## Primary design document (read first)

- `docs/architecture/le/doc.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and boundary contracts |
| `docs/architecture/le-tooling.md` | le's registration, path and test rules, and its gates |
| `docs/architecture/core-design.md`, "Command engine and composition roots" | The retired-name sweep and the citation judgement in full |
| `docs/architecture/le/doc.md` | What each action of this area judges |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | The `le doc check` action table, the link and citation gate, the retired-name sweep with its command-citation judgement, and the retired selector value sweep |
