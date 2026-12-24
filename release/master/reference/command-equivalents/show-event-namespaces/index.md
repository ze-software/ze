# `show event namespaces`

Count the recent events Ze still holds\, by namespace\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show event namespaces`
- Registry path: `show event namespaces`
- Mode: Read\-only
- Wire method: `ze-cmd:show-event-namespaces`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: namespace\, count
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Counts the events the ring of recent events holds now\, by namespace\. A full ring drops its oldest event for each new one\, so a count is not a total since the daemon started\, and a namespace with no event left in the ring is absent\.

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
