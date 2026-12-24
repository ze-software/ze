# `debug ip ospf inject opaque scope <link|area|as> id <opaque-id>`

Inject a crafted IPv4 opaque LSA into the local LSDB \(RFC 5250\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `debug ip ospf inject opaque scope <link|area|as> id <opaque-id> [type <type>] [hex <body> ...] [tlv <type> <value-hex> ...] [withdraw]`
- Registry path: `debug ip ospf inject opaque`
- Mode: Daemon
- Wire method: `ze-ospf:debug-inject`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `hex`, `id`, `scope`, `tlv`, `type`, `withdraw`
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, when the answer has rows: status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

The default Opaque Type is Private\-Use so a test LSA never collides with a standards\-track consumer\. Requires \`debug ospf inject enable\`\.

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
