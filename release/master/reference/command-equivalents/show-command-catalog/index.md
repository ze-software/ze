# `show command catalog`

List every command this binary carries with its summary\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show command catalog [filter <filter>]`
- Registry path: `show command catalog`
- Mode: Read\-only
- Wire method: `ze-help:show-command-catalog`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: map
- Address fields: none
- Column order: path\, short\-help\, mode\, usage\, description
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Walks the YANG command tree and the local command registry\, and prints one row per command with its summary\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `filter` | string | no | any value of this type | Text a command\'s path or description must hold\. | Keep only the commands whose path or description holds this text\. A bare first word is the filter too\. |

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
