---
spec: cli-local-render-2-local-client
topic: CLI
feature: cli-commands
pages: docs/features/cli-commands.md, docs/guide/cli.md, docs/guide/config-editor.md, docs/guide/ssh-ai-assistant.md, docs/guide/bgp-policy.md, docs/guide/operations.md, docs/guide/ze-install.md, docs/plugin-development/commands.md
compare: none: rg across docs/comparison.md and website/compare/ found no comparison row describing ze cli local rendering vs ze ssh server PTY
checked: website/compare/nos/management.md, docs/guide/command-reference.md, docs/architecture/api/commands.md, website/faq/faq.md, website/guides/index.md
---

## Before
Interactive `ze cli` and live stored `ze config edit` ran the terminal user interface on the router over a remote SSH PTY, so every keystroke, cursor move, completion dropdown change, scroll, resize, diff gutter draw, and live view tick waited on terminal ANSI round trips.

## After
Interactive `ze cli` and live stored `ze config edit` now render the terminal interface locally using a cached daemon schema and compact state deltas over the `ze-cli` SSH subsystem, authenticating once and keeping commits, validation, secret masking, and role checks on the router while failing closed with a clear message pointing to `ze ssh` when connecting to a router without `ze-cli`.

## Corrects
none

## Exposure
none

## Upstream
none

## Asked by
none
