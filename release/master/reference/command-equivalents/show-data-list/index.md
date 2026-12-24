# `show data list`

List the keys in the selected store\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show data list [prefix <prefix>]`
- Registry path: `show data list`
- Mode: read\-only\, offline
- Wire method: `ze-config-storage:show-data-list`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: key
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists the keys in the selected store\. Use \'show data cat \| limit key \<key\>\' to read one value\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `prefix` | string | no | any value of this type | Storage key prefix | Return only keys beginning with this prefix\. Omit it to list every key\. |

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
