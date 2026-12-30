---
kind: directive
level: MUST
stage:
---
**A change MUST update the document its row names when it changes user or agent behavior, changes an architecture contract, invariant or documented data flow, makes existing documentation stale, or adds something users or agents have to discover.** Ask whether a reader who trusts the pages would now be misled, or would miss what was built; a private implementation change does neither and needs no prose. Name the file, the section and the change, because "update documentation" tells nobody what to write. Every spec carries the Documentation Update Checklist from `plan/templates/TEMPLATE.md`, each row answered Yes or No, and each Yes naming the file and what to add.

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
