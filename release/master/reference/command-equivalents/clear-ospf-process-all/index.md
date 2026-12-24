# `clear ospf process all`

Full OSPF reset\: tear down every adjacency and re\-run SPF\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear ospf process all`
- Registry path: `clear ospf process all`
- Mode: Daemon
- Wire method: `ze-ospf:clear-process`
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

Every adjacency\, in every configured instance\, is torn down and SPF re\-runs over every area\. Adjacencies re\-form from the next Hello\; the configuration is unchanged\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Reset OSPF\: drop every adjacency and run SPF again

Category: Routing protocols

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR
- `clear ospf process` (verified, iosxr\-ncs5500\-ospf)
  - Intent: Reset OSPF\: drop every adjacency and run SPF again

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
