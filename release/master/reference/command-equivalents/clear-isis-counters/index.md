# `clear isis counters`

Reset IS\-IS observational counters and the SPF log\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear isis counters`
- Registry path: `clear isis counters`
- Mode: Daemon
- Wire method: `ze-isis:clear-counters`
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

Monotonic Prometheus series are not reset\; the SPF\-run history is cleared\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Clear the IS\-IS SPF run history

Category: Routing protocols

Ze clears only the SPF run history\. It does not reset packet counters\, which is what clear isis statistics does on Junos and IOS XR and clear router isis statistics does on SR OS\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS
- `clear router isis spf-log` (verified, nokia\-cmst\-s)
  - Intent: Clear the IS\-IS SPF run history

### VyOS

No equivalent listed.
