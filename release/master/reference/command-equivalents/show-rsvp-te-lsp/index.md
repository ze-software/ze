# `show rsvp-te lsp`

Show RSVP\-TE label\-switched paths\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show rsvp-te lsp`
- Registry path: `show rsvp-te lsp`
- Mode: Read\-only
- Wire method: `ze-rsvpte:show-rsvp-te-lsp`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: tunnel\-endpoint\, sender\-address
- Column order: tunnel\-endpoint\, tunnel\-id\, lsp\-id\, sender\-address\, state\, role\, bandwidth\, in\-label\, out\-label\, ero\, rro
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Returns state\, role \(ingress\/transit\/egress\, or unspecified while the message or configuration that created the LSP is still being handled\)\, reserved bandwidth\, and in\/out labels for each LSP\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### RSVP\-TE LSPs that start at\, cross or end at this router

Category: Routing protocols

## Vendor equivalents

### Junos MX
- `show rsvp session` (verified, junos\-rsvp\-session)
  - Intent: RSVP\-TE LSPs that start at\, cross or end at this router

### IOS XR
- `show rsvp session` (verified, iosxr\-rsvp\-commands)
  - Intent: RSVP\-TE LSPs that start at\, cross or end at this router

### SR OS
- `show router rsvp session` (verified, nokia\-cmst\-s)
  - Intent: RSVP\-TE LSPs that start at\, cross or end at this router

### VyOS

No equivalent listed.
