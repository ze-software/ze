# `show command help <path>`

Show usage and arguments for a specific command\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show command help <path>`
- Registry path: `show command help`
- Mode: Read\-only
- Wire method: `ze-meta:bgp-command-help`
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

Gives you the full description\, expected arguments\, and usage pattern for one command\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `path` | string | yes | any value of this type | Command path | The command path\, as system command list prints it\: every word after help\, or after the keyword path\, joined by one space\. No word in it is read as a keyword\. A path that is a strict prefix of visible commands answers every visible command below it\. Any other path in neither the builtin table nor the plugin registry fails with unknown command\. |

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
