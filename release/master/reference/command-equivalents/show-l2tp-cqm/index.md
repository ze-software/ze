# `show l2tp cqm`

Show subscriber line quality \(CQM latency buckets\)\, narrowed by \| limit login \<login\>\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show l2tp cqm`
- Registry path: `show l2tp cqm`
- Mode: Read\-only
- Wire method: `ze-l2tp:cqm`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: login\, last\-state\, echo\-count\, avg\-rtt\-ms\, bucket\-count\, start\, state\, min\-rtt\-ms\, max\-rtt\-ms
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit login <value>`: Narrow L2TP line\-quality output by subscriber login
- Pipe aliases: none

Without a pipe\, summarizes every tracked login\. Narrow with \'\| limit login \<login\>\' for the latency buckets of one subscriber\. Use it to diagnose a poor subscriber experience\.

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
