# `show fib dummy`

Show the routes fib\-dummy holds and programs nowhere\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fib dummy`
- Registry path: `show fib dummy`
- Mode: Read\-only
- Wire method: `ze-fib:show-fib-dummy`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: prefix\, next\-hop
- Column order: table\, prefix\, protocol\, route\-type\, next\-hop\, interface\, paths\, programmed
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `counters`: Show the route and label counters fib\-dummy holds and programs nowhere
- Pipe aliases: none

Lists every best route the system RIB selected and handed to fib\-dummy\. Each row is held in memory only and written to no forwarding table\, so every row carries programmed\=no\. The counters view \(\| counters\) reads the held\-route and label\-refusal counters\. Named\-table static routes\, policy routing\, the IPsec tunnel\-source guard and interface addresses are outside the system RIB\, and fib\-dummy leaves them untouched\. The command takes no argument\: a word typed after it is refused\, except counters\, which runs that view\.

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
