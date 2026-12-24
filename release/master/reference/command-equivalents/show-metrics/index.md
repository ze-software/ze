# `show metrics`

Query Prometheus metrics\, optionally narrowed by label or \| limit name\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show metrics [label <key> <value> ...]`
- Registry path: `show metrics`
- Mode: Read\-only
- Wire method: `ze-cmd:show-metrics-query`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `label`, `list`, `pool`, `values`
- Answer shape: tab
- Address fields: none
- Column order: line
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Filter Prometheus metrics to one metric by name
- Pipe aliases: none

Returns matching Prometheus time series from the internal registry\. Narrow to one metric by name with \| limit name \<name\> and filter by labels with repeatable label \<key\> \<value\> clauses \(multiple label filters are ANDed\)\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Value of one metric

Category: Operations

`show metrics | limit name <name>`

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
