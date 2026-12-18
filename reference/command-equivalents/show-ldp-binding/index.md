# `show ldp binding`

Show LDP FEC\-to\-label bindings\.

## Ze command

- Registry path: `show ldp binding`
- Usage: `show ldp binding`
- Mode: Read\-only
- Wire method: `ze-ldp:show-binding`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: fec\, peer\-address
- Column order: fec\, label\, direction\, peer\-address
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists local and remote label bindings for each FEC \(prefix\)\. Use this to verify label distribution is working\.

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
