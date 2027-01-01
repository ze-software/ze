# `show command complete <partial>`

Get tab\-completion candidates for a partial command\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show command complete <partial>`
- Registry path: `show command complete`
- Mode: Read\-only
- Wire method: `ze-meta:bgp-command-complete`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: value\, short\-help
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Returns possible completions for the given input\. Used internally by the CLI editor\, but also callable for scripting\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `partial` | string | yes | any value of this type | Partial command text | The text typed so far\: every word after complete\, or after the keyword partial\, joined by one space\. No word in it is read as a keyword\. Write args first to complete an argument or a path value of the command named after it\; the command name can hold path values written in the invocation grammar or stop at a keyword that awaits a path value\. |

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
