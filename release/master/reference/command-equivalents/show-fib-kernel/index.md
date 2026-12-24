# `show fib kernel`

Show the routes this backend programmed into the Linux forwarding table\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fib kernel`
- Registry path: `show fib kernel`
- Mode: Read\-only
- Wire method: `ze-fib:show-fib-kernel`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: prefix\, next\-hop
- Column order: prefix\, table\-id\, next\-hop
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists the routes fib\-kernel programmed into the Linux forwarding table\, each with its prefix\, table and next hop\. A prefix that is in two tables has two rows\. The command takes no argument\: a word typed after it is refused\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show only the kernel routes Ze installed

Category: Routing

Use show route for the whole kernel table\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
