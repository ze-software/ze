# `request fleet command device <name> help`

Show command help from a managed device\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request fleet command device <name> help [line <line>]`
- Registry path: `request fleet command device help`
- Mode: Daemon
- Wire method: `ze-managed:fleet-command-device-help`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, when the answer has rows: status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Return the managed device\'s own help for an optional command prefix or command path\. Answers its caller at once and opens no task\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Managed device name | A device cannot be named run\, operate or help here\; rename the device on the hub and on the device before a command can reach it\. |
| `line` | string | no | any value of this type | Optional command line on the device\. | The optional command prefix or path on the managed device to describe\, passed as one argument\. Omit to list top\-level commands\. |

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
