# `show interface rate`

Show per\-second traffic rates on your interfaces\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show interface rate`
- Registry path: `show interface rate`
- Mode: Read\-only
- Wire method: `ze-iface:show-interface-rate`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, rx\-bps\, tx\-bps\, rx\-pps\, tx\-pps
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Narrow interface rates by interface name
- Pipe aliases: none

Returns rx\/tx bytes and packets per second\. Narrow to one interface with \'\| limit name \<name\>\'\. Requires the rate tracker\. For continuous monitoring\, use \'monitor interface rate\' instead\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the current traffic rate of every interface once

Category: Interfaces

Add \| limit name \<name\> for one interface\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
