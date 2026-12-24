# `clear dns cache all`

Flush all DNS cache entries and reset all DNS cache counters\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear dns cache all`
- Registry path: `clear dns cache all`
- Mode: Daemon
- Wire method: `ze-resolve:clear-dns-cache`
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

The entries and the four counters go together\. Use clear dns cache stats to zero the counters and keep the entries\, or clear dns cache record to evict one name\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Clear the router\'s own DNS cache

Category: System

Ze resets the cache counters too\. IOS XR keeps the entries that the configuration defines\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR
- `clear host *` (verified, iosxr\-host\-services)
  - Intent: Clear the router\'s own DNS cache

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
