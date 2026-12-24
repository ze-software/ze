# `show system kernel-log`

Show kernel log messages \(dmesg\-style\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system kernel-log`
- Registry path: `show system kernel-log`
- Mode: Read\-only
- Wire method: `ze-host:show-system-kernel-log`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: level\, sequence\, timestamp\-us\, message\, level\-num\; count\, entries
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `first <value>`: Return at most N newest kernel log messages \(1\-10000\, default 50\); `limit level <value>`: Filter kernel log messages by maximum syslog level
- Pipe aliases: none

Reads from \/dev\/kmsg\. Filter by syslog level with \'\| limit level \<emerg\|alert\|crit\|err\|warning\|notice\|info\|debug\|0\.\.7\>\' and bound message count with \'\| first \<n\>\' \(1 to 10000\, default 50\)\. Linux only\. Useful for spotting NIC errors or OOM events\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the kernel log

Category: Operations

Ze shows the 50 newest messages\; ask for more with \| first \<count\>\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show log kernel` (verified, vyos\-src\-show\-log)
  - Intent: Show the kernel log
