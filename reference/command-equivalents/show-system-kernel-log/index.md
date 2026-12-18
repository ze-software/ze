# `show system kernel-log`

Show kernel log messages \(dmesg\-style\)\.

## Ze command

- Registry path: `show system kernel-log`
- Usage: `show system kernel-log`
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
