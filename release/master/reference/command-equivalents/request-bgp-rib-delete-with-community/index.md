# `request bgp rib delete-with-community <peer> <family> <community>`

Delete a peer\'s stale routes that carry a community\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp rib delete-with-community <peer> <family> <community>`
- Registry path: `request bgp rib delete-with-community`
- Mode: Daemon
- Wire method: `ze-bgp:rib-delete-with-community`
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

Removes the stale routes of one peer and family that carry a community\, as long\-lived graceful restart does for NO\_LLGR\. The peer\, the family and the community come in that order\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `peer` | union | yes | any value of this type | Peer address | The address of the peer whose stale routes are deleted\. |
| `family` | string | yes | any value of this type | Address family | The family of the stale routes\, such as ipv4\/unicast\. |
| `community` | string | yes | any value of this type | Community in hex | The community in hexadecimal\, as the wire carries it\. |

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
