# `set system file-descriptors <limit|max>`

Raise the file descriptor limit for the daemon process\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `set system file-descriptors <limit|max>`
- Registry path: `set system file-descriptors`
- Mode: Daemon
- Wire method: `ze-host:set-system-file-descriptors`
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

Pass a number or \'max\' to go to the hard limit\. Takes effect immediately\. Check current limits with \'show system file\-descriptors\'\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `limit` | union | yes | `max` | New limit or max for hard limit\. | The value is the new soft limit on open descriptors\, a count from 1 up to the hard limit\, or the word max\. Ze sets it with setrlimit and reports the previous\, the current and the hard limit\. Zero\, or a count above the hard limit\, is refused\. |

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
