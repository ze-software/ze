# `show bgp irr`

Show IRR filter status and prefix lists\.

## Ze command

- Registry path: `show bgp irr`
- Usage: `show bgp irr`
- Mode: Read\-only
- Wire method: `ze-bgp:show-irr-status`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `check`
- Answer shape: tab
- Address fields: none
- Column order: asn\, as\-set\, status\, error\, ipv4\-count\, ipv6\-count\, server\, generation\, checked\-at\, refreshed\-at\, peers
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `depth <value>`: Expand nested structures up to depth N; `get <value>`: Extract a nested branch or lazy IRR prefix list; `limit <asn|peer> <value>`: Narrow IRR entries or prefix lists by ASN or peer; `recursive`: Expand all nested structures including lazy IRR prefix lists; `status`: Show IRR filter health rollups and enforcement status; `summary`: Show compact IRR filter counts
- Pipe aliases: `prefixes`: Materialize resolved IRR prefix lists \(narrow with \| limit peer or \| limit asn\) (`get prefixes`)

Lists each enrolled ASN with the AS\-SET it is filtered by\, the prefix counts of the stored copy the filter enforces\, which copy that is \(server\, generation\, checked\-at\, refreshed\-at\)\, and whether it could be read\. Use \| prefixes or \| get prefixes with \| limit peer or \| limit asn to materialize resolved prefix lists\. The irr plugin fetches and stores the copies\; show irr answers when each is due\.

## Arguments

No command-specific arguments listed.

## Examples

| Command | Summary |
| --- | --- |
| `show bgp irr` | Show IRR filter enforcement status for all enrolled ASNs |
| `show bgp irr \| status` | Show IRR filter health rollups and entries |
| `show bgp irr \| summary` | Show concise IRR filter counts |
| `show bgp irr \| prefixes \| limit peer 192.0.2.1` | Show resolved IRR prefixes for one peer |
| `show bgp irr \| limit asn 65001` | Show IRR filter status for one ASN |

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
