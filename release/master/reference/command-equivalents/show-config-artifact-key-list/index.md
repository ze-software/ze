# `show config artifact <artifact> key list`

List raw artifact keys\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show config artifact <artifact> key list [prefix <prefix>]`
- Registry path: `show config artifact key list`
- Mode: Read\-only
- Wire method: `ze-config:artifact-key-list`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: key
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

List literal\-prefix raw keys from the existing native store inventory\. This private answer requires edit authorization\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `artifact` | string | yes | any value of this type | Artifact\. | Artifact for this private operation\; ownership comes only from authentication\. |
| `prefix` | string | no | any value of this type | Literal raw\-key prefix\. | Optional literal raw\-key prefix\. Omission lists the entire selected artifact\. |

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
