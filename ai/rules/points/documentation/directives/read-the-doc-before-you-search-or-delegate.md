---
kind: directive
level: MUST NOT
stage:
rationale: ai/rationale/documentation.md
---
**You MUST read the page that covers a surface before you spawn an agent, open a broad search, or read wide code to learn how it works.** Use the hierarchical discovery path: start with `ai/doors/` for system and subsystem boundaries, then `docs/README.md`, the directory `README.md`, or `ai/INDEX.md` to locate the topic, then `ai/PACKAGE-MAP.md`, `ai/digests/`, and the unified bidirectional indexes `ai/CODE-TO-DOCS.md` (code to docs) and `ai/DOCS-TO-CODE.md` (docs to code). Those derived indexes are untracked and materialized on demand by Bash commands naming them or their directory, not by the `Read` or `Grep` tools. The investigation is then authorized by a gap you name: the page is silent on the question, or the page disagrees with the code.
**A change that makes a page wrong MUST carry its page edit in the same piece of work, before the next code edit starts.** A page that disagrees with the code is a defect repaired here rather than reported, and you MUST read the producing function to learn which side is wrong. You MUST NOT defer a page to a final pass, a closing commit, a review gate, or a follow-up spec.
