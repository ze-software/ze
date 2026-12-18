# `show vpn ipsec`

Show IPsec IKE and Child Security Associations\.

## Ze command

- Registry path: `show vpn ipsec`
- Usage: `show vpn ipsec`
- Mode: Read\-only
- Wire method: `ze-ike:show-vpn-ipsec`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `dataplane`
- Answer shape: tab
- Address fields: virtual\-ip\, original\-tsi\, original\-tsr
- Column order: peer\-name\, state\, is\-initiator\, initiator\-spi\, responder\-spi\, encryption\, integrity\, dh\-group\, uptime\-seconds\, rekey\-count\, nat\-detected\, behind\-nat\, peer\-behind\-nat\, original\-tsi\, original\-tsr\, peer\-window\-size\, virtual\-ip\, created\-at\, established\-at
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit peer <value>`: Narrow IPsec display to one peer by name; `status`: Show IKE engine operational health and SA counts; `summary`: Show compact IPsec peer and SA totals
- Pipe aliases: none

Lists every active IKE and Child Security Association with peer\, negotiated algorithms\, byte counts\, rekey timers\, SPIs\, NAT detection\, traffic selectors\, and uptime\. Narrow to one peer with \'\| limit peer \<name\>\'\, or inspect engine health and compact totals with \'\| status\' or \'\| summary\'\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### IPsec security associations

Category: VPN and access

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
