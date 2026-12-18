# `show system memory`

Show how much memory the daemon is using\, from the OS\'s view\.

## Ze command

- Registry path: `show system memory`
- Usage: `show system memory`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-memory-map`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit plugin <value>`: Inspect a running plugin process by endpoint name instead of the daemon
- Pipe aliases: none

Returns VmRSS\, VmSize\, VmSwap\, and thread count from \/proc\/self\/status \(Linux only\)\. This is what the operating system reports the process is using\. For the Go runtime allocator view \(heap\, GC\)\, use \'show runtime memory\'\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### CPU and memory usage

Category: System

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show hardware cpu` (verified, vyos\-cli)
  - Intent: CPU and memory usage
- `show system memory` (verified, vyos\-cli)
  - Intent: CPU and memory usage
