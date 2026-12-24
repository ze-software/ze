# `show l2tp echo`

Show LCP echo health for one subscriber \(narrow with \| limit login \<login\>\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show l2tp echo`
- Registry path: `show l2tp echo`
- Mode: Read\-only
- Wire method: `ze-l2tp:echo`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: login\, bucket\-state\, last\-rtt\-ms\, echo\-interval\, loss\-ratio
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit login <value>`: Narrow L2TP line\-quality output by subscriber login
- Pipe aliases: none

Returns echo request and reply counters and round\-trip times for the subscriber selected with \'\| limit login \<login\>\'\. Rising loss or high RTT indicates a degraded line\.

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
