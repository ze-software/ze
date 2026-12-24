# `show fleet sample latest`

Show the latest metric observations reported by managed devices\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fleet sample latest`
- Registry path: `show fleet sample latest`
- Mode: Read\-only
- Wire method: `ze-managed:show-fleet-sample-latest`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: device\, status\, connected\, declared\, has\-report\, received\-at\, age\-seconds\, device\-time\, labels\, figures\, unsupported\; figure\, unit\, aggregation\, value\, ratio\, contributors\, missing
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit <device|figure|label|rank> <value>`: Narrow or rank latest observations by device\, figure\, label\, or rank; `reduce`: Fold selected observations across matching devices
- Pipe aliases: none

Show the latest metric observations reported by authorized managed devices\, with hub receipt time\, age\, availability status\, and registered figures\. Narrow\, rank\, or fold observations with \| limit device\/label\/figure\/rank and \| reduce\.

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
