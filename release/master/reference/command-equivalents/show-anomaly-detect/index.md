# `show anomaly detect`

Show the recent behavioral anomaly incidents\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show anomaly detect`
- Registry path: `show anomaly detect`
- Mode: Read\-only
- Wire method: `ze-anomaly:show-anomaly`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: entity
- Column order: entity\, entity\-kind\, cohort\, score\, severity\, at\, fired\-features
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Each incident carries the source entity\, the cohort\, the fired features with their deviation z\-scores\, the combined score\, and the severity\. The detector only reports\. The anomaly shape responder \(Spec 2b\) acts on the report\.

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
