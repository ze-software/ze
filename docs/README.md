# Ze Documentation

This directory holds user guides, feature inventories, architecture references, plugin documentation, migration notes, lab guides, and research material. Verify current behavior against the source anchors in each document and, for registered runtime surfaces, against generated registries or runtime introspection commands.

## Information Types

| Type | Location | Source of truth | Purpose |
|------|----------|-----------------|---------|
| Orientation | [architecture.md](architecture.md), [DESIGN.md](DESIGN.md), [why-ze.md](why-ze.md), [history.md](history.md), [ai-development.md](ai-development.md), [glossary.md](glossary.md) | Code plus current feature inventory | Explain what Ze is, its history, and its terminology |
| User guide | [guide/](guide/README.md) | YANG schemas, command handlers, plugins | Operator-facing setup and feature usage |
| Feature inventory | `features.md`, [features/](features/README.md), [canonical feature declarations](../features/README.md) | Source anchors and status labels | Shipped, partial, experimental, and rejected capabilities |
| RFC status | `features/rfc-status.md` | Source anchors, tests, implementation notes, and explicit gaps | Standards support ledger with implemented requirements and gaps |
| Architecture reference | [architecture/](architecture/README.md), [bgp-fsm.md](bgp-fsm.md) | Go packages named in source anchors | Internal design, data flow, wire format, config, testing, and decisions |
| API and wire reference | [architecture/api/](architecture/api/README.md), [architecture/wire/](architecture/wire/README.md) | YANG RPC schemas, parser and encoder code | External command, plugin IPC, text, JSON, and wire contracts |
| Plugin development | [plugin-overview.md](plugin-overview.md), [plugin-development.md](plugin-development.md), [plugin-development/](plugin-development/README.md) | Plugin registry, SDK, RPC packages | How built-in and external plugins register, start, and run |
| ExaBGP migration | [exabgp/](exabgp/README.md), [config-migration.md](config-migration.md), [config-reference.md](config-reference.md) | Migration command and compatibility bridge | Mapping ExaBGP concepts and configuration syntax to Ze |
| Comparisons and benchmarks | [comparison.md](comparison.md), [performance.md](performance.md), [perf-stale-arp.md](perf-stale-arp.md) | Upstream sources and `le perf` benchmarks | Routing daemon comparisons and latency benchmark notes |
| Contributing and tests | [contributing/](contributing/README.md), [functional-tests.md](functional-tests.md) | Native `./le` actions and Go test runners | How documentation, code, and behavior are tested |
| Interop labs and integrations | [labs/](labs/README.md), [integrations/](integrations/README.md) | Docker interop labs and external API references | Isolated dataplane proof and third-party API notes |
| Research and background | [research/](research/README.md) | Historical notes and external references | Design input, not a current behavior contract unless explicitly source-anchored |
| Assets | `logo/`, diagrams | Generated or static assets | Images and presentation material |

## Current Entry Points

| Need | Start here |
|------|------------|
| Run Ze | [guide/README.md](guide/README.md) |
| Test Ze with an AI agent | [guide/ai-agent.md](guide/ai-agent.md) |
| Check project status | [guide/status.md](guide/status.md) |
| Check feature support | `features.md`, [features/README.md](features/README.md), and [../features/README.md](../features/README.md) |
| Check RFC support and gaps | `features/rfc-status.md` |
| Understand architecture | [architecture.md](architecture.md), then [architecture/core-design.md](architecture/core-design.md) |
| Understand plugins | [plugin-overview.md](plugin-overview.md), then [guide/plugins.md](guide/plugins.md) or [plugin-development/README.md](plugin-development/README.md) |
| Check command and API behavior | [guide/command-reference.md](guide/command-reference.md), [architecture/api/commands.md](architecture/api/commands.md) |
| Check config syntax | [config-reference.md](config-reference.md), [guide/configuration.md](guide/configuration.md) |
| Migrate from ExaBGP | [exabgp/exabgp-migration.md](exabgp/exabgp-migration.md), [exabgp/](exabgp/README.md) |
| Migrate a home CPE from VyOS | [guide/migrating-from-vyos.md](guide/migrating-from-vyos.md) |

## Relationships

`features.md` is the public capability index, rendered from the canonical declarations in [../features/README.md](../features/README.md). Each feature row points to a guide or feature page and carries source anchors for implementation evidence.

[guide/](guide/README.md) explains how to use each feature. Guides match the code and YANG schema.

[architecture/](architecture/README.md) explains why and how the implementation is shaped. Pages name concrete packages, files, and runtime registration paths.

[plugin-development/](plugin-development/README.md) describes the external contract. It matches `pkg/plugin/sdk/`, `pkg/plugin/rpc/`, and the 5-stage plugin server startup code.

[research/](research/README.md) holds historical comparisons and design inputs. Check source anchors before treating a research page as current product behavior.

## Runtime Checks

| Surface | Check |
|---------|-------|
| Registered plugins | `./ze show plugin list` |
| All commands | `./ze help command` (filterable, `\| json` for tooling) |
| Root CLI verbs | `./ze help ai` |
| Daemon API endpoints | `./ze help ai api` (`ze-bgp:*`, `ze-iface:*`, and other modules) |
| YANG modules | `./ze schema list` |
| Config validity | `./ze config validate <file>` |
| Feature status | `docs/features.md` plus source anchors |
