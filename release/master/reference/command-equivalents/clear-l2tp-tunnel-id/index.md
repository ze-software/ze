# `clear l2tp tunnel id <tunnel-id>`

Gracefully tear down one L2TP tunnel\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear l2tp tunnel id <tunnel-id>`
- Registry path: `clear l2tp tunnel id`
- Mode: Daemon
- Wire method: `ze-l2tp:tunnel-teardown`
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

Sends a StopCCN to the peer\. Every session on this tunnel is disconnected\. Pass the local tunnel ID\: clear l2tp tunnel id \<id\>\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `tunnel-id` | string | yes | any value of this type | Local tunnel ID \(1\.\.65535\)\. | The ID Ze assigned to the tunnel\, the local\-tid of a tunnels row\. Zero is refused because RFC 2661 reserves it\. |

## Mapping intents

### Close one L2TP tunnel and its sessions

Category: VPN and access

Ze and Junos take the local tunnel ID\. SR OS takes its own connection ID\.

## Vendor equivalents

### Junos MX
- `clear services l2tp tunnel local-tunnel-id <tunnel-id>` (verified, junos\-clear\-services\-l2tp\-tunnel)
  - Intent: Close one L2TP tunnel and its sessions

### IOS XR

No equivalent listed.

### SR OS
- `clear router l2tp tunnel <connection-id>` (verified, nokia\-cmst\-t)
  - Intent: Close one L2TP tunnel and its sessions

### VyOS

No equivalent listed.
