# `request bgp reset peer-group hard <group> <afi> <safi>`

Hard reset group members for one family\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp reset peer-group hard <group> <afi> <safi>`
- Registry path: `request bgp reset peer-group hard`
- Mode: Daemon
- Wire method: `ze-bgp:reset-group-hard`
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

Select group members configured for the family and reset their whole sessions\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `group` | string | yes | any value of this type | Configured peer group name\. | The exact name of the configured peer group to reset or refresh\. |
| `afi` | string | yes | any value of this type | Address family name\. | Registered address family identifier\, such as ipv4\, ipv6 or l2vpn\. |
| `safi` | string | yes | any value of this type | Subsequent address family name\. | Registered subsequent address family\, such as unicast or evpn\. |

## Mapping intents

### Reset whole BGP sessions in a group for peers configured for the chosen family\. All families on those sessions disconnect\.

Category: BGP

Ze takes the group and an address family\: request bgp reset peer\-group hard \<group\> ipv4 unicast\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `reset bgp ipv4 peer-group <group>` (verified, vyos\-bgp)
  - Intent: Reset whole BGP sessions in a group for peers configured for the chosen family\. All families on those sessions disconnect\.
  - Note: IPv4 example\.
