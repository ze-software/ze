# `show config validation <file>`

Check a config for errors without applying it\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show config validation <file> [pending]`
- Registry path: `show config validation`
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

Both the grammar of the file and the meaning of its values are checked\, and each problem is reported with the diagnostic code that explains it\. Nothing is applied\. The local route also reads stdin when file is \-\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `file` | string | yes | any value of this type | Configuration filename on the answering host\. | A configuration filename on the answering host\. Daemon routes confine the path to configured directories\. |
| `pending` | flag | no | any value of this type | Validate the saved draft beside the selected file\. | Check the saved \<file\>\.draft source instead of the committed file\. The daemon confines the draft path itself\, including symbolic links\. |

## Mapping intents

### Check a configuration file without applying it

Category: Configuration

Both check the syntax and the meaning of the file\.

### Check the configuration being edited before you commit it

Category: Configuration

`show config validation <file> pending`

Ze checks the saved draft of the file\. Junos and SR OS check the candidate in the configuration editor\.

## Vendor equivalents

### Junos MX
- `commit check` (configuration mode) (verified, junos\-commit)
  - Intent: Check the configuration being edited before you commit it
- `test configuration <file>` (verified, junos\-test\-configuration)
  - Intent: Check a configuration file without applying it

### IOS XR

No equivalent listed.

### SR OS
- `validate` (configuration mode) (verified, nokia\-mdcli\-workflow)
  - Intent: Check the configuration being edited before you commit it

### VyOS

No equivalent listed.
