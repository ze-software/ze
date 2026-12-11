---
spec: fixit-selector-narrows-through-a-pipe
topic: CLI
---

## Before

Display commands mixed subject names, item selectors, and output-detail keywords in the command path. `show bgp peer list` shared a token position with `show bgp peer <selector> detail`, `show bgp rib` narrowed peers with `| peer <selector>`, and 31 single-item display commands across interfaces, BFD, L2TP, PPPoE, subscriber, PKI, IPsec, firewall, DNS cache, config, data, env, metrics, skills, VRRP, and fleet placed `name`, `id`, `type`, or `key` selectors before the pipe. Fleet alarm commands also used `| limit <N>` for page sizing, colliding with narrowing.

## After

Operational display commands stop at their subject and narrow server-side through one keyed pipe operator, `| limit <key> <value>`, with optional `| extensive` for full detail:

- `show bgp peer` returns lightweight rows for all configured peers; add `| limit peer <selector>` to narrow server-side and `| extensive`, `| capabilities`, `| statistics`, or `| session-facts` for detailed peer views.
- `show bgp peer history`, `show bgp peer rib`, `show bgp rib` (including `best` and `protocol`), `show policy chain`, and `show policy test` narrow peers through `| limit peer <selector>`.
- Single-item display commands (`show interface`, `show interface counters`, `show bfd profile`, `show l2tp tunnel`, `show l2tp session`, `show l2tp session history`, `show l2tp session traffic`, `show l2tp observer`, `show pppoe session`, `show subscriber`, `show pki certificate` and its `pem`, `bundle pem confirm`, and `fingerprint` forms, `show bgp reject-asn`, `show config cat`, `show data cat`, `show dns cache record`, `show env get`, `show firewall irr prefix`, `show firewall ruleset`, `show metrics`, `show vpn ipsec peer`, `show fleet device`, `show fleet device inventory`, `show fleet device health`, `show fleet divergence`, `show fleet alarm history`, `show skill`, and `show vrrp interface`) narrow through `| limit <key> <value>` (and `| extensive` on `show interface` and `show subscriber`).
- Fleet alarm page sizing on `show fleet alarm` and `show fleet alarm history` now uses `| first <N>`.
- Pressing Tab after `| limit ` autocompletes each command's registered YANG key names across CLI, SSH, and web, and `show command help` / `ze help command '|' json` publish the same keys.
- Retired display spellings are refused without compatibility aliases; peers may now be named `history` or `rib`, and all state-changing action commands (`request`, `create`, `delete`, `update`, `clear`, `send`) keep their mandatory path selectors unchanged.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
