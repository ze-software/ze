---
kind: directive
level: MUST
stage:
applies: recording a design decision Thomas states, or changing a page's Design decisions section
---
**A design decision Thomas states MUST be written, in the turn he states it, as a row of the `## Design decisions` section of the page that documents its subject, with his record as its Source.** That page is what an agent reads before it edits the code, so a ruling written anywhere else is broken by somebody who had no way to know it existed. The section's format is `docs/architecture/README.md`, "Page format", and `./le doc consistency` judges it.

**A row once written MUST change or leave its page only with him.** The change reaches a commit through an approved `departs` row of a spec or through `./le commit create ... decision-change "<his words>"` run from his terminal; `judgeDecisionRows` (`internal/le/doc/consistency/decisionschange.go`) refuses every other such commit, and a malformed added row.
