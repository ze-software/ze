# `show bfd`

Show BFD session state and timer configuration\.

## Ze command

- Registry path: `show bfd`
- Usage: `show bfd`
- Mode: Read\-only
- Wire method: `ze-bfd:show-bfd`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `profile`
- Answer shape: tab
- Address fields: peer
- Column order: peer\, state\, mode\, vrf\, diag\, detect\-multiplier\, tx\-interval\, rx\-interval\, detection\-interval\, tx\-packets\, rx\-packets\, local\-discriminator\, remote\-discriminator\, refcount
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit address <value>`: Narrow BFD sessions by peer address; `status`: Show BFD session operational status summary; `summary`: Show compact one\-line summary per BFD session
- Pipe aliases: none

List live BFD sessions with peer address\, state\, negotiated timers\, detect multiplier\, and packet counters\. The timers reported are the negotiated ones and not the configured ones\; BFD takes the slower of the two peers\' intervals\. Narrow to one peer with \'\| limit address \<peer\>\'\, or project views with \'\| status\' or \'\| summary\'\. Subcommand\: profile\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### BFD session state

Category: Routing protocols

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
