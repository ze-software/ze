# `show fleet sample latest`

Show the latest metric observations reported by managed devices\.

## Ze command

- Registry path: `show fleet sample latest`
- Usage: `show fleet sample latest`
- Mode: Read\-only
- Wire method: `ze-managed:show-fleet-sample-latest`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: device\, status\, connected\, declared\, has\-report\, received\-at\, age\-seconds\, device\-time\, labels\, figures\, unsupported\; figure\, unit\, aggregation\, value\, ratio\, contributors\, missing
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save\, match\, count\, first\, last\, display\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `device <value>`: Select one managed device by exact registry name; `figure <value>`: Select one registered sample figure; `label <value>`: Select managed devices with this key\=value label; `rank <value>`: Sort measured devices descending by one figure; `reduce`: Fold selected observations across matching devices
- Pipe aliases: none

Show the latest metric observations reported by authorized managed devices\, with hub receipt time\, age\, availability status\, and registered figures\. Narrow\, rank\, or fold observations with command\-specific pipe filters such as device\, label\, figure\, reduce\, and rank\.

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
