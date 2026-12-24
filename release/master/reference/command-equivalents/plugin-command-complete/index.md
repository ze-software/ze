# `plugin command complete <partial>`

List the completion candidates for a partial plugin command\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `plugin command complete <partial>`
- Registry path: `plugin command complete`
- Mode: Read\-only
- Wire method: `ze-plugin:command-complete`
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

The candidates come from the plugin registry only\, and a command marked hidden is left out\. A built\-in command is never offered here\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `partial` | string | yes | any value of this type | Partial command text | The text typed so far\: every word after complete\, or after the keyword partial\, joined by one space\. No word in it is read as a keyword\. The candidates match it on a case\-insensitive prefix over the plugin command names\. |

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
