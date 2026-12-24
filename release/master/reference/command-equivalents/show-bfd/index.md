# `show bfd`

Show BFD session state and timer configuration\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show bfd`
- Registry path: `show bfd`
- Mode: Read\-only
- Wire method: `ze-bfd:show-bfd`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `profile`
- Answer shape: tab
- Address fields: peer
- Column order: peer\, state\, mode\, network\-instance\, diag\, detect\-multiplier\, tx\-interval\, rx\-interval\, detection\-interval\, tx\-packets\, rx\-packets\, local\-discriminator\, remote\-discriminator\, refcount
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

### BFD sessions and their state

Category: Routing protocols

### BFD session with one peer

Category: Routing protocols

`show bfd | limit address <peer>`

## Vendor equivalents

### Junos MX
- `show bfd session` (verified, junos\-show\-bfd\-session)
  - Intent: BFD sessions and their state
- `show bfd session address <peer>` (verified, junos\-show\-bfd\-session)
  - Intent: BFD session with one peer

### IOS XR
- `show bfd session` (verified, iosxr\-bfd\-commands)
  - Intent: BFD sessions and their state

### SR OS
- `show router bfd session` (verified, nokia\-cmst\-s)
  - Intent: BFD sessions and their state
- `show router bfd session src <local-address> dest <peer>` (verified, nokia\-cmst\-s)
  - Intent: BFD session with one peer

### VyOS
- `show bfd peer <peer>` (verified, vyos\-src\-show\-bfd)
  - Intent: BFD session with one peer
- `show bfd peers` (verified, vyos\-bfd)
  - Intent: BFD sessions and their state
