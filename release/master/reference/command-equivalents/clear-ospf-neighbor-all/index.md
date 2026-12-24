# `clear ospf neighbor all`

Tear down every OSPF adjacency so neighbors re\-form\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear ospf neighbor all`
- Registry path: `clear ospf neighbor all`
- Mode: Daemon
- Wire method: `ze-ospf:clear-neighbor`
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

Adjacencies re\-learn from the next Hello\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Drop every OSPF adjacency and let it form again

Category: Routing protocols

Ze has no form for a single neighbor\. Junos and SR OS can also name one\.

## Vendor equivalents

### Junos MX
- `clear ospf neighbor all` (verified, junos\-clear\-ospf\-ospf3\-neighbor)
  - Intent: Drop every OSPF adjacency and let it form again

### IOS XR

No equivalent listed.

### SR OS
- `clear router ospf neighbor` (verified, nokia\-cmst\-n)
  - Intent: Drop every OSPF adjacency and let it form again

### VyOS

No equivalent listed.
