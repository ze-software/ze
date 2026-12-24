# `show ldp neighbor`

Show LDP neighbors and their session state\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ldp neighbor`
- Registry path: `show ldp neighbor`
- Mode: Read\-only
- Wire method: `ze-ldp:show-neighbor`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: transport\-address
- Column order: lsr\-id\, transport\-address\, state\, hold\-time
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Returns peer address\, transport address\, session state\, and hold time for each LDP neighbor\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### LDP neighbors and the state of their sessions

Category: Routing protocols

Ze reports the session state\. On Junos that is show ldp session\: show ldp neighbor there lists the neighbors without it\.

## Vendor equivalents

### Junos MX
- `show ldp session` (verified, junos\-show\-ldp\-session)
  - Intent: LDP neighbors and the state of their sessions

### IOS XR
- `show mpls ldp neighbor` (verified, iosxr\-ldp\-commands)
  - Intent: LDP neighbors and the state of their sessions

### SR OS
- `show router ldp session` (verified, nokia\-cmst\-s)
  - Intent: LDP neighbors and the state of their sessions

### VyOS
- `show mpls ldp neighbor` (verified, vyos\-mpls)
  - Intent: LDP neighbors and the state of their sessions
