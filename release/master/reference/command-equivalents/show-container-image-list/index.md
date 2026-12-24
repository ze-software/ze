# `show container image list`

Show the images in the store and the fetches in flight\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show container image list`
- Registry path: `show container image list`
- Mode: Read\-only
- Wire method: `ze-container:show-image-list`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: reference\, digest\, size\, fetched\, state\, received\, used\-by\, error\, code
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

One row for each image in the store\, each fetch in flight and each fetch that failed\: the whole reference\, the digest\, the size and the fetch time\, the state \(present\, fetching\, failed or previous\)\, the bytes a fetch received so far\, and the containers that hold the image\. A failed row carries the error and its doctor code\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### List the stored container images

Category: System

Ze also shows downloads in progress and failed downloads\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show container image` (verified, vyos\-container)
  - Intent: List the stored container images
