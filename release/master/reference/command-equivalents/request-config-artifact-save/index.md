# `request config artifact <artifact> save name <name> text <text> base <base> review <review>`

Save reviewed text into its private artifact\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request config artifact <artifact> save name <name> text <text> base <base> review <review>`
- Registry path: `request config artifact save`
- Mode: Daemon
- Wire method: `ze-config:artifact-save`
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

Save reviewed text into its private artifact\. The private owner checks the authenticated account\, cancellation and resource allowance\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `artifact` | string | yes | any value of this type | Artifact\. | Artifact for this private operation\; ownership comes only from authentication\. |
| `name` | string | yes | any value of this type | Name\. | Name for this private operation\; ownership comes only from authentication\. |
| `text` | string | yes | any value of this type | Completed private editing text transfer\. | Completed private text transfer\. It holds one editing statement or a whole configuration\, as the command states\. The transfer belongs to the authenticated account\. |
| `base` | string | yes | any value of this type | Base\. | Base for this private operation\; ownership comes only from authentication\. |
| `review` | string | yes | any value of this type | Review\. | Review for this private operation\; ownership comes only from authentication\. |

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
