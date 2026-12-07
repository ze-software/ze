# `show interface counters`

Show interface Rx and Tx counters\.

## Ze command

- Registry path: `show interface counters`
- Usage: `show interface counters`
- Mode: Read\-only
- Wire method: `ze-iface:show-interface-counters`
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
- Command pipes: `limit name <value>`: Narrow interface counters by interface name
- Pipe aliases: none

Without a pipe filter\, returns Rx and Tx statistics for every interface\. Narrow to one interface with \'show interface counters \| limit name \<name\>\'\. A backend that keeps no statistics for an interface answers no counters available rather than an error\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Interface counters and error counters

Category: Interfaces

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
