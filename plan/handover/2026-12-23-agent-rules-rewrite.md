# Handover: rewriting the agent rules as understanding (2026-12-23)

Thomas asked for guidelines rooted in the underlying cause rather than lists of
orders (programs carry instructions; AI gets guidelines and directions), and for
fewer rules. The first pass landed through `617c2880ff`; a second pass
(2026-12-24, `75fdc43e33`, `a9e34f8f5c`, `323116c515`, `901842739b`,
`66ae9108a0`) condensed `ai/META-DECISIONS.md`, the six untouched `CORE.md`
rules, and `commands`, `completion`, and `planning`. No spec owns the rest, and
nothing here is ordered: it waits until he returns to it.

## Done

- `ai/META-DECISIONS.md` (`75fdc43e33`): rewritten around root causes across
  shared checkout, testing, pre-release, specs, delegation, and reporting
  (770 lines / 8,825 words down to 342 lines / 3,328 words); every standing
  owner ruling preserved.
- `ai/rules/CORE.md` core rules (`a9e34f8f5c`, `323116c515`): rewrote
  `rule-precedence`, `principles`, `git-safety`, `never-destroy-work`,
  `interop-and-goal-validation`, and `rfc-compliance` (retiring 13 redundant
  points; keeping all hard bans and gated slugs).
- Previously done: `pre-release`, `precommit-verify`, `rule-format`
  (`7dc90b5cfc`, `574ae1b11b`, `617c2880ff`).
- Heaviest routed rules (`commands`, `completion`, `planning`, `901842739b`,
  `66ae9108a0`): condensed around root causes, retiring 18 redundant points
  while keeping all 11 gated slugs intact.
- Thomas clarified how he reviews designs (recorded in `ai/META-DECISIONS.md`):
  he shapes user feel (configuration syntax, CLI, API format) and high-level
  software structure (module boundaries, separation of concerns, integration,
  performance architecture), leaving low-level internals to agents. Designs
  presented to him on screen include concrete configuration or API examples and
  a high-level diagram showing how pieces plug together; when he is marked away
  from keyboard, agents continue and hand that high-level summary back when he
  returns.
- Thomas removed the manual terminal design-approval gate (recorded in
  `ai/META-DECISIONS.md` and `ai/rules/planning.md`, with the `./le` gate
  updated to admit judged clean designs directly): ask all open questions
  during design, and once answered and approved by `ze-design-judge`, move
  straight to `ready` and implement.

- Rewrote the 16 remaining domain rules (`df1542cf03`, `56c0a78e8d`,
  `25da20c3de`, plus the Wave 2 render commit): framed `go-standards` with an
  opening 4-cause note while keeping all 13 prescriptive directives intact, and
  rewrote `testing`, `platform-linux`, `rfc-conformance`, `cli`,
  `architecture`, `context-economy`, `evidence`, `plugins`, `repo-maintenance`,
  `user-facing-errors`, `config`, `simplicity`, `performance`, `protocol`, and
  `quality` around root causes (retiring 65 redundant point files total, from
  248 down to 184 points, cutting ungated directives from 147 to 29 while
  preserving all 55 gated bindings).

## Still to rewrite

- `documentation` and `writing` once concurrent edits in the working tree land.
- `ai/META-DECISIONS-SITUATIONAL.md` (and remaining product-scope rulings in
  `ai/META-DECISIONS.md`) still hold product decisions whose home is the
  `## Design decisions` section of a design page.

Take one root cause at a time and keep the git bans and gated hooks absolute.

- `docs/contributing/spec-workflow.md` and `docs/contributing/committing.md`
  carried concurrent edits from another session; update their "Design
  approval" and "Decision-changed" prose once those edits land.

## Questions put to Thomas and not answered

1. Whether he accepts the three substitute tests in
   `spec-wire-edit-2-deferred-ci-substitution`.

## Not a task

`plan/records/release-spec-triage.md` sorts the release specs. Thomas said to
leave the specs where they are and that he will use the page later. Refresh it
from the commit it names before relying on it.
