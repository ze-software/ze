# `request bgp rib withdraw peer <peer> <family> <prefix>`

Withdraw a route from the Adj\-RIB\-In\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp rib withdraw peer <peer> <family> <prefix>`
- Registry path: `request bgp rib withdraw peer`
- Mode: Daemon
- Wire method: `ze-bgp:rib-withdraw`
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

Removes a previously injected or received route from a peer\'s Adj\-RIB\-In\, triggering best\-path recomputation\. The peer\, the family and the prefix are typed in that order\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `peer` | union | yes | any value of this type | Peer address label | The address the route is filed under\. A link\-local IPv6 address can include its interface zone\. |
| `family` | string | yes | any value of this type | Address family\, such as ipv4\/unicast | The family of the route\, such as ipv4\/unicast\. |
| `prefix` | string | yes | any value of this type | CIDR prefix\, such as 10\.0\.0\.0\/24 | The prefix in CIDR form\, encoded as the route\'s NLRI\. |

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
