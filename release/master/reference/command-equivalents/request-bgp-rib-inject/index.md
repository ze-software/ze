# `request bgp rib inject <peer> <family> <prefix>`

Inject a synthetic route into the Adj\-RIB\-In\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp rib inject <peer> <family> <prefix> [origin <origin>] [nhop <nhop>] [nexthop <nexthop>] [aspath <aspath>] [localpref <localpref>] [med <med>]`
- Registry path: `request bgp rib inject`
- Mode: Daemon
- Wire method: `ze-bgp:rib-inject`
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

Behaves as if the route was received from a peer\. Use this for testing policy filters or simulating route announcements\. The peer\, the family and the prefix come first\, in that order\; each attribute after them is typed after its keyword\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `peer` | union | yes | any value of this type | Peer address label | The address the route is filed under\. A link\-local IPv6 address can include its interface zone\. |
| `family` | string | yes | any value of this type | Address family\, such as ipv4\/unicast | The family of the route\, such as ipv4\/unicast\. |
| `prefix` | string | yes | any value of this type | CIDR prefix\, such as 10\.0\.0\.0\/24 | The prefix in CIDR form\, encoded as the route\'s NLRI\. |
| `origin` | string | no | any value of this type | Origin\: igp\, egp or incomplete | igp\, egp or incomplete\. Absent\, the route carries igp\. |
| `nhop` | union | no | any value of this type | Next\-hop IP address | The next hop\. An IPv6 value for an IPv4 prefix needs extended\-nexthop\. |
| `nexthop` | union | no | any value of this type | Next\-hop IP address | The next hop under its long spelling\. Give nhop or nexthop\, not both\. |
| `aspath` | string | no | any value of this type | AS path\, such as 64500\,64501 | The ASNs of the AS\_PATH in order\, separated by commas\. |
| `localpref` | uint | no | any value of this type | LOCAL\_PREF value | The LOCAL\_PREF value\. Absent\, the route carries none\. |
| `med` | uint | no | any value of this type | MULTI\_EXIT\_DISC value | The MULTI\_EXIT\_DISC value\. Absent\, the route carries none\. |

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
