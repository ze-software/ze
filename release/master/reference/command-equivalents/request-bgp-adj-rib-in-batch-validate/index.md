# `request bgp adj-rib-in batch-validate`

Apply a batch of validation decisions\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp adj-rib-in batch-validate [decision <decision>]`
- Registry path: `request bgp adj-rib-in batch-validate`
- Mode: Daemon
- Wire method: `ze-bgp:adj-rib-in-batch-validate`
- Backends: any backend
- Task support: forbidden: the MCP server never answers with a task handle
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, when the answer has rows: status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Applies several validation decisions at once\, at most 256 in one call\; a larger batch is refused\. Each decision is nine words\: the action\, the peer\, the family\, the prefix\, the path ID\, the state\, the message ID\, the peer owner and the connection ID\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `decision` | string | no | any value of this type | Validation decisions | The decisions\, nine words each\. The command refuses a word count that is not a multiple of nine\. |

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
