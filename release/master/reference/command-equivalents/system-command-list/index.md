# `system command list`

List every command the daemon knows\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `system command list [verbose]`
- Registry path: `system command list`
- Mode: Read\-only
- Wire method: `ze-plugin:system-command-list`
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

The rows carry the built\-in commands first\, then the commands the plugins registered\. Each row carries the command name\, its summary and its long explanation\. Add the word verbose to put the source of each row beside it\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `verbose` | flag | no | any value of this type | Include each command\'s source\. | The source names the plugin instance registered on the command path\. If no plugin is registered there\, the source is builtin\. |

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
