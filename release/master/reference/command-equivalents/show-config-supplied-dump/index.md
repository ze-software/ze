# `show config supplied dump <content>`

Show the resolved tree from supplied configuration bytes\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show config supplied dump <content> [name <name>] [strip-private]`
- Registry path: `show config supplied dump`
- Mode: read\-only\, offline
- Wire method: `ze-config-cli:show-config-supplied-dump`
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

Parse and resolve supplied configuration bytes with the same producer as show config dump\. Sensitive values retain its encoded or stripped display\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `content` | string | yes | any value of this type | Input bytes in padded base64\, at most 195\,840 bytes\. | Caller\-held bytes encoded as padded base64\. The whole input is bounded to 195\,840 decoded bytes and never recorded in command history or accounting\. |
| `name` | string | no | any value of this type | Filename label for diagnostics\; no file is opened\. | An optional filename label for diagnostics\, without a directory or control characters\. The default is supplied\.conf\. No file is opened or written\. |
| `strip-private` | flag | no | any value of this type | Replace sensitive values with a marker\. | Replace every sensitive value in the answer with a marker\, so the tree can be shared without its secrets\. |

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
