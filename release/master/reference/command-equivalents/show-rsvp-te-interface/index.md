# `show rsvp-te interface`

Show RSVP\-TE bandwidth allocation per interface\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show rsvp-te interface`
- Registry path: `show rsvp-te interface`
- Mode: Read\-only
- Wire method: `ze-rsvpte:show-rsvp-te-interface`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, available\-bandwidth\, reserved\-bandwidth\, max\-reservable\, max\-bandwidth
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Returns reserved\, available\, and maximum bandwidth for each TE\-enabled interface\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### RSVP\-TE bandwidth per interface

Category: Routing protocols

## Vendor equivalents

### Junos MX
- `show rsvp interface` (verified, junos\-rsvp\-interface)
  - Intent: RSVP\-TE bandwidth per interface

### IOS XR
- `show rsvp interface` (verified, iosxr\-rsvp\-commands)
  - Intent: RSVP\-TE bandwidth per interface

### SR OS
- `show router rsvp interface` (verified, nokia\-cmst\-i)
  - Intent: RSVP\-TE bandwidth per interface

### VyOS

No equivalent listed.
