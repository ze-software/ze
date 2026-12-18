# `show l2tp pool`

Show the subscriber address pools and their allocations\.

## Ze command

- Registry path: `show l2tp pool`
- Usage: `show l2tp pool`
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
