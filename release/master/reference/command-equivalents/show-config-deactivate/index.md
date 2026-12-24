# `show config deactivate <file> <content>`

Return a detached file transformed by one deactivate command\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show config deactivate <file> <content> [dry-run]`
- Registry path: `show config deactivate`
- Mode: read\-only\, offline
- Wire method: `ze-config-cli:show-config-deactivate`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: blob
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Read a confined source file and apply one base64\-encoded deactivate command\. The transformed text is returned without changing the source or live candidate\. The local route also reads stdin when file is \-\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `file` | string | yes | any value of this type | Configuration filename on the answering host\. | A configuration filename on the answering host\. Daemon routes confine the path to configured directories\. |
| `content` | string | yes | any value of this type | Input bytes in padded base64\, at most 195\,840 bytes\. | Caller\-held bytes encoded as padded base64\. The whole input is bounded to 195\,840 decoded bytes and never recorded in command history or accounting\. |
| `dry-run` | flag | no | any value of this type | Return only the masked change preview\. | Return the masked difference without serializing a changed configuration\. Every form remains detached and never publishes into a file or live candidate\. |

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
