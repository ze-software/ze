# `request fleet tool id <id> run <devices>`

Run a registered read\-only diagnostic tool on managed devices\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request fleet tool id <id> run <devices>`
- Registry path: `request fleet tool id run`
- Mode: Daemon
- Wire method: `ze-managed:fleet-tool-run`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: id\, tool\, command\, state\, targets\, devices\, failed\-without\-read
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Runs one registered read\-only diagnostic tool on 1 to 200 managed devices as one diagnostic\-run fleet task\. Pass one device name or a quoted space\-separated list of device names\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | string | yes | any value of this type | Diagnostic tool identifier\. | Registered read\-only diagnostic tool identifier \(1 to 64 bytes\)\. |
| `devices` | string | yes | any value of this type | Target managed device names\. | One device name or a quoted space\-separated list of 1 to 200 managed device names\. |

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
