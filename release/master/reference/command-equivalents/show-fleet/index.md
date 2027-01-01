# `show fleet`

Whether this device follows a hub and matches its last configuration\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fleet`
- Registry path: `show fleet`
- Mode: read\-only\, offline
- Wire method: `ze-managed:show-fleet`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `alarm`, `audit`, `device`, `devices`, `divergence`, `health`, `sample`, `task`
- Answer shape: doc
- Address fields: none
- Column order: managed\, frozen\, hub\-declared\, hub\-name\, hub\-address\, baseline\-recorded\, baseline\-hash\, active\-recorded\, active\-hash\, diverged\, daemon\-answered\, client\, connection\, holding\, held\-by\-hub\, revert\-offered\, chain\-hash\, chain\-state\, last\-resync\, relay\-grant\, relay\-profile\, relay\-held
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `status`: Show full local fleet status document; `summary`: Show compact local fleet status overview
- Pipe aliases: none

Reports whether this device is managed and frozen\, the hub its configuration declares\, the hash of the last configuration the hub gave it \(the baseline\)\, the hash of the configuration it runs\, and whether the two differ\. It reads the store and changes nothing\, so ze show fleet answers with no daemon too\, and the answer says whether a running daemon gave it\. Use \| status for the full status document or \| summary for a compact overview\.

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
