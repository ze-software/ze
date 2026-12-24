# `request bgp watchdog withdraw <name>`

Withdraw the routes of a watchdog\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp watchdog withdraw <name> [peer <peer>] [if-exists]`
- Registry path: `request bgp watchdog withdraw`
- Mode: Daemon
- Wire method: `ze-bgp:watchdog-withdraw`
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

Ze withdraws every route of the watchdog from each peer that carries it\, and holds them withdrawn across a reconnect until the next announce\. A watchdog none of the selected peers carries is refused\, and the refusal names the ones Ze knows\. One whose routes are already withdrawn is a success\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Watchdog name | The watchdog\'s name\. A name that is also a keyword of this command\, such as peer\, is typed after the keyword name\. |
| `peer` | string | no | any value of this type | Peer address\, or \* for every peer | The peer the routes are withdrawn from\, or \* for every peer that carries the watchdog\. Absent\, the peer the command was sent for\. |
| `if-exists` | flag | no | any value of this type | Succeed when no selected peer has the watchdog | Given\, a watchdog the selected peer does not carry is a success that moves no route\, even when another peer carries it\. With every peer selected\, that is a watchdog no peer carries\. The ExaBGP bridge sends it\, because ExaBGP answers done for such a watchdog\, and a healthcheck probe sends it when it stops\, because the reload that stops it can remove the watchdog too\. |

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
