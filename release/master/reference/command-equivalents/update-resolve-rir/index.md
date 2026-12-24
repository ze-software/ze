# `update resolve rir`

Refresh the RIR delegation table from the five registry delegation files\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `update resolve rir`
- Registry path: `update resolve rir`
- Mode: Daemon
- Wire method: `ze-resolve:update-rir`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, when the answer has rows: status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Fetches the delegation file of each of the five Regional Internet Registries\, parses them\, and stores one table under the meta\/rir\/delegation key\. All\-or\-nothing\: a run in which any fetch or parse fails stores nothing and leaves the previous copy in place\.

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
