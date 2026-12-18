# `update system firmware check`

Check for a new firmware version right now\.

## Ze command

- Registry path: `update system firmware check`
- Usage: `update system firmware check`
- Mode: Daemon
- Wire method: `ze-update:system-firmware-check`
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

Bypasses the scheduled interval timer and contacts the update server immediately on direct or gokrazy installs\. Package\-managed DEB\, RPM\, and Homebrew installs keep package\-manager ownership\, refuse the check\, and return the host package\-manager upgrade command\. Compare with \'show system update\'\.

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
