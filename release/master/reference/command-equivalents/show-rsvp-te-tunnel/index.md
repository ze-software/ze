# `show rsvp-te tunnel`

Show configured RSVP\-TE tunnels and their current state\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show rsvp-te tunnel`
- Registry path: `show rsvp-te tunnel`
- Mode: Read\-only
- Wire method: `ze-rsvpte:show-rsvp-te-tunnel`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: tunnel\-endpoint
- Column order: tunnel\-endpoint\, tunnel\-id\, state\, bandwidth\, ero\-hops
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Returns\, for each LSP this router signals as ingress\, the tunnel endpoint\, the tunnel ID\, the signaling state\, the bandwidth and the explicit route hop count\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### RSVP\-TE tunnels that start at this router

Category: Routing protocols

Junos and IOS XR also list the LSPs that cross or end at the router\.

## Vendor equivalents

### Junos MX
- `show mpls lsp` (verified, junos\-show\-mpls\-lsp)
  - Intent: RSVP\-TE tunnels that start at this router

### IOS XR
- `show mpls traffic-eng tunnels` (verified, iosxr\-mpls\-te\-commands)
  - Intent: RSVP\-TE tunnels that start at this router

### SR OS
- `show router mpls lsp` (verified, nokia\-cmst\-l)
  - Intent: RSVP\-TE tunnels that start at this router

### VyOS

No equivalent listed.
