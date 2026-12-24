# `show event recent`

Show recent events\, newest first\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show event recent`
- Registry path: `show event recent`
- Mode: Read\-only
- Wire method: `ze-cmd:show-event-recent`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: timestamp\, namespace\, event\-type\, source\, subject\, direction\, operation\-id
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `first <value>`: Limit returned events to the newest N records; `limit <namespace|operation> <value>`: Filter recent events by namespace or operation ID
- Pipe aliases: none

Each event includes timestamp\, namespace\, and event\-type\, plus source\, subject\, and direction when present\. Narrow with \'\| limit namespace \<name\>\' or \'\| limit operation \<id\>\'\, and bound output with \'\| first \<N\>\'\. Useful for reconstructing what happened before an incident\.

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
