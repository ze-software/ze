# `show config validation`

Check a config for errors without applying it\.

## Ze command

- Registry path: `show config validation`
- Usage: `show config validation <file> [pending]`
- Mode: read\-only\, offline
- Wire method: `ze-config-cli:show-config-validation`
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

Both the grammar of the file and the meaning of its values are checked\, and each problem is reported with the diagnostic code that explains it\. Nothing is applied\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `file` | string | yes | any value of this type | Config file path\, or \- for stdin\. | The config file to check\, or \- to read it on stdin\. |
| `pending` | flag | no | any value of this type | Validate the saved draft beside the selected file\. | Check the saved \<file\>\.draft source instead of the committed file\. The daemon confines the draft path itself\, including symbolic links\. |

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
