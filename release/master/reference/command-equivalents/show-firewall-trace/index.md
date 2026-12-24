# `show firewall trace <table>`

Trace a synthetic packet through applied firewall rules\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show firewall trace <table> [chain <chain>] [protocol <tcp|udp|icmp|icmpv6>] [source-address <source-address>] [destination-address <destination-address>] [source-port <source-port>] [destination-port <destination-port>] [input-interface <input-interface>] [output-interface <output-interface>] [connection-state <new|established|related|invalid>]`
- Registry path: `show firewall trace`
- Mode: Read\-only
- Wire method: `ze-firewall:show-trace`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: table\, family\, chain\, verdict\, matched\-chain\, matched\-term\, default\-policy\, incomplete\, steps
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Evaluates a synthetic packet against the last applied firewall tables without sending traffic or mutating dataplane state\. Works across all firewall backends and returns per\-term match steps\, actions\, and final verdict\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `table` | string | yes | any value of this type | Applied firewall table name\. | Bare name of the applied firewall table to trace\, without the ze\_ backend prefix\. |
| `chain` | string | no | any value of this type | Entry chain name to start evaluation\. | Optional entry chain name within the table\. Defaults to the lowest\-priority base chain when omitted\. |
| `protocol` | enum | no | `tcp`, `udp`, `icmp`, `icmpv6` | Packet L4 protocol\. | L4 protocol of the synthetic packet\. |
| `source-address` | string | no | any value of this type | Packet source IP address\. | Source IPv4 or IPv6 host address of the synthetic packet\. |
| `destination-address` | string | no | any value of this type | Packet destination IP address\. | Destination IPv4 or IPv6 host address of the synthetic packet\. |
| `source-port` | uint | no | any value of this type | Packet source transport port\. | Source transport port of the synthetic packet\. |
| `destination-port` | uint | no | any value of this type | Packet destination transport port\. | Destination transport port of the synthetic packet\. |
| `input-interface` | string | no | any value of this type | Packet input interface name\. | Input interface name of the synthetic packet\. |
| `output-interface` | string | no | any value of this type | Packet output interface name\. | Output interface name of the synthetic packet\. |
| `connection-state` | enum | no | `new`, `established`, `related`, `invalid` | Packet connection tracking state\. | Connection tracking state of the synthetic packet\. |

## Mapping intents

No vendor equivalent has been curated yet for this Ze command.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
