# `show system reload`

Show configuration reload status and transaction history\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system reload`
- Registry path: `show system reload`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-reload`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: status\, history
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, first
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `first <value>`: Limit the reload history to the newest N transactions \(1\-32\); `history`: Show the reload transaction history alone\, newest first; `limit operation <value>`: Narrow the reload history to one transaction by operation ID; `status`: Show the reload generation\, last outcome\, its time\, and last operation ID alone
- Pipe aliases: none

Returns reload generation status alongside the bounded circular history of recent configuration reload transactions \(newest first\, up to 32 entries\)\. Pipe through \'\| status\' for generation\, last outcome\, timestamp\, and last operation ID alone\; pipe through \'\| history\' for transaction history with per\-plugin verify\/apply\/rollback timings\; narrow history with \'\| limit operation \<id\>\' and \'\| first \<1\.\.32\>\'\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Inspect recent configuration reloads

Category: System

Ze reports the outcome of each reload\, including failures\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
