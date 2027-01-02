# `show fleet sample storage`

Show hub metric history storage usage and retention\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fleet sample storage`
- Registry path: `show fleet sample storage`
- Mode: Read\-only
- Wire method: `ze-managed:show-fleet-sample-storage`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: whole\-hub\, interval\-seconds\, configured\-retention\-days\, effective\-retention\-seconds\, used\-bytes\, hub\-budget\-bytes\, device\-budget\-bytes\, capacity\-pressure\, oldest\-sample\, device\-count\, last\-checkpoint\-at\, last\-checkpoint\-age\-seconds\, checkpoint\-failed\, last\-checkpoint\-error\, corrupt\-shards\, rejected\-reports\, rate\-limited\-reports\, devices\; device\, used\-bytes\, latest\-bytes\, shard\-bytes\, oldest\-sample\, newest\-sample\, capacity\-pressure\, effective\-retention\-seconds
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Show metric history storage usage\, configured and effective retention\, budget caps\, capacity pressure\, checkpoint health\, and per\-device byte usage\. The whole\-hub field says whether the totals are of the whole hub or only of the devices the caller may read\; the hub budget\, capacity pressure and checkpoint health are given only for the whole hub\.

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
