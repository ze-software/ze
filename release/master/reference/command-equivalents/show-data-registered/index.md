# `show data registered`

List the key patterns registered by all subsystems\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show data registered [pattern <pattern>]`
- Registry path: `show data registered`
- Mode: read\-only\, offline
- Wire method: `ze-config-storage:show-data-registered`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: pattern\, description
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists the storage key patterns registered by subsystems\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `pattern` | string | no | any value of this type | Exact registered key pattern | Read one exact registered key pattern\. An unknown pattern is refused\. |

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
