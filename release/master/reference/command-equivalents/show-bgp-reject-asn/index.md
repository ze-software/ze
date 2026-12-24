# `show bgp reject-asn`

Show reject\-asn lists\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show bgp reject-asn`
- Registry path: `show bgp reject-asn`
- Mode: Read\-only
- Wire method: `ze-bgp:show-reject-asn`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `known`
- Answer shape: tab
- Address fields: none
- Column order: name\, import\-peers\, export\-peers\, entries\, patterns\; asn\, positions\, network
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Narrow reject\-asn listing by list name
- Pipe aliases: none

Lists each configured reject\-asn list with every ASN it holds\, the effective position set for that ASN\, the network the curated table names for it\, and how many peers name the list on import and on export\. Narrow to one list with \'show bgp reject\-asn \| limit name \<name\>\'\. An ASN the curated table does not know prints with no annotation\.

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
