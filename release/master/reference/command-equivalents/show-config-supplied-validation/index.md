# `show config supplied validation <content>`

Validate supplied configuration without applying it\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show config supplied validation <content> [name <name>]`
- Registry path: `show config supplied validation`
- Mode: read\-only\, offline
- Wire method: `ze-config-cli:show-config-supplied-validation`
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

Check supplied configuration with the existing full validation producer\. An invalid configuration retains its diagnostics and failed verdict\. Nothing is applied\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `content` | string | yes | any value of this type | Input bytes in padded base64\, at most 195\,840 bytes\. | Caller\-held bytes encoded as padded base64\. The whole input is bounded to 195\,840 decoded bytes and never recorded in command history or accounting\. |
| `name` | string | no | any value of this type | Filename label for diagnostics\; no file is opened\. | An optional filename label for diagnostics\, without a directory or control characters\. The default is supplied\.conf\. No file is opened or written\. |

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
