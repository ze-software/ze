# `show fib dummy`

Show the routes fib\-dummy holds and programs nowhere\.

## Ze command

- Registry path: `show fib dummy`
- Usage: `show fib dummy`
- Mode: Read\-only
- Wire method: `not listed`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: prefix\, next\-hop
- Column order: table\, prefix\, protocol\, route\-type\, next\-hop\, interface\, paths\, programmed
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save\, match\, count\, first\, last\, display\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists every best route the system RIB selected and handed to fib\-dummy\. Each row is held in memory only and written to no forwarding table\, so every row carries programmed\=no\. Named\-table static routes\, policy routing\, the IPsec tunnel\-source guard\, and interface addresses are outside the system RIB and untouched\.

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
