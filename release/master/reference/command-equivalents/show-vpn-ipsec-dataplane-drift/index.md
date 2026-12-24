# `show vpn ipsec dataplane drift`

Compare what the IKE engine believes against what the kernel holds\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show vpn ipsec dataplane drift`
- Registry path: `show vpn ipsec dataplane drift`
- Mode: Read\-only
- Wire method: `ze-ike:show-vpn-ipsec-dataplane-drift`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: peer\, direction\, spi\, if\-id
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Reports each Child SA the engine counts as installed whose expected identity the kernel SAD does not hold\. The command exits non\-zero when it finds drift\, so a script CAN test it\. A rekey window holds two SPIs and is not drift\.

## Arguments

No command-specific arguments listed.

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
