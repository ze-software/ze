# `show system update history`

Show recent firmware update activity\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system update history`
- Registry path: `show system update history`
- Mode: Read\-only
- Wire method: `ze-update:show-system-update-history`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: timestamp\, from\, to\, result
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists the last 20 update events \(checks\, downloads\, installs\, and rollbacks\) with timestamps and outcomes\. Package\-managed DEB\, RPM\, and Homebrew installs keep package upgrade history in the host package manager\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the history of software updates

Category: Lifecycle

Ze keeps the last 20 update results\: successful installs and downloads\, and the failures\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR
- `show install log` (verified, iosxr\-install)
  - Intent: Show the history of software updates

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
