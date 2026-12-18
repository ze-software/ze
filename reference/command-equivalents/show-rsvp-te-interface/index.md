# `show rsvp-te interface`

Show RSVP\-TE bandwidth allocation per interface\.

## Ze command

- Registry path: `show rsvp-te interface`
- Usage: `show rsvp-te interface`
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
