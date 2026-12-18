# le root registry (internal/le/le/root)

Owns `leroot`, the registry every le area registers into from `init()`
(`Register`, `RegisterActions`, `RegisterHidden`, `RegisterForwarding`), and
everything read from it: dispatch of a typed line, the manifest and the root
page, help pages, completion, `le help ai`, the derived command tree, the
citation resolver the documentation sweep calls, the help-text check, and the
before-dispatch hooks. It does not declare any area's grammar: each area's
action table is `internal/le/le/action`.

## Primary design document (read first)

- `docs/architecture/le/le.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and boundary contracts |
| `docs/architecture/le-tooling.md` | le's registration, path and test rules, and its gates |
| `docs/architecture/core-design.md`, "Command engine and composition roots" | Dispatch, help words, the manifest, hidden and forwarding areas in full |
| `ai/META-DECISIONS-SITUATIONAL.md`, "Developer tooling" | Help, completion and `le help ai` cover every word le accepts |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Registration (`leroot.go`, `hidden.go`, `group.go`), dispatch (`dispatch.go`, `exitcode.go`, `heavy.go`, `admitter.go`, `beforedispatch.go`), the manifest and pages (`manifest.go`, `namespacesummary.go`, `describe.go`), completion and prompts (`complete.go`, `shellcallback.go`, `prompt.go`, `nearest.go`, `tree.go`), `le help ai` (`helpai.go`), the citation resolver (`citation.go`), the launcher words (`launcher.go`) and the self-test (`selftest.go`) |
