# GNU program argument syntax conventions

## Meta

| Field | Value |
|-------|-------|
| Spec | The GNU C Library Reference Manual, section 26.1.1 "Program Argument Syntax Conventions" |
| Title | Program Argument Syntax Conventions |
| Author | Free Software Foundation, The GNU C Library Reference Manual |
| Status | GNU project documentation of the command-line conventions `getopt`, `getopt_long` and `argp_parse` implement, not an IETF document |
| Authoritative URL | https://sourceware.org/glibc/manual/latest/html_node/Argument-Syntax.html |
| Source revision | the "latest" manual sourceware.org served on 2026-12-08; the page names no glibc release |
| Source capture | none: no copy of the text is held in this repository (see `Enrolment reason`) |
| Enrolment | blocked |
| Enrolment reason | The GNU C Library Reference Manual is published by the Free Software Foundation under the GNU Free Documentation License and is fetchable, but neither the section's text nor the licence text was captured under standards/gnu/full/ on 2026-12-08. With no captured source, no requirement row can be quoted against it; capturing the section and its licence discharges this. |
| Implementation | ze |
| Implementation reason | `ai/rules/cli.md` binds every program this repository ships to GNU option syntax (`gnu-option-syntax-binds-every-ze-program.md`), and `plan/release/fixes/spec-gnu-option-syntax-across-every-program.md` designs the one option parser every Go program's flag set goes through. |
| Support | - |
| Aggregate | drafts |
| Use cases | - |
| Optional use cases | - |

**Purpose:** the owner rule in `ai/rules/cli.md` names GNU option syntax as
the grammar of every argv Ze reads: two dashes introduce one long option, one
dash a cluster of one-letter options. This summary names the document that
defines those conventions, so the option parser and its tests rest on the
source rather than on habit.

**Scope:** the conventions of section 26.1.1: what makes an argument an
option, short-option clusters, option arguments, the order of options and
operands, the `--` end-of-options marker, the lone `-` operand, and GNU long
options with their `--name=value` form. `getopt`'s programming interface
(`optstring`, `struct option`) is out of scope: Ze declares its options with
Go's `flag.FlagSet`.

## No requirement rows

A row quotes the document's own sentence, and `./le rfc check` refuses a row
whose source text is not under standards/gnu/full/. No copy of the text is
held yet, so this summary declares no row and allocates no id. What the
option-parser design takes from the conventions, and what Go's `flag` package
does instead, is recorded in the `## Facts` section of
`docs/architecture/cli/command-namespacing.md`, each row with its source and
whether it is verified.

Two points of the conventions are where Ze's owner rule is stricter, and the
design states them as Ze's own rule rather than as GNU's: the conventions do
not forbid an option argument that begins with a dash, and they let a user
abbreviate a long option to any unique prefix. `ai/rules/cli.md` refuses the
first by name, and the design refuses an abbreviation as an undeclared option
whose refusal names the declared long option it abbreviates.
