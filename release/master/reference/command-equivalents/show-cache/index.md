# `show cache`

List the cached BGP UPDATE message IDs\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show cache`
- Registry path: `show cache`
- Mode: Read\-only
- Wire method: `ze-bgp:cache-list`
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

The answer carries two keys\, \'ids\' and \'count\'\. An ID is listed while its entry is retained\, or while that entry has not expired\. The IDs come alone\, with no retain flag and no consumer state beside them\.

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
