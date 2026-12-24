# `show firewall irr prefix`

Show the prefixes the firewall enforces for configured references\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show firewall irr prefix`
- Registry path: `show firewall irr prefix`
- Mode: Read\-only
- Wire method: `ze-firewall:show-irr-prefix`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: ipv4\, ipv6
- Column order: name\, as\-set\, ipv4\, ipv6
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Narrow enforced prefixes by ASN or AS\-SET name
- Pipe aliases: none

Without a pipe filter\, lists all IPv4 and IPv6 prefixes the firewall enforces for every configured reference\. Narrow to one ASN or AS\-SET with \'show firewall irr prefix \| limit name \<asn\-or\-as\-set\>\'\.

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
