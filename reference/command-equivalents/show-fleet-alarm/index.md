# `show fleet alarm`

Show open hub\-derived fleet alarms\.

## Ze command

- Registry path: `show fleet alarm`
- Usage: `show fleet alarm`
- Mode: Read\-only
- Wire method: `ze-managed:show-fleet-alarm`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `history`
- Answer shape: tab
- Address fields: none
- Column order: total\, counts\, has\-more\, cursor\, snapshot\-id\, degraded\, degraded\-reason\, alarms\; id\, kind\, severity\, scope\, device\, subject\, summary\, detail\, since\, hidden\-behind
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save\, match\, count\, first\, last\, display\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `cursor <value>`: Continue an open\-alarm listing from a prior page cursor; `device <value>`: Filter open alarms by managed device name; `first <value>`: Limit open alarms returned per page \(1 to 1024\); `hidden <value>`: Filter open alarms by hidden state\: true or false; `kind <value>`: Filter open alarms by registered alarm kind; `severity <value>`: Filter open alarms by severity\: critical\, warning\, or informational
- Pipe aliases: none

Show open hub\-derived fleet alarms across authorized managed devices\, including occurrence identity\, severity\, subject\, opening time\, authorized totals\, and continuation paging\. Narrow or page with \| severity\, \| kind\, \| device\, \| hidden\, \| cursor\, and \| first \<N\>\.

## Arguments

No command-specific arguments listed.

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
