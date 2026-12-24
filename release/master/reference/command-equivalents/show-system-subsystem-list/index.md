# `show system subsystem list`

List every registered subsystem and whether it is running\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system subsystem list`
- Registry path: `show system subsystem list`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-subsystem-list`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, stage\, running\, command\-count\, process\-mode\, pid
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Shows you which components \(bgp\, dns\, web\, l2tp\, etc\.\) are active\, stopped\, or failed\. Each row carries name\, stage\, running\, command\-count\, and process\-mode \(\'internal\' for in\-daemon plugins or \'external\' for forked processes\)\, plus pid for forked processes with a live OS PID \(omitted for in\-daemon rows\)\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### List Ze subsystems and their states

Category: System

The list covers the components of Ze\, including plugins that run inside the daemon\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
