# `show pppoe`

PPPoE session and protocol state\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show pppoe`
- Registry path: `show pppoe`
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

### PPPoE protocol message counters

Category: VPN and access

`show pppoe | statistics`

## Vendor equivalents

### Junos MX
- `show pppoe statistics` (verified, junos\-show\-pppoe\-statistics)
  - Intent: PPPoE protocol message counters

### IOS XR
- `show pppoe statistics location <node-id>` (verified, iosxr\-pppoe)
  - Intent: PPPoE protocol message counters

### SR OS
- `show service id <service-id> pppoe statistics` (verified, nokia\-cmst\-s)
  - Intent: PPPoE protocol message counters

### VyOS
- `show pppoe-server statistics` (verified, vyos\-src\-pppoe\-server)
  - Intent: PPPoE protocol message counters
