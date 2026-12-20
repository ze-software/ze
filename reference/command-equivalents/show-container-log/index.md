# `show container log`

Show recent stdout and stderr rows from a container\'s log buffer\.

## Ze command

- Registry path: `show container log`
- Usage: `show container log [lines <lines>] [after <after>]`
- Mode: Read\-only
- Wire method: `ze-container:show-log`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, sequence\, time\, stream\, line
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Show log rows for one configured container
- Pipe aliases: none

Recent output rows from containers\' bounded in\-memory log buffers\: name\, sequence\, time\, stream \(stdout or stderr\)\, and sanitized line\, newest last\. Use \| limit name \<name\> \(or the container name as the default key\) to select one container\; omit it to merge the newest rows across all containers that retain output\. The after cursor requires \| limit name \<name\>\. Refused when a selected container\'s log setting is none\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `lines` | uint | no | any value of this type | Maximum number of newest log rows to return\. | Maximum number of newest rows returned from the container\'s log buffer\, from 1 to 10000\. |
| `after` | uint | no | any value of this type | Return only log rows after this sequence number\. | Return only rows whose sequence number is strictly greater than this cursor value\. |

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
