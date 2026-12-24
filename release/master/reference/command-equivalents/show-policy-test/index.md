# `show policy test <import|export> update <hex>`

Dry\-run a BGP UPDATE through a policy chain \(read\-only\, safe\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show policy test <import|export> [filter <name>] update <hex> [route-kind <learned|local>] [source-asn4 <true|false>]`
- Registry path: `show policy test`
- Mode: Read\-only
- Wire method: `ze-bgp:show-policy-test`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `filter`, `route-kind`, `source-asn4`, `update`
- Answer shape: doc
- Address fields: peer
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit peer <value>`: Narrow policy inspection by peer selector
- Pipe aliases: none

Feed a hex\-encoded BGP UPDATE through a peer\'s external policy chain and see its final decision and attribute modifications\. Named in\-process protocol checks are marked not\-evaluated\, not simulated\; the result does not establish that those checks would accept a live UPDATE\. Selecting one as a single\-filter override is refused\. Read\-only\: no routes are actually forwarded\. Select the peer with \'\| limit peer \<selector\>\' \(IP\, peer name\, or AS pattern matching exactly one peer\)\. The direction\, filter\, update\, source\-asn4 and route\-kind tokens can arrive in any order\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `direction` | enum | yes | `import`, `export` | Which half of the chain to test | The word is required\, and a call without it is refused\. It picks which of the peer\'s two chains the UPDATE is fed through\. |

## Mapping intents

### Dry\-run a BGP routing policy

Category: BGP

`show policy test <import|export> update <hex> | limit peer <peer>`

Ze runs one UPDATE you supply in hexadecimal through the policies of the peer\, as in show policy test import update \<hex\> \| limit peer \<peer\>\. The vendor commands run a policy you name over routes the router already holds\.

## Vendor equivalents

### Junos MX
- `test policy <policy> <prefix>` (verified, junos\-test\-policy)
  - Intent: Dry\-run a BGP routing policy

### IOS XR
- `show bgp policy route-policy <policy>` (verified, iosxr\-bgp\-commands)
  - Intent: Dry\-run a BGP routing policy

### SR OS
- `show router bgp policy-test <policy> family ipv4 prefix <prefix>` (verified, nokia\-cmst\-p)
  - Intent: Dry\-run a BGP routing policy

### VyOS

No equivalent listed.
