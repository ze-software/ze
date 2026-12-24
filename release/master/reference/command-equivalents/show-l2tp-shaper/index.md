# `show l2tp shaper`

Show each shaped subscriber session and its rates\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show l2tp shaper`
- Registry path: `show l2tp shaper`
- Mode: Read\-only
- Wire method: `ze-l2tp:shaper-show`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: subscriber\-id\, access\-type\, interface\, download\-rate\-bps\, upload\-rate\-bps\, tunnel\-id\, session\-id\, applied\-at
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists each shaped subscriber session with its download and upload rate\. The command takes no argument\: a word typed after it is refused\.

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
