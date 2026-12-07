# `show pki certificate bundle pem`

Export certificate\, intermediates and private key as PEM \(use \| limit name \<name\>\)\.

## Ze command

- Registry path: `show pki certificate bundle pem`
- Usage: `show pki certificate bundle pem confirm`
- Mode: Read\-only
- Wire method: `ze-pki:show-certificate-bundle-pem`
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
