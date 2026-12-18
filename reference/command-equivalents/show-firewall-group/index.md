# `show firewall group`

Show members of a firewall address\/port group\.

## Ze command

- Registry path: `show firewall group`
- Usage: `show firewall group`
- Mode: Read\-only
- Wire method: `ze-firewall:show-group`
- Backends: `kernel`
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, tables\, members
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Show the set elements of one firewall group
- Pipe aliases: none

Bare output lists all known groups\. Pipe through \'\| limit name \<group\>\' to show the set elements of one group\. Reads from the last applied config\, not the kernel\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Firewall address\, network\, and port groups

Category: Firewall

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
