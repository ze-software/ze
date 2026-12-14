# le (internal/le)

Owns `le`, Ze's development launcher: the composition root (`register.go`,
package `le`) that blank-imports every tool, and one package per tool area
under this directory. Each area registers itself with `leroot.Register` and
`leroot.RegisterActions` from `init()`, and its package sits at the path its
command name predicts (`le spec journal` is `internal/le/spec/journal`). A
shipped `ze` never links any package here; only the `ze_le` tag does.

## Primary design document (read first)

- `docs/architecture/le-tooling.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and boundary contracts |
| `docs/architecture/le-tooling.md` | Who depends on le, package-path and before-dispatch boundaries, traps, and gates (run one package with `./le test unit pkg path <dir>/`) |
| `docs/architecture/core-design.md`, "Command engine and composition roots" | How le shares the command engine with `ze`, and how an area registers |
| `docs/contributing/running-commands.md` | The launcher, builds, job admission, scratch and session identity |
| `ai/META-DECISIONS-SITUATIONAL.md`, "Developer tooling" | Every word le accepts is shown by its help |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | The composition root and the tests that judge every registered area together (help, completion, `le help ai`, command paths) |
| `le/` | The shared core: action tables (`le/action`), the root registry (`le/root`), the retired tooling names (`le/retired`) and their helpers |
| every other directory | One tool area each, named by the command that reaches it; `le help` lists them |
