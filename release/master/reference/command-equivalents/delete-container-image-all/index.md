# `delete container image all`

Delete every stored image no configured container holds\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `delete container image all`
- Registry path: `delete container image all`
- Mode: Daemon
- Wire method: `ze-container:delete-image-all`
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

Every stored image no configured container holds is removed\, with the blobs a stopped fetch left\. An image a container holds is kept and listed under kept\, with the container that holds it\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Delete the stored container images

Category: System

Ze keeps every image that a configured container uses\, and lists what it kept\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `delete container image all` (verified, vyos\-container)
  - Intent: Delete the stored container images
