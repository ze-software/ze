# `show interface`

Show network interfaces on this box\.

## Ze command

- Registry path: `show interface`
- Usage: `show interface`
- Mode: read\-only\, offline
- Wire method: `ze-iface:show-interface`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `delegated-prefix`, `pppoe-client`, `rate`, `scan`
- Answer shape: tab
- Address fields: address
- Column order: name\, state\, type\, mtu\, mac\-address\, addresses\, alias\, index
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `counters`: Show interface Rx and Tx counters; `errors`: Show interfaces with non\-zero error or drop counters; `extensive`: Show full detail including stats and QoS maps; `limit <name|type> <value>`: Narrow interfaces by name or type; `recursive`: Expand all nested interface fields without depth limit; `status`: Show interface operational status summary; `summary`: Show compact one\-line summary per interface
- Pipe aliases: none

Without pipes\, returns all interfaces in a named envelope\. Narrow with \'\| limit name \<name\>\' or \'\| limit type \<type\>\'\, project compact views with \'\| summary\'\, \'\| status\'\, \'\| errors\'\, or \'\| counters\'\, and expand full detail with \'\| extensive\' or \'\| recursive\'\. Subcommands\: rate\, scan\, pppoe\-client\, delegated\-prefix\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Interface list and brief status

Category: Interfaces

### Detailed interface state

Category: Interfaces

Use \| extensive \(and \| limit name \<name\>\) for detailed interface state\.

### Interface counters and error counters

Category: Interfaces

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show interfaces` (verified, vyos\-cli)
  - Intent: Interface list and brief status
- `show interfaces <name>` (verified, vyos\-cli)
  - Intent: Detailed interface state
