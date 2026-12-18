# le action tables (internal/le/le/action)

Owns `leaction`, the action table every le area declares: each action's verb,
purpose, write flag and closed keyword grammar, the typed `Parameter` and its
`Kind`, and the parser, usage line, help pages, value help and refusals read
from that one declaration. It does not render an action's answer (`leroot`
does, so every pipe reaches every action) and it does not register areas
(`internal/le/le/root`).

## Primary design document (read first)

- `docs/architecture/le/le.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and boundary contracts |
| `docs/architecture/le-tooling.md` | le's registration, path and test rules, and its gates |
| `docs/architecture/core-design.md`, "Command engine and composition roots" | The keyword grammar, help words and the manifest in full |
| `ai/META-DECISIONS-SITUATIONAL.md`, "Developer tooling" | Every word le accepts is shown by its help |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | The action table (`leaction.go`), parameters and their parser (`parameter.go`), kinds (`kind.go`), help pages (`page.go`), value help (`valuehelp.go`) and the verb vocabulary (`vocabulary.go`) |
