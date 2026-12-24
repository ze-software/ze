# `show bgp rpki`

Show RPKI validation counters\, actions and RTR cache servers\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show bgp rpki`
- Registry path: `show bgp rpki`
- Mode: Read\-only
- Wire method: `ze-bgp:show-rpki`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: address
- Column order: address\, port\, preference\, state\, synced\, version\, session\-id\, serial\, refresh\-interval\, retry\-interval\, expire\-interval
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `depth <value>`: Expand nested structures up to depth N; `get <value>`: Extract a nested branch or lazy ROA\/ASPA table; `limit <prefix|asn> <value>`: Narrow ROA or ASPA entries by prefix or ASN; `recursive`: Expand all nested structures including lazy ROA and ASPA tables; `status`: Show RPKI health\, cache session status\, and effective actions; `summary`: The validation counters\, without the cache server rows
- Pipe aliases: `aspas`: Materialize ASPA records \(narrow with \| limit asn\) (`get aspas`); `cache`: Show RTR cache server sessions with protocol details (`get cache-servers`); `roas`: Materialize ROA table entries \(narrow with \| limit prefix or \| limit asn\) (`get roas`)

Shows the RPKI validation counters\, the effective origin and ASPA actions\, the RTR cache server sessions and the ROA and ASPA counts\. One word typed after the command is the prefix it narrows to\, run as \| limit prefix \<prefix\>\, or one of its views such as \| status\, \| summary\, \| cache\, \| roas or \| aspas\; any other word is refused\.

## Arguments

No command-specific arguments listed.

## Examples

| Command | Summary |
| --- | --- |
| `show bgp rpki` | Show RPKI validation overview and RTR cache servers |
| `show bgp rpki \| status` | Show RPKI health and cache session rollups |
| `show bgp rpki \| summary` | Show concise RPKI validation counters |
| `show bgp rpki \| cache` | Show RTR cache server sessions with protocol timers |
| `show bgp rpki \| roas \| limit prefix 192.0.2.0/24` | Show covering ROAs for a prefix |
| `show bgp rpki \| aspas \| limit asn 65001` | Show ASPA providers for a customer ASN |

## Mapping intents

### Show the RPKI counters\, actions and cache servers together

Category: BGP

Ze answers in one command what the vendors split between their cache session and validation commands\.

### Check that RPKI validation is healthy

Category: BGP

`show bgp rpki | status`

### Show the RPKI validation counters

Category: BGP

`show bgp rpki | summary`

### Show the sessions with the RPKI cache servers

Category: BGP

`show bgp rpki | cache`

### List the ROAs received from the RPKI cache servers

Category: BGP

`show bgp rpki | roas`

Ze lists IPv4 and IPv6 ROAs together\. The IOS XR command lists IPv4\.

### List the ASPA records received from the RPKI cache servers

Category: BGP

`show bgp rpki | aspas`

### ROA records for one prefix

Category: BGP

`show bgp rpki | roas | limit prefix <prefix>`

Ze lists every ROA that covers the prefix\. IOS XR looks up one record by its exact prefix and maximum length\, and SR OS lists the records of that prefix and length\.

## Vendor equivalents

### Junos MX
- `show validation database` (verified, junos\-validation\-database)
  - Intent: List the ROAs received from the RPKI cache servers
- `show validation database record <prefix>` (verified, junos\-validation\-database)
  - Intent: ROA records for one prefix
- `show validation session` (verified, junos\-show\-validation\-session)
  - Intent: Show the sessions with the RPKI cache servers
- `show validation statistics` (verified, junos\-show\-validation\-statistics)
  - Intent: Show the RPKI validation counters

### IOS XR
- `show bgp rpki server summary` (verified, iosxr\-rpki\-guide)
  - Intent: Show the sessions with the RPKI cache servers
- `show bgp rpki table <prefix> max <length>` (verified, iosxr\-rpki\-guide)
  - Intent: ROA records for one prefix
- `show bgp rpki table ipv4` (verified, iosxr\-rpki\-guide)
  - Intent: List the ROAs received from the RPKI cache servers

### SR OS
- `show router origin-validation database` (verified, nokia\-cmst\-d)
  - Intent: List the ROAs received from the RPKI cache servers
- `show router origin-validation database <prefix>` (verified, nokia\-cmst\-d)
  - Intent: ROA records for one prefix
- `show router origin-validation rpki-session` (verified, nokia\-cmst\-r)
  - Intent: Show the sessions with the RPKI cache servers

### VyOS
- `show rpki cache-connection` (verified, vyos\-src\-rpki)
  - Intent: Show the sessions with the RPKI cache servers
- `show rpki prefix-table` (verified, vyos\-src\-rpki)
  - Intent: List the ROAs received from the RPKI cache servers
