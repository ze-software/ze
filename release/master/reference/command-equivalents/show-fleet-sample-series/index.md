# `show fleet sample series`

Show metric history time series for managed devices\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fleet sample series`
- Registry path: `show fleet sample series`
- Mode: Read\-only
- Wire method: `ze-managed:show-fleet-sample-series`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: device\, figure\, unit\, resolution\, start\, end\, value\, sum\, max\, ratio\, count\, observed\-minutes\, total\-minutes\, coverage\, gap\, contributors\, missing\, labels
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit <device|figure|from|label|until> <value>`: Narrow series observations by device\, figure\, from\, label\, or until; `points <value>`: Limit each series to at most N points \(1 to 2112\); `reduce`: Fold matching devices per figure and UTC slot
- Pipe aliases: none

Show dual\-resolution metric history series across authorized managed devices over a half\-open UTC time range\, preserving offline gaps\, bucket coverage\, weighted averages\, and exact aligned peaks\. Narrow or fold observations with \| limit device\/label\/figure\/from\/until\, \| reduce\, and \| points\.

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
