# `clear vpn ipsec sa peer <name>`

Tear down one peer\'s IKE Security Associations\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear vpn ipsec sa peer <name>`
- Registry path: `clear vpn ipsec sa peer`
- Mode: Daemon
- Wire method: `ze-ike:clear-vpn-ipsec-sa-peer`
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

Only the named peer\'s SAs are terminated\. A name that matches no configured peer is refused\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Peer name\. | The peer name as configured under the IPsec connection\. |

## Failures

| Error | Why | Fix |
| --- | --- | --- |
| ipsec engine not running | the IKEv2 engine is not running\, so IPsec security associations cannot be read or cleared\; this is not an empty SA table\. Configure vpn ipsec and commit to start it\, or run show doctor if vpn ipsec is already configured | `show vpn ipsec \| status` |

## Mapping intents

### Tear down the IPsec security associations of one peer

Category: VPN and access

Ze takes the configured peer name and ends the IKE SA and its Child SAs together\. Junos takes the peer address and clears IPsec and IKE SAs with separate commands\. SR OS clears one static tunnel by its name\.

## Vendor equivalents

### Junos MX
- `clear services ipsec-vpn ike security-associations <peer-address>` (verified, junos\-clear\-services\-ipsec\-vpn\-ike\-security\-associations)
  - Intent: Tear down the IPsec security associations of one peer
- `clear services ipsec-vpn ipsec security-associations remote-gateway <address>` (verified, junos\-clear\-services\-ipsec\-vpn\-ipsec\-security\-associations)
  - Intent: Tear down the IPsec security associations of one peer

### IOS XR

No equivalent listed.

### SR OS
- `clear ipsec tunnel <tunnel>` (verified, nokia\-cmst\-26\-7\-t)
  - Intent: Tear down the IPsec security associations of one peer

### VyOS
- `reset vpn ipsec site-to-site peer <peer>` (verified, vyos\-site2site)
  - Intent: Tear down the IPsec security associations of one peer
