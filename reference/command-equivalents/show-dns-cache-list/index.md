# `show dns cache list`

List all non\-expired DNS cache entries\, sorted by shortest TTL first\.

## Ze command

- Registry path: `show dns cache list`
- Usage: `show dns cache list`
- Mode: Read\-only
- Wire method: `ze-resolve:show-dns-cache-list`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, type\, ttl\-seconds\, records
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `statistics`: Show DNS cache hit\, miss\, eviction\, expiry\, and hit\-rate counters
- Pipe aliases: none

An entry whose TTL has run out is left out rather than reported as expired\. The count beside the list is the number of entries reported\. Use \'\| statistics\' to read cache hit\, miss\, eviction\, expiry\, and hit\-rate counters\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### DNS lookup and cache inspection

Category: Diagnostics

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show dns` (verified, vyos\-cli)
  - Intent: DNS lookup and cache inspection
