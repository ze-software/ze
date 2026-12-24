# `show data cat`

Print the value of one storage key\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show data cat`
- Registry path: `show data cat`
- Mode: read\-only\, offline
- Wire method: `ze-config-storage:show-data-cat`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: blob
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit key <value>`: Select one storage key to print
- Pipe aliases: none

Outputs the decoded value for one storage key\. Narrow to one key printed by show data list using \| limit key \<key\>\.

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
