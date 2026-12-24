# `resolve dns aaaa <hostname>`

Look up IPv6 addresses \(AAAA records\) for a hostname\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `resolve dns aaaa <hostname>`
- Registry path: `resolve dns aaaa`
- Mode: Read\-only
- Wire method: `ze-resolve:dns-aaaa`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, when the answer has rows: status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

The answer is the list of IPv6 addresses\. A valid cache entry answers without a query\, and a fresh answer is cached for the TTL the server gave\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `hostname` | string | yes | any value of this type | Hostname to look up\. | A DNS name of 1 to 253 characters\, which the router\'s own resolver queries\. The first word after the command is the name\, and a call with no name is refused with a usage line\. |

## Mapping intents

### IPv6 addresses of a name

Category: Diagnostics

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show host lookup <hostname>` (verified, vyos\-src\-show\-host\, vyos\-bind\-host)
  - Intent: IPv6 addresses of a name
  - Note: Also prints the IPv4 addresses and mail servers\.
