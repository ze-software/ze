# `request bgp rib purge-stale <peer>`

Purge a peer\'s stale routes\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp rib purge-stale <peer> [family <family>] [level <level>]`
- Registry path: `request bgp rib purge-stale`
- Mode: Daemon
- Wire method: `ze-bgp:rib-purge-stale`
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

Removes the routes of a peer still marked stale\, as graceful restart does when the restart time runs out\. The peer comes first\, then an optional family\, then an optional stale level\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `peer` | union | yes | any value of this type | Peer address | The address of the peer whose stale routes are purged\. |
| `family` | string | no | any value of this type | Address family\, such as ipv4\/flow | Given\, only that family is purged\. Absent\, every family the peer holds\. |
| `level` | uint | no | any value of this type | Lowest stale level to purge | Typed after the family\. Given\, only the routes at that stale level or above it are purged\: level 2 leaves the routes that are still in their ordinary restart time\. Absent\, every stale route\. |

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
