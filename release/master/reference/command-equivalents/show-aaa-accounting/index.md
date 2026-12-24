# `show aaa accounting`

Show AAA accounting counters and any dropped records\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show aaa accounting`
- Registry path: `show aaa accounting`
- Mode: Read\-only
- Wire method: `ze-aaa:show-accounting`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Tells you whether TACACS\+ accounting is working or if records are being lost due to server unreachability\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Check whether TACACS\+ accounting records are being lost

Category: Security

Ze counts only the accounting records it could not queue\. IOS XR counts requests\, failures and timeouts for each server\, for authentication and authorization as well as accounting\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR
- `show tacacs counters` (verified, iosxr\-aaa)
  - Intent: Check whether TACACS\+ accounting records are being lost

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
