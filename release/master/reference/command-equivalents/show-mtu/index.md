# `show mtu`

Measure path MTU and size IPsec and non\-IPsec tunnels\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show mtu [host <host>] [search <exhaustive>]`
- Registry path: `show mtu`
- Mode: Read\-only
- Wire method: `ze-mtu:show-mtu`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `recursive`: Report every probe size tried and every reply received per target
- Pipe aliases: none

Measures the path MTU to every IPsec\, GRE\, VXLAN\, WireGuard\, and IP\-in\-IP tunnel endpoint and to the reference address\. It derives each tunnel ceiling from live encapsulation state\. It reports each tunnel interface as oversized\, tight\, under\-utilized\, or correct\, with the commands that fix it\. The run changes nothing on the router\. With host \<address\>\, Ze measures one address instead of the tunnels\. Use \'\| recursive\' to include every probe sent and every reply received per target\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `host` | union | no | any value of this type | Measure one address instead of the tunnel endpoints\. | The value follows the host keyword and names one IPv4 or IPv6 address\. Ze measures the path MTU to that address alone and skips all tunnels and the reference address\. Ze refuses a hostname because probes go to the typed address\. |
| `search` | enum | no | `exhaustive` | exhaustive\: a slower run that probes every size and discards the cached and reported path MTU\. | The bare word exhaustive makes the run slower and its figure comes from probing every size on the wire\: the path MTU the kernel remembered and the value a router reported are both discarded\, so a stale or poisoned cache value cannot reach the answer\. |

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
