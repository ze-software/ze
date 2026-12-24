# `show route lookup <ip>`

Look up which route the kernel would use for a given IP\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show route lookup <ip>`
- Registry path: `show route lookup`
- Mode: Read\-only
- Wire method: `ze-iface:show-route-lookup`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: destination\, next\-hop
- Column order: destination\, prefix\, next\-hop\, interface\, protocol\, metric\, table
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Performs a longest\-prefix\-match and returns the matching route with gateway\, interface\, protocol\, and metric\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `ip` | string | yes | any value of this type | Destination IP address to look up | One IPv4 or IPv6 address without a prefix length\. The kernel answers with the route it selects for a packet to that address\. |

## Mapping intents

### Ask which installed route a packet to an address takes

Category: Routing

Ze takes an address without a prefix length and asks the Linux kernel\. To look in the routing table instead\, use show rib \| limit longest\-match \<address\>\.

## Vendor equivalents

### Junos MX
- `show route forwarding-table destination <address>` (verified, junos\-forwarding\-table)
  - Intent: Ask which installed route a packet to an address takes

### IOS XR
- `show cef <address>` (verified, iosxr\-cef\-commands)
  - Intent: Ask which installed route a packet to an address takes

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
