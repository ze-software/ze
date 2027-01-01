# `request fleet command device <name> operate <line>`

Run an operational command on a managed device\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request fleet command device <name> operate <line>`
- Registry path: `request fleet command device operate`
- Mode: Daemon
- Wire method: `ze-managed:fleet-command-device-operate`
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

Run one state\-changing command on the named managed device under the profile that device grants\. Answers its caller at once and opens no task\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Managed device name | A device cannot be named run\, operate or help here\; rename the device on the hub and on the device before a command can reach it\. |
| `line` | string | yes | any value of this type | Command line to run on the device\. | The command line to run on the managed device\, passed as one argument\. Quote multi\-word lines or pipes so they are sent to the device\. |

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
