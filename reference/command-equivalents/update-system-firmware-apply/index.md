# `update system firmware apply`

Run full upgrade or report package\-manager upgrade ownership\.

## Ze command

- Registry path: `update system firmware apply`
- Usage: `update system firmware apply`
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

Runs the complete update cycle in one command on platforms where Ze owns the update lifecycle \(direct Linux installs and gokrazy\)\. On DEB\, RPM\, and Homebrew installs\, package\-manager ownership applies\: in\-place binary mutations are refused and the host package\-manager upgrade command is returned\.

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
