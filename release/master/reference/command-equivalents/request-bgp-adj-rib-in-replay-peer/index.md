# `request bgp adj-rib-in replay peer <peer>`

Replay stored routes to one peer\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp adj-rib-in replay peer <peer> [from-index <from-index>] [max-msg-id <max-msg-id>]`
- Registry path: `request bgp adj-rib-in replay peer`
- Mode: Daemon
- Wire method: `ze-bgp:adj-rib-in-replay`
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

Sends one peer the stored routes every other peer sent\. The target peer comes first\, then an optional index to start from\, then an optional highest message ID\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `peer` | union | yes | any value of this type | Target peer address | The peer the routes are replayed to\. |
| `from-index` | uint | no | any value of this type | Store index to start from | The store index to start from\. Absent\, 0\: every stored route\. |
| `max-msg-id` | string | no | any value of this type | Highest message ID replayed | Typed after the index\. Given\, a route received after that message is left out\. |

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
