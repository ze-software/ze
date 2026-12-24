# `request bgp reset external <afi> <safi>`

Hard reset external peers for one family\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp reset external <afi> <safi>`
- Registry path: `request bgp reset external`
- Mode: Daemon
- Wire method: `ze-bgp:reset-external`
- Backends: any backend
- Task support: forbidden: the MCP server never answers with a task handle
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: peer\, name\, group\, action\, result\, reason
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Select eBGP peers configured for the family and reset their whole sessions\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `afi` | string | yes | any value of this type | Address family name\. | Registered address family identifier\, such as ipv4\, ipv6 or l2vpn\. |
| `safi` | string | yes | any value of this type | Subsequent address family name\. | Registered subsequent address family\, such as unicast or evpn\. |

## Mapping intents

### Reset whole external BGP sessions selected by address family\. All families on each selected session disconnect\.

Category: BGP

Ze requires an address family\, as in request bgp reset external ipv4 unicast\, and resets the whole session of each external peer configured for it\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR
- `clear bgp ipv4 unicast external` (verified, iosxr\-bgp\-commands)
  - Intent: Reset whole external BGP sessions selected by address family\. All families on each selected session disconnect\.
  - Note: IPv4 unicast example\.

### SR OS

No equivalent listed.

### VyOS
- `reset bgp ipv4 external` (verified, vyos\-bgp)
  - Intent: Reset whole external BGP sessions selected by address family\. All families on each selected session disconnect\.
  - Note: IPv4 peers\. A hard reset drops the whole session\.
