# `clear isis adjacency all`

Tear down every IS\-IS adjacency so neighbors re\-form\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear isis adjacency all`
- Registry path: `clear isis adjacency all`
- Mode: Daemon
- Wire method: `ze-isis:clear-adjacency`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, when the answer has rows: status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Adjacencies re\-learn from the next Hello\; the circuit is not closed and the configuration is unchanged\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Clear IS\-IS adjacencies

Category: Routing protocols

## Vendor equivalents

### Junos MX
- `clear isis adjacency all` (verified, junos\-clear\-isis\-adjacency)
  - Intent: Clear IS\-IS adjacencies

### IOS XR

No equivalent listed.

### SR OS
- `clear router isis adjacency` (verified, nokia\-cmst\-a)
  - Intent: Clear IS\-IS adjacencies

### VyOS

No equivalent listed.
