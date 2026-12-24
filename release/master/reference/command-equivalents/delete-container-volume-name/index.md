# `delete container volume name <name> instance <instance>`

Delete a stored volume the configuration no longer declares\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `delete container volume name <name> instance <instance>`
- Registry path: `delete container volume name`
- Mode: Daemon
- Wire method: `ze-container:delete-volume`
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

The volume\'s folder and everything the container wrote in it are removed\. A volume the configuration still declares is refused\, and the refusal names the statement to remove\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Name of the volume\. | The name of the volume\, as the container\'s volume entry spelled it\. It is typed after the name keyword\, which the leaf repeats\. |
| `instance` | string | yes | any value of this type | Name of the container\. | The container the volume belongs to\: two containers may each hold a volume of the same name\. It is typed after the instance keyword and never by position\, so a word typed after the volume with no keyword in front of it is refused rather than taken for the container\. |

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
