# `show debug profile`

Show stored debug profiles\, one by name \(\| limit name \<name\>\)\, or filtered by module subtree\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show debug profile`
- Registry path: `show debug profile`
- Mode: read\-only\, offline
- Wire method: `ze-debug:show-profile`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: module\, level\, flags\, scopes\; debug\-profiles
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit <name|module> <value>`: Select one stored debug profile by name or filter modules by subtree prefix
- Pipe aliases: none

Reads debug\.zefs and asks no daemon\. With no pipe it lists the profile names\. \| limit name \<name\> prints that profile as a table of module\, level\, flags and scopes\, and \| limit module \<prefix\> then keeps the rows under one subsystem subtree\. Any positional word is refused rather than ignored\.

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
