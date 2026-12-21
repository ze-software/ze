# A checklist step names a page that changed role

A page gets split (a dispatch page plus one or more detail pages), or a file
moves and a redirect stub takes its old name. The checklist step that told an
agent to check that page for drift was never updated, so it keeps naming the
old target. Nothing fails: the step still resolves to a real file, so an agent
runs it against the wrong page and reports the check done.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-09-07 | - (weekly checklist follow-up) | `website/AI.md` Phase 4 and `ai/skills/ze-weekly-update.md` | After splitting `comparison.md`, both checklist copies named the dispatch page instead of the mirror, and the skill duplicated `website/AI.md`'s checklist | fixed: `website/AI.md` names `data/comparisons/` and `compare/`, and `ai/skills/ze-update-report.md` delegates Phase 4 to `website/AI.md` |
