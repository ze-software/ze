# `show yang tree`

Print the YANG tree for a module in a readable hierarchy\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show yang tree [commands] [config]`
- Registry path: `show yang tree`
- Mode: read\-only\, offline
- Wire method: `ze-config-yang:show-yang-tree`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, kind\, source\, description
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Shows node types\, data types\, and config\-vs\-state annotations\. Similar to \'pyang \-f tree\'\. Useful for understanding the config or command structure\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `commands` | flag | no | any value of this type | Show only the command nodes | Answers only the command nodes of the tree\. Giving it with config is refused\. |
| `config` | flag | no | any value of this type | Show only the config nodes | Answers only the config nodes of the tree\. Giving it with commands is refused\. |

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
