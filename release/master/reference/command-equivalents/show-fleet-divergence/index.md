# `show fleet divergence`

What differs for a managed client that holds \(use \| limit name \<client\>\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fleet divergence`
- Registry path: `show fleet divergence`
- Mode: read\-only\, offline
- Wire method: `ze-managed:fleet-divergence-show`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `list`
- Answer shape: doc
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Select one managed client by name
- Pipe aliases: none

On a hub\: what differs between the configuration this hub serves a managed client and the one the client holds\, as a list of changes with every secret masked\, their count\, both hashes\, when the client\'s configuration became active and when the hub received it\, and any revert decision\. Select the client with \| limit name \<client\>\. It answers no configuration text\.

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
