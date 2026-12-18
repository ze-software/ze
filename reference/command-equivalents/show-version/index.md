# `show version`

Show the running Ze version and build date\.

## Ze command

- Registry path: `show version`
- Usage: `show version`
- Mode: read\-only\, offline
- Wire method: `ze-cmd:show-version`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `list`
- Answer shape: doc
- Address fields: none
- Column order: version\, build
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `extensive`: Also show the build details\: commit\, Go toolchain\, platform and image
- Pipe aliases: none

You can verify which release is deployed on this box\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Software version and uptime

Category: System

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show system uptime` (verified, vyos\-cli)
  - Intent: Software version and uptime
