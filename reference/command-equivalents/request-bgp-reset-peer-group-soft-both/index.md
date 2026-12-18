# `request bgp reset peer-group soft both`

Refresh routes in both directions for group members\.

## Ze command

- Registry path: `request bgp reset peer-group soft both`
- Usage: `request bgp reset peer-group soft both <group> <afi> <safi>`
- Mode: Daemon
- Wire method: `ze-bgp:reset-group-soft-both`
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

Request inbound refresh and outbound replay independently for each member\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `group` | string | yes | any value of this type | Configured peer group name\. | The exact name of the configured peer group to refresh\. |
| `afi` | string | yes | any value of this type | Address family name\. | Registered address family identifier\, such as ipv4\, ipv6 or l2vpn\. |
| `safi` | string | yes | any value of this type | Subsequent address family name\. | Registered subsequent address family\, such as unicast or evpn\. |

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
