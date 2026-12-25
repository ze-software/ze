# Writing

**When:** writing or reviewing any prose in Ze: docs, code comments, error messages, CLI output, YANG descriptions, specs, commit messages, or a product comparison
**Severity:** blocking
**Related:** cli, evidence, rule-format, repo-maintenance, completion

## Directives

**Project text MUST be US English and Simplified Technical English (ASD-STE100 Issue 9), and prose written in Thomas's voice MUST be UK English.** Text about Ze is US English: Go identifiers, comments and godoc, error messages, CLI output, YANG descriptions, `docs/`, `ai/`, `plan/`, and commit messages. Text that is Thomas speaking is UK English (`colour`, `behaviour`, `licence` as a noun): blog posts, articles, essays, emails, and the update reports, all produced under the `/ze-author` skill. A new identifier, comment, doc or error string MUST be US English, and UK spelling that has drifted into `docs/` MUST be fixed opportunistically in a file you already touch, never by a global replace, because some occurrences are quoted external text.
**STE is a guideline. It is not a law, and it is not a gate.** The checker reports and lets the work through, so apply a finding when it makes the text clearer and never rewrite a sentence only to satisfy a count. The six habits, the word choices, the sentence limits, the detail budget, the comparison rules and the config-example rules are in `docs/contributing/writing-style.md`. Read that page before documentation work, a deep prose review, or resolving an STE finding.

## Detail Budget

- **You MUST write what changes the reader's next action, and nothing else.** Detail is a cost the reader pays, not proof that you did the work, so a fact the reader can recover in seconds by opening the code MUST NOT be written down.
- **You MUST cite a location so the reader can navigate, never to show that you looked, and you MUST name the file and the symbol: `session.go` `Session.Run`.** A line number is correct only when the line is the fact, or when a gate or a generator pins it: a stack frame, a generated ledger row, a gate's own message, a `file:line -> sha` audit entry, an `ai/digests/` anchor, a handoff edit range, a `<!-- source: -->` anchor. Everywhere else it rots at the next edit.
- **The artifact budgets, the banned detail patterns, and how to ask a question in plain English are in `docs/contributing/writing-style.md`.** Over budget means cut, never split into two documents.

## Documentation

**A change MUST update the document its row names when it changes user or agent behavior, changes an architecture contract, invariant or documented data flow, makes existing documentation stale, or adds a surface users or agents have to discover.** A private implementation change that meets none of those triggers needs no prose. Name the file and the section and describe the change: "update documentation" is not an instruction. Every spec carries the Documentation Update Checklist from `plan/templates/TEMPLATE.md`, each row answered Yes or No, and each Yes naming the file and what to add.

| # | Category | Location | When to update |
|---|----------|----------|----------------|
| 1 | Feature declaration | `features/<id>.md`, which renders `docs/features.md` (`docs/contributing/feature-maturity.md`) | New user-facing feature, or a change to a feature's scope, evidence or level |
| 2 | User guide | `docs/guide/<topic>.md` | Feature with usage instructions |
| 3 | Config syntax | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` | Config format changes |
| 4 | CLI reference | `docs/guide/command-reference.md` | New or changed CLI commands |
| 5 | API and RPC docs | `docs/architecture/api/commands.md`, `docs/architecture/api/architecture.md` | New or changed RPCs or event types |
| 6 | Plugin guide | `docs/guide/plugins.md`, `docs/plugin-development/` | Plugin SDK or lifecycle changes |
| 7 | Wire format | `docs/architecture/wire/*.md` | Encoding or decoding changes |
| 8 | Plugin SDK rules | `ai/rules/plugins.md` | Registration fields, protocol changes |
| 9 | RFC compliance | `standards/rfc/short/rfcNNNN.md` | New RFC implementation |
| 10 | Test infrastructure | `docs/functional-tests.md`, `docs/architecture/testing/` | New test tools or patterns |
| 11 | Comparison | `docs/comparison.md` with its website copy `website/compare/bgp.md`, `website/compare/nos.md` | Feature parity with other daemons and network operating systems |
| 12 | Architecture | `docs/architecture/core-design.md`, the subsystem doc, and directory `README.md` indexes | Structural design changes, new pages, or moved pages |
| 13 | Route metadata | `docs/architecture/meta/README.md` and `docs/architecture/meta/<plugin>.md` | A plugin sets or reads route metadata keys |
| 14 | Prometheus counters | `docs/plugin-development/metrics.md` or the subsystem telemetry doc | Counters or gauges added or changed |
| 15 | Agent discovery | `ai/rules/repo-maintenance.md`, `ai/INDEX.md`, `ai/doors/system.md`, `<subsystem>/README.md`, `ai/digests/*.md`, `ai/patterns/*.md` | New features, tools, self-checks, verification gates, platform or subsystem boundaries, flow digests, pattern cookbooks, or agent workflows |
| 16 | Website-only pages | `website/use-cases/`, `website/faq/`, `website/labs/`, `website/guides/` | A page there describes the subject (`ai/rules/documentation.md`) |
| 17 | Wiki | The `docs/` page the wiki page follows; `/ze-doc-update` syncs the wiki | Never edited by the change itself (`ai/rules/documentation.md`) |

**When a tool's output misleads its reader, the output MUST be fixed, and a paragraph that tells the reader how to read past it MUST NOT be written in its place.** This covers every output an operator or an agent acts on: a CLI answer, an MCP tool result or error, a `./le` diagnostic, a hook refusal, a `ze doctor` report. The output is met at the moment of use, and a doc, skill or rule note is read only by whoever already knows to look for it. A page explains a result the corrected output cannot carry by itself, and a skill carries only workflow judgment the tool cannot express. Neither one is the repair for an output that is wrong, unclear or hard to discover.

**Every paragraph or table in `docs/`, `ai/patterns/`, `features/`, `ai/doors/`, or a website page that carries a factual claim about syntax, field names, behavior, or data structures MUST carry a source anchor, written `<!-- source: <relative-path> -- <symbol-or-topic> -->` after that paragraph or row.** One anchor per factual paragraph or table, never per sentence and never per file. It MUST NOT sit inside a fenced code block, because an HTML comment renders as visible text there. Put it after the closing fence. A website page is an `.md` or `.html` file under `website/`, except `website/AI.md`, `changes/`, `blog/`, `talks/` and `assets/`; one that makes no claim about what Ze does, such as an index of links, carries none. `./le doc index check` validates the anchors of these trees (`anchorDirs` and `IsWebsitePage`) and no others.
**When you edit a page you MUST verify its existing anchors and fix a stale one, and when you change code you MUST check whether a doc anchors the changed file and update the claim that is now wrong.** You MUST run `./le doc check all` (which includes `./le doc check hierarchy`) on demand after editing any file under `docs/`, `ai/patterns/`, `features/`, `ai/doors/`, `standards/README.md`, or `ai/INDEX.md`, after adding or removing a plugin, or after touching a YANG `ze:command` declaration, and `./le doc index check` after editing a website page. `./le doc check all` is also a stage of `./le verify current` (`fullStages` and `fastStages`), which agents never run directly.

**A path inside a `plan/` record MUST NOT be repointed when the file it names moves.** A spec, a journal row, a debt row and a known-failure shard each describe what was true when they were written, so the path is a fact about that moment rather than a claim about the tree today. `Policed` (`internal/le/doc/citation/policed.go`) keeps those trees out of `./le doc check links` and out of `./le rfc move`'s citation rewrite, and it keeps the live instruction files in by name: `plan/README.md`, the two templates, and the learned indexes.
**Everywhere else the rule is fix on touch: you MUST repair a stale path in a file you are already editing for another reason, and you MUST leave the rest alone.** A rename owes the record trees nothing.
