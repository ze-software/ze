# `update system firmware restart`

Reboot into the already\-staged firmware\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `update system firmware restart`
- Registry path: `update system firmware restart`
- Mode: Daemon
- Wire method: `ze-update:system-firmware-restart`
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

Activates an already\-staged version on direct installs without downloading\. A gokrazy appliance refuses the command\, because gokrazy manages its image updates\. Package\-managed DEB\, RPM\, and Homebrew installs keep package\-manager ownership\, refuse in\-place restart mutations\, and return the host package\-manager upgrade command\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Switch to a software update that is already downloaded

Category: Lifecycle

Ze restarts into the new version\. IOS XR reloads only when the package needs it\, and keeps the package after a reload only once install commit has run\. On Junos and VyOS\, a normal reboot does this\. A Ze appliance refuses this command\: update it from another machine with ze appliance push\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR
- `install activate <package>` (verified, iosxr\-install)
  - Intent: Switch to a software update that is already downloaded
- `install commit` (verified, iosxr\-install)
  - Intent: Switch to a software update that is already downloaded

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
