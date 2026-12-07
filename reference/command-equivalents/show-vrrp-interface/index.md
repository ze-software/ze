# `show vrrp interface`

Show the VRRP virtual routers hosted on one parent interface\.

## Ze command

- Registry path: `show vrrp interface`
- Usage: `show vrrp interface`
- Mode: Read\-only
- Wire method: `ze-vrrp:show-interface`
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
- Command pipes: `limit name <value>`: Select one parent interface by name
- Pipe aliases: none

One interface can host several virtual routers\. Each one has its own VRID and its own election\. Select the parent interface with \'show vrrp interface \| limit name \<interface\>\'\.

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
