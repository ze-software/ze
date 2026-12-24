# `show anomaly observe`

Show the behavioral anomaly incident lifecycle\, newest first\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show anomaly observe`
- Registry path: `show anomaly observe`
- Mode: Read\-only
- Wire method: `ze-anomaly:show-observe`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: entity
- Column order: id\, entity\, score\, active\, start\-time
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Per incident\: the source entity\, cohort\, fired features with their deviation z\-scores\, combined score\, severity\, start time\, end time\, and whether it is still active\. Finalized incidents stay in the list\, so this shows a finished incident\'s duration\, which \`show anomaly detect\` cannot\.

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
