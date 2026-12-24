# `update system firmware apply`

Run full upgrade or report package\-manager upgrade ownership\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `update system firmware apply`
- Registry path: `update system firmware apply`
- Mode: Daemon
- Wire method: `ze-update:system-firmware-apply`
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

Runs the complete update cycle in one command where Ze owns the update lifecycle \(direct Linux installs\)\. A gokrazy appliance refuses the command\, because gokrazy manages its image updates\. On DEB\, RPM\, and Homebrew installs\, package\-manager ownership applies\: in\-place binary mutations are refused and the host package\-manager upgrade command is returned\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Install a software update and restart into it

Category: Lifecycle

Ze fetches the new version from its update server\; the vendor commands take the package or image you name\. IOS XR keeps the new software after a reload only once install commit has run\. A Ze installed from a DEB\, RPM or Homebrew package is updated by the package manager instead\. A Ze appliance refuses this command\: update it from another machine with ze appliance push\.

## Vendor equivalents

### Junos MX
- `request system software add <package> reboot` (verified, junos\-request\-system\-software\-add)
  - Intent: Install a software update and restart into it

### IOS XR
- `install add source <path> <file> activate` (verified, iosxr\-install)
  - Intent: Install a software update and restart into it
- `install commit` (verified, iosxr\-install)
  - Intent: Install a software update and restart into it

### SR OS

No equivalent listed.

### VyOS
- `add system image <url>` (verified, vyos\-update)
  - Intent: Install a software update and restart into it
- `reboot` (verified, vyos\-src\-reboot)
  - Intent: Install a software update and restart into it
