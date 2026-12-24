# `show route`

Show the kernel routing table\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show route`
- Registry path: `show route`
- Mode: Read\-only
- Wire method: `ze-iface:show-route`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `lookup`
- Answer shape: tab
- Address fields: prefix\, next\-hop
- Column order: prefix\, next\-hop\, interface\, protocol\, metric\, family
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `first <value>`: Cap the number of kernel routes read; `limit prefix <value>`: Filter kernel routes by CIDR prefix or default
- Pipe aliases: none

Lists installed routes with next\-hop\, interface\, protocol\, and metric\. Narrow to a CIDR prefix or \'default\' with \'\| limit prefix \<cidr\>\' and cap the number of routes with \'\| first \<n\>\'\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the system forwarding table

Category: Routing

Ze includes routes installed by other programs\. SR OS shows one line card\. VyOS shows IPv4 routes\.

## Vendor equivalents

### Junos MX
- `show route forwarding-table` (verified, junos\-forwarding\-table)
  - Intent: Show the system forwarding table

### IOS XR
- `show cef` (verified, iosxr\-cef\-commands)
  - Intent: Show the system forwarding table

### SR OS
- `show router fib <slot>` (verified, nokia\-cmst\-f)
  - Intent: Show the system forwarding table

### VyOS
- `show ip route forward` (verified, vyos\-ip\-doc)
  - Intent: Show the system forwarding table
