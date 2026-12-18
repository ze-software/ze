---
spec: cli-command-rationalization-families
topic: CLI
---

## Before

Operational `show` and `monitor` commands across OSPF, IS-IS, host, interface, session, service, and system families mixed path-baked view leaves (`detail`, `brief`, `status`, `summary`, `statistics`, `counters`, `all`), fifteen ad-hoc single-key pipes (`| operation`, `| plugin`, `| protocol`, `| subsystem`, `| device`, `| kind`, `| severity`, `| label`, `| name`, `| hidden`, `| figure`, `| from`, `| until`, `| since`, `| type`), and path-level filter or paging arguments. Several commands returned bare JSON arrays or ignored extra positional words, `| limit` values were checked inconsistently (or answered with empty rows for unknown values such as an unregistered BGP family on `show rib bgp`), Tab did not complete typed `| limit` key values, `| limit` typed after a view could be silently folded in, and plugin help and hidden flags could diverge between YANG nodes and Stage 1 declarations across CLI, SSH, REST, gRPC, MCP, and web surfaces.

## After

Every operational `show` and `monitor` command family now follows one structured-tree and pipe model across CLI, SSH, REST, gRPC, MCP, and the web workbench:

- **Unified subject trees and named envelopes:** OSPF (`show ospf*` reduced from 50 to 25 commands), IS-IS (bare `show isis`, retiring `database detail` and `route ipv6`), host (bare `show host` with lazy branches `| cpu`, `| nics`, `| memory`, `| storage`, `| thermal`, `| dmi`, `| kernel`, `| platform`, aligned offline and online), interfaces (bare `show interface` wrapped in `{"interfaces": [...]}` with `| summary`, `| errors`, `| counters`, and `| extensive`), and the session, service, and system families (`bfd`, `vrrp`, `l2tp`, `pppoe`, `subscriber`, `ike`, `ddos`, `anomaly`, `bmp`, `flowexport`, `pki`, `resolve`, `firewall`, `traffic*`, `sysrib`, `fib/*`, `mpls`, `ldp`, `rsvpte`, `sysctl`, `internal/component/cmd/show`, `log`, `diag`, `skills`, `managed`, `thanks`, `meta`) emit named JSON envelopes with declared `answer-shape`, human-first `column-orders`, and `address-fields`. All non-BGP entries in the CLI display grammar debt ledgers are empty.
- **One dispatcher judgment for selectors, views, and leftover words:** Commands with `| limit` keys declare one default selector (`| limit <key>` or `| first`), and a single word after a command is judged in one order — child command, keyword-claimed argument, registered view (`show bmp peers` runs as `show bmp | peers`), open positional leaf, then default selector (`show interface eth0` runs as `show interface | limit name eth0`). Any leftover word or retired spelling is refused with an actionable operator error. On `show rib bgp`, a single word accepts only IP forms (address as `| limit longest-match`, prefix as `| limit exact`, partial prefix as `| limit prefix`) and refuses other words naming the explicit `| limit` key (`| limit asn <N>` is now supported for neighbor remote AS).
- **Typed `| limit` keys, Tab completion, and pre/post pipe ordering:** Every `| limit` key declares a registered value kind judged uniformly at dispatch; enumerating kinds (such as `| limit family` on `show bgp peer` / `show rib bgp`, `| limit protocol`, and `show neighbor | limit family`) offer Tab completion for their values while keeping unregistered values refused. Placing `| limit` after a view that replaces the answer (`| status`, `| summary`, `| count`, or a command view) is refused with the reordered pipeline as the fix, and Tab after a view offers only legal post-processing operations.
- **Single YANG authority for plugin commands and hardened operator errors:** Every plugin command is backed by a YANG node that owns its `ze:help`, `description`, `ze:hidden`, and argument definitions across every surface; `show pki certificate bundle pem` retains explicit authorization, confirmation, and private-key export auditing; and the CLI guide, formatting guide, and command reference are consolidated onto the structured-tree and pipe model (`| select`, `| hide`, `| get`, `| where`, `| exclude`, `| sort`, `| limit`, `| status`, `| summary`, `| depth`, `| recursive`, `| transpose`).

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
