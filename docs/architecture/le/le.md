# le core: action tables and the root registry

Parent: [le Development Tooling](README.md)

The packages under `internal/le/le` are the machinery every le area shares.
An area is one package under `internal/le/` that calls `leroot.Register` and
`leroot.RegisterActions` from `init()`; these packages turn that registration
into dispatch, help, completion, the manifest and refusals, so no area carries
its own. How le shares the command engine with `ze` is
[core-design.md](../core-design.md), "Command engine and composition roots",
which holds the full rules this page summarizes.
<!-- source: internal/le/le/root/leroot.go -- Register, RegisterActions -->

## Packages

| Package | Go name | What it owns |
|---------|---------|--------------|
| `internal/le/le/action` | `leaction` | The action table of one area: each action's verb, purpose, write flag and closed keyword grammar, and the parser, usage, help page and refusals read from it |
| `internal/le/le/root` | `leroot` | The registry of areas, dispatch of a typed line, the manifest, help pages, completion, `le help ai`, the citation resolver and the before-dispatch hooks |
| `internal/le/le/retired` | `leretired` | The retired build tags, harness file names and harness variables, read only by the `le doc check retired-commands` sweep |
| `internal/le/le/human` | `human` | Shell-safe replay of an exact command line |
| `internal/le/le/path` | `lepath` | Repository root, session identity and per-session paths |
| `internal/le/le/tail` | `tail` | The last octets a command wrote, so a refusal can be read from the end of its stderr |

## A keyword is declared once

Each `leaction.Parameter` declares a keyword (or, for the first slot, a
positional value), a kind from the closed set in `kind.go`, a one-line help,
and for an enum or a list its values; it may declare a value source for
completion, a pair (`rename <old> <new>`), whether it is required and whether
it repeats. `leaction.New` panics at `init()` on a table it cannot dispatch:
a parameter with no kind or no help, a positional value of kind string or
not in the first slot, a keyword with a space or a leading dash, or a keyword
declared twice. The listing, the usage line, the manifest, completion and the
help page all render from the same declaration.
<!-- source: internal/le/le/action/parameter.go -- Parameter, checkParameters, checkPositional, checkKeyword, checkTyped -->
<!-- source: internal/le/le/action/kind.go -- Kind -->

le keeps no compatibility layer for a former spelling. A word the action does
not declare, a former keyword included, is refused with exit 2 naming every
complete spelling the action takes (`keywordOf`, `spellings`), and nothing
names a replacement. A tracked line that cites a former spelling is refused by
the documentation sweep's citation judgement as a command le does not hold
([doc.md](doc.md)).
<!-- source: internal/le/le/action/parameter.go -- keywordOf, spellings, parseArguments -->

## Related

- [core-design.md](../core-design.md), "Command engine and composition roots".
- [doc.md](doc.md): the documentation gates, the retired-name sweep included.
- [le-tooling.md](../le-tooling.md): who depends on le, its boundaries, traps and gates.
