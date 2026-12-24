# `show l2tp pool`

Show the subscriber address pools and their allocations\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show l2tp pool`
- Registry path: `show l2tp pool`
- Mode: Read\-only
- Wire method: `ze-l2tp:pool-show`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: gateway\, range\-start\, range\-end\, dns\-primary\, dns\-secondary\, address\, block
- Column order: gateway\, range\-start\, range\-end\, total\, allocated\, available\, dns\-primary\, dns\-secondary\, sessions\, ipv6\-pd\, named\-pools\, named\-ipv6\-pools
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Shows the IPv4 and IPv6 subscriber address pools and what each has allocated\. The command takes no argument\: a word typed after it is refused\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the subscriber address pools and how much of them is in use

Category: VPN and access

Ze shows its IPv4 and IPv6 subscriber pools in one answer\. The Junos and IOS XR commands show the pool you name\.

## Vendor equivalents

### Junos MX
- `show network-access aaa statistics address-assignment pool <pool>` (verified, junos\-show\-network\-access\-aaa\-statistics)
  - Intent: Show the subscriber address pools and how much of them is in use

### IOS XR
- `show pool ipv4 name <pool>` (verified, iosxr\-pool)
  - Intent: Show the subscriber address pools and how much of them is in use
- `show pool ipv6 name <pool>` (verified, iosxr\-pool)
  - Intent: Show the subscriber address pools and how much of them is in use

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
