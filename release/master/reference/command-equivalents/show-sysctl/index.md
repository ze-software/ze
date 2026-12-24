# `show sysctl`

Show all active sysctl keys with source and persistence\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show sysctl`
- Registry path: `show sysctl`
- Mode: Read\-only
- Wire method: `ze-sysctl:show-sysctl`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `keys`, `profiles`
- Answer shape: tab
- Address fields: none
- Column order: key\, value\, source\, persistent
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists every active sysctl key with its value\, the source that set it and whether it persists\. The command takes no argument\: a word typed after it that names neither of its keys and profiles commands is refused as a word the command does not take\.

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
