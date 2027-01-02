# `show system drift`

Check intended state against live dataplane state for drift\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system drift`
- Registry path: `show system drift`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-drift`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: subsystem\, status\, checked\, drifted\, truncated\, findings\, error
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit subsystem <value>`: Narrow the drift check to one registered subsystem
- Pipe aliases: none

Runs read\-only dataplane drift checks comparing Ze\'s intended state against live programmed state across non\-disruptive registered subsystems\. Subsystems declared manual\-only because checking them disrupts packet forwarding \(such as fib\-vpp\, which pauses VPP packet forwarding while dumping routes\) are skipped by bare sweeps and automatic checks\; pass \'\| limit subsystem \<name\>\' to inspect one on demand\.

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
