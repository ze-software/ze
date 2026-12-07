# `show pki certificate pem`

Export a certificate and its intermediates as PEM \(use \| limit name \<name\>\)\.

## Ze command

- Registry path: `show pki certificate pem`
- Usage: `show pki certificate pem`
- Mode: Read\-only
- Wire method: `ze-pki:show-certificate-pem`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save
- Pipes, when the answer has rows: match\, count\, first\, last\, display\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Select one certificate by configured store name
- Pipe aliases: none

Use this form with \'\| limit name \<name\>\' to give the certificate to another system\.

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
