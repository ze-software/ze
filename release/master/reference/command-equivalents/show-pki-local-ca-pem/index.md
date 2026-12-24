# `show pki local-ca pem`

Export the root certificate of the local certificate authority as PEM\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show pki local-ca pem`
- Registry path: `show pki local-ca pem`
- Mode: Read\-only
- Wire method: `ze-pki:show-local-ca-pem`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: subject\, not\-after\, pem
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Give this text to each client that must trust this node\, in its \`pki ca \<name\> certificate\` block\. The output holds the certificate only\: the root private key never leaves the daemon\.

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
