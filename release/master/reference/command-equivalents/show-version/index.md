# `show version`

Show the running Ze version and build date\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show version`
- Registry path: `show version`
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

### Software version

Category: System

## Vendor equivalents

### Junos MX
- `show version` (verified, junos\-show\-version)
  - Intent: Software version

### IOS XR
- `show version` (verified, iosxr\-show\-version)
  - Intent: Software version

### SR OS
- `show version` (verified, nokia\-cmst\-v)
  - Intent: Software version

### VyOS
- `show version` (verified, vyos\-information)
  - Intent: Software version
