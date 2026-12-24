# `show metrics values`

Dump all metrics in Prometheus text format\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show metrics values`
- Registry path: `show metrics values`
- Mode: Read\-only
- Wire method: `ze-cmd:bgp-metrics-values`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: metrics
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Outputs every registered metric with labels and values\. Suitable for feeding into Prometheus\, Grafana\, or curl\-based monitoring\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Values of every metric

Category: Operations

Ze prints them in the Prometheus format\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
