# `show dns resolver`

LAN DNS resolver status\, cache and counters\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show dns resolver`
- Registry path: `show dns resolver`
- Mode: Read\-only
- Wire method: `ze-dnsresolver:show-dns-resolver`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Enabled\, mode\, listeners\, allow\-from and deny\-from counts\, upstreams\, limits\, the answer and negative cache entry counts\, cache hits\, misses and hit rate\, the queries refused \(by reason\)\, rate\-limited and dropped\, and the upstream exchanges by result\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the cache counters of the DNS resolver that serves the LAN

Category: System

Ze also reports the listeners\, the upstream servers and the refused queries\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show dns forwarding statistics` (verified, vyos\-src\-dns\-forwarding)
  - Intent: Show the cache counters of the DNS resolver that serves the LAN
