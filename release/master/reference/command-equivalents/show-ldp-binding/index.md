# `show ldp binding`

Show LDP FEC\-to\-label bindings\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ldp binding`
- Registry path: `show ldp binding`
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

### LDP label bindings for each prefix

Category: Routing protocols

## Vendor equivalents

### Junos MX
- `show ldp database` (verified, junos\-show\-ldp\-database)
  - Intent: LDP label bindings for each prefix

### IOS XR
- `show mpls ldp bindings` (verified, iosxr\-ldp\-commands)
  - Intent: LDP label bindings for each prefix

### SR OS
- `show router ldp bindings` (verified, nokia\-cmst\-b)
  - Intent: LDP label bindings for each prefix

### VyOS
- `show mpls ldp binding` (verified, vyos\-mpls)
  - Intent: LDP label bindings for each prefix
