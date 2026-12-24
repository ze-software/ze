# `update system firmware check`

Check for a new firmware version right now\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `update system firmware check`
- Registry path: `update system firmware check`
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

Bypasses the scheduled interval timer and contacts the update server immediately on direct installs\. A gokrazy appliance refuses the check\, because gokrazy manages its image updates\. Package\-managed DEB\, RPM\, and Homebrew installs keep package\-manager ownership\, refuse the check\, and return the host package\-manager upgrade command\. Compare with \'show system update\'\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Ask the update server for a newer software version now

Category: Lifecycle

VyOS needs system update\-check in its configuration\. A Ze appliance refuses this command\: update it from another machine with ze appliance push\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show system updates` (verified, vyos\-updates)
  - Intent: Ask the update server for a newer software version now
