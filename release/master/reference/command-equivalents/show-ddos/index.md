# `show ddos`

Show DDoS observation status and recent incidents\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ddos`
- Registry path: `show ddos`
- Mode: Read\-only
- Wire method: `ze-ddos:show-ddos`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `flowspec`, `local`
- Answer shape: doc
- Address fields: none
- Column order: enabled\, active\-attacks\, incidents\-count\, incidents
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `get <value>`: Extract a field or the recent incident ring from the DDoS overview; `status`: Show DDoS observation health and active attack counts; `summary`: Show compact DDoS observation summary
- Pipe aliases: `incidents`: Show the recent DDoS incident ring \(newest first\) (`get incidents`)

Reports DDoS observation status \(enabled\, active\-attacks\, incidents\-count\) and the recent incident ring newest\-first\. Detection and mitigation are separate\: a detected attack is reported even when no mitigation is armed\. Use \'\| status\' or \'\| summary\' for compact status counts\, or \'\| incidents\' \(\'\| get incidents\'\) for the incident ring alone\.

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
