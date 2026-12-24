# `show yang completion`

Show YANG paths available for tab completion\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show yang completion [min-prefix <min-prefix>]`
- Registry path: `show yang completion`
- Mode: read\-only\, offline
- Wire method: `ze-config-yang:show-yang-completion`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: prefix\, path\, min\-chars\, max\-chars\, siblings\; name\, source\, type\, description
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists every valid completion point in the command tree\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `min-prefix` | uint | no | any value of this type | Minimum disambiguation depth to report | The shortest disambiguation depth a collision is reported at\. |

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
