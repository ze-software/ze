# `show l2tp health`

Find your worst L2TP sessions at a glance\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show l2tp health`
- Registry path: `show l2tp health`
- Mode: Read\-only
- Wire method: `ze-l2tp:show-health`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: login\, last\-state\, loss\-ratio\, echo\-count\, avg\-rtt\-ms\, bucket\-count
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Sorts sessions by echo loss ratio \(worst first\)\. Shows subscriber login\, session state\, loss ratio\, echo count\, average RTT\, and CQM bucket count\. The loss counts the echoes due so far in the current 100\-second bucket\, or since the login reconnected when that bucket had already ended\. A login with none due yet\, or whose peer rejects Echo\-Request\, has no loss ratio and comes last\. Reports how many sessions are degraded\.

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
