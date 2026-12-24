# `show config cat`

Print the full text of one stored configuration snapshot\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show config cat`
- Registry path: `show config cat`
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

### Print a stored configuration revision

Category: Configuration

`show config cat | limit id <id>`

Ze uses a snapshot key from show config list\. Junos and VyOS use a revision number\.

## Vendor equivalents

### Junos MX
- `show system rollback <number>` (verified, junos\-show\-system\-rollback)
  - Intent: Print a stored configuration revision

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show system commit file <number>` (verified, vyos\-src\-show\-system)
  - Intent: Print a stored configuration revision
