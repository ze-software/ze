# `clear ospf counters`

Reset the OSPF SPF\-run history\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear ospf counters`
- Registry path: `clear ospf counters`
- Mode: Daemon
- Wire method: `ze-ospf:clear-counters`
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

Monotonic Prometheus series are not reset\; the SPF\-run log is cleared\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Clear the OSPF SPF run history

Category: Routing protocols

Ze clears only the SPF history that show ospf spf prints\. It does not reset packet or neighbor counters\, which the statistics commands of the other systems do\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
