# `create container image reference <reference>`

Fetch the named image into the store\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `create container image reference <reference>`
- Registry path: `create container image reference`
- Mode: Daemon
- Wire method: `ze-container:create-image`
- Backends: any backend
- Task support: required: the MCP server always answers with a task handle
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

The image is fetched from its registry\, each byte checked against its digest and size\, and stored in one folder named by its digest\. A name with no registry host is fetched from the default registry\, and a name with no tag means the tag latest\. The command answers once\, at the end\; the image listing shows the fetch meanwhile\. Every container that waited for the image then starts\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `reference` | string | yes | any value of this type | Image reference\. | The image reference\: a name\, optionally with a registry host first and a tag or a digest last\. It is typed after the reference keyword\, which the leaf repeats\. |

## Mapping intents

### Download a container image

Category: System

Ze then starts every container that was waiting for the image\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `add container image <image>` (verified, vyos\-container)
  - Intent: Download a container image
