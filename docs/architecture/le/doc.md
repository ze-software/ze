# le doc check: the documentation gates

Parent: [le Development Tooling](README.md)

`le doc check` is the area of le that judges the repository's documentation
and the lines that cite le. Its package is `internal/le/doc/check` (Go package
`doccheck`). It registers one area in the `[gate]` group with a closed action
table: no action takes a value, each judges the checkout from the repository
root and exits 1 on a finding. The shared dispatch, listing, help page and
refusals come from `internal/le/le/action`.
<!-- source: internal/le/doc/check/register.go -- init -->
<!-- source: internal/le/doc/check/actions.go -- actions, atRoot -->

## Actions

| Action | What it judges | Producer |
|--------|----------------|----------|
| `links` | Instruction links, tracked citations, suppression reasons and `// Design:` references resolve | `runLinks` (`actions.go`, `links.go`, `citation.go`, `names.go`, `repository.go`) |
| `all` | The complete ordered documentation gate | `docwiring.Verify` (`internal/le/doc/wiring`) |
| `templ-output` | Generated templ output matches its sources | `docwiring.TemplOutput` |
| `retired-commands` | No tracked line names a retired build tag, harness file name or harness variable, and no line cites an le command le does not hold | `runRetiredCheck` (`retired.go`, `commandcitation.go`) |
| `retired-selector-values` | No tracked file names a data plane by a retired selector value | `runRetiredSelectorCheck` (`retired_selector.go`) |
| `hierarchy` | Door targets resolve, every `docs/` directory with Markdown has a README linking its files and child directories, and `ai/INDEX.md` paths resolve | `docwiring.Hierarchy` |
<!-- source: internal/le/doc/check/actions.go -- runLinks -->
<!-- source: internal/le/doc/check/retired.go -- sweepRetired -->
<!-- source: internal/le/doc/check/retired_selector.go -- sweepRetiredSelectors -->
<!-- source: internal/le/doc/check/commandcitation.go -- citationsOf -->

## The retired-name sweep

le keeps no compatibility layer for a former spelling: a typed former command
or keyword is refused as any unknown word is, and nothing names its
replacement. `retired-commands` walks the tracked files, skips the declared
historical records, owned journal rows, reseal notes and per-file exceptions,
and names the file and line of every line that still names a retired build
tag, harness file name or harness variable, which `internal/le/le/retired`
declares once with what a caller writes instead. The same walk judges every le
command a line cites against what le holds, so a line that cites a former
spelling of a command is refused as a citation of a command le does not hold,
with the resolver's own reason and no name of what replaced it. The full rules
of both halves are in [core-design.md](../core-design.md), "Command engine and
composition roots".
<!-- source: internal/le/le/retired/retired.go -- Retirements -->
<!-- source: internal/le/doc/check/commandcitation.go -- unheldCitations -->
<!-- source: internal/le/doc/check/retired.go -- newRetiredRecordMatcher, retiredOwnedRowsAfter -->

## The retired selector value sweep

`retired-selector-values` refuses the three old implementation names where a line
uses them to name a data plane, because every selector now says `kernel` or
`vpp`. The place of the word decides: the value of a backend or of a default, the
name of a backend or a data plane ("the kernel backend", not the name of the Linux
tool), one plane of a choice beside `vpp` ("or"), one of two backends named together
("and", before the word "backends"), or an argument that registers or loads a
backend. Elsewhere the same words name a Linux mechanism, a program or a path, and
they are correct.

The check has no list of exceptions. When it misses a shape that names a data
plane, add the shape to `namesDataPlane`, with a fixture line. Until 2026-12-31 it
refused every occurrence and had an exception for each correct one, so new text
about Linux netlink made it fail.
<!-- source: internal/le/doc/check/retired_selector.go -- namesDataPlane -->

## Related

- [core-design.md](../core-design.md), "Command engine and composition roots":
  how le registers areas and actions, and the citation judgement.
- `ai/doors/system.md`: the platform door every change starts from.
- [le-tooling.md](../le-tooling.md): who depends on le, its boundaries, traps
  and gates.
