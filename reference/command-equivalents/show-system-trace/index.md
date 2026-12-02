# `show system trace`

Inspect flight\-recorder status or fetch a trace snapshot\.

## Ze command

- Registry path: `show system trace`
- Usage: `show system trace [id <id>]`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-trace`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save
- Pipes, when the answer has rows: match\, count\, first\, last\, display\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Inspect the always\-on Go execution flight recorder and its in\-memory snapshot ring\. Without an id\, returns recorder status and snapshot metadata without raw trace bytes\. With \'id \<id\>\'\, returns one snapshot with base64 Go execution trace bytes for \'go tool trace\'\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | string | no | any value of this type | Snapshot identifier to fetch\. | Snapshot identifier returned by \'show system trace\' or \'request system trace snapshot\'\. When present\, returns that snapshot\'s metadata and base64\-encoded Go trace payload\. |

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
