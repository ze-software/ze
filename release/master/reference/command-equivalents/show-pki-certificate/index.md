# `show pki certificate`

Inspect a specific certificate in detail or export forms \(narrow with \| limit name \<name\>\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show pki certificate`
- Registry path: `show pki certificate`
- Mode: Read\-only
- Wire method: `ze-pki:show-certificate`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `bundle`, `fingerprint`, `pem`
- Answer shape: doc
- Address fields: none
- Column order: name\, type\, subject\, issuer\, not\-before\, not\-after\, key\-algorithm\, key\-size\, serial\, has\-private\-key\, chain\-valid\, sans\, key\-usage\, chain\-error
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Select one certificate by configured store name
- Pipe aliases: none

The detail view decodes one certificate narrowed with \'\| limit name \<name\>\'\. An export form writes it in a shape another program consumes\, and each export form is a command of its own\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Details of one certificate

Category: Security

`show pki certificate | limit name <name>`

## Vendor equivalents

### Junos MX
- `show security pki local-certificate certificate-id <name> detail` (verified, junos\-show\-security\-pki\-local\-certificate)
  - Intent: Details of one certificate

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show pki certificate <name>` (verified, vyos\-pki)
  - Intent: Details of one certificate
