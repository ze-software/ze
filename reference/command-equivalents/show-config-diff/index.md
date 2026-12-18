# `show config diff`

Compare two configuration versions side by side\.

## Ze command

- Registry path: `show config diff`
- Usage: `show config diff <from> <to>`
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

### Show running\, candidate\, and diffed configuration

Category: Configuration

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `compare` (verified, vyos\-cli)
  - Intent: Show running\, candidate\, and diffed configuration
- `show configuration` (verified, vyos\-cli)
  - Intent: Show running\, candidate\, and diffed configuration
