# `show interface`

Show network interfaces on this box\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show interface`
- Registry path: `show interface`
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

### List the interfaces\, one line each

Category: Interfaces

`show interface | summary`

SR OS lists the physical ports with one command and the IP interfaces with the other\. The IOS XR show interfaces summary counts interfaces by type instead\.

### Show every interface with its state and addresses

Category: Interfaces

The vendor commands also print counters\. In Ze\, add \| extensive for them\. The SR OS command covers the physical ports\.

### Show everything about one interface

Category: Interfaces

`show interface | limit name <name> | extensive`

SR OS shows the physical port with one command and the IP interface with the other\. VyOS has one such command for each interface type\.

### Show the traffic counters of the interfaces

Category: Interfaces

`show interface | counters`

Ze shows every interface\. Put \| limit name \<name\> before \| counters for one\. IOS XR prints the counters in show interfaces\.

### Find the interfaces with errors or drops

Category: Interfaces

`show interface | errors`

Ze lists only the interfaces whose error or drop counters are not zero\. Junos shows the errors of the interface you name\, with its other counters\.

## Vendor equivalents

### Junos MX
- `show interfaces` (verified, junos\-show\-interfaces)
  - Intent: Show every interface with its state and addresses
- `show interfaces <interface> extensive` (verified, junos\-13\-2\-show\-interfaces\-ge)
  - Intent: Show everything about one interface
- `show interfaces statistics <interface>` (verified, junos\-13\-2\-show\-interfaces\-statistics)
  - Intent: Show the traffic counters of the interfaces
- `show interfaces terse` (verified, junos\-show\-interfaces\-terse)
  - Intent: List the interfaces\, one line each

### IOS XR
- `show interfaces` (verified, iosxr\-interfaces)
  - Intent: Show every interface with its state and addresses
- `show interfaces <interface>` (verified, iosxr\-interfaces)
  - Intent: Show everything about one interface
- `show interfaces brief` (verified, iosxr\-interfaces)
  - Intent: List the interfaces\, one line each

### SR OS
- `show port` (verified, nokia\-cmst\-26\-7\-p2)
  - Intent: List the interfaces\, one line each
- `show port <port> detail` (verified, nokia\-cmst\-26\-7\-p2)
  - Intent: Show everything about one interface
- `show port detail` (verified, nokia\-cmst\-26\-7\-p2)
  - Intent: Show every interface with its state and addresses
- `show port statistics` (verified, nokia\-cmst\-26\-7\-p2)
  - Intent: Show the traffic counters of the interfaces
- `show router interface` (verified, nokia\-cmst\-i)
  - Intent: List the interfaces\, one line each
- `show router interface <name> detail` (verified, nokia\-cmst\-i)
  - Intent: Show everything about one interface

### VyOS
- `show interfaces` (verified, vyos\-cli\, vyos\-coverage)
  - Intent: List the interfaces\, one line each
- `show interfaces counters` (verified, vyos\-src\-show\-interfaces)
  - Intent: Show the traffic counters of the interfaces
- `show interfaces detail` (verified, vyos\-troubleshooting)
  - Intent: Show every interface with its state and addresses
- `show interfaces ethernet <name>` (verified, vyos\-ethernet)
  - Intent: Show everything about one interface
