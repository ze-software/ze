# `show gnmi`

Show whether the gNMI server is running and how it is configured\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show gnmi`
- Registry path: `show gnmi`
- Mode: Read\-only
- Wire method: `ze-gnmi:show-gnmi`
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
- Command pipes: none
- Pipe aliases: none

Returns listen address\, TLS details\, authentication mode\, and the number of active streaming subscribers\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the state of the gNMI server

Category: Operations

The SR OS command shows the gRPC server that carries gNMI\: its state and the gNMI version it supports\. Ze also shows the listener\, TLS\, authentication and the number of streaming subscribers\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS
- `show system grpc` (verified, nokia\-cmst\-26\-7\-g)
  - Intent: Show the state of the gNMI server

### VyOS

No equivalent listed.
