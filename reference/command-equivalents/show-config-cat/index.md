# `show config cat`

Print the full text of one stored configuration snapshot\.

## Ze command

- Registry path: `show config cat`
- Usage: `show config cat`
- Mode: read\-only\, offline
- Wire method: `ze-config-cli:show-config-cat`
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
- Command pipes: `limit id <value>`: Select one stored configuration snapshot by id
- Pipe aliases: none

Outputs a stored configuration snapshot as\-is\. Narrow to one snapshot key printed by show config list using \| limit id \<id\>\.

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
