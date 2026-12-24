# `show config dump <file>`

Show the fully resolved configuration tree of a file\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show config dump <file> [strip-private]`
- Registry path: `show config dump`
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

Parses the config and outputs it after includes\, defaults\, and group inheritance have been applied\. It reads the file you name\, so it shows what the daemon would load from it\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `file` | string | yes | any value of this type | Configuration filename on the answering host\. | The configuration file to resolve\, on the answering host\. Daemon routes confine the path to configured directories\, and the local route reads stdin when it is \-\. To see what a running daemon applied\, use show config running\. |
| `strip-private` | flag | no | any value of this type | Replace sensitive values with a marker\. | Replace every sensitive value in the answer with a marker\, so the tree can be shared without its secrets\. |

## Mapping intents

### Show a configuration file as Ze would load it

Category: Configuration

It reads the file you name\. For the configuration in use\, use show config running\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
