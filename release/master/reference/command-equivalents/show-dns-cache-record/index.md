# `show dns cache record`

Show DNS cache entries for one record name\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show dns cache record`
- Registry path: `show dns cache record`
- Mode: Read\-only
- Wire method: `ze-resolve:show-dns-cache-record`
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
- Command pipes: `limit name <value>`: Select one DNS cache record by exact cache key name
- Pipe aliases: none

Select one cache key with \'show dns cache record \| limit name \<name\>\'\. The name must match the cache key exactly\, and a reverse lookup is held under its in\-addr\.arpa or ip6\.arpa name\. A name that is not cached answers an empty list and a count of zero\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### One name in the router\'s own DNS cache

Category: Diagnostics

`show dns cache record | limit name <name>`

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR
- `show hosts <name>` (verified, iosxr\-host\-services)
  - Intent: One name in the router\'s own DNS cache

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
