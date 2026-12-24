# `show neighbor`

Show the ARP and neighbor discovery table\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show neighbor`
- Registry path: `show neighbor`
- Mode: Read\-only
- Wire method: `ze-iface:show-neighbor`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: address
- Column order: address\, mac\-address\, device\, family\, state
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit family <value>`: Narrow neighbors by address family \(ipv4\, ipv6\, any\, all\)
- Pipe aliases: none

Lists IPv4 ARP and IPv6 ND entries with MAC addresses and states\. Narrow by address family with \'\| limit family \<ipv4\|ipv6\|any\|all\>\'\. Without a pipe\, shows both families\. For the IPv4\-only view\, \'show arp\' is a shortcut\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the IPv6 neighbor cache

Category: Neighbors

`show neighbor | limit family ipv6`

Without the pipe\, Ze also lists the IPv4 ARP entries\.

## Vendor equivalents

### Junos MX
- `show ipv6 neighbors` (verified, junos\-show\-ipv6\-neighbors)
  - Intent: Show the IPv6 neighbor cache

### IOS XR
- `show ipv6 neighbors` (verified, iosxr\-ip\-stack)
  - Intent: Show the IPv6 neighbor cache

### SR OS
- `show router neighbor` (verified, nokia\-cmst\-n)
  - Intent: Show the IPv6 neighbor cache

### VyOS
- `show ipv6 neighbors` (verified, vyos\-ipv6)
  - Intent: Show the IPv6 neighbor cache
