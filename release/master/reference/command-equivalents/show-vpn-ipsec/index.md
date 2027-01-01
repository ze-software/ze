# `show vpn ipsec`

Show IPsec IKE and Child Security Associations\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show vpn ipsec`
- Registry path: `show vpn ipsec`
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

## Failures

| Error | Why | Fix |
| --- | --- | --- |
| ipsec engine not running | the IKEv2 engine is not running\, so IPsec security associations cannot be read or cleared\; this is not an empty SA table\. Configure vpn ipsec and commit to start it\, or run show doctor if vpn ipsec is already configured | `show vpn ipsec \| status` |

## Mapping intents

### Show the IKE and IPsec security associations

Category: VPN and access

Ze shows both kinds together\. Junos and VyOS have one command for the IKE associations and one for the IPsec ones\. The IOS XR command shows the IPsec ones\.

### Check that the IPsec service is running

Category: VPN and access

`show vpn ipsec | status`

Ze also counts the security associations\.

## Vendor equivalents

### Junos MX
- `show services ipsec-vpn ike security-associations` (verified, junos\-show\-services\-ipsec\-vpn\-ike\-security\-associations)
  - Intent: Show the IKE and IPsec security associations
- `show services ipsec-vpn ipsec security-associations` (verified, junos\-show\-services\-ipsec\-vpn\-ipsec\-security\-associations)
  - Intent: Show the IKE and IPsec security associations

### IOS XR
- `show crypto ipsec sa` (verified, iosxr\-ipsec)
  - Intent: Show the IKE and IPsec security associations

### SR OS
- `show ipsec tunnel` (verified, nokia\-cmst\-t)
  - Intent: Show the IKE and IPsec security associations

### VyOS
- `show vpn ike sa` (verified, vyos\-site2site)
  - Intent: Show the IKE and IPsec security associations
- `show vpn ipsec sa` (verified, vyos\-site2site)
  - Intent: Show the IKE and IPsec security associations
- `show vpn ipsec status` (verified, vyos\-site2site)
  - Intent: Check that the IPsec service is running
