# `show metrics pool`

Show the memory use and sharing of the BGP attribute tables\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show metrics pool`
- Registry path: `show metrics pool`
- Mode: Read\-only
- Wire method: `ze-bgp:pool-stats`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, live\-slots\, waiting\-slots\, free\-slots\, live\-bytes\, waiting\-bytes\, free\-bytes\, intern\, hits\, dedup\-rate
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Shows how much memory each table of BGP route attributes uses\. Ze stores each value once\, and routes share it\. Live values are in use\. Waiting values are released and not freed yet\, because a read can still see them\. Some always wait\. A number that grows and does not come down means that one read lasts too long\: see show doctor\. Free is room that the next values take\, and needs no action\. The dedup rate is the share of the stored values that were there already\.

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
