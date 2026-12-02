# `show fib dummy counters`

Show the route and label counters fib\-dummy holds and programs nowhere\.

## Ze command

- Registry path: `show fib dummy counters`
- Usage: `show fib dummy counters`
- Mode: Read\-only
- Wire method: `not listed`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Reports the count of routes fib\-dummy holds in memory\, the install\, replace\, removal\, invalid\-change and refused MPLS label totals since startup\, and forwarding\=none to confirm no route is written to any forwarding table\.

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
