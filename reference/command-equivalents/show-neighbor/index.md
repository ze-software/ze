# `show neighbor`

Show the ARP and neighbor discovery table\.

## Ze command

- Registry path: `show neighbor`
- Usage: `show neighbor`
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

### IPv6 neighbor discovery cache

Category: Neighbors

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show ipv6 neighbors` (verified, vyos\-cli)
  - Intent: IPv6 neighbor discovery cache
