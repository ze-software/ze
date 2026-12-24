# `monitor interface rate`

Stream per\-second traffic rates for your interfaces\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `monitor interface rate`
- Registry path: `monitor interface rate`
- Mode: Read\-only
- Wire method: `ze-iface:monitor-interface-rate`
- Backends: any backend
- Task support: required: the MCP server always answers with a task handle
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, rx\-bps\, tx\-bps\, rx\-pps\, tx\-pps
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Stream traffic rates for one interface
- Pipe aliases: none

Shows rx\/tx bytes and packets per second\, updating every second\. Narrow to one interface with \'\| limit name \<name\>\'\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Watch live traffic rates of every interface

Category: Interfaces

### Watch live traffic rates of one interface

Category: Interfaces

`monitor interface rate | limit name <name>`

## Vendor equivalents

### Junos MX
- `monitor interface <interface>` (verified, junos\-monitor\-interface)
  - Intent: Watch live traffic rates of one interface
- `monitor interface traffic` (verified, junos\-monitor\-interface)
  - Intent: Watch live traffic rates of every interface

### IOS XR
- `monitor interface` (verified, iosxr\-perfmgmt)
  - Intent: Watch live traffic rates of every interface
- `monitor interface <interface>` (verified, iosxr\-perfmgmt)
  - Intent: Watch live traffic rates of one interface

### SR OS
- `monitor port <port> rate` (verified, nokia\-cmst\-26\-7\-p2)
  - Intent: Watch live traffic rates of one interface

### VyOS
- `monitor bandwidth` (verified, vyos\-troubleshooting\, vyos\-src\-monitor\-bandwidth)
  - Intent: Watch live traffic rates of every interface
- `monitor bandwidth interface <interface>` (verified, vyos\-troubleshooting)
  - Intent: Watch live traffic rates of one interface
