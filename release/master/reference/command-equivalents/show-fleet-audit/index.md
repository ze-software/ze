# `show fleet audit`

Show centralized fleet audit log entries\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fleet audit`
- Registry path: `show fleet audit`
- Mode: Read\-only
- Wire method: `ze-managed:show-fleet-audit`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: has\-more\, cursor\, entries\; seq\, event\-time\, receipt\-time\, type\, device\, actor\, surface\, outcome\, version\, previous\-version\, diagnostic\-code\, summary\, metadata
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `count`: Count every matching fleet audit entry\, not one page of them; `first <value>`: Limit fleet audit entries returned per page \(1 to 1000\); `limit <actor|cursor|device|outcome|since|task|type|until> <value>`: Narrow fleet audit entries by actor\, cursor\, device\, outcome\, since\, type\, or until
- Pipe aliases: none

Show centralized hub\-side fleet audit entries newest first across authorized managed devices\. Narrow entries with \| limit actor\/device\/outcome\/since\/task\/type\/until\, page with \| first \<N\> and \| limit cursor \<cursor\>\, and count every match with \| count\.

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
