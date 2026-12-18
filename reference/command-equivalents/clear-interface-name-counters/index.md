# `clear interface name counters`

Zero the Rx\/Tx counters for one interface\.

## Ze command

- Registry path: `clear interface name counters`
- Usage: `clear interface name <name> counters`
- Mode: Daemon
- Wire method: `ze-iface:clear-interface-counters`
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

Only the named interface is reset\. Ze translates the name to its kernel device first\, so a name bound to hardware by a selector clears the right port\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Interface name | The interface whose counters are reset\. The answer names it as the scope cleared\, where clear interface counters all reports all\. |

## Mapping intents

### Clear interface counters

Category: Interfaces

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `clear interfaces ethernet <name> counters` (verified, vyos\-cli)
  - Intent: Clear interface counters
