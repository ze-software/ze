# `show fleet alarm`

Show open hub\-derived fleet alarms\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fleet alarm`
- Registry path: `show fleet alarm`
- Mode: Read\-only
- Wire method: `ze-managed:show-fleet-alarm`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `history`
- Answer shape: tab
- Address fields: none
- Column order: total\, counts\, has\-more\, cursor\, snapshot\-id\, degraded\, degraded\-reason\, alarms\; id\, kind\, severity\, scope\, device\, subject\, summary\, detail\, since\, hidden\-behind
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `first <value>`: Limit open alarms returned per page \(1 to 1024\); `limit <cursor|device|hidden|kind|severity> <value>`: Narrow open alarms by cursor\, device\, hidden\, kind\, or severity
- Pipe aliases: none

Show open hub\-derived fleet alarms across authorized managed devices\, including occurrence identity\, severity\, subject\, opening time\, authorized totals\, and continuation paging\. Narrow or page with \| limit severity\/kind\/device\/hidden\/cursor and \| first \<N\>\.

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
