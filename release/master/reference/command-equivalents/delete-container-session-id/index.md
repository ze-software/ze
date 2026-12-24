# `delete container session id <id>`

Close the shell session with the given id\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `delete container session id <id>`
- Registry path: `delete container session id`
- Mode: Daemon
- Wire method: `ze-container:delete-session`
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

Closes only the named shell session with reason operator\-closed\, leaving all other sessions and the container running\. An unknown id is refused with ze show container session list\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `id` | string | yes | any value of this type | Identifier of the shell session to close\. | Identifier of an open shell session\, a decimal number as shown by show container session list\. |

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
