# `update system firmware rollback`

Print how to return to the previous firmware without changing it\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `update system firmware rollback`
- Registry path: `update system firmware rollback`
- Mode: Daemon
- Wire method: `ze-update:system-firmware-rollback`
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

Changes nothing\: the running daemon cannot roll back its own firmware\, so Ze refuses\. On a direct install the refusal prints the three shell commands that return to the previous release\. DEB\, RPM and Homebrew installs get the package manager\'s upgrade command\, and an appliance answers that it does not support this command\.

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
