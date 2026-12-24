# `show rr`

Route reflector status and client peers\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show rr`
- Registry path: `show rr`
- Mode: Read\-only
- Wire method: `ze-bgp:show-rr`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `peers`
- Answer shape: doc
- Address fields: none
- Column order: running\, peers\, peers\-up
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `status`: Show route reflector operational state; `summary`: Show compact route reflector peer counts
- Pipe aliases: none

A client is a peer this router reflects for\, which is a configured relationship rather than something negotiated with the peer\. Returns running state and peer counts\; narrow with \| status or \| summary\.

## Arguments

No command-specific arguments listed.

## Examples

| Command | Summary |
| --- | --- |
| `show rr` | Show route reflector running state and peer counts |
| `show rr \| status` | Show route reflector operational state |
| `show rr \| summary` | Show compact route reflector peer counts |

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
