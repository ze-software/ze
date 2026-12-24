# `show pki certificate bundle pem confirm`

Export certificate\, intermediates and private key as PEM \(use \| limit name \<name\>\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show pki certificate bundle pem confirm`
- Registry path: `show pki certificate bundle pem`
- Mode: Read\-only
- Wire method: `ze-pki:show-certificate-bundle-pem`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: pem
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Select one certificate by configured store name
- Pipe aliases: none

Device certificates only\, selected with \'\| limit name \<name\>\'\: a CA certificate in the store holds no private key\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `confirm` | flag | yes | any value of this type | Confirm cleartext private\-key export\. | Confirm exporting the private key in cleartext\; also requires an explicit RBAC grant\. |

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
