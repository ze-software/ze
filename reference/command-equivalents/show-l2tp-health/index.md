# `show l2tp health`

Find your worst L2TP sessions at a glance\.

## Ze command

- Registry path: `show l2tp health`
- Usage: `show l2tp health`
- Mode: Read\-only
- Wire method: `ze-l2tp:show-health`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: login\, last\-state\, echo\-count\, avg\-rtt\-ms\, bucket\-count
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Sorts sessions by echo loss ratio \(worst first\)\. Shows subscriber login\, session state\, echo count\, average RTT\, and CQM bucket count\. Reports how many sessions are degraded\.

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
