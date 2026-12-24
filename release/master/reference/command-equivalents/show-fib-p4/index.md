# `show fib p4`

Show the routes the P4 backend installed\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fib p4`
- Registry path: `show fib p4`
- Mode: Read\-only
- Wire method: `ze-fib:show-fib-p4`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: prefix\, next\-hop
- Column order: prefix\, next\-hop
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists the routes fib\-p4 installed\, each with its prefix and next hop\. The command takes no argument\: a word typed after it is refused\.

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
