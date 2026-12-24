# `show bgp rs`

Show route server status and peer states\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show bgp rs`
- Registry path: `show bgp rs`
- Mode: Read\-only
- Wire method: `ze-bgp:show-rs`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: address
- Column order: name\, address\, remote\, up
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit peer <value>`: Narrow route server peers by peer name or address; `status`: Show route server lifecycle status and peer counts; `summary`: Show compact route server summary counts
- Pipe aliases: none

Shows the route server\'s running state\, its lifecycle diagnostics and each tracked peer\, with the peer\'s configured name and address\. One word typed after the command is the peer it narrows to\, run as \| limit peer \<peer\>\, or one of its views\, \| status or \| summary\; any other word is refused\.

## Arguments

No command-specific arguments listed.

## Examples

| Command | Summary |
| --- | --- |
| `show bgp rs` | Show route server status and all tracked peers |
| `show bgp rs \| limit peer edge1` | Show route server state narrowed to one peer |
| `show bgp rs \| status` | Show route server lifecycle and peer count rollups |
| `show bgp rs \| summary` | Show compact route server peer counts |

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
