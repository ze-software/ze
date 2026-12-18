# `show version list`

List installed Ze releases and which one runs\.

## Ze command

- Registry path: `show version list`
- Usage: `show version list`
- Mode: read\-only\, offline
- Wire method: `ze-cmd:show-version-list`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: release\, latest\, selected\, daemon\-running\, owner\, path
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Returns one row per installed Ze release with whether it is the latest\, whether this command would run it\, whether a daemon runs it\, its owner\, and its path\. On a package install or appliance it returns one row\.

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
