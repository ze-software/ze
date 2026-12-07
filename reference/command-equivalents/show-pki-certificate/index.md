# `show pki certificate`

Inspect a specific certificate in detail or export forms \(narrow with \| limit name \<name\>\)\.

## Ze command

- Registry path: `show pki certificate`
- Usage: `show pki certificate`
- Mode: Read\-only
- Wire method: `ze-pki:show-certificate`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `bundle`, `fingerprint`, `pem`
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save
- Pipes, when the answer has rows: match\, count\, first\, last\, display\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Select one certificate by configured store name
- Pipe aliases: none

The detail view decodes one certificate narrowed with \'\| limit name \<name\>\'\. An export form writes it in a shape another program consumes\, and each export form is a command of its own\.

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
