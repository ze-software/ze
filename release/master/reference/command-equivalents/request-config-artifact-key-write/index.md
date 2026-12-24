# `request config artifact <artifact> key <key> write transfer <transfer>`

Write one raw artifact key\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request config artifact <artifact> key <key> write transfer <transfer>`
- Registry path: `request config artifact key write`
- Mode: Daemon
- Wire method: `ze-config:artifact-key-write`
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

Write complete private source bytes to one explicit key through the native store writer and complete artifact staging\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `artifact` | string | yes | any value of this type | Artifact\. | Artifact for this private operation\; ownership comes only from authentication\. |
| `key` | string | yes | any value of this type | Explicit raw storage key\. | One explicit raw storage key\. The native store validates its complete key grammar before reading or writing it\. |
| `transfer` | string | yes | any value of this type | Transfer\. | Transfer for this private operation\; ownership comes only from authentication\. |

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
