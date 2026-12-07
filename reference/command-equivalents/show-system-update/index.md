# `show system update`

Show firmware update status or package\-manager ownership\.

## Ze command

- Registry path: `show system update`
- Usage: `show system update`
- Mode: Read\-only
- Wire method: `ze-update:show-system-update`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `history`
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save
- Pipes, when the answer has rows: match\, count\, first\, last\, display\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Shows the active update backend\, running version\, latest available version\, and last check time\. Package\-managed DEB\, RPM\, and Homebrew installs report package\-manager ownership\, refuse in\-place binary mutations\, and return the host package\-manager upgrade command\.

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
