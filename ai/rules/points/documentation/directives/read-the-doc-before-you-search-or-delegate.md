---
kind: directive
level: MUST NOT
stage:
rationale: ai/rationale/documentation.md
---
**You MUST read the page that covers a surface before you spawn an agent, open a broad search, or read wide code to learn how it works.** Skipping it pays twice for an answer Ze already holds, and builds a second mechanism beside the one the page describes. Read in the six-step order of `docs/contributing/navigating-the-code.md`: session rules, `ai/doors/system.md`, the nearest enclosing `<subsystem>/README.md` (`ai/INDEX.md` locates a topic), its primary `docs/architecture/` design doc with the cross-cutting docs and `ai/digests/`, the producing code through `./le go symbols list path <file>` and `gopls`, then the matching rows of `ai/rules/TRIGGERS.md` and `ai/META-DECISIONS-SITUATIONAL.md`, with `docs/contributing/ze-go-style.md` before the first Go edit. Grep the derived indexes (`ai/CODE-TO-DOCS.md`, `ai/DOCS-TO-CODE.md`, `ai/PACKAGE-MAP.md`) from Bash, which builds them; the `Read` and `Grep` tools do not. Then investigate from a gap you name: the page is silent on the question, or it disagrees with the code.

**A change that makes a page wrong MUST carry its page edit in the same piece of work, before the next code edit starts.** Until it lands, a reader who trusts the page is misled with no signal, so you MUST NOT defer it to a final pass, a closing commit, a review gate, or a follow-up spec. A page that disagrees with the code is a defect you repair rather than report, and you MUST read the producing function first, because either side can be the wrong one.
