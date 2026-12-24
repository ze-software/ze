# `show fleet alarm history`

Show retained alarm history for one managed device \(use \| limit name \<name\>\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fleet alarm history`
- Registry path: `show fleet alarm history`
- Mode: Read\-only
- Wire method: `ze-managed:show-fleet-alarm-history`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: device\, total\, has\-more\, cursor\, snapshot\-id\, retained\-since\, truncated\, degraded\, degraded\-reason\, events\; id\, kind\, severity\, scope\, device\, subject\, summary\, detail\, opened\, cleared\, cleared\-at\, hidden\, hidden\-behind\, hidden\-unknown
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `first <value>`: Limit history events returned per page \(1 to 512\); `limit <name|cursor> <value>`: Select one managed device by name or continue from a page cursor
- Pipe aliases: none

Show one managed device\'s retained alarm openings and clearings over the hub retention period\, with earliest retained time\, truncation status\, and continuation paging\. Select the device with \| limit name \<name\> and page with \| first \<N\> and \| limit cursor \<token\>\.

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
