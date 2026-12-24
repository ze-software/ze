# `set debug active name <profile-name>`

Load a named debug profile and apply it to the running daemon\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `set debug active name <profile-name>`
- Registry path: `set debug active name`
- Mode: daemon\, offline
- Wire method: `ze-debug:set-active-name`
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

The named profile becomes the live state and the default slot is not overwritten\, so a restart returns the daemon to the default profile rather than to this one\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `profile-name` | string | yes | any value of this type | Profile name\. | A stored profile\, as show debug profile lists it\. |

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
