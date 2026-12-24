# Repository Maintenance

**When:** adding or changing a feature, tool, gate, or generated file, or editing a canonical source whose generated files need a resync
**Severity:** blocking

## Directives

**Update canonical discovery sources in the same change** (`// Design:` headers, `<!-- source: -->` anchors, directory/subsystem `README.md` indexes, `ai/doors/system.md`, `ai/digests/*.md`, `ai/INDEX.md`, owning `docs/architecture/` pages, and a `ze doctor` check for new runtime dependencies). Never hand-edit untracked derived indexes (`ai/CODE-TO-DOCS.md`, `ai/DOCS-TO-CODE.md`, `ai/PACKAGE-MAP.md`). Hook reminders that belong in model context write to stdout (one line for `UserPromptSubmit`); zero-token banners write to stderr.

**Wire every new verification gate into `StagesForMode`** (`internal/le/verify/engine/stages.go`), explicitly naming which of `fullStages`, `staticcheckStages`, and `fastStages` it joins. An unregistered gate compiles, passes unit tests, and checks nothing.

**A commit that first imports a third-party module into code that ships MUST carry the module's entry in `website/data/dependencies.json` and the credits data `./le deps credits update` generates from it (`internal/core/credits/data/`), and a commit that changes the declaration, the data, or a credited work's licence or notice file MUST carry data generated from the declaration it leaves.** The `deps credits` change-set check refuses the commit otherwise. What the entry holds is in `docs/contributing/dependency-approval.md`, "What a new dependency owes".

**A CI job or a suite that ran zero tests MUST report red, whether or not it blocks a push.** "Advisory" says the job does not block a push. It never says that a job can die before its first test unseen: that job hides every defect in what it would have run, for as long as nobody reads it.
**The setup a CI job depends on (the binaries it builds, the restriction it lifts, the tool it installs) MUST be pinned by a test in `internal/le/workflowcheck`, and MUST be built through the native action that owns the list, never a hand-written step.** `TestQEMUNightlyBuildsEveryGuestDaemon` and `TestDockerPeersLiftsTheUsernsRestrictionBeforeItsTests` are the shape: each goes red when the step is missing from the workflow.

## Canonical Sources and Sync Direction

**A generated file MUST NOT be edited. Edit its canonical source, then run its sync command.**

| Canonical source | Generates | Sync command |
|------------------|-----------|--------------|
| `ai/INSTRUCTIONS.md` | `AGENTS.md`, which every agent reads (the sync removes a root `CLAUDE.md`, because Claude Code ignores `AGENTS.md` while one exists) | `./le ai sync update` |
| `ai/skills/*.md` | the per-tool `SKILL.md` stubs, holding each skill's name, description and a pointer to its source | `./le ai sync update` |
| `ai/rules/points/<rule>/` | `ai/rules/<rule>.md` | `./le ai rules update render` |
| A rule's points or manifest | `TRIGGERS.md`, `CORE.md` | `./le ai rules update render`, then `update condensed` |
| `// Design:` headers and `<!-- source: -->` anchors | `ai/DOCS-TO-CODE.md`, `ai/CODE-TO-DOCS.md` (untracked, materialized on demand) | `./le doc index update` |
| Go package doc comments | `ai/PACKAGE-MAP.md` (untracked, materialized on demand) | `./le repo package-map update` |
| `features/*.md` | `docs/features.md` (untracked, derived on demand by the Bash hook) | none (`docs/features.md` has no `./le feature update` verb; validate declarations with `./le feature check`) |
| `standards/rfc/short/*.md` | `docs/features/rfc-status.md`, `ai/RFC-REQUIREMENTS.md`, `standards/rfc/enrolled.txt`, `standards/rfc/not-enrolled.txt`, `standards/rfc/requirements/<stem>.md`, `standards/rfc/graph.tsv` (untracked, materialized on demand) | `./le rfc update` |

**Before editing any file listed in the "Generates" column above, stop. You MUST find its canonical source in the left column and edit that instead.**

- **Project-wide behavior, workflow and agent rules MUST live under `ai/rules/`, never under a tool-specific home such as `~/.claude/rules/`, so every agent discovers the same rule.** A tool-specific file carries only behavior that applies to that tool outside this repository, and `.claude/rules/*.md` are Claude-specific originals that MUST NOT hold shared Ze behavior.
- **`ai/rules/*.md` are rendered from `ai/rules/points/<rule>/` and MUST NOT be edited by hand.** One instruction is one file and its path is its id; the manifest carries the title, the trigger, the severity and the reading order. A point on disk that the manifest does not list is a hard render error, never a silent drop.
