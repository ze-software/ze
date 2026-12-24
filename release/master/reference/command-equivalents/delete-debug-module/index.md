# `delete debug module <module-name>`

Disable debug for a subsystem\, or remove one of its flags or scopes\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `delete debug module <module-name> [flag <flag>] [scope <kind> <value>]`
- Registry path: `delete debug module`
- Mode: daemon\, offline
- Wire method: `ze-debug:delete-module`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `scope`
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, when the answer has rows: status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

The module name alone removes the whole module\. Naming a flag or a scope removes that one and leaves the module enabled\. Deleting a module the profile does not hold succeeds and changes nothing\, so a repeated command is safe\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `module-name` | string | yes | any value of this type | Subsystem name\. | The subsystem name\, as show debug lists it\. |
| `flag` | string | no | any value of this type | Debug flag to remove\. | The flag to remove\. The module stays enabled\. |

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
