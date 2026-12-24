# `plugin command help <name>`

Show one plugin command\'s summary\, explanation\, arguments\, and source plugin\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `plugin command help <name>`
- Registry path: `plugin command help`
- Mode: Read\-only
- Wire method: `ze-plugin:command-help`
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

The name is looked up in the plugin registry only\, so a built\-in command is reported as unknown\. The answer carries the summary\, the long explanation\, the argument form and the plugin that registered it\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Plugin command name | The full command name\, as system command list prints it\: every word after help\, or after the keyword name\, joined by one space\. No word in it is read as a keyword\. A name no plugin registered fails with unknown plugin command\. |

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
