# `system command help <name>`

Show the detailed help for one command\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `system command help <name>`
- Registry path: `system command help`
- Mode: Read\-only
- Wire method: `ze-plugin:system-command-help`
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
- Command pipes: none
- Pipe aliases: none

The answer carries command\, short\-help\, description\, usage and source\. A plugin command also carries its timeout\. An unknown name fails with \'unknown command\: \<name\>\'\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Command name | The full command name\, as command list prints it\: every word after help\, or after the keyword name\, joined by one space\. No word in it is read as a keyword\. A name that is a strict prefix of visible commands answers every visible command below it\. Any other name in neither registry fails with unknown command\. |

## Examples

| Command | Summary |
| --- | --- |
| `system command help name "system command list"` | Show detailed help\, arguments\, and pipe operations for system command list\. |
| `system command help name "system command list" \| json` | Show detailed help for system command list as JSON\. |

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
