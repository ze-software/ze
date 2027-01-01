# `system command complete <partial>`

List the completion candidates for a partial command\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `system command complete <partial>`
- Registry path: `system command complete`
- Mode: Read\-only
- Wire method: `ze-plugin:system-command-complete`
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

Ze completes a command NAME from the partial text\. Write \'args\' before the command name to complete an ARGUMENT or a path value of that command instead\, in the form \'system command complete args \<cmd\> \[\<completed\>\.\.\.\] \[\<partial\>\]\'\. The command name can hold values typed inside the command path\, written as the invocation grammar writes them\, or stop at a keyword that awaits a path value\. With no partial it lists every candidate\. A builtin answers from the daemon\'s own state\, a plugin command from the plugin that registered it\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `partial` | string | yes | any value of this type | Partial command text | The text typed so far\: every word after complete\, or after the keyword partial\, joined by one space\. No word in it is read as a keyword\. The candidates match it on a case\-insensitive prefix\, and a prefix that matches nothing answers an empty list\. |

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
