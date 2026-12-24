# `monitor container log`

Stream live stdout and stderr rows from a container\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `monitor container log`
- Registry path: `monitor container log`
- Mode: Read\-only
- Wire method: `ze-container:monitor-log`
- Backends: any backend
- Task support: required: the MCP server always answers with a task handle
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, sequence\, time\, stream\, line
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Stream live log rows for one container
- Pipe aliases: none

Streams new stdout and stderr rows from containers\' bounded log buffers as they arrive\: name\, sequence\, time\, stream\, and sanitized line\. Use \| limit name \<name\> \(or the container name as the default key\) to select one container\; omit it to follow all containers that retain output\. One\-shot surfaces return the newest 100 rows\.

## Arguments

No command-specific arguments listed.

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
