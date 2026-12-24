# `show diagnostic <code>`

Explain one diagnostic code Ze printed\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show diagnostic <code>`
- Registry path: `show diagnostic`
- Mode: read\-only\, offline
- Wire method: `ze-explain:show-diagnostic`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: code\, severity\, summary\, cause\, fix\, examples
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

The answer gives the meaning of the code\, its likely cause and the recommended fix\. It is read from the diagnostic catalog this binary carries and asks no daemon\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `code` | string | yes | any value of this type | Diagnostic code\. | A diagnostic code as a log line or an error message printed it\. An unknown code is refused\. |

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
