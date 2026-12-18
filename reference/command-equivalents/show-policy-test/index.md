# `show policy test`

Dry\-run a BGP UPDATE through a policy chain \(read\-only\, safe\)\.

## Ze command

- Registry path: `show policy test`
- Usage: `show policy test <import|export> [filter <name>] update <hex> [route-kind <learned|local>] [source-asn4 <true|false>]`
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
