# `show traffic usage`

Show per\-interface traffic byte counters captured by eBPF TCX\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show traffic usage`
- Registry path: `show traffic usage`
- Mode: Read\-only
- Wire method: `ze-trafficusage:show-traffic-usage`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: interface\, ingress\-ports\, egress\-ports\, ingress\-ips\, egress\-ips\, map\-entries
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Narrow traffic usage to one monitored interface
- Pipe aliases: none

Per destination\/source port and protocol counters are always present\; per\-IP top\-talker counters appear when track\-ip is enabled\. Lists all monitored interfaces wrapped in an interfaces array\. Narrow to one interface with \'\| limit name \<interface\>\'\.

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
