# `show pki certificate fingerprint`

Show a certificate\'s hash to verify its identity \(use \| limit name \<name\>\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show pki certificate fingerprint [sha256|sha384|sha512]`
- Registry path: `show pki certificate fingerprint`
- Mode: Read\-only
- Wire method: `ze-pki:show-certificate-fingerprint`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: name\, algorithm\, fingerprint
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Select one certificate by configured store name
- Pipe aliases: none

Select one certificate with \'\| limit name \<name\>\'\. Without an algorithm\, SHA\-256\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the fingerprint of a certificate

Category: Security

`show pki certificate fingerprint | limit name <name>`

The VyOS example requests SHA\-256\. Junos includes the fingerprint in the certificate details\.

## Vendor equivalents

### Junos MX
- `show security pki local-certificate detail certificate-id <certificate>` (verified, junos\-show\-security\-pki\-local\-certificate)
  - Intent: Show the fingerprint of a certificate

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show pki certificate <name> fingerprint sha256` (verified, vyos\-fingerprint)
  - Intent: Show the fingerprint of a certificate
