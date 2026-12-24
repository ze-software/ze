# Finishing Work

**When:** before claiming any work done, complete, or ready to commit, and whenever a defect, a red test, or a missing behavior blocks that claim
**Severity:** blocking
**Related:** planning, testing, interop-and-goal-validation, writing, evidence, rule-precedence, rfc-compliance, never-destroy-work

## Directives

**Judge completion against agreed acceptance criteria and real entry points.** Wire every new exported symbol into a non-test caller first (unused symbols leave the feature unfinished; `./le doc wiring` checks structural wiring). Read the diff hunk by hunk, update every public page the change reaches (`ai/rules/documentation.md`), preserve unrelated unfinished changes, and distinguish tested, unverified, and unimplemented behavior in your report.

**When asked why something is missing—or in a status report—put undone work in the first sentence, never behind mechanism.** Accurate explanations of gates or backlogs feel honest from the inside, yet read as cover when they bury the admission that the work has not started.

**Fix defects that block the goal (including inverse/undo paths and bad tests) regardless of whether they are "pre-existing".** Name the exact producing file and symbol before editing, never offer reduced coverage or weakened assertions as a way out, and ask *how* rather than *whether*. After two failed fixes on one assumption, write that belief down and test it directly; after three, stop and ask the owner which direction to take.

**Route non-blocking finds by who meets them and how big they are** (`ai/META-DECISIONS.md`, "How agents work"): ignore cases no operator, peer, or attacker would plausibly meet; fix small problems in hand (widening the spec's Task and ACs, committing the fix separately); record big problems as one five-column row (`<=600` chars, Fix starting with `fixed: ` or `open: `) in `plan/journal/<class>.md` owned by an existing spec (new spec only if none fits), then close the work in hand. Absent requirements of implemented RFCs get a gap record under `ai/rules/rfc-compliance.md`.

**A test that fails under load is a bug, not an excuse, and unrun checks stay distinct from defects.** Wait on the condition or daemon readiness signal (adding one if missing) rather than raising timeouts. Keep unverified work, known defects, and absent RFC requirements truthfully labeled; commit admission keywords (`review-override`, `rfc-change-ok`) are self-service and never block on asking Thomas (`deriveDebt` enforces push debt from git trailers).

**Finish what was asked without re-asking, drop unasked extras, and clean up only your own leftover artifacts.** Remove spent session scratch, commit scripts/messages, and approval ledgers, plus completed `plan/handover/` files via `./le commit create ... remove <path>`—leaving other sessions' and user files untouched.
