# `show vpn ipsec peer`

Show IPsec peer detail\.

## Ze command

- Registry path: `show vpn ipsec peer`
- Usage: `show vpn ipsec peer`
- Mode: Read\-only
- Wire method: `ze-ike:show-vpn-ipsec-peer`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save
- Pipes, when the answer has rows: match\, count\, first\, last\, display\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Narrow IPsec peer display by peer name
- Pipe aliases: none

This is the IKE layer\, so it reports the negotiation and the authentication rather than the traffic selectors the kernel enforces\. Without a pipe filter\, lists every active IPsec peer with its IKE SAs and child SAs\. Narrow to one peer with \'show vpn ipsec peer \| limit name \<name\>\'\.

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
