# `clear dns cache record <hostname>`

Evict DNS cache entries for one record name\, or one name and type when a type is provided\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear dns cache record <hostname> [type <A|AAAA|MX|NS|TXT|CNAME|PTR>]`
- Registry path: `clear dns cache record`
- Mode: Daemon
- Wire method: `ze-resolve:clear-dns-cache-record`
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

Add type \<record\-type\> after the name to evict one type\, and give no other tail\. An unknown type is reported inside the answer rather than as an error\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `hostname` | string | yes | any value of this type | Hostname to look up\. | A DNS name of 1 to 253 characters\, which the router\'s own resolver queries\. The first word after the command is the name\, and a call with no name is refused with a usage line\. |
| `type` | enum | no | `A`, `AAAA`, `MX`, `NS`, `TXT`, `CNAME`, `PTR` | Optional DNS record type to evict for the named record\. | Written after the type keyword\, it evicts that one type and leaves the other types of the name in place\. The answer reports found true or false\. |

## Mapping intents

### Remove one name from the router\'s own DNS cache

Category: System

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR
- `clear host <name>` (verified, iosxr\-host\-services)
  - Intent: Remove one name from the router\'s own DNS cache

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
