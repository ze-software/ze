# Handover: rewriting the agent rules as understanding (2026-12-23)

Thomas asked for guidelines rooted in the underlying cause rather than lists of
orders (programs carry instructions; AI gets guidelines and directions), and for
fewer rules. The first pass landed through `617c2880ff`; a second pass
(2026-12-24, `75fdc43e33` through the `commands`/`completion`/`planning` render
commit) condensed `ai/META-DECISIONS.md`, the six untouched `CORE.md` rules,
and `commands`, `completion`, and `planning`. No spec owns the rest, and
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
- Heaviest routed rules (`commands`, `completion`, `planning`): condensed
  around root causes, retiring 18 redundant points while keeping all 11 gated
  slugs intact.

## Still to rewrite

- `ai/rules/points/`: the remaining routed domain rules (`platform-linux`,
  `testing`, `go-standards`, `cli`, `rfc-conformance`, `plugins`,
  `architecture`, `repo-maintenance`, `context-economy`, `evidence`,
  `user-facing-errors`, `performance`, `config`, `simplicity`, `protocol`,
  `quality`), plus `documentation` and `writing` once concurrent edits in
  the working tree land.
- `ai/META-DECISIONS-SITUATIONAL.md` (and remaining product-scope rulings in
  `ai/META-DECISIONS.md`) still hold product decisions whose home is the
  `## Design decisions` section of a design page.

Take one root cause at a time and keep the git bans and gated hooks absolute.

## Questions put to Thomas and not answered

1. Which areas he shapes himself and which he delegates (OSPF, IS-IS, L2TP,
   IPsec and the firewall were the examples). The planning rules still require
   his approval of every design, which contradicts the delegation he described.
2. Whether to restore a separate clause under design questions saying an answer
   shows the configuration an operator would write. (The requirement is already
   present under "Reports and messages" in `ai/META-DECISIONS.md`.)
3. Whether he accepts the three substitute tests in
   `spec-wire-edit-2-deferred-ci-substitution`.

## Not a task

`plan/records/release-spec-triage.md` sorts the release specs. Thomas said to
leave the specs where they are and that he will use the page later. Refresh it
from the commit it names before relying on it.
