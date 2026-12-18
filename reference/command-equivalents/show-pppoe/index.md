# `show pppoe`

PPPoE session and protocol state\.

## Ze command

- Registry path: `show pppoe`
- Usage: `show pppoe`
- Mode: Read\-only
- Wire method: `ze-l2tp:pppoe-summary`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `interfaces`, `session`
- Answer shape: doc
- Address fields: none
- Column order: session\-count\, interface\-count\, captured\-at\, sessions\-active\, interfaces
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `statistics`: Show PPPoE protocol message counters
- Pipe aliases: none

Without a subcommand\, shows a summary of active sessions\. Pipe to \'\| statistics\' for PPPoE protocol counters\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### PPPoE subscriber sessions

Category: VPN and access

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
