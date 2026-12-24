# `request config artifact <artifact> rollback name <name> revision <revision>`

Roll back an artifact configuration\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request config artifact <artifact> rollback name <name> revision <revision>`
- Registry path: `request config artifact rollback`
- Mode: Daemon
- Wire method: `ze-config:artifact-rollback`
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

Publish one verified native history revision inside the private artifact\. Pending candidate and interrupted publication fences remain enforced\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `artifact` | string | yes | any value of this type | Artifact\. | Artifact for this private operation\; ownership comes only from authentication\. |
| `name` | string | yes | any value of this type | Name\. | Name for this private operation\; ownership comes only from authentication\. |
| `revision` | uint | yes | any value of this type | One\-based history revision\. | One\-based ordinal in the native stored history\, newest first\. |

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
