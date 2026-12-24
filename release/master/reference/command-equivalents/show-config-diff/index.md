# `show config diff <from> <to>`

Compare two configuration versions side by side\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show config diff <from> <to>`
- Registry path: `show config diff`
- Mode: read\-only\, offline
- Wire method: `ze-config-cli:show-config-diff`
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

Shows what was added\, removed\, or changed\. Commonly used with rollback revisions to review what changed before you roll back\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `from` | string | yes | any value of this type | Configuration file or revision number to compare from\. | The older side of the comparison\: a configuration file\, or the number of a stored revision of the file named by to \(see show config history\)\. |
| `to` | string | yes | any value of this type | Configuration file to compare to\. | The newer side of the comparison\: a configuration file\. |

## Mapping intents

### Compare a stored revision or a file with another configuration

Category: Configuration

Junos compares two revisions with the first command and two files with the second\. The SR OS command is the classic CLI and compares rollback checkpoints\. The VyOS command shows what one commit changed\.

## Vendor equivalents

### Junos MX
- `file compare files <file> <file>` (verified, junos\-file\-compare)
  - Intent: Compare a stored revision or a file with another configuration
- `show system rollback <number> compare <number>` (verified, junos\-show\-system\-rollback)
  - Intent: Compare a stored revision or a file with another configuration

### IOS XR

No equivalent listed.

### SR OS
- `admin compare <source> to <source>` (verified, nokia\-classic\-c2)
  - Intent: Compare a stored revision or a file with another configuration

### VyOS
- `show system commit diff <number>` (verified, vyos\-cli)
  - Intent: Compare a stored revision or a file with another configuration
