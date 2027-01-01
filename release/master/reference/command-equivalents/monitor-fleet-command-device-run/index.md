# `monitor fleet command device <name> run <line>`

Stream a monitor command on a managed device\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `monitor fleet command device <name> run <line>`
- Registry path: `monitor fleet command device run`
- Mode: Read\-only
- Wire method: `ze-managed:monitor-fleet-command-device-run`
- Backends: any backend
- Task support: required: the MCP server always answers with a task handle
- Subcommands: none: this command takes no subcommand
- Answer shape: blob
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Stream one read\-only monitor command from the named managed device until stopped\.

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
