# `show vpn ipsec dataplane policy`

Show the Security Policy Database the kernel holds\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show vpn ipsec dataplane policy`
- Registry path: `show vpn ipsec dataplane policy`
- Mode: Read\-only
- Wire method: `ze-ike:show-vpn-ipsec-dataplane-policy`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: src\, dst\, tunnel\-src\, tunnel\-dst
- Column order: direction\, action\, src\, dst\, src\-port\, dst\-port\, upper\-proto\, priority\, spd\, role\, mode\, if\-id\, if\-index\, reqid\, tunnel\-src\, tunnel\-dst\, owner\, owner\-known\, icmp\-error\-return\, icmp\-error\-yield\, icmp\-error\-payload\, displaced\-final\-entry\, displaced\-final\-action
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists each policy with its selector prefixes and ports\, direction\, priority\, upper\-layer protocol\, if\_id\, interface index\, tunnel endpoints\, and the peer that installed it\. Each policy also names the SPD that holds it \(spd\: node for if\_id 0\, the bound XFRM interface\, or if\-id and the number\) and the job Ze installed it for \(role\)\, which reads unknown for a policy Ze did not install\. On VPP the role tunnel\-hold is an entry that drops the traffic of a peer whose tunnel an earlier ze had\, until that tunnel is back\. A per\-socket policy\, which overrides every SPD entry for its one socket\, reads spd socket\, its direction in\, out or fwd\, and role esp\-form\-socket for Ze\'s own ESP form reader\, ike\-bypass for its IKE sockets\, ospf for an OSPFv3 socket that requires IPsec\, or socket\-override for any other process\'s\. A policy with no matching SA is the failure this command exists to show\. RFC 4301 Section 4\.4 keeps the SPD and the SAD separate\, and so does this tree\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the IPsec policies installed in the kernel

Category: VPN and access

Both read the Linux kernel\. Ze also names the peer that installed each policy\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show vpn ipsec policy` (verified, vyos\-site2site)
  - Intent: Show the IPsec policies installed in the kernel
