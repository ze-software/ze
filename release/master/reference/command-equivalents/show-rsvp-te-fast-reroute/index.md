# `show rsvp-te fast-reroute`

Show RSVP\-TE Fast Reroute \(RFC 4090\) protection state\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show rsvp-te fast-reroute`
- Registry path: `show rsvp-te fast-reroute`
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

### RSVP\-TE fast reroute protection

Category: Routing protocols

Ze lists the bypass LSPs and the LSPs they protect\. The Junos and SR OS commands list the bypass LSPs\, and the IOS XR command lists the protected LSPs with their backup\.

## Vendor equivalents

### Junos MX
- `show rsvp session bypass` (verified, junos\-rsvp\-session)
  - Intent: RSVP\-TE fast reroute protection

### IOS XR
- `show mpls traffic-eng fast-reroute database` (verified, iosxr\-mpls\-forwarding\-commands)
  - Intent: RSVP\-TE fast reroute protection

### SR OS
- `show router mpls bypass-tunnel` (verified, nokia\-cmst\-b)
  - Intent: RSVP\-TE fast reroute protection

### VyOS

No equivalent listed.
