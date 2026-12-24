# `show geodns`

Show the GeoDNS server status\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show geodns`
- Registry path: `show geodns`
- Mode: Read\-only
- Wire method: `ze-geodns:show-geodns`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Returns whether the server is enabled\, the bind addresses and port\, and the client\-IP source mode\. It also returns the zones\, the nameserver\, host\-set and source counts\, and the current SOA serial\.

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
