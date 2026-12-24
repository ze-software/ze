# `clear vpn ipsec sa all`

Tear down every IKE Security Association\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear vpn ipsec sa all`
- Registry path: `clear vpn ipsec sa all`
- Mode: Daemon
- Wire method: `ze-ike:clear-vpn-ipsec-sa`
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

Every IKE SA and its Child SAs are terminated\, and the answer counts them\. Each tunnel whose config is still active WILL renegotiate\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Tear down the IPsec security associations of every peer

Category: VPN and access

Ze ends the IKE SA and its Child SAs together\. Junos clears IPsec and IKE SAs with separate commands\, and the IOS XR command is documented for IPsec SAs only\.

## Vendor equivalents

### Junos MX
- `clear services ipsec-vpn ike security-associations` (verified, junos\-clear\-services\-ipsec\-vpn\-ike\-security\-associations)
  - Intent: Tear down the IPsec security associations of every peer
- `clear services ipsec-vpn ipsec security-associations` (verified, junos\-clear\-services\-ipsec\-vpn\-ipsec\-security\-associations)
  - Intent: Tear down the IPsec security associations of every peer

### IOS XR
- `clear crypto ipsec sa all` (verified, iosxr\-ipsec)
  - Intent: Tear down the IPsec security associations of every peer

### SR OS

No equivalent listed.

### VyOS
- `reset vpn ipsec site-to-site all` (verified, vyos\-site2site)
  - Intent: Tear down the IPsec security associations of every peer
