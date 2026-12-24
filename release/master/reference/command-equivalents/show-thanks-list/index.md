# `show thanks list`

List the third\-party works this binary carries\, with version\, licence and copyright\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show thanks list`
- Registry path: `show thanks list`
- Mode: Read\-only
- Wire method: `ze-thanks:show-list`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, version\, licence\, copyright\, why\, category\, source
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Prints one row per third\-party work this binary carries\, with its version\, licence\, copyright holder\, the reason Ze uses it\, its category and its source\. Rows are ordered by category\.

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
