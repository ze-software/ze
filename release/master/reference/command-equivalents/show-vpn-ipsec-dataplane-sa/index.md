# `show vpn ipsec dataplane sa`

Show the Security Association Database the kernel holds\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show vpn ipsec dataplane sa`
- Registry path: `show vpn ipsec dataplane sa`
- Mode: Read\-only
- Wire method: `ze-ike:show-vpn-ipsec-dataplane-sa`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: src\, dst
- Column order: spi\, direction\, src\, dst\, proto\, mode\, if\-id\, reqid\, encryption\, encryption\-keybits\, integrity\, integrity\-keybits\, replay\-window\, esn\, bytes\, packets\, bytes\-hard\, packets\-hard\, options\-known\, df\-bit\, dscp\-map\, icmp\-error\-check\, added\-at\, used\-at
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit spi <value>`: Narrow installed SAs to one decimal SPI \(1\.\.4294967295\)
- Pipe aliases: none

Lists each installed ESP SA with its SPI\, addresses\, mode\, algorithms\, replay window\, byte and packet counters\, and timestamps\. Narrow to one decimal SPI with \'\| limit spi \<spi\>\' \(RFC 4303 Section 2\.1 reserves SPI 0\, so 0 is refused\)\. Without a selector the command dumps every SA\, which on a device with many tunnels is one row per SA\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the IPsec SAs installed in the kernel

Category: VPN and access

Both read the Linux kernel\. For the security associations of the IKE engine\, use show vpn ipsec\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show vpn ipsec state` (verified, vyos\-site2site)
  - Intent: Show the IPsec SAs installed in the kernel
