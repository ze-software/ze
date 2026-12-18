# `show pki certificates`

List all loaded certificates with expiry dates\.

## Ze command

- Registry path: `show pki certificates`
- Usage: `show pki certificates`
- Mode: Read\-only
- Wire method: `ze-pki:show-certificates`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, type\, subject\-cn\, issuer\-cn\, not\-after\, key\-algorithm\, valid
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Shows name\, type \(CA or device\)\, subject\, issuer\, expiry\, and validity status\. Check here to find certificates approaching expiration\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Certificate inventory

Category: Security

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
