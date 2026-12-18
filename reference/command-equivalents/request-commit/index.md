# `request commit`

Group route changes into named atomic commits\.

## Ze command

- Registry path: `request commit`
- Usage: `request commit <list|start|end|eor|rollback|show|withdraw> [name <name>] [route <route>]`
- Mode: Daemon
- Wire method: `ze-bgp:commit`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, when the answer has rows: status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Actions\: start \(begin a commit\)\, end \(finalize\)\, eor \(signal end of RIB\)\, rollback \(undo\)\, show \(inspect\)\, withdraw \(queue a route withdrawal\)\, list \(show all commits\)\. Grammar\: request commit \<action\> \[\<name\>\] \[route \<prefix\>\]\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `action` | enum | yes | `list`, `start`, `end`, `eor`, `rollback`, `show`, `withdraw` | Commit action\. | What to do with the commit\. Every action except list needs a name\. |
| `name` | string | no | any value of this type | Commit name\. | The name of the commit the action operates on\. start is what first creates it\. list takes none\. |
| `route` | string | no | any value of this type | Prefix to withdraw\. | The IPv4 or IPv6 prefix whose withdrawal withdraw queues\. Only withdraw takes it\, and withdraw needs it\. |

## Mapping intents

### Validate and commit configuration

Category: Configuration

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `commit` (verified, vyos\-cli)
  - Intent: Validate and commit configuration
