# `show pki certificates`

List all loaded certificates with expiry dates\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show pki certificates`
- Registry path: `show pki certificates`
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

### List the certificates

Category: Security

Ze lists the device certificates and the CA certificates together\. Junos and VyOS use one command for each\.

## Vendor equivalents

### Junos MX
- `show security pki ca-certificate` (verified, junos\-show\-security\-pki\-ca\-certificate)
  - Intent: List the certificates
- `show security pki local-certificate` (verified, junos\-show\-security\-pki\-local\-certificate)
  - Intent: List the certificates

### IOS XR
- `show crypto ca certificates` (verified, iosxr\-pki)
  - Intent: List the certificates

### SR OS

No equivalent listed.

### VyOS
- `show pki ca` (verified, vyos\-pki)
  - Intent: List the certificates
- `show pki certificate` (verified, vyos\-pki)
  - Intent: List the certificates
