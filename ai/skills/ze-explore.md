---
name: ze-explore
description: Find and read everything about a topic (code, pages, specs) before proposing changes, and report what exists. Use at the start of work on an unfamiliar area, as /ze-explore <topic>.
---

# Explore Topic

Find and read all files related to a topic before proposing any changes.

The user will specify the topic as an argument: `/ze-explore <topic>`

See also: `/ze-spec` (create a spec from findings), `/ze-design` (stress-test a design)

## Delegation

The main thread gives the scope and phase to `ze-read`, sends independent
briefs together and verifies the returned evidence. It does not run the steps
inline (`ai/rules/planning.md`). The reader follows `ai/rules/context-economy.md`
for symbol lookup and returns any blocking question to the main thread.
Report conclusions and what would disprove them in under 40 lines. Cite the
producing file and symbol for each claim (`ai/rules/evidence.md`).

## Steps

1. **Read the pages first (BLOCKING, `ai/rules/documentation.md`):** `ai/INDEX.md` maps the topic to its page. `ai/DOCS-TO-CODE.md` maps a page to its files. `ai/CODE-TO-DOCS.md` maps a file to its pages. Read those pages before the search below. Say what they answered. Search for what they left silent or got wrong.
2. **Search by category:** For each remaining question, search for files related to the topic:

   | Category | Where to look |
   |----------|--------------|
   | Source code | `internal/`, `pkg/`, `cmd/` |
   | Tests | `*_test.go`, `test/` (`.ci`, `.et`) |
   | Specs | Work-item paths from `./le spec status` and `plan/README.md` |
   | Problem journal | `plan/journal/` |
   | Docs | `docs/` |
   | Config/YANG | `schema/`, `*.yang` |
   | Rules | `.claude/rules/` |

3. **Read each file:** Read every match. Do not skim or skip.
4. **Summarize findings:**
   - Which files exist and what they do
   - Current behavior and patterns used
   - How the pieces connect (data flow, imports, callers/callees)
   - Every place a page from step 1 disagrees with the code you read. Name the page, the sentence, and the producing function. That list is a defect list, and the work that acts on this exploration repairs it (`ai/rules/documentation.md`).
   - Each observed fact (what a unit, a board or an upstream program does) with its source and whether you verified it, ready to be written as a row of the `## Facts` section of its subject's design page (`docs/architecture/README.md`, "Page format").
5. **Propose a plan:** Based on what exists, suggest what to change and how -- extending existing code, not duplicating

Do NOT edit anything. Summarize and propose only. Wait for user approval before making any changes.

## Done when

Done when the step 4 summary, with every page-versus-code disagreement, and the step 5 plan are presented, and nothing was edited.
