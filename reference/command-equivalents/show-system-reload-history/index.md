# `show system reload history`

Show recent configuration reload transactions and per\-plugin timings\.

## Ze command

- Registry path: `show system reload history`
- Usage: `show system reload history [count <count>]`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-reload-history`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save
- Pipes, when the answer has rows: match\, count\, first\, last\, display\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `operation <value>`: Filter entries by operation correlation ID
- Pipe aliases: none

Returns the bounded circular history of recent configuration reload transactions \(newest first\, up to 32 entries\)\, including generation\, operation ID\, trigger\, outcome\, duration\, changed roots\, transaction state\, per\-plugin verify\/apply\/rollback timings\, and errors\. Pipe through \'\| operation \<id\>\' to filter to one operation\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `count` | uint | no | any value of this type | Limit number of reload history entries\. | Maximum number of reload history entries to return \(1 to 32\, default 32\)\. |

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
