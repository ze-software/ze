# `debug ipv6 ospf inject lsa type <ls-type> id <link-state-id>`

Inject a crafted OSPFv3 LSA into the local LSDB \(RFC 5340\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `debug ipv6 ospf inject lsa type <ls-type> id <link-state-id> [scope <link|area|as>] [hex <body> ...] [withdraw] [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
- Registry path: `debug ipv6 ospf inject lsa`
- Mode: Daemon
- Wire method: `ze-ospf:debug-ospfv3-inject`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `address-family`, `hex`, `id`, `scope`, `type`, `withdraw`
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, when the answer has rows: status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

The flooding scope is derived from the LS Type S2\/S1 bits \(a reserved scope is rejected\)\. For link scope Ze injects on the first OSPFv3 interface\, in name order\, that is up and neither passive nor a loopback\, and refuses the command when there is none\. Requires \`debug ospf inject enable\`\.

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
