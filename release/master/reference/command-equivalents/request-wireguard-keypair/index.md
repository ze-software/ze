# `request wireguard keypair`

Generate a WireGuard keypair\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request wireguard keypair`
- Registry path: `request wireguard keypair`
- Mode: daemon\, offline
- Wire method: `ze-diag:request-wireguard-keypair`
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

The private key is written on the first line and the public key on the second\. Ze makes the keys itself\, so no other program is needed\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Generate a WireGuard key pair

Category: VPN and access

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `generate pki wireguard key-pair` (verified, vyos\-wireguard)
  - Intent: Generate a WireGuard key pair
