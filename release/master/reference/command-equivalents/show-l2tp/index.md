# `show l2tp`

L2TP tunnel\, session\, and subscriber state\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show l2tp`
- Registry path: `show l2tp`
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

### L2TP tunnel and session totals

Category: VPN and access

### L2TP protocol counters

Category: VPN and access

`show l2tp | statistics`

## Vendor equivalents

### Junos MX
- `show services l2tp summary` (verified, junos\-show\-services\-l2tp\-summary)
  - Intent: L2TP tunnel and session totals
- `show services l2tp summary statistics` (verified, junos\-show\-services\-l2tp\-summary)
  - Intent: L2TP protocol counters

### IOS XR
- `show l2tpv2 statistics` (verified, iosxr\-l2tp)
  - Intent: L2TP protocol counters

### SR OS
- `show router l2tp statistics` (verified, nokia\-cmst\-26\-7\-s2)
  - Intent: L2TP tunnel and session totals

### VyOS
- `show l2tp-server statistics` (verified, vyos\-l2tp)
  - Intent: L2TP tunnel and session totals
