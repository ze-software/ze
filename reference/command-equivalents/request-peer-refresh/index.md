# `request peer refresh`

Ask a peer to re\-send all routes \(RFC 2918\)\.

## Ze command

- Registry path: `request peer refresh`
- Usage: `request peer <selector> refresh <family>`
- Mode: Daemon
- Wire method: `ze-bgp:peer-refresh`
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

Sends a ROUTE\-REFRESH message for the specified AFI\/SAFI\. The peer will re\-advertise its entire Adj\-RIB\-Out\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `selector` | string | yes | any value of this type | An address or peer name\; \* or a pattern for refresh\, borr\, eorr and flush | The value is an IP address\, a peer name\, an AS pattern such as as65001\, a glob\, or \* for every peer\. \'refresh\'\, \'borr\'\, \'eorr\' and \'flush\' act on every peer it matches\. \'teardown\'\, \'notify\'\, \'disable\'\, \'enable\'\, \'pause\'\, \'resume\' and \'clear soft\' act on one session\: they refuse \*\, an exclusion such as \!edge1\, and a selector that matches more than one peer\, and they accept a pattern or glob that matches exactly one peer\. |
| `family` | string | yes | any value of this type | Address family\, such as ipv4\/unicast | The address family the ROUTE\-REFRESH asks the peer to re\-send\, such as ipv4\/unicast\. |

## Mapping intents

### Refresh BGP routes without a hard reset

Category: BGP

## Vendor equivalents

### Junos MX
- `clear bgp neighbor <peer> soft-inbound` (verified, junos\-clear\-bgp)
  - Intent: Refresh BGP routes without a hard reset

### IOS XR
- `clear bgp ipv4 unicast <peer> soft in` (verified, iosxr\-bgp\-commands)
  - Intent: Refresh BGP routes without a hard reset

### SR OS

No equivalent listed.

### VyOS
- `reset bgp <peer> soft in` (verified, vyos\-cli)
  - Intent: Refresh BGP routes without a hard reset
