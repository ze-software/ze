# `show policy list`

List all available filter types and named instances\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show policy list`
- Registry path: `show policy list`
- Mode: Read\-only
- Wire method: `ze-cmd:show-policy-list`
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

Shows each filter type and its implementing plugin\. Check here when building a new policy chain to see what filters you can use\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### List the configured routing policies

Category: BGP

Ze also lists the available filter types and match lists\.

## Vendor equivalents

### Junos MX
- `show policy` (verified, junos\-policy)
  - Intent: List the configured routing policies

### IOS XR
- `show rpl route-policy brief` (verified, iosxr\-rpl\-commands)
  - Intent: List the configured routing policies

### SR OS
- `show router policy` (verified, nokia\-cmst\-p)
  - Intent: List the configured routing policies

### VyOS
- `show route-map` (verified, vyos\-src\-show\-route\-map)
  - Intent: List the configured routing policies
