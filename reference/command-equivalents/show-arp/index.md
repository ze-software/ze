# `show arp`

Show the IPv4 ARP table \(shortcut for \'show neighbor \| limit family ipv4\'\)\.

## Ze command

- Registry path: `show arp`
- Usage: `show arp`
- Mode: Read\-only
- Wire method: `ze-iface:show-arp`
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
- Command pipes: none
- Pipe aliases: none

Lists IPv4 ARP entries with MAC address and state\. ARP is IPv4\-only\. Use \'show neighbor\' for both families or \'show neighbor \| limit family ipv6\' for the IPv6 ND table\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### IPv4 ARP table

Category: Neighbors

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show arp` (verified, vyos\-cli)
  - Intent: IPv4 ARP table
