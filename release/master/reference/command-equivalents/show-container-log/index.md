# `show container log`

Show recent stdout and stderr rows from a container\'s log buffer\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show container log [lines <lines>] [after <after>]`
- Registry path: `show container log`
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

### Show the output of a container

Category: System

`show container log | limit name <name>`

Ze keeps the recent output in memory\. The IOS XR command is documented for the Cisco 8000 application manager\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR
- `show appmgr application name <name> logs` (verified, iosxr\-appmgr)
  - Intent: Show the output of a container

### SR OS

No equivalent listed.

### VyOS
- `show container log <name>` (verified, vyos\-container)
  - Intent: Show the output of a container
