# `show config graph <file>`

Show how components and peers depend on each other\, as JSON\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show config graph <file>`
- Registry path: `show config graph`
- Mode: read\-only\, offline
- Wire method: `ze-config-cli:show-config-graph`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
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

Prints the dependency graph of a config file as JSON\. Inactive blocks are left out\, so the graph is the one the daemon would build\. The local route also reads stdin when file is \-\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `file` | string | yes | any value of this type | Configuration filename on the answering host\. | A configuration filename on the answering host\. Daemon routes confine the path to configured directories\. |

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
