# `show vpp trace start`

Start capturing packets in the VPP dataplane\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show vpp trace start [node <node>] [packets <packets>]`
- Registry path: `show vpp trace start`
- Mode: Read\-only
- Wire method: `ze-iface:show-vpp-trace-start`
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

Default input node is dpdk\-input\, default capture is 100 packets \(max 10000\)\. After starting\, use \'show vpp trace show\' to retrieve the captured packets\. Requires the VPP backend\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `node` | string | no | any value of this type | VPP graph node to trace\. | The VPP graph node whose incoming packets are captured\, such as dpdk\-input or ip4\-input\. Absent\, the node is dpdk\-input\. |
| `packets` | uint | no | any value of this type | Number of packets to capture\. | The capture stops after this many packets\. Absent\, it stops after 100\. |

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
