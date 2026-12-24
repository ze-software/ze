# `update container image name <name>`

Fetch the named container\'s image again and move it to a new digest\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `update container image name <name>`
- Registry path: `update container image name`
- Mode: Daemon
- Wire method: `ze-container:update-image`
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

The reference the container\'s configuration names is fetched again\. When it resolves to another digest\, the container restarts on it with an empty writable layer\, and the image it ran stays as its previous generation\. When the digest is the same\, nothing changes\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Name of the container\. | The name of a configured container\, as its instance entry spells it\. It is typed after the name keyword\, which the leaf repeats\. |

## Mapping intents

### Fetch the image of a container again

Category: System

Ze restarts the container when the image changed\. VyOS only fetches the image\, so restart the container afterwards\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `update container image <name>` (verified, vyos\-container)
  - Intent: Fetch the image of a container again
