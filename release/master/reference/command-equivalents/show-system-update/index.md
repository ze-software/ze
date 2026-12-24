# `show system update`

Show firmware update status or package\-manager ownership\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system update`
- Registry path: `show system update`
- Mode: Read\-only
- Wire method: `ze-update:show-system-update`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `history`
- Answer shape: doc
- Address fields: none
- Column order: status\, backend\, running\-version\, remote\-version\, update\-available\, last\-check\, download\-status\, staged\-version\, restart\, server\-paused\, last\-error
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Shows the active update backend\, running version\, latest available version\, and last check time\. Package\-managed DEB\, RPM\, and Homebrew installs report package\-manager ownership\, refuse in\-place binary mutations\, and return the host package\-manager upgrade command\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show whether a newer software version is available

Category: Lifecycle

Ze shows the result of its last check\. VyOS asks the server each time\, and needs system update\-check in its configuration\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show system updates` (verified, vyos\-updates)
  - Intent: Show whether a newer software version is available
