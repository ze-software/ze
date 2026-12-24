# `clear interface name <name> counters`

Zero the Rx\/Tx counters for one interface\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear interface name <name> counters`
- Registry path: `clear interface name counters`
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

### Clear the counters of one interface

Category: Interfaces

In Ze the interface name goes before counters\. SR OS clears the physical port with one command and the IP interface with the other\.

## Vendor equivalents

### Junos MX
- `clear interfaces statistics <interface>` (verified, junos\-clear\-interfaces\-statistics)
  - Intent: Clear the counters of one interface

### IOS XR
- `clear counters <interface>` (verified, iosxr\-clear\-counters)
  - Intent: Clear the counters of one interface

### SR OS
- `clear port <port> statistics` (verified, nokia\-cmst\-26\-7\-p2)
  - Intent: Clear the counters of one interface
- `clear router interface <name> statistics` (verified, nokia\-cmst\-i)
  - Intent: Clear the counters of one interface

### VyOS
- `clear interfaces ethernet <name> counters` (verified, vyos\-cli\, vyos\-coverage)
  - Intent: Clear the counters of one interface
  - Note: VyOS 1\.4 and 1\.5\. The rolling release uses clear interfaces counters ethernet \<name\>\.
