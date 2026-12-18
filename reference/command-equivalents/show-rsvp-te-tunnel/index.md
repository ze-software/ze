# `show rsvp-te tunnel`

Show configured RSVP\-TE tunnels and their current state\.

## Ze command

- Registry path: `show rsvp-te tunnel`
- Usage: `show rsvp-te tunnel`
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

### MPLS\, LDP\, and RSVP\-TE state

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
