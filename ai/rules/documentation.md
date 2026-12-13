# Documentation First

**When:** before you spawn an agent or open a search to learn how a surface works, and whenever an edit changes behavior a page describes
**Severity:** blocking
**Related:** architecture, completion, evidence, context-economy, repo-maintenance, writing

## Directives

**You MUST read the page that covers a surface before you spawn an agent, open a broad search, or read wide code to learn how it works.** Use the hierarchical discovery path: start with `ai/doors/` for system and subsystem boundaries, then `docs/README.md`, the directory `README.md`, or `ai/INDEX.md` to locate the topic, then `ai/PACKAGE-MAP.md`, `ai/digests/`, and the unified bidirectional indexes `ai/CODE-TO-DOCS.md` (code to docs) and `ai/DOCS-TO-CODE.md` (docs to code). Those derived indexes are untracked and materialized on demand by Bash commands naming them or their directory, not by the `Read` or `Grep` tools. The investigation is then authorized by a gap you name: the page is silent on the question, or the page disagrees with the code.
**A change that makes a page wrong MUST carry its page edit in the same piece of work, before the next code edit starts.** A page that disagrees with the code is a defect repaired here rather than reported, and you MUST read the producing function to learn which side is wrong. You MUST NOT defer a page to a final pass, a closing commit, a review gate, or a follow-up spec.

**A design decision Thomas states MUST be written, in the turn he states it, as a row of the `## Design decisions` section of the page that documents its subject, with his record as its Source; a row once written MUST change or leave its page only with him.** The section's format is `docs/architecture/README.md`, "Page format", and `./le doc consistency` judges it. A changed or removed row reaches a commit only through an approved `departs` row of a spec or `./le commit create ... decision-change "<his words>"` run from his terminal; `judgeDecisionRows` (`internal/le/doc/consistency/decisionschange.go`) refuses every other such commit, and a malformed added row.

**A fact observed during research or design (what a unit, a board or an upstream program does) MUST be written, when it is found and before the spec is judged, as a row of the `## Facts` section of the design page of its subject, with its source and whether it is verified. The page holds the fact, and a spec that rests on it MUST cite that row in its `## Design documents` table.** The section's format is `docs/architecture/README.md`, "Page format", and `./le doc consistency` judges it. Whoever holds new evidence corrects the row, with a new Source and Date: the spec quotes the Fact cell verbatim, so a corrected or removed fact fails that spec's `./le spec design check`.
