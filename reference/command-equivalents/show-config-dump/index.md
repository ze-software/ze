# `show config dump`

Show the fully resolved configuration tree of a file\.

## Ze command

- Registry path: `show config dump`
- Usage: `show config dump [file <file>] [strip-private]`
- Mode: read\-only\, offline
- Wire method: `ze-config-cli:show-config-dump`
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
- Command pipes: `implied`: Include registered defaults and implied configuration beside written config
- Pipe aliases: none

Parses the config and outputs it after includes\, defaults\, and group inheritance have been applied\. It reads the file you name\, so it shows what the daemon would load from it\. To see what a running daemon applied\, use show config running\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `file` | string | no | any value of this type | Config file path\, or \- for stdin\. | The config file to resolve\, or \- to read it on stdin\. Without it the command is refused with show config running\, which answers what the daemon applied\. |
| `strip-private` | flag | no | any value of this type | Replace sensitive values with a marker\. | Replace every sensitive value in the answer with a marker\, so the tree can be shared without its secrets\. |

## Mapping intents

### Show running\, candidate\, and diffed configuration

Category: Configuration

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `compare` (verified, vyos\-cli)
  - Intent: Show running\, candidate\, and diffed configuration
- `show configuration` (verified, vyos\-cli)
  - Intent: Show running\, candidate\, and diffed configuration
