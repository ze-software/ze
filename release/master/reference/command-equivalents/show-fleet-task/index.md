# `show fleet task`

Show centralized fleet tasks and per\-device target results\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fleet task`
- Registry path: `show fleet task`
- Mode: Read\-only
- Wire method: `ze-managed:show-fleet-task`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: total\, running\, counts\, truncated\, degraded\, degraded\-reason\, tasks\; id\, kind\, kind\-label\, state\, actor\, node\, summary\, reason\, tool\-id\, command\, command\-note\, label\-masked\, label\-truncated\, can\-cancel\, can\-retry\, devices\, retry\-of\, partial\, queued\, counts\, started\-at\, updated\-at\, ended\-at\, not\-saved\; id\, kind\, kind\-label\, state\, actor\, node\, summary\, reason\, tool\-id\, command\, command\-note\, label\-masked\, label\-truncated\, can\-cancel\, can\-retry\, devices\, retry\-of\, partial\, queued\, counts\, started\-at\, updated\-at\, ended\-at\, not\-saved\, truncated\, degraded\, degraded\-reason\, results\-total\, has\-more\, cursor\, results\; device\, state\, reason\, answer\, answer\-note\, answer\-truncated\, answer\-dropped\, wanted\-version\, ack\-version\, writer\, replaced\-by\-task\, duration\-ms\, started\-at\, updated\-at\, ended\-at\, not\-saved\, audit\-ids
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit <actor|cursor|device|id|kind|state> <value>`: Narrow fleet tasks by actor\, cursor\, device\, id\, kind\, or state
- Pipe aliases: none

Show hub fleet tasks newest first across authorized managed devices\, with per\-state counts and progress\, or select one task to inspect per\-device targets\, bounded answers\, writers\, and audit links\. Narrow tasks with \| limit actor\/device\/id\/kind\/state and page a task\'s targets with \| limit cursor \<token\>\.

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
