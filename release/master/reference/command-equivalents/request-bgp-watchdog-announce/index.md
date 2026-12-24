# `request bgp watchdog announce <name>`

Announce the routes of a watchdog\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp watchdog announce <name> [med <med>] [peer <peer>] [if-exists]`
- Registry path: `request bgp watchdog announce`
- Mode: Daemon
- Wire method: `ze-bgp:watchdog-announce`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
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

Ze announces every route of the watchdog to each peer that carries it\, and the routes stay announced across a reconnect\. The peer is every peer\, \*\, or one address\. A watchdog whose routes a process gave refuses med\, because Ze cannot change the MED of an update text it did not write\. A watchdog none of the selected peers carries is refused\, and the refusal names the ones Ze knows\. One whose routes are already announced is a success\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Watchdog name | The watchdog\'s name\. A name that is also a keyword of this command\, such as med\, is typed after the keyword name\. |
| `med` | uint | no | any value of this type | MED override | The MED the configured routes are announced with\, in place of their own\. Absent\, each route keeps its configured MED\. |
| `peer` | string | no | any value of this type | Peer address\, or \* for every peer | The peer the routes are announced to\, or \* for every peer that carries the watchdog\. Absent\, the peer the command was sent for\. |
| `if-exists` | flag | no | any value of this type | Succeed when no selected peer has the watchdog | Given\, a watchdog the selected peer does not carry is a success that moves no route\, even when another peer carries it\. With every peer selected\, that is a watchdog no peer carries\. The ExaBGP bridge sends it\, because ExaBGP answers done for such a watchdog\. |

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
