# `clear dns cache stats`

Reset DNS cache hit\, miss\, eviction\, and expiry counters without removing cached entries\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear dns cache stats`
- Registry path: `clear dns cache stats`
- Mode: Daemon
- Wire method: `ze-resolve:clear-dns-cache-stats`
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

The cached entries stay\, so the next lookup is still served from the cache\. Only the hit\, miss\, eviction and expiry counters go to zero\.

## Arguments

No command-specific arguments listed.

## Mapping intents

No vendor equivalent has been curated yet for this Ze command.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
