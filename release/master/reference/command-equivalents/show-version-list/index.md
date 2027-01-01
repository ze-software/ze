# `show version list`

List installed Ze releases and which one runs\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show version list`
- Registry path: `show version list`
- Mode: read\-only\, offline
- Wire method: `ze-cmd:show-version-list`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: release\, latest\, selected\, daemon\-running\, owner\, path\, vpp\-bundle\, vpp\-on\-disk
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Returns one row per installed Ze release with whether it is the latest\, whether this command would run it\, whether a daemon runs it\, its owner\, and its path\. On a package install or appliance it returns one row\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### List the software versions installed on the router

Category: Lifecycle

Ze lists each installed release and which one runs\. On a package install or an appliance it lists one release\. IOS XR lists packages\, the active and the inactive ones with separate commands\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR
- `show install active` (verified, iosxr\-install)
  - Intent: List the software versions installed on the router
- `show install inactive` (verified, iosxr\-install)
  - Intent: List the software versions installed on the router

### SR OS

No equivalent listed.

### VyOS
- `show system image` (verified, vyos\-image)
  - Intent: List the software versions installed on the router
