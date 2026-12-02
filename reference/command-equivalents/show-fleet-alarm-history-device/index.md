# `show fleet alarm history device`

Show retained alarm history for one managed device\.

## Ze command

- Registry path: `show fleet alarm history device`
- Usage: `show fleet alarm history device <name>`
- Mode: Read\-only
- Wire method: `ze-managed:show-fleet-alarm-history`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: device\, total\, has\-more\, cursor\, snapshot\-id\, retained\-since\, truncated\, degraded\, degraded\-reason\, events\; id\, kind\, severity\, scope\, device\, subject\, summary\, detail\, opened\, cleared\, cleared\-at\, hidden\, hidden\-behind\, hidden\-unknown
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save\, match\, count\, first\, last\, display\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `cursor <value>`: Continue alarm history from a prior page cursor; `limit <value>`: Limit history events returned per page \(1 to 512\)
- Pipe aliases: none

Show one managed device\'s retained alarm openings and clearings over the hub retention period\, with earliest retained time\, truncation status\, and continuation paging\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Managed device name\. | The managed device name declared or recorded on this hub\. |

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
