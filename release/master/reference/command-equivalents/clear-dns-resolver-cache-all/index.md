# `clear dns resolver cache all`

Empty every LAN DNS resolver cache\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear dns resolver cache all`
- Registry path: `clear dns resolver cache all`
- Mode: Daemon
- Wire method: `ze-dnsresolver:clear-dns-resolver-cache`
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

Empties the answer and the negative cache\, so the next query for any name goes upstream\. The counters are kept\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Clear the cache of the DNS resolver that serves the LAN

Category: System

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `reset dns forwarding all` (verified, vyos\-coverage\, vyos\-dns)
  - Intent: Clear the cache of the DNS resolver that serves the LAN
