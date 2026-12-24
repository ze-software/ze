# `update system firmware download`

Download the latest firmware image right now\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `update system firmware download`
- Registry path: `update system firmware download`
- Mode: Daemon
- Wire method: `ze-update:system-firmware-download`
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

Bypasses the maintenance window and spread timers on direct Linux installs so the release is staged without restarting\. Package\-managed DEB\, RPM\, and Homebrew installs keep package\-manager ownership\, refuse in\-place downloads\, and return the host package\-manager upgrade command\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Prepare a software update without restarting

Category: Lifecycle

Ze starts the new version when you run update system firmware restart\. Junos and VyOS start it at the next reboot\, and IOS XR when you activate the package\. A Ze appliance refuses this command\: update it from another machine with ze appliance push\.

## Vendor equivalents

### Junos MX
- `request system software add <package>` (verified, junos\-request\-system\-software\-add)
  - Intent: Prepare a software update without restarting

### IOS XR
- `install add source <path> <file>` (verified, iosxr\-install)
  - Intent: Prepare a software update without restarting

### SR OS

No equivalent listed.

### VyOS
- `add system image <url>` (verified, vyos\-update)
  - Intent: Prepare a software update without restarting
