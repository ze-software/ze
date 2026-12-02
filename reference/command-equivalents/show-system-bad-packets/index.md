# `show system bad-packets`

Show recently captured malformed or offending wire packets\.

## Ze command

- Registry path: `show system bad-packets`
- Usage: `show system bad-packets [count <count>]`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-bad-packets`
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
- Command pipes: `protocol <value>`: Filter captured bad packets to one protocol
- Pipe aliases: none

Returns the bounded in\-memory ring of recent offending wire frames captured on malformed\-message\, RFC 7606\, and task\-panic recovery paths \(newest first\, up to 16 records\, each payload capped at 4096 bytes\)\. Pipe through \'\| protocol \<name\>\' to filter to one protocol\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `count` | uint | no | any value of this type | Maximum number of bad packet records to return \(1\-16\)\. | Maximum number of bad packet records to return \(1 to 16\, default 16\)\. |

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
