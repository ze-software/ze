# `request fleet task id <id> retry`

Retry failed targets of a fleet task\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request fleet task id <id> retry`
- Registry path: `request fleet task id retry`
- Mode: Daemon
- Wire method: `ze-managed:fleet-task-retry`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: id\, retry\-of\, state\, retried\, devices\, left\-out\, covered\-by
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Starts a linked retry task over the original failed or unknown targets after checking per\-device rights and preconditions\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | string | yes | any value of this type | Fleet task identifier\. | Fleet task identifier \(task\-\<n\> or task\-x\<32 hex\>\)\. |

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
