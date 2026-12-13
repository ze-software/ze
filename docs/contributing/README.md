# Contributing

Parent: [Ze Documentation](../README.md)

Guidance for working on Ze itself: how to test, how to keep documentation
accurate, and how to implement RFC behavior.

Ze development is expected on macOS or Linux. Windows is not a supported development platform.

| Document | Purpose |
|----------|---------|
| [writing-style.md](writing-style.md) | Rule one: how every word in the repository is written. The six habits to avoid, the sentence limits, and how to check your own prose |
| [ze-go-style.md](ze-go-style.md) | Rule one for code: how every line of Go in the repository is written. The judgment rules first, then the rules a tool enforces (their table is in [go-style/tool-rules.md](go-style/tool-rules.md)), then where Ze differs from standard Go |
| [go-style/](go-style/README.md) | The detail of [ze-go-style.md](ze-go-style.md), one page per section it moved out of the core: the tables, long examples, and reasoning |
| [ze-go-style-background.md](ze-go-style-background.md) | The history and reasoning behind [ze-go-style.md](ze-go-style.md): TigerStyle lineage, the sources of its quotations, and how its gates choose what they judge. It holds no rule |
| [go-conventions.md](go-conventions.md) | The Ze-specific Go reference: the package-naming glossary, file headers and cross-references, the `internal/core/env` accessors, typed-numeric-over-string, and API contract comments |
| [ze-python-style.md](ze-python-style.md) | Rules for references to external Python programs. First-party commands, hooks, test drivers, and generators are Go |
| [dependency-approval.md](dependency-approval.md) | Rules for using existing `go.mod` modules and approving third-party dependencies |
| [feature-maturity.md](feature-maturity.md) | Feature declaration model (`features/<id>.md`), maturity ceilings, and `./le feature` gates |
| [rule-authoring.md](rule-authoring.md) | How to change an agent rule: the point files behind `ai/rules/`, the manifest, the generators, and how a hook check binds to one instruction |
| [spec-workflow.md](spec-workflow.md) | The formats around a spec: its status vocabulary, the release buckets, the `Work Not Done` table, the closure gates and what each one reads, the executive summary, and the session handoff |
| [testing.md](testing.md) | How the test suites are organized and run (unit, functional, fuzz, race) |
| [committing.md](committing.md) | How `./le commit create` works: its keywords, what it refuses, what the generated script contains, and what to do when a commit or a push fails |
| [running-commands.md](running-commands.md) | How the `./le` action surface behaves: feature build tags, the changed-set selector, session scratch and binaries, verify logs, the job registry, the Bash guard |
| [patching-the-standard-library.md](patching-the-standard-library.md) | How Ze changes a Go standard-library package at build time with `go build -overlay`, the guard that stops an unpatched build, and what to do when the Go version changes |
| [documentation-testing.md](documentation-testing.md) | The `./le doc check all` drift and contract checks, and how to fix failures |
| [mcp-client-verification.md](mcp-client-verification.md) | The real-client MCP lane Thomas runs: which agent clients (Claude Code, Codex) connect to Ze's MCP server, call `ze_reference`, and what context they report the catalog costs |
| [ci-test-coverage.md](ci-test-coverage.md) | Functional `.ci`/`.et` coverage map and known gaps |
| [navigating-the-code.md](navigating-the-code.md) | How to answer a question without reading a whole file: the `gopls` routes for a Go symbol, and which generated index answers which question |
| [claude-code-cheatsheet.md](claude-code-cheatsheet.md) | Quick reference for the AI-assisted workflow and skills |
| [gh-pages.md](gh-pages.md) | Publishing the documentation site |
| [github-integration.md](github-integration.md) | Inspecting GitHub workflow runs, revisions, and development handoffs |
| [github-notifier.md](github-notifier.md) | Installing maintainer Discord notifications for GitHub Actions results |
| [preview-artifacts.md](preview-artifacts.md) | Building and verifying preview artifacts before a signed release |
| [releasing.md](releasing.md) | Runbook for cutting, verifying, and publishing a signed Ze release |
| [terminal-demos.md](terminal-demos.md) | What a terminal demo or video shows and how it sounds: the owner's decisions on sectioned config loads, the five beats, the two audiences, and the sales-engineer tone |
| [rfc-implementation-guide.md](rfc-implementation-guide.md) | How to implement an RFC: reading, summarizing, and compliance evidence |
| [rfc-conformance-gates.md](rfc-conformance-gates.md) | What `./le rfc check` measures: the artifacts, the nine ratchets, the public ledger guards, the superseded marker, the extraction sign-off, and the claim-discrimination record |
| [error-inventory.md](error-inventory.md) | What `./le arch error-inventory` lists: every place a message reaches a user, its status (`typed`, `plain-names-command`, `plain`), the pre-rank that orders the worklist, and the surface writer table |

For architecture-level testing design (CI format, interop, QEMU), see
[../architecture/testing/](../architecture/testing/README.md).
