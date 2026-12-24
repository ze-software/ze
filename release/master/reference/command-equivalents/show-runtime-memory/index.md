# `show runtime memory`

Show the Go runtime allocator memory stats\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show runtime memory`
- Registry path: `show runtime memory`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-memory`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: alloc\, heap\-in\-use\, heap\-alloc\, sys\, total\-alloc\, heap\-objects\, stack\-in\-use\, num\-gc\, gc\-cpu\-pct
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit plugin <value>`: Inspect a running plugin process by endpoint name instead of the daemon
- Pipe aliases: none

Returns allocated bytes\, heap in\-use\, total allocations\, GC cycles\, and last GC pause duration\. Compare over time to spot leaks\. For the OS\-level process memory \(RSS\/VSZ\) use \'show system memory\'\.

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
