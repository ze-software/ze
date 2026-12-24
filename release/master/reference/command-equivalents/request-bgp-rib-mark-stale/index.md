# `request bgp rib mark-stale <peer> <restart-time>`

Mark a peer\'s routes stale\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp rib mark-stale <peer> <restart-time> [level <level>] [family <family>]`
- Registry path: `request bgp rib mark-stale`
- Mode: Daemon
- Wire method: `ze-bgp:rib-mark-stale`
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

Graceful restart \(RFC 4724\) marks the routes of a restarting peer stale rather than removing them\. The peer and the restart time come first\, then an optional stale level\, then an optional family that limits the mark to one family\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `peer` | union | yes | any value of this type | Peer address | The address of the peer whose routes are marked\. |
| `restart-time` | uint | yes | any value of this type | Restart time in seconds | Seconds the stale routes are kept before they are purged\. |
| `level` | uint | no | any value of this type | Stale level | The stale level to mark at\. Absent\, level 1\. Level 0 means fresh\, so it is refused\. |
| `family` | string | no | any value of this type | Address family\, such as ipv4\/unicast | Typed after the level\. Given\, only the routes of that family are marked\. |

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
