# `monitor event`

Stream live events as they happen\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `monitor event`
- Registry path: `monitor event`
- Mode: Read\-only
- Wire method: `ze-meta:event-monitor`
- Backends: any backend
- Task support: required: the MCP server always answers with a task handle
- Subcommands: none: this command takes no subcommand
- Answer shape: map
- Address fields: none
- Column order: type\, bgp
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit <peer|event|direction> <value>`: Stream only the events of the peers\, event types or direction named
- Pipe aliases: none

Shows a real\-time feed of internal events\. Narrow it with \| limit event \<types\> to keep the listed event types\, or \| limit event \!\<types\> to leave them out\, and with \| limit peer \<selector\> and \| limit direction received or sent\. One word after the command is the event selection\.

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
