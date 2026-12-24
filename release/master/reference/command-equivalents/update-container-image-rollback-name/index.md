# `update container image rollback name <name>`

Return the named container to its previous image and its writes\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `update container image rollback name <name>`
- Registry path: `update container image rollback name`
- Mode: Daemon
- Wire method: `ze-container:update-image-rollback`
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

The container\'s current and previous generations swap\, and the container restarts on the image it ran before\, with the writes it had\. Ze never rolls back on its own\. A container with no previous generation is refused\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Name of the container\. | The name of a configured container\, as its instance entry spells it\. It is typed after the name keyword\, which the leaf repeats\. |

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
