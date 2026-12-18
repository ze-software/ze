# `show plugin declarations config`

Read the plugin blocks of a config file as well\.

## Ze command

- Registry path: `show plugin declarations config`
- Usage: `show plugin declarations config <path>`
- Mode: read\-only\, offline
- Wire method: `ze-plugin:show-declarations-config`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, kind\, state\, commands\, pipes\, reason
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

The keyword types the value after it\, so the reader of the command line knows the token is a config file and not a plugin name\. The file is read with the daemon\'s own loader\, so the answer covers the plugins the daemon would start from it\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `path` | string | yes | any value of this type | Path of the config file whose plugin blocks are read | One filesystem path\, or \- for a config arriving on stdin\. A path that names no readable file is refused before the read\, and a second path after it is refused\. |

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
