# `show l2tp`

L2TP tunnel\, session\, and subscriber state\.

## Ze command

- Registry path: `show l2tp`
- Usage: `show l2tp`
- Mode: Read\-only
- Wire method: `ze-l2tp:summary`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `config`, `cqm`, `echo`, `health`, `listeners`, `observer`, `pool`, `reliable`, `session`, `shaper`, `tunnel`
- Answer shape: doc
- Address fields: none
- Column order: tunnel\-count\, session\-count\, listener\-count\, captured\-at\, tunnels\-active\, sessions\-active
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `statistics`: Show aggregate L2TP protocol counters
- Pipe aliases: none

Without a subcommand\, shows a summary of tunnels and sessions\. Pipe to \'\| statistics\' for aggregate L2TP protocol counters\.

## Arguments

No command-specific arguments listed.

## Mapping intents

No vendor equivalent has been curated yet for this Ze command.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
