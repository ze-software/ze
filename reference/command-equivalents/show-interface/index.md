# `show interface`

Show network interfaces on this box\.

## Ze command

- Registry path: `show interface`
- Usage: `show interface`
- Mode: read\-only\, offline
- Wire method: `ze-iface:show-interface`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `brief`, `counters`, `delegated-prefix`, `errors`, `pppoe-client`, `rate`, `scan`
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save
- Pipes, when the answer has rows: match\, count\, first\, last\, display\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `extensive`: Show full detail for matched interfaces; `limit <name|type> <value>`: Narrow interfaces by name or type
- Pipe aliases: none

Without arguments\, returns all interfaces with full detail\. Narrow with \'\| limit name \<name\>\' or \'\| limit type \<type\>\'\, and request full detail with \'\| extensive\'\. Subcommands\: brief\, counters\, errors\, rate \[\<name\>\]\, scan\, pppoe\-client\, delegated\-prefix\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Detailed interface state

Category: Interfaces

Use \| extensive \(and \| limit name \<name\>\) for detailed interface state\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show interfaces <name>` (verified, vyos\-cli)
  - Intent: Detailed interface state
