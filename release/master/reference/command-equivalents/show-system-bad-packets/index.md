# `show system bad-packets`

Show recently captured malformed or offending wire packets\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system bad-packets`
- Registry path: `show system bad-packets`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-bad-packets`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: peer
- Column order: id\, captured\-at\, protocol\, peer\, message\-type\, action\, reason\, length\, truncated\, hex
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `first <value>`: Limit returned bad packet records to the newest N entries \(1\-16\); `limit protocol <value>`: Narrow captured bad packets to one protocol
- Pipe aliases: none

Returns the bounded in\-memory ring of recent offending wire frames captured on malformed\-message\, RFC 7606\, and task\-panic recovery paths \(newest first\, up to 16 records\, each payload capped at 4096 bytes\)\. Pipe through \'\| limit protocol \<name\>\' to filter to one protocol and \'\| first \<1\.\.16\>\' to limit count\.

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
