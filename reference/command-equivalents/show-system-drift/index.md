# `show system drift`

Check intended state against live dataplane state for drift\.

## Ze command

- Registry path: `show system drift`
- Usage: `show system drift`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-drift`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save
- Pipes, when the answer has rows: match\, count\, first\, last\, display\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `subsystem <value>`: Filter drift check to one registered subsystem
- Pipe aliases: none

Runs read\-only dataplane drift checks comparing Ze\'s intended state against live programmed kernel or VPP state across every registered subsystem\. Pipe through \'\| subsystem \<name\>\' to inspect one registered subsystem\.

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
