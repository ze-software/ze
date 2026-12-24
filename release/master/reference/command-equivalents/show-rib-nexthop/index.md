# `show rib nexthop`

Show each tracked next hop and how it resolves\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show rib nexthop`
- Registry path: `show rib nexthop`
- Mode: Read\-only
- Wire method: `ze-sysrib:show-rib-nexthop`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: next\-hop\, direct\-next\-hop
- Column order: next\-hop\, table\-id\, resolved\, direct\-next\-hop\, igp\-metric\, dependents
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists each next hop the resolver tracks\, under next\-hops\: whether it resolves\, the directly connected next hop it resolves to\, the IGP metric of the way there and the prefixes that depend on it\. The command takes no argument and none of the \| limit keys or views of show rib\: a word typed after it is refused\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Next hops and how they resolve

Category: Routing

The SR OS command covers BGP next hops only\. VyOS lists IPv6 next hops with show ipv6 nht\.

## Vendor equivalents

### Junos MX
- `show route resolution` (verified, junos\-route\-resolution)
  - Intent: Next hops and how they resolve

### IOS XR
- `show rib next-hop` (verified, iosxr\-rib\-commands)
  - Intent: Next hops and how they resolve

### SR OS
- `show router bgp next-hop` (verified, nokia\-cmst\-n)
  - Intent: Next hops and how they resolve

### VyOS
- `show ip nht` (verified, vyos\-ip\-doc)
  - Intent: Next hops and how they resolve
