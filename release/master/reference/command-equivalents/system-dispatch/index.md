# `system dispatch`

Dispatch a text command through the command dispatcher\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `system dispatch [command <command>]`
- Registry path: `system dispatch`
- Mode: Read\-only
- Wire method: `ze-plugin:system-dispatch`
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

Ze runs the command line typed after the keyword through the text dispatcher the CLI uses\. A plugin command is reachable this way\. With no dispatcher\, the command fails with \'dispatcher not available\'\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `command` | string | no | any value of this type | Command line to dispatch | The command line to run\, as its words are typed\. No word in it is read as a keyword of this command\, so the line can hold the word command\. |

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
