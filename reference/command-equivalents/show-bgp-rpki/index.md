# `show bgp rpki`

Show RPKI validation counters\, actions and RTR cache servers\.

## Ze command

- Registry path: `show bgp rpki`
- Usage: `show bgp rpki`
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

### RPKI cache and validation session state

Category: BGP

## Vendor equivalents

### Junos MX
- `show validation session` (unknown, no source ref)
  - Intent: RPKI cache and validation session state

### IOS XR
- `show bgp rpki server summary` (unknown, no source ref)
  - Intent: RPKI cache and validation session state

### SR OS

No equivalent listed.

### VyOS
- `show rpki cache-connection` (verified, vyos\-cli)
  - Intent: RPKI cache and validation session state
