# `request bgp adj-rib-in accept-routes <peer> <family> <prefix> <path-id> <state>`

Install one pending route under a validation state\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp adj-rib-in accept-routes <peer> <family> <prefix> <path-id> <state> [msg-id <msg-id>] [peer-owner <peer-owner>] [connection-id <connection-id>]`
- Registry path: `request bgp adj-rib-in accept-routes`
- Mode: Daemon
- Wire method: `ze-bgp:adj-rib-in-accept-routes`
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

Installs one pending route under the validation state given\. The peer\, the family\, the prefix\, the path ID and the state come in that order\, then an optional message ID\, then an optional pair of peer owner and connection ID\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `peer` | union | yes | any value of this type | Peer address | The address of the peer that sent the route\. |
| `family` | string | yes | any value of this type | Address family | The family of the route\, such as ipv4\/unicast\. |
| `prefix` | string | yes | any value of this type | Route prefix | The route\'s prefix as the store keys it\. |
| `path-id` | string | yes | any value of this type | Path ID | The ADD\-PATH path ID\, 0 when the session negotiated none\. |
| `state` | uint | yes | any value of this type | Validation state\: 1\, 2 or 3 | 1 for Valid\, 2 for NotFound\, 3 for Invalid\. |
| `msg-id` | string | no | any value of this type | Message ID of the decision | The message the decision is for\. Absent or 0\, the decision is unversioned\. |
| `peer-owner` | uint | no | any value of this type | Peer owner of the source | Typed after the message ID\, with the connection ID\: the source the route came from\. |
| `connection-id` | string | no | any value of this type | Connection ID of the source | Typed after the peer owner\. Both are 0\, or both are nonzero\. |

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
