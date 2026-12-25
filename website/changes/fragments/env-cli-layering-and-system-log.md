---
spec: env-cli-layering-and-system-log
topic: Config
feature: configuration
pages: docs/architecture/api/commands.md, docs/architecture/testing/ci-format.md, docs/architecture/testing/interop.md, docs/features/ai-first.md, docs/guide/appliance.md, docs/guide/authentication.md, docs/guide/bgp-policy.md, docs/guide/cli.md, docs/guide/command-reference.md, docs/guide/configuration.md, docs/guide/debugging-tools.md, docs/guide/environment-variables.md, docs/guide/fleet-config.md, docs/guide/health-checks.md, docs/guide/lifecycle.md, docs/guide/logging.md, docs/guide/mcp/overview.md, docs/guide/mcp/remote-access.md, docs/guide/mpls.md, docs/guide/operations.md, docs/guide/quickstart.md, website/quality/functional-ci.md, website/quality/verify-debugging.md
compare: none: website/compare/bgp.md and website/compare/nos.md remain accurate against their 2026-12-21 snapshot
checked: docs/features/configuration.md, website/compare/bgp.md, website/compare/nos.md, website/project/index.md, website/quality/quality.md, website/use-cases/appliance-lifecycle/index.md, website/use-cases/exabgp-migration/index.md, website/use-cases/fleet-management/index.md
---

## Before

Logging lived under `environment log` with a single `backend` leaf (`stderr`,
`syslog`, or `kmsg`) and one `destination`, so operators could not run stderr,
kernel logging, and multiple remote syslog hosts at the same time. Arbitrary
subsystem names in `environment log` were accepted silently even when
misspelled, `ze start` offered only hand-wired CLI flags (`--mcp-token`,
`-f`, `-d`/`--debug`, etc.) with inconsistent names and precedence, and
dotted overrides on `ze.*` did not uniformly cover every configuration leaf.
Unrecognized or colliding `ZE_*` / `ze.*` environment variables were silently
ignored instead of being surfaced by `ze doctor`.

## After

Logging now lives under `system log` with independent `stderr`, `stdout`,
`kmsg`, and `syslog` containers, keyed multi-host `system log syslog host
<address>` entries (with `address`, `port`, mandatory `source-address`, and
optional `facility`), and bounded memory-capped fan-out buffering while targets
are unreachable. Subsystem overrides move under `system log subsystem { <name>
<level>; }` and are validated against the compiled startup catalog of canonical
subsystem names (`bgp`, `bgp.peer`, `ssh`, `aaa`, `rsvp.te`, etc.), refusing
typos at config load with closest-match suggestions. Every registered
environment variable and every `system log` leaf now auto-derives a canonical
CLI flag (such as `--mcp-secret`, `--system-log-level`, and `--log-<subsystem>`)
with strict precedence: CLI flags beat OS environment variables (dotted `ze.*`
beating underscore `ZE_*` on overlap), which beat the config file, which beats
schema defaults. `ze doctor` flags unknown `ZE_*` / `ze.*` variables and
underscore-vs-dotted overlaps, `show log levels` returns every registered
subsystem with `levels`, `descriptions`, and `count`, `show log recent` exposes
pending syslog buffer stats (`pending-count`, `dropped-count`, `| limit state
pending`, and `| limit host <addr>`), and `ze exabgp migrate` drops obsolete
ExaBGP `log.*` topic settings with a clear notice.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
