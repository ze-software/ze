---
spec: cli-local-render-1-ssh-and-protocol
topic: CLI
feature: cli-commands
pages: docs/guide/cli.md, docs/features/cli-commands.md
compare: none: cli ssh and ze-cli transport split does not alter vendor comparison rows
checked: website/compare/bgp/projects.md, website/compare/nos/security.md
---

## Before

Operators had no `ze ssh` command to request the server-hosted interactive SSH
terminal explicitly, and the daemon SSH server exposed no `ze-cli` subsystem
for bounded client-rendered schema, configuration delta, and multiplexed live
streams.

## After

Operators can run `ze ssh` with the same `--remote`, `--user`, and AI forwarding
flags as `ze cli` to open the server-hosted interactive SSH PTY terminal (while
`-c` single-command execution stays on `ze cli -c`). The daemon SSH server
now registers the long-lived `"ze-cli"` subsystem with RBAC, secret masking,
confirmed-commit origin metadata, clean shutdown draining, bounded `#<id>`/`!<sid>`
line framing, incremental candidate configuration deltas, and coalescing push
streams.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
