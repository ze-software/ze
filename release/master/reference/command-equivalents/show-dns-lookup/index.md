# `show dns lookup <hostname>`

Look up a DNS name from the router\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show dns lookup <hostname> [type <A|AAAA|MX|NS|TXT|CNAME|PTR>]`
- Registry path: `show dns lookup`
- Mode: Read\-only
- Wire method: `ze-resolve:show-dns-lookup`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Resolves \<hostname\> using the daemon\'s DNS resolver \(or the registered network DNS client\; refuses with a configuration fix when no DNS client is available\)\. Default type is A\. Returns records\, TTL\, and query time\. Supports A\, AAAA\, MX\, NS\, TXT\, CNAME\, and PTR\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `hostname` | string | yes | any value of this type | Hostname to look up\. | A DNS name of 1 to 253 characters\, which the router\'s own resolver queries\. The first word after the command is the name\, and a call with no name is refused with a usage line\. |
| `type` | enum | no | `A`, `AAAA`, `MX`, `NS`, `TXT`, `CNAME`, `PTR` | DNS record type\. | The record type to query\, written after the type keyword\. The default is A\. Ze upper\-cases the value\, and a type outside this list is refused with the list of accepted ones\. |

## Mapping intents

### Look up a name in the DNS

Category: Diagnostics

Ze asks for the IPv4 address unless you give a record type\.

## Vendor equivalents

### Junos MX
- `show host <hostname>` (verified, junos\-show\-host)
  - Intent: Look up a name in the DNS

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show host lookup <hostname>` (verified, vyos\-src\-show\-host)
  - Intent: Look up a name in the DNS
