# `clear dns cache record`

Evict DNS cache entries for one record name\, or one name and type when a type is provided\.

## Ze command

- Registry path: `clear dns cache record`
- Usage: `clear dns cache record <name> [type <A|AAAA|MX|NS|TXT|CNAME|PTR>]`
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
| `name` | string | yes | any value of this type | Record name to evict\. | The cache key\, compared as an exact string\. Alone\, it evicts every type cached under the name and the answer counts the entries removed\. |
| `type` | enum | no | `A`, `AAAA`, `MX`, `NS`, `TXT`, `CNAME`, `PTR` | Optional DNS record type to evict for the named record\. | Written after the type keyword\, it evicts that one type and leaves the other types of the name in place\. The answer reports found true or false\. |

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
