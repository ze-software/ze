# `show dns cache list`

List all non\-expired DNS cache entries\, sorted by shortest TTL first\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show dns cache list`
- Registry path: `show dns cache list`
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

### Names in the router\'s own DNS cache

Category: Diagnostics

IOS XR also prints the default domain and the name servers\.

### Hit and miss counters of the router\'s own DNS cache

Category: Diagnostics

`show dns cache list | statistics`

This is the cache for the router\'s own lookups\. For the resolver that serves the LAN\, use show dns resolver\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR
- `show hosts` (verified, iosxr\-host\-services)
  - Intent: Names in the router\'s own DNS cache

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
