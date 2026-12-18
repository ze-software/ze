# `show rsvp-te fast-reroute`

Show RSVP\-TE Fast Reroute \(RFC 4090\) protection state\.

## Ze command

- Registry path: `show rsvp-te fast-reroute`
- Usage: `show rsvp-te fast-reroute`
- Mode: Read\-only
- Wire method: `ze-rsvpte:show-rsvp-te-fast-reroute`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: tunnel\-endpoint
- Column order: tunnel\-endpoint\, tunnel\-id\, lsp\-id\, kind\, state\, mode\, node\-protection\, protection\-available\, protection\-in\-use\, bypass
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Returns each configured facility\-backup bypass LSP and each protected LSP with its armed bypass\, mode\, and whether local protection is available and in use\.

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
