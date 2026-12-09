> **Pre-Alpha.** This page is auto-generated from `ze help command --json`.

# Command Catalog

## Contents

- [clear](#clear) (37)
- [create](#create) (13)
- [debug](#debug) (4)
- [delete](#delete) (14)
- [doctor](#doctor) (1)
- [help](#help) (3)
- [monitor](#monitor) (8)
- [plugin](#plugin) (10)
- [request](#request) (113)
- [resolve](#resolve) (11)
- [send](#send) (9)
- [set](#set) (6)
- [show](#show) (355)
- [system](#system) (8)
- [thanks](#thanks) (2)
- [update](#update) (23)

## Pipe operators

Every piped command lists its accepted operators by availability qualifier (`always`, `with-rows`, `when-streaming`, `local-only`); an operator absent from a command's summary is refused by name.

| Operator | Class | Surface | Argument | Repeated | Description |
|----------|-------|---------|----------|----------|-------------|
| `json` | global | all | `[<option>]` | refuse | JSON output |
| `ndjson` | global | all | none | refuse | One JSON object per line |
| `table` | global | all | none | refuse | Render as table |
| `text` | global | all | none | refuse | Space-aligned columns |
| `yaml` | global | all | none | refuse | YAML output |
| `raw` | global | all | none | refuse | Dispatcher JSON, unformatted |
| `transpose` | global | all | none | refuse | Flip rows and columns across the screen |
| `vertical` | global | all | none | refuse | Render each item as a stacked vertical block |
| `wide` | global | all | none | refuse | Keep horizontal columns without width-based flipping |
| `no-more` | global | all | none | idempotent | Disable paging |
| `log` | stream | all | none | idempotent | Append each update instead of replacing it, where the command keeps answering |
| `save` | global | local-only | `<path>` | compose | Write the answer to a file |
| `status` | data | all | none | refuse | Show health and status fields |
| `summary` | data | all | none | refuse | Show compact overview and totals |
| `get` | data | all | `<text>` | compose | Extract a nested object, list, or scalar value and re-root it |
| `depth` | data | all | `<n>` | refuse | Expand nested structures up to depth N |
| `recursive` | data | all | none | idempotent | Expand all nested structures without a depth limit |
| `where` | data | all | `<text>` | compose | Keep rows matching a field comparison |
| `match` | data | all | `<text>` | compose | Keep the rows holding this text |
| `exclude` | data | all | `<text>` | compose | Drop the rows holding this text |
| `sort` | data | all | `<text>` | refuse | Sort rows by a field (ascending or desc) |
| `count` | data | all | none | refuse | Count the rows |
| `first` | data | all | `<n>` | compose | Take first N rows |
| `last` | data | all | `<n>` | compose | Take last N rows |
| `select` | data | all | `<field>...` | compose | Answer with these fields, in this order |
| `hide` | data | all | `<field>...` | compose | Drop these fields while keeping the rest |
| `fill` | data | all | `[<option>]` | refuse | Bring the remaining columns back, in the command's order or a named one |
| `resolve` | data | all | none | idempotent | Reverse DNS for IP addresses |
| `origin` | data | all | none | idempotent | ASN and network for IP addresses |

## clear

| Command | Mode | Description |
|---------|------|-------------|
| `clear bgp healthcheck` | daemon | Reset healthcheck probe to INIT |
| `clear bgp rib advertised` | daemon | Withdraw every route advertised to a peer. |
| `clear bgp rib in` | daemon | Remove all routes received from a peer. |
| `clear bgp rib out` | daemon | Re-advertise all routes to a peer. |
| `clear bgp rib out-excluding-owner` | daemon | Replay while excluding one original destination owner. |
| `clear container layer` | daemon | Clear a writable layer: name \<container\>. |
| `clear container layer name` | daemon | Empty the named container's writable layer. |
| `clear cymru cache address` | daemon | Remove the cached Cymru origin of one IP address. |
| `clear cymru cache all` | daemon | Remove every cached Cymru answer. |
| `clear debug` | daemon, offline | Clear the default debug profile. |
| `clear dns cache all` | daemon | Flush all DNS cache entries and reset all DNS cache counters. |
| `clear dns cache record` | daemon | Evict DNS cache entries for one record name, or one name and type when a type is provided. |
| `clear dns cache stats` | daemon | Reset DNS cache hit, miss, eviction, and expiry counters without removing cached entries. |
| `clear dns resolver cache all` | daemon | Empty every LAN DNS resolver cache. |
| `clear firewall domain-group` | daemon | Remove the addresses Ze cached for a domain group. |
| `clear interface counters all` | daemon | Zero the Rx/Tx counters for every managed interface. |
| `clear interface name counters` | daemon | Zero the Rx/Tx counters for one interface. |
| `clear irr as-set` | daemon | Remove the stored IRR dataset of an AS-SET. |
| `clear irr asn` | daemon | Remove the stored IRR dataset of an AS number. |
| `clear irr cache all` | daemon | Remove every cached IRR answer. |
| `clear irr cache as-set` | daemon | Remove the cached IRR answers of one AS-SET. |
| `clear isis adjacency all` | daemon | Tear down every IS-IS adjacency so neighbors re-form. |
| `clear isis counters` | daemon | Reset IS-IS observational counters and the SPF log. |
| `clear l2tp session address` | daemon | Disconnect the subscriber session holding one IPv4 address. |
| `clear l2tp session all` | daemon | Disconnect every L2TP session on this box. |
| `clear l2tp session id` | daemon | Disconnect one subscriber session. |
| `clear l2tp session user` | daemon | Disconnect the subscriber session of one user name. |
| `clear l2tp tunnel all` | daemon | Tear down every L2TP tunnel on this box. |
| `clear l2tp tunnel id` | daemon | Gracefully tear down one L2TP tunnel. |
| `clear ospf counters` | daemon | Reset the OSPF SPF-run history. |
| `clear ospf neighbor all` | daemon | Tear down every OSPF adjacency so neighbors re-form. |
| `clear ospf process all` | daemon | Full OSPF reset: tear down every adjacency and re-run SPF. |
| `clear peeringdb cache all` | daemon | Remove every cached PeeringDB answer. |
| `clear peeringdb cache asn` | daemon | Remove the cached PeeringDB answers of one AS number. |
| `clear vpn ipsec sa all` | daemon | Tear down every IKE Security Association. |
| `clear vpn ipsec sa peer` | daemon | Tear down one peer's IKE Security Associations. |
| `clear vrrp statistics all` | daemon | Reset every VRRP virtual router's counters to zero. |

### `clear bgp healthcheck`

Mode: daemon
Usage: `clear bgp healthcheck`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear bgp rib advertised`

Withdraws every route the selected peers' sessions hold in their Adj-RIB-Out,
configured routes included, and the peers are left with nothing from Ze until
routes are announced again. clear bgp rib out resends the same table instead.
The selector is mandatory: clear bgp rib advertised alone is refused, and \* is
the explicit form for every peer. A family typed after its keyword, as family
ipv4/unicast, limits the withdrawal to that family.

Mode: daemon | Wire: `ze-bgp:rib-clear-advertised`
Usage: `clear bgp rib advertised <selector> [family <family>]`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | \* for every peer, or an address, a peer name or an AS pattern | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, a comma-separated list of those, or \* for every peer. A selector that matches no peer is refused. |
| `family` | `string` |  |  | Address family to withdraw, such as ipv4/unicast | An address family such as ipv4/unicast. Absent, every family is withdrawn. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear bgp rib in`

Wipes the Adj-RIB-In for the peers the selector matches. They will
need to re-advertise everything (or you can send a route-refresh). The selector is
mandatory: clear bgp rib in alone is refused, and \* is the explicit form for every peer.

Mode: daemon | Wire: `ze-bgp:rib-clear-in`
Usage: `clear bgp rib in <selector>`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | \* for every peer, or an address, a peer name or an AS pattern | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, a comma-separated list of those, or \* for every peer. The Adj-RIB-In of each peer it matches is wiped. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear bgp rib out`

Triggers a full Adj-RIB-Out replay to the selected peers. Useful
after a policy change to push updated attributes without tearing down the session. The
selector is mandatory: clear bgp rib out alone is refused, and \* is the explicit form for
every peer. A family typed after its keyword, as family ipv4/unicast, limits the replay to
that family.

Mode: daemon | Wire: `ze-bgp:rib-clear-out`
Usage: `clear bgp rib out <selector> [family <family>]`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | \* for every peer, or an address, a peer name or an AS pattern | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, a comma-separated list of those, or \* for every peer. The Adj-RIB-Out of each peer it matches is replayed. |
| `family` | `string` |  |  | Address family to replay, such as ipv4/unicast | An address family such as ipv4/unicast. Absent, every family the session negotiated is replayed. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear bgp rib out-excluding-owner`

Re-advertise to current destinations except one captured original
peer owner. This narrows replay and grants no send permission. The ordinary out command
and its literal peer selectors keep their existing grammar.

Mode: daemon | Wire: `ze-bgp:rib-clear-out-excluding-owner`
Usage: `clear bgp rib out-excluding-owner owner <owner> [family <family>]`
Answer shape: `map`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `owner` | `uint` | yes |  | Original destination owner to exclude | The configured Peer owner whose original destination is left out of the replay, typed after its keyword as owner 12. It narrows the replay and grants no send permission. |
| `family` | `string` |  |  | Address family to replay, such as ipv4/unicast | An address family such as ipv4/unicast, typed after its keyword. Absent, every family the session negotiated is replayed. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Failures:**

| Error | Why | Fix |
|-------|-----|-----|
| The owner-excluded route replay has an invalid scope | Supply one nonzero original owner and an optional registered address family | `ze clear bgp rib out-excluding-owner owner <nonzero-owner> [family <afi/safi>]` |
| The owner-excluded route replay could not complete: context deadline exceeded | Replay must preserve each destination's original owner and live UP receipt | `ze show bgp rib \| status` |
| The owner-excluded route replay could not complete: a live destination has no original owner | Replay must preserve each destination's original owner and live UP receipt | `ze show bgp rib \| status` |
| The owner-excluded route replay could not complete: a live destination has no captured control metadata | Replay must preserve each destination's original owner and live UP receipt | `ze show bgp rib \| status` |
| The owner-excluded route replay could not complete: a live destination has no observed address | Replay must preserve each destination's original owner and live UP receipt | `ze show bgp rib \| status` |
| The owner-excluded route replay could not complete: a live destination has no matching original owner | Replay must preserve each destination's original owner and live UP receipt | `ze show bgp rib \| status` |
| The owner-excluded route replay could not complete: a live destination has no captured UP receipt | Replay must preserve each destination's original owner and live UP receipt | `ze show bgp rib \| status` |
| The owner-excluded route replay could not complete: a retained sent route has no immutable attribute snapshot | Replay must preserve each destination's original owner and live UP receipt | `ze show bgp rib \| status` |
| The owner-excluded route replay could not complete: an ordinary destination has no deciding refresh worker | Replay must preserve each destination's original owner and live UP receipt | `ze show bgp rib \| status` |
| The owner-excluded route replay could not complete: the captured ordinary destination has ended | Replay must preserve each destination's original owner and live UP receipt | `ze show bgp rib \| status` |
| The owner-excluded route replay could not complete: the captured ordinary destination has another owner | Replay must preserve each destination's original owner and live UP receipt | `ze show bgp rib \| status` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): selected dispatcher failed fatally | The dispatcher stopped deciding output for every destination, so no refresh can settle and the bracket was left open with no EoRR. | `ze request plugin restart <configured-name>` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): selected refresh dispatcher has stopped | The deciding dispatcher stopped before queueing the family refresh, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again. | `ze clear bgp rib out <peer> <afi/safi>` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): selected refresh family was not registered for this captured Session | The requested family was not negotiated in the destination's OPEN, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again. | `ze clear bgp rib out <peer> <afi/safi>` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): selected refresh marker writer is unavailable | The deciding dispatcher has no marker writer bound, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again. | `ze clear bgp rib out <peer> <afi/safi>` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): selected refresh owner differs from the captured Session | An active or queued refresh on the destination carries a different owner, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again. | `ze clear bgp rib out <peer> <afi/safi>` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): ordinary destination did not queue or settle before the deadline | The command deadline expired before every ordinary destination family was queued and settled, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again. | `ze clear bgp rib out <peer> <afi/safi>` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): captured ordinary destination session ended | The captured session ended, and the new session's initial advertisement sends this family again. | `ze show bgp \| limit peer <peer> \| extensive` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): captured auxiliary destination session ended | The captured session ended, and the new session's initial advertisement sends this family again. | `ze show bgp \| limit peer <peer> \| extensive` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): auxiliary BoRR, bound replay, or EoRR request failed | A BoRR, bound replay, or EoRR request failed or expired, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again. | `ze clear bgp rib out <peer> <afi/safi>` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): overtaken row did not settle before the command deadline | A captured sent row stayed overtaken when the 30 s budget ended, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again. | `ze clear bgp rib out <peer> <afi/safi>` |
| The owner-excluded route replay failed for \<count\> destinations (\<family\>) | Two or more live destinations failed with brackets left open without EoRR; repeat the owner-excluded replay as typed. | `ze clear bgp rib out-excluding-owner owner <owner> [family <afi/safi>]` |

### `clear container layer`

A clear needs the name of one container, after the name keyword:
clear container layer name \<container\>.

Mode: daemon
Usage: `clear container layer name <container>`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `name`

### `clear container layer name`

The container's writable layer is emptied. A running container is stopped
first and started again on the empty layer. The name of a container the
configuration no longer holds is accepted, and its stored layer is removed.

Mode: daemon | Wire: `ze-container:clear-layer`
Usage: `clear container layer name <value>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `value` | `string` | yes |  | Name of the container. | The name of a container, configured or not. The word after the name keyword is the value. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear cymru cache address`

Removes the origin of one address. The name of the AS it pointed
at stays cached, because it belongs to the AS. The answer reports found true when any owner
held it, removed, and the owners rows.

Mode: daemon | Wire: `ze-resolve:clear-cymru-cache-address`
Usage: `clear cymru cache address <ip-address>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `ip-address` | `union` | yes |  | IP address to clear. | An IPv4 or IPv6 address. Any spelling of the address finds the entry, so 2001:DB8::1 and 2001:db8:0::1 are the same key. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear cymru cache all`

Removes the address origins and the AS names. The answer gives
removed, the entries removed in total, and owners, one row per owner. The next lookup asks
DNS again.

Mode: daemon | Wire: `ze-resolve:clear-cymru-cache-all`
Usage: `clear cymru cache all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear debug`

It writes an empty profile into the default slot and applies it, so the
stored default and the running daemon both stop. A named profile is not touched.

Mode: daemon, offline | Wire: `ze-debug:clear-debug`
Usage: `clear debug`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear dns cache all`

The entries and the four counters go together. Use clear dns cache
stats to zero the counters and keep the entries, or clear dns cache record to evict one
name.

Mode: daemon | Wire: `ze-resolve:clear-dns-cache`
Usage: `clear dns cache all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear dns cache record`

Add type \<record-type\> after the name to evict one type, and
give no other tail. An unknown type is reported inside the answer rather than as an error.

Mode: daemon | Wire: `ze-resolve:clear-dns-cache-record`
Usage: `clear dns cache record <name> [type <A|AAAA|MX|NS|TXT|CNAME|PTR>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Record name to evict. | The cache key, compared as an exact string. Alone, it evicts every type cached under the name and the answer counts the entries removed. |
| `type` | `enum` |  | `A`, `AAAA`, `MX`, `NS`, `TXT`, `CNAME`, `PTR` | Optional DNS record type to evict for the named record. | Written after the type keyword, it evicts that one type and leaves the other types of the name in place. The answer reports found true or false. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear dns cache stats`

The cached entries stay, so the next lookup is still served
from the cache. Only the hit, miss, eviction and expiry counters go to zero.

Mode: daemon | Wire: `ze-resolve:clear-dns-cache-stats`
Usage: `clear dns cache stats`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear dns resolver cache all`

Empties the answer and the negative cache, so the next query for any
name goes upstream. The counters are kept.

Mode: daemon | Wire: `ze-dnsresolver:clear-dns-resolver-cache`
Usage: `clear dns resolver cache all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear firewall domain-group`

Drops the group's addresses from memory and from the persisted
cache, then re-applies the firewall tables. Config that still
names the group fails to verify until it is resolved again with
'update firewall domain-group \<name\>'.

Mode: daemon | Wire: `ze-firewall:clear-domain-group`
Usage: `clear firewall domain-group <name>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Domain group name | A group from the firewall configuration. The cache entries of that group's names are purged, and a name no group carries is an error. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear interface counters all`

One call resets every interface the backend manages, and the answer
reports the scope as all. Nothing else about the interfaces changes.

Mode: daemon | Wire: `ze-iface:clear-interface-counters`
Usage: `clear interface counters all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear interface name counters`

Only the named interface is reset. Ze translates the name to
its kernel device first, so a name bound to hardware by a selector clears the right port.

Mode: daemon | Wire: `ze-iface:clear-interface-counters`
Usage: `clear interface name <name> counters`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Interface name | The interface whose counters are reset. The answer names it as the scope cleared, where clear interface counters all reports all. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear irr as-set`

Removes the stored dataset and pointer of one AS-SET. The answer
names every consumer still referencing it; those consumers stop enforcing it, and
it is not fetched again until update irr or a commit that newly names it.

Mode: daemon | Wire: `ze-irr:clear-irr-as-set`
Usage: `clear irr as-set <as-set>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `as-set` | `string` | yes |  | AS-SET name. | The RPSL set name the update stored, for example AS-EXAMPLE. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear irr asn`

Removes the stored binding of the AS number and the dataset of the
AS-SET it names. The answer names every consumer still referencing it; those
consumers stop enforcing it, and it is not fetched again until update irr or a
commit that newly names it.

Mode: daemon | Wire: `ze-irr:clear-irr-asn`
Usage: `clear irr asn <asn>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `asn` | `union` | yes |  | AS number. | The AS number in plain decimal or in asdot notation, which Ze parses to one 32-bit value: 0 to 4294967295 in plain decimal, 0.0 to 65535.65535 in asdot. A spelling that parses to no AS number is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear irr cache all`

The answer gives removed, the entries removed in total, and
owners, one row per owner with the entries it removed. The next lookup of each AS-SET
queries the whois server again. An owner that does not answer makes the command an error
naming it.

Mode: daemon | Wire: `ze-resolve:clear-irr-cache-all`
Usage: `clear irr cache all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear irr cache as-set`

Removes the members and the prefix list of one AS-SET and keeps
the other entries, at every owner. The answer reports found true when any owner held one,
removed, and the owners rows.

Mode: daemon | Wire: `ze-resolve:clear-irr-cache-as-set`
Usage: `clear irr cache as-set <name>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | AS-SET name to clear. | The AS-SET name, compared as an exact string: give it as it was looked up, for example AS-EXAMPLE. A name with a control character is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear isis adjacency all`

Adjacencies re-learn from the next Hello; the circuit is not closed and the
configuration is unchanged.

Mode: daemon | Wire: `ze-isis:clear-adjacency`
Usage: `clear isis adjacency all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear isis counters`

Monotonic Prometheus series are not reset; the SPF-run history is cleared.

Mode: daemon | Wire: `ze-isis:clear-counters`
Usage: `clear isis counters`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear l2tp session address`

Clears the one live session that IPCP assigned the given IPv4 address:
clear l2tp session address \<ipv4\> \[actor \<label\>\] \[reason \<text\>\] \[cause \<code\>\].
When several sessions hold the address, nothing is cleared and the refusal lists
one clear l2tp session id command for each.

Mode: daemon | Wire: `ze-l2tp:session-teardown-address`
Usage: `clear l2tp session address`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear l2tp session all`

Sends CDN for all sessions across all tunnels. The
tunnels stay up. Use with care.

Mode: daemon | Wire: `ze-l2tp:session-teardown-all`
Usage: `clear l2tp session all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear l2tp session id`

Captures one original session, sends its CDN and confirms its local
physical cleanup before reporting success. Pass the local session ID:
clear l2tp session id \<id\> \[expected-id \<birth\>\] \[tunnel-id \<tid\>\]
\[listener \<name-or-endpoint\>\] \[actor \<label\>\] \[reason \<text\>\] \[cause \<code\>\].
The optional expected-id is the canonical immutable reference from the displayed
session; a stale reference refuses before audit or mutation. A listener name
resolves to its original bound endpoint. Unknown names and ambiguous selections
are refused. Quote reasons that contain another keyword.

Mode: daemon | Wire: `ze-l2tp:session-teardown`
Usage: `clear l2tp session id`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear l2tp session user`

Clears the one live session whose user name equals the given name exactly:
clear l2tp session user \<name\> \[actor \<label\>\] \[reason \<text\>\] \[cause \<code\>\].
When several sessions carry the name, nothing is cleared and the refusal lists
one clear l2tp session id command for each, as a RADIUS Disconnect-Request
matching several sessions is refused.

Mode: daemon | Wire: `ze-l2tp:session-teardown-user`
Usage: `clear l2tp session user`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear l2tp tunnel all`

Sends StopCCN for all tunnels. Every subscriber
session is disconnected. Use with care during maintenance.

Mode: daemon | Wire: `ze-l2tp:tunnel-teardown-all`
Usage: `clear l2tp tunnel all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear l2tp tunnel id`

Sends a StopCCN to the peer. Every session on this
tunnel is disconnected. Pass the local tunnel ID: clear l2tp tunnel id
\<id\>.

Mode: daemon | Wire: `ze-l2tp:tunnel-teardown`
Usage: `clear l2tp tunnel id`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear ospf counters`

Monotonic Prometheus series are not reset; the SPF-run log is cleared.

Mode: daemon | Wire: `ze-ospf:clear-counters`
Usage: `clear ospf counters`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear ospf neighbor all`

Adjacencies re-learn from the next Hello.

Mode: daemon | Wire: `ze-ospf:clear-neighbor`
Usage: `clear ospf neighbor all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear ospf process all`

Every adjacency, in every configured instance, is torn down and SPF
re-runs over every area. Adjacencies re-form from the next Hello; the configuration is
unchanged.

Mode: daemon | Wire: `ze-ospf:clear-process`
Usage: `clear ospf process all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear peeringdb cache all`

The answer gives removed, the entries removed in total, and
owners, one row per owner with the entries it removed. The next lookup of each AS number
queries PeeringDB again. An owner that does not answer makes the command an error naming
it.

Mode: daemon | Wire: `ze-resolve:clear-peeringdb-cache-all`
Usage: `clear peeringdb cache all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear peeringdb cache asn`

Removes the prefix counts and the AS-SET names of one AS
number at every owner and keeps the other entries. The answer reports found true when any
owner held one, removed, and the owners rows.

Mode: daemon | Wire: `ze-resolve:clear-peeringdb-cache-asn`
Usage: `clear peeringdb cache asn <as-number>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `as-number` | `union` | yes |  | AS number to clear. | The AS number in plain decimal or in asdot notation, which Ze parses to one 32-bit value. A spelling that parses to no AS number is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear vpn ipsec sa all`

Every IKE SA and its Child SAs are terminated, and the answer
counts them. Each tunnel whose config is still active WILL renegotiate.

Mode: daemon | Wire: `ze-ike:clear-vpn-ipsec-sa`
Usage: `clear vpn ipsec sa all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear vpn ipsec sa peer`

Only the named peer's SAs are terminated. A name that matches
no configured peer is refused.

Mode: daemon | Wire: `ze-ike:clear-vpn-ipsec-sa-peer`
Usage: `clear vpn ipsec sa peer <name>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Peer name. | The peer name as configured under the IPsec connection. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear vrrp statistics all`

Protocol state is untouched: clearing counters never triggers a failover.

Mode: daemon | Wire: `ze-vrrp:clear-statistics`
Usage: `clear vrrp statistics all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

## create

| Command | Mode | Description |
|---------|------|-------------|
| `create agent skill` | daemon, offline | Install the ze skill for the operator's agent harnesses. |
| `create bgp peer` | daemon | Add a peer to the running daemon. |
| `create container image` | daemon | Fetch an image: reference \<image\>. |
| `create container image reference` | daemon | Fetch the named image into the store. |
| `create interface address` | daemon | Add an IP address to an interface. |
| `create interface bridge name` | daemon | Create a Linux bridge for L2 forwarding. |
| `create interface bridge name address` | daemon | Add an IP address to the bridge. |
| `create interface bridge name unit` | daemon | Add a VLAN sub-interface to the bridge. |
| `create interface dummy name` | daemon | Create a dummy (loopback-style) interface. |
| `create interface dummy name address` | daemon | Add an IP address to the dummy. |
| `create interface dummy name unit` | daemon | Add a VLAN sub-interface to the dummy. |
| `create interface unit` | daemon | Add a VLAN sub-interface (802.1Q tagged). |
| `create interface veth name` | daemon | Create a veth pair (two linked virtual Ethernet interfaces). |

### `create agent skill`

At a shell, installs the ze stub skill for every harness found or
for the one named, and with no harness found the shared stub Codex, OpenCode and Pi read.
For Claude Code and Codex it also adds one session-start hook to the harness's settings file,
leaving every other byte of that file as it was. Through the daemon, writes nothing and answers the stub a remote agent places.

Mode: daemon, offline | Wire: `ze-skills:create-agent-skill`
Usage: `create agent <claude|codex|opencode|pi> skill`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `agent` | `enum` |  | `claude`, `codex`, `opencode`, `pi` | Agent harness. | The one harness to act on. Without it create acts on every harness whose configuration directory exists, and show reports every harness Ze knows. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `create bgp peer`

The peer address and 'asn' are required. Every other keyword is
optional. Ze builds the peer, starts it, and dials the address unless 'connect
false' says otherwise. Ze writes nothing to the configuration file, and a
commit or a reload whose configuration does not declare the peer keeps it
running. 'delete bgp peer' is how it leaves, and it does not change the file on
disk either; 'update bgp config' writes the running peers to the file. An
address that already names a peer is refused, and so is a keyword Ze cannot
honor.

Mode: daemon | Wire: `ze-bgp:peer-create`
Usage: `create bgp peer <selector> <asn> [local-as <local-as>] [local-address <local-address>] [router-id <router-id>] [receive-hold-time <receive-hold-time>] [send-hold-time <send-hold-time>] [connect-retry <connect-retry>] [connect <true|false>] [accept <true|false>] [family <family>] [graceful-restart <graceful-restart>] [group-updates <true|false>] [endpoint <endpoint>]`
Column orders: `peer`, `remote-as`, `message`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `union` | yes |  | Address of the peer to create | The token typed after 'peer' is an IPv4 or IPv6 address and nothing else. A name, a glob or an AS pattern is refused, because a peer that does not exist yet matches none of them. An address that already names a peer is refused. |
| `asn` | `union` | yes |  | Remote AS of the peer, in any notation RFC 5396 names | The value is 1 to 4294967295, in asplain or asdot notation. Ze stores the decimal form whichever notation you typed. AS 0 is refused, because RFC 7607 reserves it. |
| `local-as` | `union` |  |  | Local AS for this session, overriding the router's, in any notation RFC 5396 names | The value is 1 to 4294967295, in asplain or asdot notation. Absent, the session uses the router's own AS. AS 0 is refused. |
| `local-address` | `union` |  |  | Local address to bind the session to | The value is an IPv4 or IPv6 address of this router. Ze binds the TCP session to it. Absent, the kernel picks the source address. |
| `router-id` | `string` |  |  | BGP Identifier for this session, overriding the router's | The value is a dotted quad and it MUST NOT be 0.0.0.0. Ze sends it as the BGP Identifier in the OPEN for this session. Absent, the session uses the router's own. |
| `receive-hold-time` | `uint` |  |  | Hold time in seconds (RFC 4271) | The value is 0 to 65535 seconds and Ze puts it in the Hold Time field of its OPEN. The two peers then hold the lower of the two proposals. Absent, the value is 90. |
| `send-hold-time` | `uint` |  |  | Send hold time in seconds, 0 for automatic (RFC 9687) | The value is 0 to 65535 seconds. A non-zero value MUST be at least 480 and more than the receive hold time, or the peer is refused. 0 derives it as the larger of 480 and twice the receive hold time. |
| `connect-retry` | `uint` |  |  | ConnectRetry interval in seconds | The value is 0 to 65535 seconds and Ze reads it for a dynamic peer alone. A disconnected dynamic peer is removed after this delay when no connection comes back. A static peer reconnects on its own backoff, which this value does not change. Absent, the value is 120. |
| `connect` | `enum` |  | `true`, `false` | Dial the peer, default true | The value is true or false and nothing else. With false, the session comes up only when the peer opens the TCP connection and 'accept' lets it in. |
| `accept` | `enum` |  | `true`, `false` | Accept a connection from the peer, default true | The value is true or false and nothing else. With false, the session comes up only when 'connect' lets Ze dial the peer. |
| `family` | `string` |  |  | Address families to negotiate, comma separated | Each name is an AFI/SAFI pair such as ipv4/unicast, and a name Ze does not know is refused. Ze negotiates each family in the OPEN. Absent, the session uses the configured default families. |
| `graceful-restart` | `uint` |  |  | Graceful restart time in seconds (RFC 4724) | The value is 0 to 4095 seconds. It is the Restart Time Ze advertises in the graceful restart capability of its OPEN. Absent, the session advertises none. |
| `group-updates` | `enum` |  | `true`, `false` | Group this peer's UPDATEs with other peers, default true | The value is true or false and nothing else. Packing reduces the number of UPDATE messages from one per route to one per set of path attributes. Use false for a peer that requires one prefix per UPDATE. |
| `endpoint` | `string` |  |  | Bus endpoint names granted send access, comma separated | One or more bus endpoint names, comma separated, granted send access to the created peer beside their written send rules. Every named endpoint MUST exist in the running configuration, or the command is refused and no peer is created. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `create container image`

A fetch needs an image reference, after the reference keyword:
create container image reference \<image\>.

Mode: daemon
Usage: `create container image reference <image>`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `reference`

### `create container image reference`

The image is fetched from its registry, each byte checked against its digest
and size, and stored in one folder named by its digest. A name with no
registry host is fetched from the default registry, and a name with no tag
means the tag latest. The command answers once, at the end; the image
listing shows the fetch meanwhile. Every container that waited for the image
then starts.

Mode: daemon | Wire: `ze-container:create-image`
Usage: `create container image reference <value>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `value` | `string` | yes |  | Image reference. | The image reference: a name, optionally with a registry host first and a tag or a digest last. The word after the reference keyword is the value. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `create interface address`

The interface must already exist.

Mode: daemon | Wire: `ze-iface:interface-addr-add`
Usage: `create interface address <name> <prefix>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Interface name | The interface that receives the address. This form creates no interface, so the name must be present in the kernel before the command runs. |
| `prefix` | `union` | yes |  | Address in CIDR form | An IPv4 or IPv6 address with its prefix length, for example 10.0.0.1/24. Ze passes the string to the kernel backend. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `create interface bridge name`

The command is idempotent. When a unit or address command under
it fails, and this command created the bridge, the bridge is deleted again.

Mode: daemon | Wire: `ze-iface:interface-create-bridge`
Usage: `create interface bridge name <name>`

**Requires backend:** `kernel`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Interface name | The name of the bridge to create. A name that holds an interface of another type is refused, and the error names both types. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `address`, `unit`

### `create interface bridge name address`

The address is written in CIDR form, for example
10.0.0.1/32. The bridge is created first when it is absent, and deleted again when this step
fails.

Mode: daemon | Wire: `ze-iface:interface-addr-add`
Usage: `create interface bridge name <name> address <prefix>`

**Requires backend:** `kernel`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Interface name | The bridge that receives the address. The dispatcher creates it first when it is absent. |
| `prefix` | `union` | yes |  | Address in CIDR form | An IPv4 or IPv6 address with its prefix length, for example 10.0.0.1/32. Ze passes the string to the kernel backend. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `create interface bridge name unit`

The VLAN id is 1 to 4094, and the new interface is named
\<name\>.\<vid\>. The bridge is created first when it is absent, and deleted again when this
step fails.

Mode: daemon | Wire: `ze-iface:interface-unit-add`
Usage: `create interface bridge name <name> unit <vid>`

**Requires backend:** `kernel`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Parent interface name | The bridge the unit hangs off. The dispatcher creates it first when it is absent. |
| `vid` | `uint` | yes |  | VLAN ID | The 802.1Q tag of the unit. The new device is named \<name\>.\<vid\>, and a tag outside 1 to 4094 is refused before the backend is called. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `create interface dummy name`

The command is idempotent. When a unit or address command under
it fails, and this command created the interface, the interface is deleted again.

Mode: daemon | Wire: `ze-iface:interface-create-dummy`
Usage: `create interface dummy name <name>`

**Requires backend:** `kernel`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Interface name | The name of the dummy to create. A name that holds an interface of another type is refused, and the error names both types. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `address`, `unit`

### `create interface dummy name address`

The address is written in CIDR form, for example
10.0.0.1/32. The dummy is created first when it is absent, and deleted again when this step
fails.

Mode: daemon | Wire: `ze-iface:interface-addr-add`
Usage: `create interface dummy name <name> address <prefix>`

**Requires backend:** `kernel`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Interface name | The dummy that receives the address. The dispatcher creates it first when it is absent. |
| `prefix` | `union` | yes |  | Address in CIDR form | An IPv4 or IPv6 address with its prefix length, for example 10.0.0.1/32. Ze passes the string to the kernel backend. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `create interface dummy name unit`

The VLAN id is 1 to 4094, and the new interface is named
\<name\>.\<vid\>. The dummy is created first when it is absent, and deleted again when this step
fails.

Mode: daemon | Wire: `ze-iface:interface-unit-add`
Usage: `create interface dummy name <name> unit <vid>`

**Requires backend:** `kernel`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Parent interface name | The dummy the unit hangs off. The dispatcher creates it first when it is absent. |
| `vid` | `uint` | yes |  | VLAN ID | The 802.1Q tag of the unit. The new device is named \<name\>.\<vid\>, and a tag outside 1 to 4094 is refused before the backend is called. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `create interface unit`

The parent interface must already exist.

Mode: daemon | Wire: `ze-iface:interface-unit-add`
Usage: `create interface unit <name> <vid>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Parent interface name | The parent interface. This form creates no interface, so the name must be present in the kernel before the command runs. |
| `vid` | `uint` | yes |  | VLAN ID | The 802.1Q tag of the unit. The new device is named \<name\>.\<vid\>, and a tag outside 1 to 4094 is refused before the backend is called. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `create interface veth name`

The peer name is the second value and is required. A second
create of the same name changes nothing and reports that the pair is present.

Mode: daemon | Wire: `ze-iface:interface-create-veth`
Usage: `create interface veth name <name> <peer>`

**Requires backend:** `kernel`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Interface name | The name of the first end of the pair. A pair already present under that name is reported, and nothing changes. |
| `peer` | `string` | yes |  | Peer interface name | The name of the second end. Both ends appear in the kernel after the one command. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

## debug

| Command | Mode | Description |
|---------|------|-------------|
| `debug ip ospf inject opaque` | daemon | Inject a crafted IPv4 opaque LSA into the local LSDB (RFC 5250). |
| `debug ipv6 ospf inject lsa` | daemon | Inject a crafted OSPFv3 LSA into the local LSDB (RFC 5340). |
| `debug ospf inject disable` | daemon | Disable OSPF debug LSA injection. |
| `debug ospf inject enable` | daemon | Enable OSPF debug LSA injection (shared across both address families). |

### `debug ip ospf inject opaque`

The default Opaque Type is Private-Use so a test LSA never collides with a
standards-track consumer. Requires \`debug ospf inject enable\`.

Mode: daemon | Wire: `ze-ospf:debug-inject`
Usage: `debug ip ospf inject opaque scope <link|area|as> id <opaque-id> [type <type>] [hex <body> ...] [tlv <type> <value-hex> ...] [withdraw]`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `hex`, `id`, `scope`, `tlv`, `type`, `withdraw`

### `debug ipv6 ospf inject lsa`

The flooding scope is derived from the LS Type S2/S1 bits (a reserved scope is
rejected). Requires \`debug ospf inject enable\`.

Mode: daemon | Wire: `ze-ospf:debug-ospfv3-inject`
Usage: `debug ipv6 ospf inject lsa type <ls-type> id <link-state-id> [scope <link|area|as>] [hex <body> ...] [withdraw] [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `address-family`, `hex`, `id`, `scope`, `type`, `withdraw`

### `debug ospf inject disable`

One flag covers both address families, so this stops IPv4 and IPv6
injection together. An inject after it fails with 'debug injection not enabled
(run \`debug ospf inject enable\`)'. The flag is never written to the config, so
a reboot returns the router to injection off.

Mode: daemon | Wire: `ze-ospf:debug-inject-disable`
Usage: `debug ospf inject disable`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `debug ospf inject enable`

Off by default.

Mode: daemon | Wire: `ze-ospf:debug-inject-enable`
Usage: `debug ospf inject enable`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

## delete

| Command | Mode | Description |
|---------|------|-------------|
| `delete agent skill` | daemon, offline | Remove the ze skill from the operator's agent harnesses. |
| `delete bgp peer` | daemon | Remove a peer from the running config. |
| `delete config artifact` | daemon | Remove one private artifact workspace. |
| `delete container image` | daemon | Delete images: digest \<digest\>, or all. |
| `delete container image all` | daemon | Delete every stored image no configured container holds. |
| `delete container image digest` | daemon | Delete the stored image a digest names. |
| `delete container volume` | daemon | Delete a stored volume: name \<volume\> instance \<container\>. |
| `delete container volume name` | daemon | Delete a stored volume the configuration no longer declares. |
| `delete data key` | daemon | Remove one runtime-state key from the daemon's store. |
| `delete debug module` | daemon, offline | Disable debug for a subsystem, or remove one of its flags or scopes. |
| `delete debug profile name` | daemon, offline | Delete a named debug profile. |
| `delete interface name` | daemon | Delete an interface from the kernel. |
| `delete interface name address` | daemon | Remove an IP address from an interface. |
| `delete interface name unit` | daemon | Remove a VLAN sub-interface. |

### `delete agent skill`

At a shell, removes the ze stub skill Ze installed, for the harness
named or, with no agent or agent all, for every harness found, takes its session-start hook out of the
harness's settings file, and leaves every file and hook Ze did not write. Through the daemon, writes nothing and answers the file a remote agent removes.

Mode: daemon, offline | Wire: `ze-skills:delete-agent-skill`
Usage: `delete agent <claude|codex|opencode|pi|all> skill`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `agent` | `enum` |  | `claude`, `codex`, `opencode`, `pi`, `all` | Agent harness, or all. | The one harness to remove Ze's setup from. Without it, or with all, delete acts on every harness whose configuration directory exists. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `delete bgp peer`

Tears down the TCP session and deletes the peer from the running
configuration. Does not modify the config file on disk.

Mode: daemon | Wire: `ze-bgp:peer-delete`
Usage: `delete bgp peer <selector>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | One peer: its address or peer name | The value is an IP address, a peer name, an AS pattern such as as65001, a glob. It names one peer: \*, an exclusion such as !edge1, and a selector that matches more than one peer are refused, and a pattern or glob that matches exactly one peer is accepted. Ze tears down and deletes that peer. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `delete config artifact`

Remove one private artifact workspace. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: daemon | Wire: `ze-config:artifact-delete`
Usage: `delete config artifact <artifact>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `delete container image`

A delete needs a digest, after the digest keyword, or the all keyword:
delete container image digest \<digest\>, delete container image all.

Mode: daemon
Usage: `delete container image digest <digest>`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `all`, `digest`

### `delete container image all`

Every stored image no configured container holds is removed, with the
blobs a stopped fetch left. An image a container holds is kept and listed
under kept, with the container that holds it.

Mode: daemon | Wire: `ze-container:delete-image-all`
Usage: `delete container image all`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `delete container image digest`

The one stored image the digest names is removed. An image a configured
container holds as its current or its previous generation is kept, and the
refusal names the container and the generation.

Mode: daemon | Wire: `ze-container:delete-image`
Usage: `delete container image digest <value>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `value` | `string` | yes |  | Digest of the image. | A digest, or a prefix of at least 12 hexadecimal digits that names one image. The word after the digest keyword is the value. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `delete container volume`

A volume delete needs the volume, after the name keyword, and its
container, after the instance keyword:
delete container volume name \<volume\> instance \<container\>.

Mode: daemon
Usage: `delete container volume name <volume> instance <container>`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `name`

### `delete container volume name`

The volume's folder and everything the container wrote in it are removed.
A volume the configuration still declares is refused, and the refusal names
the statement to remove.

Mode: daemon | Wire: `ze-container:delete-volume`
Usage: `delete container volume name <value> <instance>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `value` | `string` | yes |  | Name of the volume. | The name of the volume, as the container's volume entry spelled it. The word after the name keyword is the value. |
| `instance` | `string` | yes |  | Name of the container. | The container the volume belongs to: two containers may each hold a volume of the same name. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `delete data key`

Removes one runtime-state key (a key under meta/ outside meta/config/) through
the store the daemon owns, so it works while ze runs. A configuration key (under
file/ or meta/config/, or outside both) is refused before the store is touched,
because a raw removal bypasses its versions, pointers and history. A key a
plugin is granted is refused while that plugin runs, because the plugin manages
the key while it runs; the refusal names the plugin and its restart. Until the
daemon has started its plugins, such a key is refused, because the daemon
cannot tell yet whether the plugin runs. A key the store does not hold is an
error.

Mode: daemon | Wire: `ze-config:data-key-delete`
Usage: `delete data key <key>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `key` | `string` | yes |  | Store key, as show data list prints it | The key to remove, as show data list prints it. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `delete debug module`

The module name alone removes the whole module. Naming a flag or a scope
removes that one and leaves the module enabled. Deleting a module the profile does not
hold succeeds and changes nothing, so a repeated command is safe.

Mode: daemon, offline | Wire: `ze-debug:delete-module`
Usage: `delete debug module <module-name> [flag <flag>] [scope <kind> <value>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `module-name` | `string` | yes |  | Subsystem name. | The subsystem name, as show debug lists it. |
| `flag` | `string` |  |  | Debug flag to remove. | The flag to remove. The module stays enabled. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `scope`

### `delete debug profile name`

It removes the stored slot and nothing else. The running daemon keeps
whatever it is writing, so deleting the profile that is live does not turn its output off.

Mode: daemon, offline | Wire: `ze-debug:delete-profile-name`
Usage: `delete debug profile name <profile-name>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `profile-name` | `string` | yes |  | Profile name. | A stored profile, as show debug profile lists it. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `delete interface name`

The dispatcher calls this same command to undo a compound create.
An interface it created is deleted when the unit or address step after it fails.

Mode: daemon | Wire: `ze-iface:interface-delete`
Usage: `delete interface name <name>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Interface name | The interface to delete. The unit and address forms below keep this interface and remove one unit or one address of it. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `address`, `unit`

### `delete interface name address`

Give the address in the same CIDR form it was added with. The
interface stays, and only that address goes.

Mode: daemon | Wire: `ze-iface:interface-addr-del`
Usage: `delete interface name <name> address <prefix>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Interface name | The interface that holds the address. Its other addresses stay. |
| `prefix` | `union` | yes |  | Address in CIDR form | An IPv4 or IPv6 address with its prefix length. Ze passes the string to the kernel backend, so it must match the string the add used. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `delete interface name unit`

The VLAN id is 1 to 4094. The interface deleted is
\<name\>.\<vid\>, so the parent interface stays.

Mode: daemon | Wire: `ze-iface:interface-unit-del`
Usage: `delete interface name <name> unit <vid>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Parent interface name | The parent interface. Ze joins it with the VLAN id into \<name\>.\<vid\> and deletes that device. |
| `vid` | `uint` | yes |  | VLAN ID | The 802.1Q tag of the unit to remove. A tag outside 1 to 4094 is refused before the backend is called. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

## doctor

| Command | Mode | Description |
|---------|------|-------------|
| `doctor` | offline | Check that this system is ready to run Ze. |

### `doctor`

The checks cover kernel features, file descriptor limits, listening sockets and the dependencies Ze needs. Run it before the first start, and again after a change to the platform.

Mode: offline

**Pipes:** not available

This command runs offline.

## help

| Command | Mode | Description |
|---------|------|-------------|
| `help` | read-only | Show available commands at this level. |
| `help ai` | offline | Print the agent reference this binary builds from its own registries. |
| `help command` | offline | List every command this binary carries with its summary. |

### `help`

Lists every registered command verb with a brief description.

Mode: read-only | Wire: `ze-meta:bgp-help`
Usage: `help`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `help ai`

The sections are cli, api, mcp, dispatch and all, and the answer renders as JSON for a program to read.

Mode: offline

**Pipes:** not available

This command runs offline.

### `help command`

A filter word keeps the commands whose path holds it, and the answer renders as JSON for a program to read.

Mode: offline

**Pipes:** not available

This command runs offline.

**Examples:**
- `help command` -- List every command this binary carries with its summary.
- `help command --json` -- Print the full command catalog as JSON.

## monitor

| Command | Mode | Description |
|---------|------|-------------|
| `monitor bgp` | read-only | Live BGP peer dashboard that refreshes automatically. |
| `monitor event` | read-only | Stream live events as they happen. |
| `monitor interface rate` | read-only | Stream per-second traffic rates for your interfaces. |
| `monitor ping` | read-only, offline | Continuous ping with live loss and RTT statistics. |
| `monitor system netlink` | read-only | Watch kernel networking changes in real time. |
| `monitor traceroute` | read-only, offline | Live mtr-style traceroute that updates continuously. |
| `monitor traffic stat` | read-only | Start streaming traffic monitor (per-second snapshots). |
| `monitor vpn ipsec` | read-only | Watch IPsec SA events as they happen. |

### `monitor bgp`

Shows all peers with state, uptime, and prefix counts. State changes
highlight as they happen. Ctrl-C to stop.

Mode: read-only | Wire: `ze-bgp:monitor`
Usage: `monitor bgp`
**Task support:** required

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `monitor event`

Shows a real-time feed of internal events. Filter with include \<pattern\> or
exclude \<pattern\> to focus on what matters. Patterns match event type names.

Mode: read-only | Wire: `ze-meta:event-monitor`
Usage: `monitor event`
**Task support:** required

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `monitor interface rate`

Shows rx/tx bytes and packets per second, updating
every second. Optionally pass an interface name to watch just one link.

Mode: read-only | Wire: `ze-iface:monitor-interface-rate`
Usage: `monitor interface rate`
**Task support:** required

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `monitor ping`

Pings \<target\> until you stop it. Adjust interval and timeout as needed. Shows
running min/avg/max RTT and packet loss.

Mode: read-only, offline | Wire: `ze-ping:monitor-ping`
Usage: `monitor ping <destination> [interval <interval>] [timeout <timeout>] [count <count>] [size <size>]`
Answer shape: `tab`
Address fields: `target`
**Task support:** required

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `destination` | `string` | yes |  | Host or IP address to ping. | The value is the first bare word of the command, or follows the destination keyword. A host name is resolved in either address family, and the family of the answer selects ICMPv4 or ICMPv6. |
| `interval` | `string` |  |  | Time between two echo requests. | The value is the time between two echo requests, in Go duration syntax, 100ms to 30s. Absent, the value is 1s. |
| `timeout` | `string` |  |  | Time to wait for each reply. | The value is the time Ze waits for each reply, in Go duration syntax, 1s to 30s. Absent, the value is 5s. |
| `count` | `uint` |  |  | Number of echo requests before the stream stops. | Ze sends this many echo requests and stops. Absent, the stream runs until you stop it, and the one-shot answer of the API surfaces sends 5. |
| `size` | `uint` |  |  | ICMP echo payload size in bytes. | Ze fills the payload to exactly this many bytes, with its marker copied into the front. Absent, Ze sends the small default payload. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `monitor system netlink`

Streams netlink events: route adds and deletes, link
state changes, address assignments. Filter with route, link, address, or
all.

Mode: read-only | Wire: `ze-iface:monitor-system-netlink`
Usage: `monitor system netlink`
**Task support:** required

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `monitor traceroute`

Shows each hop with running RTT statistics. Keeps probing so you can watch
path changes and latency shifts over time.

Mode: read-only, offline | Wire: `ze-traceroute:monitor-traceroute`
Usage: `monitor traceroute <destination> [max-hops <max-hops>] [timeout <timeout>] [probes <probes>] [do-not-fragment <honor-cache|bypass-cache>]`
Answer shape: `tab`
Address fields: `addr`
**Task support:** required

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `destination` | `string` | yes |  | Host or IP address to trace. | The value is the first bare word of the command, or follows the destination keyword. A host name is resolved in either address family, and the family of the answer selects ICMPv4 or ICMPv6. |
| `max-hops` | `uint` |  |  | Maximum number of hops. | The value is the largest time-to-live the stream probes. Absent, the stream probes 30 hops, and the one-shot round of the API surfaces probes 16. |
| `timeout` | `string` |  |  | Timeout duration, accepted and not read. | The value is accepted in Go duration syntax, 1s to 30s, and then not read: each probe round waits one second for every answer. |
| `probes` | `uint` |  |  | Number of probes per hop, accepted and not read. | The value is accepted in the range 1 to 10 and then not read: a probe round sends one probe at each time-to-live. |
| `do-not-fragment` | `enum` |  | `honor-cache`, `bypass-cache` | Don't Fragment mode, accepted and not read. | The keyword takes one of two values, honor-cache or bypass-cache, as on show traceroute, and then neither is read: a probe round sends every probe with the Don't Fragment bit off. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `monitor traffic stat`

Without arguments, shows all interfaces. With
'name \<interface\>', filters to one interface.

Mode: read-only | Wire: `ze-trafficstat:monitor-traffic-stat`
Usage: `monitor traffic stat [name <name>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` |  |  | Interface name filter | The name of one interface, matched exactly against the interface names in each snapshot. Every other interface is left out of the stream. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `monitor vpn ipsec`

Streams sa-up, sa-down, child-up, child-down, and
child-rekey events. Use it to debug a tunnel flap or a rekey problem.

Mode: read-only | Wire: `ze-ike:monitor-vpn-ipsec`
Usage: `monitor vpn ipsec`
**Task support:** required

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

## plugin

| Command | Mode | Description |
|---------|------|-------------|
| `plugin ack` | read-only | Choose sync or async event delivery. |
| `plugin command complete` | read-only | List the completion candidates for a partial plugin command. |
| `plugin command help` | read-only | Show one plugin command's summary, explanation, arguments, and source plugin. |
| `plugin command list` | read-only | List every command a plugin registered, with its summary. |
| `plugin encoding` | read-only | Choose json or text encoding for plugin events. |
| `plugin format` | read-only | Choose how BGP message bytes appear in events. |
| `plugin help` | read-only | List the subcommands the plugin verb accepts. |
| `plugin session bye` | read-only | Tell the daemon this session is disconnecting. |
| `plugin session ping` | read-only | Answer a health check with the daemon process id. |
| `plugin session ready` | read-only | Signal that this plugin process finished its initialization. |

### `plugin ack`

sync: Ze waits for your plugin to acknowledge each event before sending the
next one. Safer but slower. async: events fire without waiting, giving higher
throughput at the cost of backpressure control.

Mode: read-only | Wire: `ze-meta:bgp-plugin-ack`
Usage: `plugin ack`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `plugin command complete`

The candidates come from the plugin registry only, and a command
marked hidden is left out. A built-in command is never offered here.

Mode: read-only | Wire: `ze-plugin:command-complete`
Usage: `plugin command complete <partial>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `partial` | `string` | yes |  | Partial command text | The text typed so far. The candidates match it on a case-insensitive prefix over the plugin command names. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `plugin command help`

The name is looked up in the plugin registry only, so a built-in
command is reported as unknown. The answer carries the summary, the long explanation, the
argument form and the plugin that registered it.

Mode: read-only | Wire: `ze-plugin:command-help`
Usage: `plugin command help <name>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Plugin command name | The full command name, as plugin command list prints it. A name no plugin registered fails with unknown plugin command. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `plugin command list`

Each row carries the command name and its summary, and nothing
else. Use plugin command help for the explanation, the argument form and the source plugin.

Mode: read-only | Wire: `ze-plugin:command-list`
Usage: `plugin command list`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `plugin encoding`

Controls how events are serialized in this session. JSON is structured and
parseable; text is more compact.

Mode: read-only | Wire: `ze-meta:bgp-plugin-encoding`
Usage: `plugin encoding`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `plugin format`

hex carries wire bytes in hex. base64 emits positional base64
UPDATE lines beside JSON control events carrying wire bytes. parsed decodes attributes
into structured fields. full includes both wire bytes and parsed content.

Mode: read-only | Wire: `ze-meta:bgp-plugin-format`
Usage: `plugin format`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `plugin help`

The answer is the two words session and command. It is a constant of
the daemon, so it does not grow when a plugin registers a command.

Mode: read-only | Wire: `ze-plugin:help`
Usage: `plugin help`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `plugin session bye`

The daemon answers goodbye. It holds no per-client state today, so
the command frees nothing and is a courtesy.

Mode: read-only | Wire: `ze-plugin:session-bye`
Usage: `plugin session bye`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `plugin session ping`

The answer carries the process id of the daemon process, not of the
plugin that asked. The command takes no argument and never fails.

Mode: read-only | Wire: `ze-plugin:session-ping`
Usage: `plugin session ping`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `plugin session ready`

The reactor counts one signal for each configured plugin process,
and it stops waiting when the count reaches that total. A daemon that runs without a
reactor accepts the command and acts on nothing.

Mode: read-only | Wire: `ze-plugin:session-ready`
Usage: `plugin session ready`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

## request

| Command | Mode | Description |
|---------|------|-------------|
| `request as112 healthcheck` | daemon | Send one authoritative query and check the AS112 answer. |
| `request bgp adj-rib-in accept-routes` | daemon | Install one pending route under the validation state given. |
| `request bgp adj-rib-in batch-validate` | daemon | Apply up to 256 validation decisions in one call. |
| `request bgp adj-rib-in disable-validation` | daemon | Remove RPKI gating without changing independent route authorization. |
| `request bgp adj-rib-in enable-validation` | daemon | Turn the validation gate on, so each new route waits in the pending state. |
| `request bgp adj-rib-in reject-routes` | daemon | Discard one pending route and do not install it. |
| `request bgp adj-rib-in replay` | daemon | Replay the stored routes of every other peer to one target peer. |
| `request bgp adj-rib-in revalidate` | daemon | Answer the installed routes of one prefix, so a validator can validate them again. |
| `request bgp reset all` | daemon | Hard reset all BGP sessions. |
| `request bgp reset external` | daemon | Hard reset external peers for one family. |
| `request bgp reset peer-group hard` | daemon | Hard reset group members for one family. |
| `request bgp reset peer-group soft both` | daemon | Refresh routes in both directions for group members. |
| `request bgp reset peer-group soft in` | daemon | Ask group members to re-advertise to Ze. |
| `request bgp reset peer-group soft out` | daemon | Re-advertise Ze routes to group members. |
| `request bgp rib attach-community` | daemon | Attach a community to stale routes for a peer family |
| `request bgp rib delete-with-community` | daemon | Delete stale routes that have a specific community |
| `request bgp rib fastpath` | daemon | Switch or report the zero-copy forward-handle fast path. |
| `request bgp rib inject` | daemon | Inject a synthetic route into the Adj-RIB-In. |
| `request bgp rib mark-stale` | daemon | Mark peer routes at stale level |
| `request bgp rib purge-stale` | daemon | Purge stale routes for peer |
| `request bgp rib release-routes` | daemon | Release retained peer RIB |
| `request bgp rib retain-routes` | daemon | Retain peer routes: \<selector\> \[on-down\] \[family ...\]; on-down delegates unretained withdrawals to the forwarding owner |
| `request bgp rib withdraw` | daemon | Withdraw a route from the Adj-RIB-In. |
| `request bgp rib withdraw-protocol` | daemon | Withdraw all routes for a peer under a protocol |
| `request bgp rib withdraw-router` | daemon | Withdraw all routes for a router under a protocol |
| `request bgp rpki validate` | daemon | Validate a prefix against the ROA cache |
| `request bgp watchdog announce` | daemon | Announce the routes of a watchdog. |
| `request bgp watchdog forget` | daemon | Withdraw and forget the routes an owner gave watchdogs. |
| `request bgp watchdog give` | daemon | Give a route to a watchdog, sent now or held. |
| `request bgp watchdog withdraw` | daemon | Withdraw the routes of a watchdog. |
| `request cache expire` | daemon | Remove a cached message immediately. |
| `request cache release` | daemon | Ack without forwarding (cache consumer) or undo retain (API). |
| `request cache retain` | daemon | Prevent eviction of a cached message. |
| `request class-of-service cleanup` | daemon | Retry failed cleanup with the original access owners. |
| `request commit` | daemon | Group route changes into named atomic commits. |
| `request config archive` | daemon | Save a snapshot of the current running configuration. |
| `request config artifact activate` | daemon | Activate an artifact configuration path. |
| `request config artifact bytes begin` | daemon | Begin a private binary source transfer. |
| `request config artifact deactivate` | daemon | Deactivate an artifact configuration path. |
| `request config artifact download begin` | daemon | Snapshot a complete private artifact. |
| `request config artifact import` | daemon | Import private bytes into an artifact configuration. |
| `request config artifact key delete` | daemon | Remove one raw artifact key. |
| `request config artifact key read` | daemon | Snapshot one raw artifact key. |
| `request config artifact key write` | daemon | Write one raw artifact key. |
| `request config artifact repair` | daemon | Salvage a source into a new private artifact. |
| `request config artifact replace` | daemon | Replace an artifact configuration. |
| `request config artifact restore config` | daemon | Restore one selected artifact configuration. |
| `request config artifact restore full` | daemon | Restore the whole store after clean shutdown. |
| `request config artifact review` | daemon | Review a masked offline configuration difference. |
| `request config artifact rollback` | daemon | Roll back an artifact configuration. |
| `request config artifact save` | daemon | Save reviewed text into its private artifact. |
| `request config artifact session activate` | daemon | Activate a saved artifact candidate path. |
| `request config artifact session changes` | daemon | Inspect this account's pending changes. |
| `request config artifact session commit` | daemon | Commit this account's artifact session. |
| `request config artifact session deactivate` | daemon | Deactivate a saved artifact candidate path. |
| `request config artifact session delete` | daemon | Delete a saved artifact candidate path. |
| `request config artifact session diff` | daemon | Inspect this account's saved difference. |
| `request config artifact session discard` | daemon | Discard this account's artifact edits. |
| `request config artifact session history` | daemon | Inspect native artifact session history. |
| `request config artifact session merge` | daemon | Merge into this account's artifact candidate. |
| `request config artifact session replace` | daemon | Replace this account's artifact candidate. |
| `request config artifact session resume` | daemon | Resume this account's saved artifact edits. |
| `request config artifact session save` | daemon | Save this account's artifact draft changes. |
| `request config artifact session set` | daemon | Set this account's artifact candidate value. |
| `request config artifact set` | daemon | Set a value in an artifact configuration. |
| `request config artifact source begin` | daemon | Snapshot raw committed configuration text. |
| `request config artifact system snapshot` | daemon | Create a complete private system backup transfer. |
| `request config artifact text begin` | daemon | Begin bounded configuration text upload. |
| `request config artifact upload abort` | daemon | Remove a private transfer and its retained bytes. |
| `request config artifact upload append` | daemon | Append bytes at the expected upload offset. |
| `request config artifact upload begin` | daemon | Begin a private artifact upload. |
| `request config artifact upload finish` | daemon | Verify and retain a completed upload. |
| `request config artifact validate` | daemon | Validate supplied offline configuration text. |
| `request container restart` | daemon | Restart one container: name \<container\>. |
| `request container restart name` | daemon | Stop the named container, then start it again. |
| `request data backup` | daemon | Write a backup of the whole store to a file on the daemon's host. |
| `request data config rename` | daemon | Rename a stored configuration and preserve all its saved state. |
| `request data config rollback` | daemon | Restore one stored revision through the configuration owner. |
| `request data repair` | daemon | Write a salvage copy of the store to a new path on the daemon's host. |
| `request data restore` | daemon | Restore a configuration now or accept full-store recovery after shutdown. |
| `request fleet disable` | daemon, offline | Leave the fleet: end the hub connection and stop following the hub. |
| `request fleet divergence name revert` | daemon, offline | Make a client that holds take the hub's configuration. |
| `request fleet enable` | daemon, offline | Rejoin the fleet: follow the hub again. |
| `request halt` | daemon | Dump goroutine stacks to stderr, then shut down as 'request shutdown' does. |
| `request l2tp outgoing-call remote called` | daemon | Place an LNS-side outgoing call (RFC 2661 S10.4). |
| `request log level` | daemon | Change a subsystem's log level without restarting. |
| `request mrt dump-rib` | daemon | Write the current RIB to the MRT table dump file. |
| `request ospf graceful-restart` | daemon | Trigger a planned OSPFv2 graceful restart (RFC 3623 section 2.1). |
| `request peer borr` | daemon | Start an Enhanced Route Refresh cycle (RFC 7313). |
| `request peer clear soft` | daemon | Soft-clear a peer without dropping the session. |
| `request peer disable` | daemon | Hold a peer administratively down. |
| `request peer enable` | daemon | Release a peer's administrative hold. |
| `request peer eorr` | daemon | Finish an Enhanced Route Refresh cycle (RFC 7313). |
| `request peer flush` | daemon | Wait until all queued updates for a peer are sent. |
| `request peer notify` | daemon | Close a peer session with a NOTIFICATION of any code and subcode. |
| `request peer pause` | daemon | Pause reading from a peer's TCP socket. |
| `request peer plugin session ready` | daemon | Signal that per-peer plugin setup is complete. |
| `request peer refresh` | daemon | Ask a peer to re-send all routes (RFC 2918). |
| `request peer resume` | daemon | Resume reading from a previously paused peer. |
| `request peer teardown` | daemon | Tear down a peer session. |
| `request plugin conformance` | daemon | Check a configured external plugin against the plugin protocol. |
| `request plugin restart` | daemon | Restart a plugin, stopping it first if it runs. |
| `request quiesce` | daemon | Block until every subsystem has drained pending async work, then reply. |
| `request reboot` | daemon | Gracefully shutdown then reboot the system. |
| `request reload` | daemon | Reload the configuration without restarting. |
| `request restart` | daemon | Restart the daemon with graceful-restart state while keeping the host running. |
| `request shutdown` | daemon | Gracefully shutdown: drain routing protocols (when configured), close peers, exit. |
| `request subscribe` | daemon | Start receiving events of one or more types. |
| `request support archive` | daemon, offline | Collect logs, config, state and diagnostics into one archive. |
| `request system storage grow` | daemon | Grow the persistent storage to the size of its disk. |
| `request system trace snapshot` | daemon | Capture an execution trace snapshot from the flight recorder now. |
| `request unsubscribe` | daemon | Stop receiving events you previously subscribed to. |
| `request wireguard keypair` | daemon, offline | Generate a WireGuard keypair. |

### `request as112 healthcheck`

The query goes to an anycast service address, or to the
given target. The exit code is 0 only when the expected AS112 answer comes
back. Finding M4: the tool a healthcheck probe calls, since dig is not on the
gokrazy appliance and 'ze resolve dns' cannot target a specific server.

Mode: daemon | Wire: `ze-as112:health`
Usage: `request as112 healthcheck [target <target>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `target` | `string` |  |  | Anycast service address to query. | An IP address, queried on port 53. When it is absent the query goes to the on-box loopback of the configured address family: 127.0.0.1, or ::1 when address-family is ipv6-only. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp adj-rib-in accept-routes`

Mode: daemon
Usage: `request bgp adj-rib-in accept-routes`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp adj-rib-in batch-validate`

Mode: daemon
Usage: `request bgp adj-rib-in batch-validate`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp adj-rib-in disable-validation`

Mode: daemon
Usage: `request bgp adj-rib-in disable-validation`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp adj-rib-in enable-validation`

Mode: daemon
Usage: `request bgp adj-rib-in enable-validation`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp adj-rib-in reject-routes`

Mode: daemon
Usage: `request bgp adj-rib-in reject-routes`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp adj-rib-in replay`

Mode: daemon
Usage: `request bgp adj-rib-in replay`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp adj-rib-in revalidate`

Mode: daemon
Usage: `request bgp adj-rib-in revalidate`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp reset all`

Request an Administrative Reset of each current BGP session.

Mode: daemon | Wire: `ze-bgp:reset-all`
Usage: `request bgp reset all`
Answer shape: `tab`
Column orders: `peer`, `name`, `group`, `action`, `result`, `reason`
**Task support:** forbidden

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp reset external`

Select eBGP peers configured for the family and reset their whole sessions.

Mode: daemon | Wire: `ze-bgp:reset-external`
Usage: `request bgp reset external <afi> <safi>`
Answer shape: `tab`
Column orders: `peer`, `name`, `group`, `action`, `result`, `reason`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `afi` | `string` | yes |  | Address family name. | Registered address family identifier, such as ipv4, ipv6 or l2vpn. |
| `safi` | `string` | yes |  | Subsequent address family name. | Registered subsequent address family, such as unicast or evpn. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp reset peer-group hard`

Select group members configured for the family and reset their whole sessions.

Mode: daemon | Wire: `ze-bgp:reset-group-hard`
Usage: `request bgp reset peer-group hard <group> <afi> <safi>`
Answer shape: `tab`
Column orders: `peer`, `name`, `group`, `action`, `result`, `reason`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `group` | `string` | yes |  | Configured peer group name. | The exact name of the configured peer group to reset. |
| `afi` | `string` | yes |  | Address family name. | Registered address family identifier, such as ipv4, ipv6 or l2vpn. |
| `safi` | `string` | yes |  | Subsequent address family name. | Registered subsequent address family, such as unicast or evpn. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp reset peer-group soft both`

Request inbound refresh and outbound replay independently for each member.

Mode: daemon | Wire: `ze-bgp:reset-group-soft-both`
Usage: `request bgp reset peer-group soft both <group> <afi> <safi>`
Answer shape: `tab`
Column orders: `peer`, `name`, `group`, `action`, `result`, `reason`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `group` | `string` | yes |  | Configured peer group name. | The exact name of the configured peer group to refresh. |
| `afi` | `string` | yes |  | Address family name. | Registered address family identifier, such as ipv4, ipv6 or l2vpn. |
| `safi` | `string` | yes |  | Subsequent address family name. | Registered subsequent address family, such as unicast or evpn. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp reset peer-group soft in`

Request Route Refresh from each eligible member of the group.

Mode: daemon | Wire: `ze-bgp:reset-group-soft-in`
Usage: `request bgp reset peer-group soft in <group> <afi> <safi>`
Answer shape: `tab`
Column orders: `peer`, `name`, `group`, `action`, `result`, `reason`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `group` | `string` | yes |  | Configured peer group name. | The exact name of the configured peer group to refresh. |
| `afi` | `string` | yes |  | Address family name. | Registered address family identifier, such as ipv4, ipv6 or l2vpn. |
| `safi` | `string` | yes |  | Subsequent address family name. | Registered subsequent address family, such as unicast or evpn. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp reset peer-group soft out`

Replay the outbound routes of each eligible group member.

Mode: daemon | Wire: `ze-bgp:reset-group-soft-out`
Usage: `request bgp reset peer-group soft out <group> <afi> <safi>`
Answer shape: `tab`
Column orders: `peer`, `name`, `group`, `action`, `result`, `reason`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `group` | `string` | yes |  | Configured peer group name. | The exact name of the configured peer group to refresh. |
| `afi` | `string` | yes |  | Address family name. | Registered address family identifier, such as ipv4, ipv6 or l2vpn. |
| `safi` | `string` | yes |  | Subsequent address family name. | Registered subsequent address family, such as unicast or evpn. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib attach-community`

Mode: daemon
Usage: `request bgp rib attach-community`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib delete-with-community`

Mode: daemon
Usage: `request bgp rib delete-with-community`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib fastpath`

The fast path hands a forward handle to the Loc-RIB consumer
without copying the route. enable and disable switch it, and status reports the
counters. Each of the three answers the same counter snapshot.

Mode: daemon | Wire: `ze-bgp:rib-fastpath`
Usage: `request bgp rib fastpath <enable|disable|status>`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `action` | `enum` | yes | `enable`, `disable`, `status` | enable, disable or status | One of the three words. Any other word is refused by name. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib inject`

Behaves as if the route was received from a peer. Use this for
testing policy filters or simulating route announcements.

Mode: daemon | Wire: `ze-bgp:rib-inject`
Usage: `request bgp rib inject`
**Task support:** forbidden

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib mark-stale`

Mode: daemon
Usage: `request bgp rib mark-stale`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib purge-stale`

Mode: daemon
Usage: `request bgp rib purge-stale`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib release-routes`

Mode: daemon
Usage: `request bgp rib release-routes`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib retain-routes`

Mode: daemon
Usage: `request bgp rib retain-routes`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib withdraw`

Removes a previously injected or received route from a peer's
Adj-RIB-In, triggering best-path recomputation.

Mode: daemon | Wire: `ze-bgp:rib-withdraw`
Usage: `request bgp rib withdraw`
**Task support:** forbidden

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib withdraw-protocol`

Mode: daemon
Usage: `request bgp rib withdraw-protocol`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib withdraw-router`

Mode: daemon
Usage: `request bgp rib withdraw-router`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rpki validate`

Mode: daemon
Usage: `request bgp rpki validate <prefix> <origin-asn>`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp watchdog announce`

Ze announces every route of the watchdog to each peer that carries it, and
the routes stay announced across a reconnect. The peer is every peer, \*, or
the one address typed after the name. A watchdog whose routes a process gave
refuses med, because Ze cannot change the MED of an update text it did not
write.

Mode: daemon | Wire: `ze-bgp:watchdog-announce`
Usage: `request bgp watchdog announce <name> [med <med>] [peer <peer>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Watchdog name | The watchdog's name. med is refused as a name, because it is the keyword of the MED override. |
| `med` | `uint` |  |  | MED override | The MED the configured routes are announced with, in place of their own. Absent, each route keeps its configured MED. |
| `peer` | `string` |  |  | Peer address, or \* for every peer | The peer the routes are announced to, or \* for every peer that carries the watchdog. Absent, the peer the command was sent for. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp watchdog forget`

Ze takes every route the owner gave any watchdog off it, and withdraws the
ones it holds announced. A later announce does not bring them back. The ExaBGP
bridge sends it when the process that gave the routes exits.

Mode: daemon | Wire: `ze-bgp:watchdog-forget`
Usage: `request bgp watchdog forget <owner>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `owner` | `string` | yes |  | Owner of the given routes | The owner named when the routes were given. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp watchdog give`

A process gives one route to a watchdog. The ExaBGP bridge sends it for an
announce that names a watchdog. The route is sent now, or with withdraw held
until 'request bgp watchdog announce \<name\>'. The same route given again
replaces the first. The command reads:
give \<name\> owner \<owner\> selector \<selector\> \[withdraw\]
announce \<n\> \<update text\> withdrawal \<update text\>
where n counts the words of the announce text, because update text has no word
that cannot appear in it. A route the engine refuses to send is not kept.

Mode: daemon | Wire: `ze-bgp:watchdog-give`
Usage: `request bgp watchdog give <name> <owner>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Watchdog name | The watchdog the route is given to. med is refused as a name. |
| `owner` | `string` | yes |  | Owner, selector, announce and withdrawal of the route | The owner, then selector \<selector\>, an optional withdraw, announce \<n\> \<update text\> and withdrawal \<update text\>. The owner names the process that gave the route, so 'request bgp watchdog forget \<owner\>' takes it back. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp watchdog withdraw`

Ze withdraws every route of the watchdog from each peer that carries it, and
holds them withdrawn across a reconnect until the next announce.

Mode: daemon | Wire: `ze-bgp:watchdog-withdraw`
Usage: `request bgp watchdog withdraw <name> [peer <peer>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Watchdog name | The watchdog's name. med is refused as a name. |
| `peer` | `string` |  |  | Peer address, or \* for every peer | The peer the routes are withdrawn from, or \* for every peer that carries the watchdog. Absent, the peer the command was sent for. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request cache expire`

The entry is removed at once rather than when its lifetime ends. The ID leaf
accepts a comma-separated list, and each ID is acted on in turn with a failure
reported per ID.

Mode: daemon | Wire: `ze-bgp:cache-expire`
Usage: `request cache expire <id>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `id` | `string` | yes |  | Cache entry ID, or a comma-separated list of IDs. | One decimal cache entry ID, as show cache lists it, or several joined by commas. A comma-separated value runs the action once for each ID and reports a failure for each ID that is not in the cache. A value that is not a decimal number is refused as an invalid cache id. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request cache release`

The meaning depends on the caller. A cache consumer acknowledges the message and
does not forward it. An API caller undoes an earlier retain. The ID leaf
accepts a comma-separated list, and each ID is acted on in turn.

Mode: daemon | Wire: `ze-bgp:cache-release`
Usage: `request cache release <id>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `id` | `string` | yes |  | Cache entry ID, or a comma-separated list of IDs. | One decimal cache entry ID, as show cache lists it, or several joined by commas. A comma-separated value runs the action once for each ID and reports a failure for each ID that is not in the cache. A value that is not a decimal number is refused as an invalid cache id. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request cache retain`

A retained entry is not evicted when it expires, so it stays listed until
'release' undoes the retain or 'expire' removes it. The ID leaf accepts a
comma-separated list, and each ID is acted on in turn with a failure reported
per ID.

Mode: daemon | Wire: `ze-bgp:cache-retain`
Usage: `request cache retain <id>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `id` | `string` | yes |  | Cache entry ID, or a comma-separated list of IDs. | One decimal cache entry ID, as show cache lists it, or several joined by commas. A comma-separated value runs the action once for each ID and reports a failure for each ID that is not in the cache. A value that is not a decimal number is refused as an invalid cache id. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request class-of-service cleanup`

Retry retained failed cleanup once for each original access owner.
Live users and live transaction tokens retain their policy.

Mode: daemon | Wire: `ze-cos:cleanup`
Usage: `request class-of-service cleanup`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request commit`

Actions: start (begin a commit), end (finalize), eor (signal end of
RIB), rollback (undo), show (inspect), withdraw (remove all routes
in a commit), list (show all commits). Grammar: request commit \<action\>
\<name\> \[args\].

Mode: daemon | Wire: `ze-bgp:commit`
Usage: `request commit`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config archive`

Captures the config into the store for later rollback or comparison. Optional
name labels the snapshot; defaults to a timestamp.

Mode: daemon | Wire: `ze-config:archive-trigger`
Usage: `request config archive`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact activate`

Apply one native activate statement to an artifact configuration, preserving the complete surrounding artifact.

Mode: daemon | Wire: `ze-config:artifact-activate`
Usage: `request config artifact <artifact> activate <name> <text> [dry-run]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `dry-run` | `flag` |  |  | Preview without publishing. | Return the native masked difference without changing the retained artifact. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Completed private editing text transfer. | Completed private text transfer containing one editing statement, or replacement configuration for replace. The transfer belongs to the authenticated account. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact bytes begin`

Begin a bounded binary source transfer. Unlike a workspace upload, finishing retains arbitrary bytes for raw-key writes or native check and repair.

Mode: daemon | Wire: `ze-config:artifact-bytes-begin`
Usage: `request config artifact bytes begin <name> [total <total>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Private source display label. | Display label without a directory or control characters. |
| `total` | `uint` |  |  | Optional exact binary length. | Optional exact byte count, checked before completion. Omission permits bounded unknown-length streaming. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact deactivate`

Apply one native deactivate statement to an artifact configuration, preserving the complete surrounding artifact.

Mode: daemon | Wire: `ze-config:artifact-deactivate`
Usage: `request config artifact <artifact> deactivate <name> <text> [dry-run]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `dry-run` | `flag` |  |  | Preview without publishing. | Return the native masked difference without changing the retained artifact. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Completed private editing text transfer. | Completed private text transfer containing one editing statement, or replacement configuration for replace. The transfer belongs to the authenticated account. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact download begin`

Snapshot a complete private artifact. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: daemon | Wire: `ze-config:artifact-download-begin`
Usage: `request config artifact <artifact> download begin`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact import`

Import complete raw source bytes under one configuration basename through native data import, preserving other artifact keys and recorded publication fences. Input need not be valid configuration.

Mode: daemon | Wire: `ze-config:artifact-import`
Usage: `request config artifact <artifact> import <name> <transfer>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `transfer` | `string` | yes |  | Transfer. | Transfer for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact key delete`

Remove exactly the selected raw key through the native store operation, preserving every unrelated key.

Mode: daemon | Wire: `ze-config:artifact-key-delete`
Usage: `request config artifact <artifact> key <key> delete`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `key` | `string` | yes |  | Explicit raw storage key. | One explicit raw storage key. The native store validates its complete key grammar before reading or writing it. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact key read`

Retain an immutable chunked snapshot of one raw key, including empty and binary values. Abort the returned transfer after its final read.

Mode: daemon | Wire: `ze-config:artifact-key-read`
Usage: `request config artifact <artifact> key <key> read`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `key` | `string` | yes |  | Explicit raw storage key. | One explicit raw storage key. The native store validates its complete key grammar before reading or writing it. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact key write`

Write complete private source bytes to one explicit key through the native store writer and complete artifact staging.

Mode: daemon | Wire: `ze-config:artifact-key-write`
Usage: `request config artifact <artifact> key <key> write <transfer>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `key` | `string` | yes |  | Explicit raw storage key. | One explicit raw storage key. The native store validates its complete key grammar before reading or writing it. |
| `transfer` | `string` | yes |  | Transfer. | Transfer for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact repair`

Salvage a completed binary source into a new independent private artifact. The original source stays retained; the native frame and history repair grade determines success, warning or error with complete finding rows.

Mode: daemon | Wire: `ze-config:artifact-repair`
Usage: `request config artifact repair <transfer>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `transfer` | `string` | yes |  | Transfer. | Transfer for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact replace`

Validate and replace one committed configuration using a complete private text transfer. The native tree editor and serializer preserve warnings and validate the result.

Mode: daemon | Wire: `ze-config:artifact-replace`
Usage: `request config artifact <artifact> replace <name> <text> [dry-run]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `dry-run` | `flag` |  |  | Preview without publishing. | Return the native masked difference without changing the retained artifact. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Completed private editing text transfer. | Completed private text transfer containing one editing statement, or replacement configuration for replace. The transfer belongs to the authenticated account. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact restore config`

Read a checked active configuration from the private artifact and publish it through the current live reload or configured managed-client owner. Refuse ambiguous source selection and targets without a reload owner.

Mode: daemon | Wire: `ze-config:artifact-restore-config`
Usage: `request config artifact <artifact> restore config [name <name>] [client <client>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` |  |  | Configuration name inside the artifact. | Optional source configuration basename. Omission uses native restore selection: only configuration, then the current target's name, otherwise refusal. |
| `client` | `string` |  |  | Configured managed client to restore. | Optional managed client this hub is configured to serve. Its configuration is published without reloading the hub. |
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact restore full`

Accept a complete independently retained recovery source, then restart only after the response transport completes. The outer owner replaces storage only after successful shutdown and store closure.

Mode: daemon | Wire: `ze-config:artifact-restore-full`
Usage: `request config artifact <artifact> restore full`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact review`

Review a masked offline configuration difference. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: daemon | Wire: `ze-config:artifact-review`
Usage: `request config artifact <artifact> review <base> <name> <text>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `base` | `string` | yes |  | Base. | Base for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Text. | Text for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact rollback`

Publish one verified native history revision inside the private artifact. Pending candidate and interrupted publication fences remain enforced.

Mode: daemon | Wire: `ze-config:artifact-rollback`
Usage: `request config artifact <artifact> rollback <name> <revision>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `revision` | `uint` | yes |  | One-based history revision. | One-based ordinal in the native stored history, newest first. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact save`

Save reviewed text into its private artifact. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: daemon | Wire: `ze-config:artifact-save`
Usage: `request config artifact <artifact> save <review> <base> <name> <text>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `review` | `string` | yes |  | Review. | Review for this private operation; ownership comes only from authentication. |
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `base` | `string` | yes |  | Base. | Base for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Text. | Text for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session activate`

Apply one native activate statement to this account's resumed artifact candidate.

Mode: daemon | Wire: `ze-config:artifact-session-activate`
Usage: `request config artifact <artifact> session activate <name> <text>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Complete private editing text. | Completed private text transfer containing one declared editing statement or native load input. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session changes`

Resume this account's native session and inspect its pending change summaries with secret masking.

Mode: daemon | Wire: `ze-config:artifact-session-changes`
Usage: `request config artifact <artifact> session changes <name>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session commit`

Validate and publish this account's native saved session through candidate promotion, preserving other owners and reporting conflicts and warnings.

Mode: daemon | Wire: `ze-config:artifact-session-commit`
Usage: `request config artifact <artifact> session commit <name> [force]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `force` | `flag` |  |  | Accept native advisories and conflict overrides. | Explicitly accept native validation advisories and native saved-session conflict override behavior. |
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session deactivate`

Apply one native deactivate statement to this account's resumed artifact candidate.

Mode: daemon | Wire: `ze-config:artifact-session-deactivate`
Usage: `request config artifact <artifact> session deactivate <name> <text>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Complete private editing text. | Completed private text transfer containing one declared editing statement or native load input. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session delete`

Apply one native delete statement to this account's resumed artifact candidate.

Mode: daemon | Wire: `ze-config:artifact-session-delete`
Usage: `request config artifact <artifact> session delete <name> <text>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Complete private editing text. | Completed private text transfer containing one declared editing statement or native load input. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session diff`

Resume this account's saved edits and return the native masked difference from committed configuration.

Mode: daemon | Wire: `ze-config:artifact-session-diff`
Usage: `request config artifact <artifact> session diff <name>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session discard`

Discard only this account's resumed session intent, preserving every other account and origin.

Mode: daemon | Wire: `ze-config:artifact-session-discard`
Usage: `request config artifact <artifact> session discard <name>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session history`

Resume this account's native session and inspect the existing indexed stored history.

Mode: daemon | Wire: `ze-config:artifact-session-history`
Usage: `request config artifact <artifact> session history <name>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session merge`

Merge complete configuration input through the native session load producer, without committing it.

Mode: daemon | Wire: `ze-config:artifact-session-merge`
Usage: `request config artifact <artifact> session merge <name> <text>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Complete private editing text. | Completed private text transfer containing one declared editing statement or native load input. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session replace`

Load complete replacement configuration through the native session load producer, without committing it.

Mode: daemon | Wire: `ze-config:artifact-session-replace`
Usage: `request config artifact <artifact> session replace <name> <text>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Complete private editing text. | Completed private text transfer containing one declared editing statement or native load input. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session resume`

Resume only the authenticated account's native local-origin records and inspect its isolated candidate.

Mode: daemon | Wire: `ze-config:artifact-session-resume`
Usage: `request config artifact <artifact> session resume <name>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session save`

Save this account's pending native changes into the shared draft while retaining other owners' intent.

Mode: daemon | Wire: `ze-config:artifact-session-save`
Usage: `request config artifact <artifact> session save <name>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session set`

Apply one native set statement to this account's resumed isolated candidate, leaving committed content unchanged.

Mode: daemon | Wire: `ze-config:artifact-session-set`
Usage: `request config artifact <artifact> session set <name> <text>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Complete private editing text. | Completed private text transfer containing one declared editing statement or native load input. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact set`

Apply one native set statement to a committed artifact configuration. Complete text comes from the authenticated account's private text transfer. Existing drafts and pending candidates remain separate.

Mode: daemon | Wire: `ze-config:artifact-set`
Usage: `request config artifact <artifact> set <name> <text> [dry-run]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `dry-run` | `flag` |  |  | Preview without publishing. | Return the native masked difference without changing the retained artifact. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Completed private editing text transfer. | Completed private text transfer containing one editing statement, or replacement configuration for replace. The transfer belongs to the authenticated account. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact source begin`

Snapshot raw committed configuration text. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: daemon | Wire: `ze-config:artifact-source-begin`
Usage: `request config artifact <artifact> source begin <name>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact system snapshot`

Create a complete immutable ZeFS transfer from the daemon-owned store, including credentials, history and saved drafts. Requires edit access; read the returned transfer and abort it afterward. No source configuration is changed.

Mode: daemon | Wire: `ze-config:artifact-system-snapshot`
Usage: `request config artifact system snapshot`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact text begin`

Begin bounded configuration text upload. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: daemon | Wire: `ze-config:artifact-text-begin`
Usage: `request config artifact text begin [total <total>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `total` | `uint` |  |  | Total. | Total for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact upload abort`

Remove a private transfer and its retained bytes. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: daemon | Wire: `ze-config:artifact-upload-abort`
Usage: `request config artifact upload abort <transfer>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `transfer` | `string` | yes |  | Transfer. | Transfer for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact upload append`

Append bytes at the expected upload offset. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: daemon | Wire: `ze-config:artifact-upload-append`
Usage: `request config artifact upload append content <content> <offset> <transfer>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Padded base64 bytes, at most 195,840 decoded bytes. | Padded base64 content, at most 195,840 decoded bytes. Content is masked from history and accounting. Empty content is a valid empty append. |
| `offset` | `uint` | yes |  | Offset. | Offset for this private operation; ownership comes only from authentication. |
| `transfer` | `string` | yes |  | Transfer. | Transfer for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact upload begin`

Begin a private artifact upload. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: daemon | Wire: `ze-config:artifact-upload-begin`
Usage: `request config artifact upload begin <name> [total <total>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `total` | `uint` |  |  | Total. | Total for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact upload finish`

Verify and retain a completed upload. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: daemon | Wire: `ze-config:artifact-upload-finish`
Usage: `request config artifact upload finish <transfer>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `transfer` | `string` | yes |  | Transfer. | Transfer for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact validate`

Validate supplied offline configuration text. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: daemon | Wire: `ze-config:artifact-validate`
Usage: `request config artifact <artifact> validate <base> <name> <text>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `base` | `string` | yes |  | Base. | Base for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Text. | Text for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request container restart`

A restart needs the name of one container, after the name keyword:
request container restart name \<container\>.

Mode: daemon
Usage: `request container restart name <container>`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `name`

### `request container restart name`

A running container is stopped, with its stop signal and then a kill
after its stop timeout, and started again as a new process. A container in the
stopped or failed state is started. A disabled container and one that waits for
its image are refused, with the statement or command that lets it run.

Mode: daemon | Wire: `ze-container:request-restart`
Usage: `request container restart name <value>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `value` | `string` | yes |  | Name of the container. | The name of a configured container, as its instance entry spells it. The word after the name keyword is the value. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request data backup`

Copies every key of the store into one blob artifact while the daemon runs. A
commit that lands meanwhile is in the backup whole or not at all. The file holds
credentials and private keys and is written 0600.

Mode: daemon | Wire: `ze-config:data-backup`
Usage: `request data backup <path> [spare <spare>] [force]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `path` | `string` | yes |  | Absolute artifact path | Absolute path of the artifact. A relative path, a '..' element, a symlink, and every name the store owns in its folder are refused, each naming the rule it broke. |
| `spare` | `uint` |  |  | Spare capacity percent (0-100) | Spare capacity in percent that each key and data slot carries. An artifact is normally copied whole, so the default is 0. |
| `force` | `flag` |  |  | Replace an existing file | Replace an existing file at path. It never lifts a refusal of a name the store owns. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request data config rename`

Rename an inactive stored configuration with its dated history,
version pointers, active and candidate mirrors, and saved draft/account changes.
Shared content objects and unrelated audit/history records are preserved. Any
destination-owned state or unfinished identity transaction refuses the rename.
The running daemon's source and configured managed-client identities are refused
because their launch or fetch bindings cannot be safely rebound by this command.

Mode: daemon | Wire: `ze-config:data-config-rename`
Usage: `request data config rename <old> <new>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `old` | `string` | yes |  | Existing stored config filename. | Existing stored configuration name, without a directory. |
| `new` | `string` | yes |  | Unused new config filename. | Unused destination configuration name, without a directory. No mirror, pointer, version or saved editor state may already belong to it. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request data config rollback`

Publish a selected stored revision as a new active version, retaining
the previous active version as rollback. Revision numbers follow the existing
history listing: 1 is the most recent dated entry. A staged candidate, a pending
confirmed window or an unfinished file publication refuses the write. The running
daemon's own configuration is staged and reloaded through its normal transaction;
other configurations use the same guarded version publication as local rollback.

Mode: daemon | Wire: `ze-config:data-config-rollback`
Usage: `request data config rollback <name> <revision>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Stored config filename. | Stored configuration name, without a directory. |
| `revision` | `uint` | yes |  | History revision number, starting at 1 for the most recent. | One-based revision number in the same descending timestamp order as the existing configuration history list. No other revision is substituted. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request data repair`

Writes a salvage copy of the live store to a new store at path, holding every
entry that reads, while the daemon runs. The daemon holds its own writes for
the walk, so the copy is one moment of the store. The history of the copy is
then repaired the way ze data repair repairs it. The answer carries the
recovered and skipped counts and the path. The live store is not changed:
installing the copy needs ze stopped.

Mode: daemon | Wire: `ze-config:data-repair`
Usage: `request data repair <path>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `path` | `string` | yes |  | Absolute path of the new store | Absolute path of the new store. A relative path, a '..' element, a symlink, a path that exists, every name the store owns in its folder and a path inside the live tree are refused, each naming the rule it broke. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request data restore`

Select config to stage one configuration through the normal reload, or full
to accept every artifact key for recovery after a clean daemon shutdown and
successful store close. Full recovery verifies an independent immutable copy
before answering, then requests restart only after response delivery. A failed
shutdown prevents replacement. With config and client, a hub updates that served
client's configuration without reloading its own.

Mode: daemon | Wire: `ze-config:data-restore`
Usage: `request data restore <path> [config] [full] [name <name>] [client <client>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `path` | `string` | yes |  | Absolute artifact path | Absolute path of the artifact, checked before it is read by the same rules as a backup path. |
| `config` | `flag` |  |  | Restore the config only | Restore one selected configuration through the normal reload. Select exactly one mode, config or full. |
| `full` | `flag` |  |  | Accept full-store recovery after a clean shutdown and owner close. | Accept a verified complete store replacement for the outer daemon lifetime. It runs only after all runtime borrowers finish, the original store closes successfully and the daemon returns its existing restart result. The response confirms acceptance rather than completion. It cannot be combined with config, name or client. |
| `name` | `string` |  |  | Config name inside the artifact | The config to take from an artifact that holds several. Without it, the artifact's only config, or the config named like this device, is taken. |
| `client` | `string` |  |  | Managed client whose served config is restored | The managed client whose served config (client-\<name\>.conf) the restore writes. The daemon MUST be a hub with a client entry of this name. Without it, the restore replaces this daemon's own config through the reload. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request fleet disable`

Stores the managed flag as false, then ends the hub connection of a
daemon that started managed, and answers once that connection has
ended. A configuration the device was applying is applied first.
The device keeps the configuration it runs, and its hub can no
longer change it. The command needs no hub and no connection, and
takes no argument. With no daemon running, ze request fleet disable
stores the flag, and the next ze start follows it.

Mode: daemon, offline | Wire: `ze-managed:fleet-disable`
Usage: `request fleet disable`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request fleet divergence name revert`

Decides that the client drops the configuration it holds and takes
the configuration this hub serves it, then tells the client. The
decision is bound to the two hashes given here, the client's and the
hub's, both as show fleet divergence \| limit name \<client\> answered them: a revert
whose hashes no longer match is refused, and a later edit on the
client, or a later write of the client's configuration on the hub,
voids a stored decision. A client that is not connected takes it at
its next connection.

Mode: daemon, offline | Wire: `ze-managed:fleet-divergence-revert`
Usage: `request fleet divergence name <name> revert <version> <hub-version>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Managed client name | The name of a managed client, as the client entry of a hub server block names it. The hub keeps one held copy for each client. |
| `version` | `string` | yes |  | Device configuration hash | The version hash of the client's configuration, as show fleet divergence \| limit name \<client\> answers it. A held copy with another hash is refused, so a decision is made only on the copy the operator saw. |
| `hub-version` | `string` | yes |  | Hub configuration hash | The version hash of the configuration this hub serves the client, as show fleet divergence \| limit name \<client\> answers it. A hub configuration written since hashes otherwise and is refused, so the client is reverted only to the configuration the operator saw. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request fleet enable`

Stores the managed flag as true. A daemon that started managed then
starts its hub client from the configuration it runs, with no
restart; a daemon that started unmanaged connects to its hub at the
next ze start, and the answer says so. The command is refused, and
the flag left as it was, while the configuration names no hub. It
takes no argument. With no daemon running, ze request fleet enable
stores the flag, and the next ze start follows it.

Mode: daemon, offline | Wire: `ze-managed:fleet-enable`
Usage: `request fleet enable`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request halt`

Ze writes every goroutine stack through the daemon logger at warning
level, with a 1 MB buffer, and then stops the way 'request shutdown' does,
stop drain included. Use it where a daemon is stuck and the stacks are the
evidence.

Mode: daemon | Wire: `ze-plugin:system-daemon-quit`
Usage: `request halt`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request l2tp outgoing-call remote called`

Dials the named remote (which must have
outgoing-calls enabled), sends OCRQ, and blocks until the call establishes or
fails. On failure the cause and RFC 2661 Result Code are reported (auth reject,
tie-breaker loss, peer CDN, or timeout).

Mode: daemon | Wire: `ze-l2tp:outgoing-call`
Usage: `request l2tp outgoing-call remote <remote> called <called>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `remote` | `string` | yes |  | Configured l2tp/remote dial-target name. | The name of an l2tp/remote entry, which supplies the address and the shared secret Ze dials with. An unknown name, or an entry without outgoing-calls, is refused before any packet is sent. |
| `called` | `string` | yes |  | Called Number for the OCRQ. | The number the remote LAC dials, as free text. Ze copies it into the Called Number AVP of the OCRQ without validation, so its form is what the LAC accepts. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request log level`

Takes effect immediately. Set to debug when troubleshooting, then back to info
when you are done.

Mode: daemon | Wire: `ze-log:bgp-log-set`
Usage: `request log level <logger> <disabled|debug|info|warn|err>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `logger` | `string` | yes |  | Logger/subsystem name | The name of a registered logger, as 'show log levels' lists it. A name no logger registered is refused. |
| `target` | `enum` | yes | `disabled`, `debug`, `info`, `warn`, `err` | Target log level | The level the logger writes at from now on. The value is matched without regard to case, and 'error' and 'warning' are accepted as spellings of err and warn. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request mrt dump-rib`

Mode: daemon
Usage: `request mrt dump-rib`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request ospf graceful-restart`

The engine originates one Grace-LSA per interface, persists the non-volatile
restart fact, and suppresses route churn so the FIB is retained across the
ensuing control-plane restart. Refused when graceful-restart is not
configured.

Mode: daemon | Wire: `ze-ospf:graceful-restart-prepare`
Usage: `request ospf graceful-restart`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request peer borr`

Tells the peer to mark existing routes as stale. After re-sending,
send EORR to purge anything not refreshed.

Mode: daemon | Wire: `ze-bgp:peer-borr`
Usage: `request peer <selector> borr`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | An address or peer name; \* or a pattern for refresh, borr, eorr and flush | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. 'refresh', 'borr', 'eorr' and 'flush' act on every peer it matches. 'teardown', 'notify', 'disable', 'enable', 'pause', 'resume' and 'clear soft' act on one session: they refuse \*, an exclusion such as !edge1, and a selector that matches more than one peer, and they accept a pattern or glob that matches exactly one peer. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request peer clear soft`

Sends ROUTE-REFRESH for every negotiated AFI/SAFI, causing the peer
to re-send all routes. No session bounce, no traffic impact. The selector names
one peer: \*, an exclusion and a selector matching several peers are refused.
refresh, borr and eorr act on every peer the selector matches.

Mode: daemon | Wire: `ze-bgp:peer-clear-soft`
Usage: `request peer <selector> clear soft`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | An address or peer name; \* or a pattern for refresh, borr, eorr and flush | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. 'refresh', 'borr', 'eorr' and 'flush' act on every peer it matches. 'teardown', 'notify', 'disable', 'enable', 'pause', 'resume' and 'clear soft' act on one session: they refuse \*, an exclusion such as !edge1, and a selector that matches more than one peer, and they accept a pattern or glob that matches exactly one peer. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request peer disable`

Ze closes a running session with Cease subcode 2, Administrative Shutdown,
and opens none until 'request peer \<selector\> enable'. The words after disable
are the RFC 9003 Shutdown Communication, and the answer echoes the text that
fits on the wire.

Mode: daemon | Wire: `ze-bgp:peer-disable`
Usage: `request peer <selector> disable [message <message>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | An address or peer name; \* or a pattern for refresh, borr, eorr and flush | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. 'refresh', 'borr', 'eorr' and 'flush' act on every peer it matches. 'teardown', 'notify', 'disable', 'enable', 'pause', 'resume' and 'clear soft' act on one session: they refuse \*, an exclusion such as !edge1, and a selector that matches more than one peer, and they accept a pattern or glob that matches exactly one peer. |
| `message` | `string` |  |  | Shutdown communication | Every word after disable, joined by one space. Absent, the Cease carries Administrative Shutdown as its communication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request peer enable`

Ze releases the hold of 'request peer \<selector\> disable' or of the peer
shutdown container, and the peer connects straight away. It takes no argument.

Mode: daemon | Wire: `ze-bgp:peer-enable`
Usage: `request peer <selector> enable`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | An address or peer name; \* or a pattern for refresh, borr, eorr and flush | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. 'refresh', 'borr', 'eorr' and 'flush' act on every peer it matches. 'teardown', 'notify', 'disable', 'enable', 'pause', 'resume' and 'clear soft' act on one session: they refuse \*, an exclusion such as !edge1, and a selector that matches more than one peer, and they accept a pattern or glob that matches exactly one peer. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request peer eorr`

The peer purges any routes not re-advertised since the matching
BORR. Only send this after the peer has finished re-advertising.

Mode: daemon | Wire: `ze-bgp:peer-eorr`
Usage: `request peer <selector> eorr`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | An address or peer name; \* or a pattern for refresh, borr, eorr and flush | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. 'refresh', 'borr', 'eorr' and 'flush' act on every peer it matches. 'teardown', 'notify', 'disable', 'enable', 'pause', 'resume' and 'clear soft' act on one session: they refuse \*, an exclusion such as !edge1, and a selector that matches more than one peer, and they accept a pattern or glob that matches exactly one peer. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request peer flush`

The command returns once the forward pool has drained, so a test asserts on what
the peer received without a fixed sleep. A selector of '\*' flushes every peer.
The wait is bounded at 30 seconds.

Mode: daemon | Wire: `ze-bgp:peer-flush`
Usage: `request peer <selector> flush`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | An address or peer name; \* or a pattern for refresh, borr, eorr and flush | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. 'refresh', 'borr', 'eorr' and 'flush' act on every peer it matches. 'teardown', 'notify', 'disable', 'enable', 'pause', 'resume' and 'clear soft' act on one session: they refuse \*, an exclusion such as !edge1, and a selector that matches more than one peer, and they accept a pattern or glob that matches exactly one peer. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request peer notify`

Ze closes the session with a NOTIFICATION carrying the error code and error
subcode given, any value from 0 to 255. Under Cease (6), subcode 2 or 4, the
words after the subcode are the RFC 9003 Shutdown Communication; under every
other pair they are the Data field. Both are sent as UTF-8. With no words the
Data field is empty. A text that does not fit is refused and the session stays
up: more than 128 octets under Cease 2 or 4 (RFC 9003 Section 3), more than
4075 octets otherwise, or text that is not UTF-8. With the word hex after the
subcode, the next word is the Data field itself in hexadecimal, sent octet for
octet with no encoding, and refused over 4075 octets. teardown is the Cease-only
form; notify is the form for testing another implementation, and the hex form
is the one the ExaBGP bridge sends for teardown with a code.

Mode: daemon | Wire: `ze-bgp:peer-notify`
Usage: `request peer <selector> notify <code> <subcode> [hex <hex>] [text <text>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | An address or peer name; \* or a pattern for refresh, borr, eorr and flush | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. 'refresh', 'borr', 'eorr' and 'flush' act on every peer it matches. 'teardown', 'notify', 'disable', 'enable', 'pause', 'resume' and 'clear soft' act on one session: they refuse \*, an exclusion such as !edge1, and a selector that matches more than one peer, and they accept a pattern or glob that matches exactly one peer. |
| `code` | `uint` | yes |  | NOTIFICATION error code | The NOTIFICATION error code, a whole number from 0 to 255. |
| `subcode` | `uint` | yes |  | NOTIFICATION error subcode | The NOTIFICATION error subcode, a whole number from 0 to 255. |
| `hex` | `string` |  |  | Data field octets in hexadecimal | The Data field in hexadecimal, two digits for each octet, as one word typed after the keyword hex in place of a text. It is sent as it is, so it can carry octets that are not UTF-8 or a Shutdown Communication whose length octet is wrong. More than 4075 octets, an odd number of digits, or a character other than 0-9, a-f or A-F is refused. |
| `text` | `string` |  |  | Data field text | Every word after the subcode, or after the keyword text, joined by one space. No word in it is read as a keyword, so a text can hold the words code, subcode, text or hex. Absent, the Data field is empty. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request peer pause`

Ze stops reading the peer's socket and the session stays up, so nothing is
withdrawn. The selector resolves to one peer and a wildcard is refused, because
flow control acts on one read loop. 'request peer \<selector\> resume' restarts
it.

Mode: daemon | Wire: `ze-bgp:peer-pause`
Usage: `request peer <selector> pause`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | An address or peer name; \* or a pattern for refresh, borr, eorr and flush | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. 'refresh', 'borr', 'eorr' and 'flush' act on every peer it matches. 'teardown', 'notify', 'disable', 'enable', 'pause', 'resume' and 'clear soft' act on one session: they refuse \*, an exclusion such as !edge1, and a selector that matches more than one peer, and they accept a pattern or glob that matches exactly one peer. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request peer plugin session ready`

The daemon closes this sending process's share of the peer's
live-forward replay fence only for the captured peer-UP session token.
Missing, stale or retired process receipts fail without releasing queued work.
An explicit operator request is a no-op; it cannot credit a named process.
A peer of '\*', and an empty peer, signal nothing.

Mode: daemon | Wire: `ze-bgp:plugin-session-peer-ready`
Usage: `request peer <selector> plugin session <session> ready`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | An address or peer name; \* or a pattern for refresh, borr, eorr and flush | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. 'refresh', 'borr', 'eorr' and 'flush' act on every peer it matches. 'teardown', 'notify', 'disable', 'enable', 'pause', 'resume' and 'clear soft' act on one session: they refuse \*, an exclusion such as !edge1, and a selector that matches more than one peer, and they accept a pattern or glob that matches exactly one peer. |
| `session` | `string` |  |  | Captured peer-UP initial-replay token. | The opaque nonzero uint64 initial-replay token captured from the peer-UP event whose replay this process finished. Never fetch a new token to finish old replay work. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request peer refresh`

Sends a ROUTE-REFRESH message for the specified AFI/SAFI. The
peer will re-advertise its entire Adj-RIB-Out.

Mode: daemon | Wire: `ze-bgp:peer-refresh`
Usage: `request peer <selector> refresh`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | An address or peer name; \* or a pattern for refresh, borr, eorr and flush | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. 'refresh', 'borr', 'eorr' and 'flush' act on every peer it matches. 'teardown', 'notify', 'disable', 'enable', 'pause', 'resume' and 'clear soft' act on one session: they refuse \*, an exclusion such as !edge1, and a selector that matches more than one peer, and they accept a pattern or glob that matches exactly one peer. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request peer resume`

The read loop restarts after a flow-control pause. The selector resolves to one
peer and a wildcard is refused, for the reason pause states. Nothing else about
the session changes.

Mode: daemon | Wire: `ze-bgp:peer-resume`
Usage: `request peer <selector> resume`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | An address or peer name; \* or a pattern for refresh, borr, eorr and flush | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. 'refresh', 'borr', 'eorr' and 'flush' act on every peer it matches. 'teardown', 'notify', 'disable', 'enable', 'pause', 'resume' and 'clear soft' act on one session: they refuse \*, an exclusion such as !edge1, and a selector that matches more than one peer, and they accept a pattern or glob that matches exactly one peer. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request peer teardown`

The subcode is the NOTIFICATION subcode for error code 6 and it takes 0 to 255.
Ze sends an RFC 9003 Shutdown Communication with subcode 2, Administrative
Shutdown, and with subcode 4, Administrative Reset, and with no other subcode.
The message follows the subcode on the command line as UTF-8, and the answer
echoes the text sent on the wire. A message longer than 128 UTF-8 octets or
containing invalid UTF-8 is refused without closing the session, matching
request peer notify (RFC 9003 Sections 2 and 3). With no message, Ze sends the
subcode's name, such as Administrative Shutdown, as the communication. The
selector names one peer: \*, an exclusion and a selector matching several peers
are refused.

Mode: daemon | Wire: `ze-bgp:peer-teardown`
Usage: `request peer <selector> teardown <cease-subcode>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | An address or peer name; \* or a pattern for refresh, borr, eorr and flush | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. 'refresh', 'borr', 'eorr' and 'flush' act on every peer it matches. 'teardown', 'notify', 'disable', 'enable', 'pause', 'resume' and 'clear soft' act on one session: they refuse \*, an exclusion such as !edge1, and a selector that matches more than one peer, and they accept a pattern or glob that matches exactly one peer. |
| `cease-subcode` | `uint` | yes |  | BGP cease NOTIFICATION subcode | The value is a whole number from 0 to 255, and a value outside that range is refused. Ze puts it in the Cease NOTIFICATION it sends before it closes the session. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request plugin conformance`

Starts one external plugin endpoint already accepted in the running
configuration in declare mode, in its accepted working directory, and judges its output
with the daemon's Stage 1 check table. Unconfigured names, staged candidates, and removed
endpoints are refused without starting any program. Requires edit authorization.

Mode: daemon | Wire: `ze-plugin:request-conformance`
Usage: `request plugin conformance <name>`
Answer shape: `tab`
Column orders: `check`, `stage`, `verdict`, `reason`, `fix`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Name of the accepted external plugin endpoint to check. | Configured external bus endpoint name accepted in the running configuration. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request plugin restart`

Starts a configured plugin again. A stopped one starts: one its failure
policy left stopped, one the respawn limit disabled (the order lifts the limit),
one whose restart or startup handshake failed. A running one is stopped first,
which cuts the commands it was serving, and started again with the running
configuration; its failure policy is not applied. ze doctor names this command
as the fix of doctor-plugin-stopped and of the rows a new process clears. A name
no configuration or auto-load started is refused, and so is a restart a plugin
asks for itself (its own request would never end), a restart while a config
transaction is in flight, and a restart of a plugin whose removal by a reload
is still pending. A restart whose old process has not finished its cleanup
fails and leaves the plugin down until that cleanup ends.

Mode: daemon | Wire: `ze-plugin:system-plugin-restart`
Usage: `request plugin restart <name>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Name of the configured plugin to start again. | The plugin's configured name, as ze doctor and show health name it. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request quiesce`

It is a test and operator barrier that replaces a fixed sleep.

Mode: daemon | Wire: `ze-plugin:system-quiesce`
Usage: `request quiesce`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request reboot`

The daemon must have a reboot action installed, including on a
router running without BGP. When BGP graceful restart is enabled, Ze saves
the local restart marker before accepting the request. A storage error leaves
the daemon and its peers running. On success, Ze writes 'reboot initiated'
before starting teardown for the host reboot.

Mode: daemon | Wire: `ze-plugin:system-daemon-reboot`
Usage: `request reboot`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request reload`

Ze reads the config from disk, verifies it with every plugin that asked for
the config roots, and then applies it to each. Every plugin verifies before
any plugin applies. A failure at any step answers 'reload failed:
\<error\>'.

Mode: daemon | Wire: `ze-plugin:system-daemon-reload`
Usage: `request reload`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request restart`

When BGP graceful restart is enabled, Ze saves the local restart
marker before accepting the request. If the write fails, Ze reports the error
and keeps serving. On success, Ze writes 'restart initiated', then closes BGP
sessions without a shutdown notification and stops the daemon. A supervisor or
foreground caller starts the next process. The host stays running. This
command takes no arguments.

Mode: daemon | Wire: `ze-plugin:system-daemon-restart`
Usage: `request restart`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request shutdown`

Ze writes the accepted answer ('shutdown initiated') first so teardown cannot
close the requesting connection under its own reply, then fences config reloads
and runs the stop drain for every plugin with a configured drain-on-shutdown wait
(BGP RFC 8326 GRACEFUL\_SHUTDOWN, OSPF RFC 6987 MaxLinkMetric and raised
injected-prefix metrics, IS-IS RFC 3787 overload and raised prefix metrics)
before tearing down sessions and sending BGP Cease. With all waits at 0,
teardown starts immediately. A daemon with no reactor uses the same hub stop
sequence that SIGTERM triggers.

Mode: daemon | Wire: `ze-plugin:system-daemon-shutdown`
Usage: `request shutdown`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request subscribe`

Events are delivered asynchronously to your plugin session until
you unsubscribe. Use 'show event list' to see available event types.

Mode: daemon | Wire: `ze-cmd:bgp-subscribe`
Usage: `request subscribe`
**Task support:** required

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request support archive`

The archive holds logs, config, state and diagnostics, and is what to send
when you report an issue. Secrets are redacted unless asked for. Modules can be selected
or excluded, and a time window narrows the logs the archive holds.

Mode: daemon, offline | Wire: `ze-support:request-support-archive`
Usage: `request support archive [module <module>] [exclude <exclude>] [since <since>] [reason <reason>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `module` | `string` |  |  | Collect only these modules (comma-separated). | Only the named modules are collected, given as a comma-separated list of module names. Not given together with exclude. |
| `exclude` | `string` |  |  | Collect every module except these (comma-separated). | Every module except the named ones is collected, given as a comma-separated list of module names. Not given together with module. |
| `since` | `string` |  |  | Start the logs at this time or this long ago. | The logs the archive holds start at this time: a duration back from now (2h, 30m) or a date or time (2026-05-25, 2026-05-25T14:00:00Z). |
| `reason` | `string` |  |  | Why the archive was collected, recorded in its manifest. | Free text recorded in the archive's manifest, cut at 256 characters. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request system storage grow`

Extends the persistent partition to the end of its disk and grows its
filesystem to the partition, with no reboot. The answer carries the sizes before
and after. A system whose storage already uses the whole disk gets that answer
and nothing is written. Read the current sizes with 'show host storage'.

Mode: daemon | Wire: `ze-host:request-system-storage-grow`
Usage: `request system storage grow`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request system trace snapshot`

Captures an execution trace snapshot from the daemon's rolling Go
flight recorder into the in-memory snapshot ring and returns its identifier
and metadata. Fetch the trace bytes with 'show system trace id \<id\>'.

Mode: daemon | Wire: `ze-cmd:request-system-trace-snapshot`
Usage: `request system trace snapshot`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request unsubscribe`

Removes the subscription for the specified event type from your
current plugin session.

Mode: daemon | Wire: `ze-cmd:bgp-unsubscribe`
Usage: `request unsubscribe`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request wireguard keypair`

The private key is written on the first line and the public key on the
second. Ze makes the keys itself, so no other program is needed.

Mode: daemon, offline | Wire: `ze-diag:request-wireguard-keypair`
Usage: `request wireguard keypair`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

## resolve

| Command | Mode | Description |
|---------|------|-------------|
| `resolve cymru asn-name` | read-only | Find out who owns an AS number. |
| `resolve dns a` | read-only | Look up IPv4 addresses (A records) for a hostname. |
| `resolve dns aaaa` | read-only | Look up IPv6 addresses (AAAA records) for a hostname. |
| `resolve dns ptr` | read-only | Reverse-lookup an IP address to its hostname (PTR). |
| `resolve dns txt` | read-only | Look up TXT records for a hostname. |
| `resolve irr expand` | read-only | Expand an AS-SET into its member AS numbers. |
| `resolve irr prefix` | read-only | Get all prefixes announced by an AS-SET's members. |
| `resolve peeringdb as-set` | read-only | Find the IRR AS-SET registered for an ASN in PeeringDB. |
| `resolve peeringdb max-prefix` | read-only | Get max-prefix limits for an ASN from PeeringDB. |
| `resolve ping` | read-only | Ping from the router with optional source binding. |
| `resolve traceroute` | read-only | Traceroute from the router with optional source binding. |

### `resolve cymru asn-name`

Queries Team Cymru DNS to return the organization name for the ASN.

Mode: read-only | Wire: `ze-resolve:cymru-asn-name`
Usage: `resolve cymru asn-name <asn>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `asn` | `union` | yes |  | AS number. | The AS number in plain decimal or in asdot notation, which Ze parses to one 32-bit value before the query. A spelling that parses to no AS number is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `resolve dns a`

The answer is the list of IPv4 addresses. A valid cache entry
answers without a query, and a fresh answer is cached for the TTL the server gave.

Mode: read-only | Wire: `ze-resolve:dns-a`
Usage: `resolve dns a <hostname>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `hostname` | `string` | yes |  | Hostname to look up. | A DNS name of 1 to 253 characters, which the router's own resolver queries. The first word after the command is the name, and a call with no name is refused with a usage line. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `resolve dns aaaa`

The answer is the list of IPv6 addresses. A valid cache entry
answers without a query, and a fresh answer is cached for the TTL the server gave.

Mode: read-only | Wire: `ze-resolve:dns-aaaa`
Usage: `resolve dns aaaa <hostname>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `hostname` | `string` | yes |  | Hostname to look up. | A DNS name of 1 to 253 characters, which the router's own resolver queries. The first word after the command is the name, and a call with no name is refused with a usage line. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `resolve dns ptr`

The address is turned into its in-addr.arpa or ip6.arpa name before
the query. The cache holds the answer under that name, so show dns cache record \| limit name
takes it in that form.

Mode: read-only | Wire: `ze-resolve:dns-ptr`
Usage: `resolve dns ptr <ip-address>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `ip-address` | `string` | yes |  | IP address to reverse-look-up. | An IPv4 or IPv6 address in its usual text form. The resolver turns it into the reverse name itself, so pass the address and not the in-addr.arpa name. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `resolve dns txt`

Returns all TXT strings.

Mode: read-only | Wire: `ze-resolve:dns-txt`
Usage: `resolve dns txt <hostname>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `hostname` | `string` | yes |  | Hostname to look up. | A DNS name of 1 to 253 characters, which the router's own resolver queries. The first word after the command is the name, and a call with no name is refused with a usage line. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `resolve irr expand`

Recursively resolves nested AS-SET objects via WHOIS into a flat list. Useful
for building prefix filters from IRR data.

Mode: read-only | Wire: `ze-resolve:irr-expand`
Usage: `resolve irr expand`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `resolve irr prefix`

Expands the AS-SET, then returns every route/route6 object for each member
ASN. Use this to build or verify prefix filters.

Mode: read-only | Wire: `ze-resolve:irr-prefix`
Usage: `resolve irr prefix`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `resolve peeringdb as-set`

Feed the result into 'resolve irr expand' to get the full member list.

Mode: read-only | Wire: `ze-resolve:peeringdb-as-set`
Usage: `resolve peeringdb as-set <asn>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `asn` | `union` | yes |  | AS number. | The AS number in plain decimal or in asdot notation, which Ze parses to one 32-bit value before the query. A spelling that parses to no AS number is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `resolve peeringdb max-prefix`

Returns IPv4 and IPv6 prefix limits. Apply via the config editor.

Mode: read-only | Wire: `ze-resolve:peeringdb-max-prefix`
Usage: `resolve peeringdb max-prefix <asn>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `asn` | `union` | yes |  | AS number. | The AS number in plain decimal or in asdot notation, which Ze parses to one 32-bit value before the query. A spelling that parses to no AS number is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `resolve ping`

The target takes a hostname or an address, and it accepts a zone suffix such as
fe80::1%eth0. The source binds a local address and takes the same zone suffix.
The count runs from 1 to 100 and the payload size from 1 to 65507 bytes. 'show
ping' declares no source leaf and puts no upper bound on its count. The
do-not-fragment keyword is the same word, with the same two values, on both.

Mode: read-only | Wire: `ze-ping:resolve-ping`
Usage: `resolve ping <target> [source <source>] [count <count>] [size <size>] [do-not-fragment <honor-cache|bypass-cache>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `target` | `string` | yes |  | Host or IP address to ping. | The value follows the target keyword. A host name is resolved in either address family, and the family of the answer selects ICMPv4 or ICMPv6. |
| `source` | `string` |  |  | Source IP address to bind. | The value is a local IPv4 or IPv6 address, with an optional %zone, that Ze binds the echo socket to. Absent, the kernel picks the source. |
| `count` | `uint` |  |  | Number of echo requests. | Ze sends this many echo requests and waits 5 seconds for each reply. Absent, the value is 4. |
| `size` | `uint` |  |  | ICMP echo payload size in bytes. | Ze fills the payload to exactly this many bytes, with its marker copied into the front. Absent, Ze sends the small default payload. |
| `do-not-fragment` | `enum` |  | `honor-cache`, `bypass-cache` | Set the Don't Fragment bit; honor-cache obeys the cached path MTU, bypass-cache ignores it. | The keyword takes one of two values. honor-cache sets the Don't Fragment bit and honors the kernel's cached path MTU: a probe larger than the cached value is refused at send time, and a router's Fragmentation Needed answer updates the cache. bypass-cache sets the bit and ignores the cached value, so the probe is put on the wire at its full size. Absent, the kernel fragments a probe larger than the path, which is the behavior of before the keyword existed. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `resolve traceroute`

The options are source, max-hops, timeout and probes, each one a
keyword and a value, and do-not-fragment, a keyword with one of two values. max-hops is 1 to 64 and defaults to 30, probes is 1 to 10 and defaults
to 3, and timeout is 1s to 30s and defaults to 3s. The source also selects the address
family: a target name is resolved in the family of the source, and a target with no
address in that family is refused.

Mode: read-only | Wire: `ze-traceroute:resolve-traceroute`
Usage: `resolve traceroute <target> [source <source>] [max-hops <max-hops>] [timeout <timeout>] [probes <probes>] [do-not-fragment <honor-cache|bypass-cache>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `target` | `string` | yes |  | Host or IP address to trace to. | The value follows the target keyword. A host name is resolved in the family of the source, or in either family when no source is given, and a name with no address in that family is refused. |
| `source` | `string` |  |  | Source IP address to bind, whose family also selects the family the target is resolved in. | The value is a local IPv4 or IPv6 address, with an optional %zone, that Ze binds the probe socket to. Absent, the kernel picks the source. |
| `max-hops` | `uint` |  |  | Largest time-to-live to probe. | The trace stops early when the target answers. Absent, the value is 30. |
| `timeout` | `string` |  |  | Per-probe timeout, 1s to 30s, in Go duration syntax. | The value is the time Ze waits for one probe before it records a missing answer. Absent, the value is 3s. |
| `probes` | `uint` |  |  | Number of probes per hop. | Each probe at one time-to-live reports its own round-trip time. Absent, the value is 3. |
| `do-not-fragment` | `enum` |  | `honor-cache`, `bypass-cache` | Set the Don't Fragment bit; honor-cache obeys the cached path MTU, bypass-cache ignores it. | The keyword takes one of two values. honor-cache sets the Don't Fragment bit and honors the kernel's cached path MTU: a probe larger than the cached value is refused at send time, and a router's Fragmentation Needed answer updates the cache. bypass-cache sets the bit and ignores the cached value, so the probe is put on the wire at its full size. Absent, the kernel fragments a probe larger than the path, which is the behavior of before the keyword existed. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

## send

| Command | Mode | Description |
|---------|------|-------------|
| `send bgp blackhole` | daemon | Originate a blackhole route on demand. |
| `send bgp cached` | daemon | Send a cached UPDATE to the peers the selector matches. |
| `send bgp flowspec` | daemon | Originate a FlowSpec rule on demand (RFC 8955). |
| `send bgp raw` | daemon | Send raw bytes into a peer's TCP stream (dangerous). |
| `send bgp unicast` | daemon | Originate a unicast route on demand. |
| `send bgp update` | daemon | Send a pre-built BGP UPDATE to a peer. |
| `send bgp withdraw all` | daemon | Withdraw every on-demand announcement. |
| `send bgp withdraw id` | daemon | Withdraw one announcement by the id that show announcements reports. |
| `send bgp withdraw tag` | daemon | Withdraw the announcements carrying a tag. |

### `send bgp blackhole`

This command attaches the BLACKHOLE community itself, so
RFC 7999 Section 3.1 narrows the fan-out to the sessions that recorded the
agreement.

Mode: daemon | Wire: `ze-bgp:announce-blackhole`
Usage: `send bgp <selector> blackhole <prefix> [tag <key> <value>] [for <duration>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | \* for every peer, or an address, a peer name or an AS pattern | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, a comma-separated list of those, or \* for every peer. The message goes to each session the selector matches. |
| `prefix` | `string` | yes |  | Prefix to blackhole, in CIDR form | The value is an IPv4 or IPv6 prefix with its length, such as 192.0.2.1/32. The address family of the route follows from the prefix. A value that is not a prefix is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `for`, `tag`

### `send bgp cached`

The ID leaf accepts a comma-separated list, and the selector applies to each
ID in that list. The command sends a message the cache already holds, so it names what
goes on the wire and not the act of sending it.

Mode: daemon | Wire: `ze-bgp:cache-forward`
Usage: `send bgp <selector> cached <id>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | \* for every peer, or an address, a peer name or an AS pattern | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, a comma-separated list of those, or \* for every peer. The message goes to each session the selector matches. |
| `id` | `string` | yes |  | Cache entry ID, or a comma-separated list of IDs. | One decimal cache entry ID, as show cache lists it, or several joined by commas. A comma-separated value runs the action once for each ID and reports a failure for each ID that is not in the cache. A value that is not a decimal number is refused as an invalid cache id. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `send bgp flowspec`

The match components come from ze-flowspec-cmd, which
augments this container. They are the FlowSpec codec vocabulary, and the plugin
that owns it declares them, so this module never restates another plugin's
words. An augmented container carries no declaration order, so the components
sort by name and land in front of the action and the options declared here.

Mode: daemon | Wire: `ze-bgp:announce-flowspec`
Usage: `send bgp <selector> flowspec [destination-ipv4 <prefix> ...] [destination-ipv6 <prefix> ...] [destination-port <value> ...] [dscp <value> ...] [flow-label <value> ...] [fragment <value> ...] [icmp-code <value> ...] [icmp-type <value> ...] [next-header <value> ...] [packet-length <value> ...] [port <value> ...] [protocol <value> ...] [rd <value>] [source-ipv4 <prefix> ...] [source-ipv6 <prefix> ...] [source-port <value> ...] [tcp-flags <value> ...] [traffic-class <value> ...] (community <value>|rate-limit <bytes-per-second>|discard) [tag <key> <value>] [for <duration>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | \* for every peer, or an address, a peer name or an AS pattern | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, a comma-separated list of those, or \* for every peer. The message goes to each session the selector matches. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `community`, `destination-ipv4`, `destination-ipv6`, `destination-port`, `discard`, `dscp`, `flow-label`, `for`, `fragment`, `icmp-code`, `icmp-type`, `next-header`, `packet-length`, `port`, `protocol`, `rate-limit`, `rd`, `source-ipv4`, `source-ipv6`, `source-port`, `tag`, `tcp-flags`, `traffic-class`

### `send bgp raw`

Injects arbitrary bytes with no BGP framing and no validation. It is for
conformance testing and fuzzing only, and it will break the session if it is used
carelessly. With a type keyword ze writes the marker and the header, and the data carries
the message body alone. Without a type keyword the data carries the whole packet, marker
and header included.

Mode: daemon | Wire: `ze-bgp:peer-raw`
Usage: `send bgp <selector> raw <hex|b64> <data> [type <open|update|notification|keepalive|route-refresh>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | \* for every peer, or an address, a peer name or an AS pattern | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, a comma-separated list of those, or \* for every peer. The message goes to each session the selector matches. |
| `encoding` | `enum` | yes | `hex`, `b64` | How the data below is encoded. | The word is required and it is typed before the data. Ze decodes the data with it, and data the decoder refuses is an error. |
| `data` | `string` | yes |  | The bytes to send, in the encoding above. | The value is one token, the octets in the encoding named before it. With a type keyword after it, the octets are the message body alone. Without one, they are the whole packet, marker and header included. |
| `type` | `enum` |  | `open`, `update`, `notification`, `keepalive`, `route-refresh` | The BGP message type ze writes a header for. | The word is optional and any other word there is refused. With it, Ze writes the 16-byte marker and the length and type fields, and the data is the body. Absent, the data is sent as it is. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `send bgp unicast`

The address family follows the prefix, so it is ipv4 unicast or ipv6
unicast. The ORIGIN is IGP, and the next hop is this router unless next-hop names one.

Mode: daemon | Wire: `ze-bgp:announce-unicast`
Usage: `send bgp <selector> unicast <prefix> [next-hop <address>] [community <value> ...] [tag <key> <value>] [for <duration>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | \* for every peer, or an address, a peer name or an AS pattern | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, a comma-separated list of those, or \* for every peer. The message goes to each session the selector matches. |
| `prefix` | `string` | yes |  | Prefix to originate, in CIDR form | The value is an IPv4 or IPv6 prefix with its length, such as 192.0.2.0/24. The address family of the route follows from the prefix. A value that is not a prefix is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `community`, `for`, `next-hop`, `tag`

### `send bgp update`

The encoding word says how the rest of the line is read. text is the
route syntax docs/architecture/api/update-syntax.md states, hex and b64 are wire octets, and
cursor replays a stored position. 'show bgp encode' builds a hex payload. The tokens after
the encoding word are that encoding's own grammar, and this model states the encoding
alone.

Mode: daemon | Wire: `ze-bgp:peer-update`
Usage: `send bgp <selector> update <text|hex|b64|cursor>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | \* for every peer, or an address, a peer name or an AS pattern | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, a comma-separated list of those, or \* for every peer. The message goes to each session the selector matches. |
| `encoding` | `enum` | yes | `text`, `hex`, `b64`, `cursor` | How the tokens after this word are read. | The word is required and any other word there is refused before the handler runs. hex and b64 keep the structure of text with the octets in place of the words. cursor keeps the attributes of the last command per process and peer, so a later command names only what changed, and 'cursor done' clears them. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `send bgp withdraw all`

The selector typed after bgp decides the scope: name a
peer to withdraw only the announcements made to it, or \* for every one.

Mode: daemon | Wire: `ze-bgp:withdraw-all`
Usage: `send bgp <selector> withdraw all`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | \* for every peer, or an address, a peer name or an AS pattern | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, a comma-separated list of those, or \* for every peer. The message goes to each session the selector matches. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `send bgp withdraw id`

Only a tagged announcement carries an id. The withdraw acts
only when the selector typed after bgp is the one the announcement was made with, compared as
text.

Mode: daemon | Wire: `ze-bgp:withdraw-id`
Usage: `send bgp <selector> withdraw id <id>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | \* for every peer, or an address, a peer name or an AS pattern | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, a comma-separated list of those, or \* for every peer. The message goes to each session the selector matches. |
| `id` | `string` | yes |  | Announcement id, as show announcements reports it | The value is the whole number show announcements reports in its id column. A value that is not a number is refused, and an id that names no announcement of the selector answers 'not found'. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `send bgp withdraw tag`

A key of \* withdraws every tagged announcement. An absent
value withdraws every value of the key.

Mode: daemon | Wire: `ze-bgp:withdraw-tag`
Usage: `send bgp <selector> withdraw tag <key> [value <value>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | \* for every peer, or an address, a peer name or an AS pattern | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, a comma-separated list of those, or \* for every peer. The message goes to each session the selector matches. |
| `key` | `string` | yes |  | Tag key, or \* for every tagged announcement | The value is the key an announcement was made with, compared as text. Ze withdraws each announcement made to the selector that carries it. A key of \* withdraws every tagged announcement made to the selector. |
| `value` | `string` |  |  | Tag value, or every value of the key when absent | The value is the tag value an announcement was made with, compared as text. With it, Ze withdraws the announcements under the key that carry this value alone. Absent, or \*, every value of the key is withdrawn. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

## set

| Command | Mode | Description |
|---------|------|-------------|
| `set debug active name` | daemon, offline | Load a named debug profile and apply it to the running daemon. |
| `set debug module` | daemon, offline | Enable debug output for one subsystem. |
| `set debug profile name` | daemon, offline | Save the current debug state as a named profile. |
| `set debug timeout` | daemon, offline | Set how long debug output stays enabled. |
| `set sysctl` | daemon | Set a transient sysctl value |
| `set system file-descriptors` | daemon | Raise the file descriptor limit for the daemon process. |

### `set debug active name`

The named profile becomes the live state and the default slot is not
overwritten, so a restart returns the daemon to the default profile rather than to this one.

Mode: daemon, offline | Wire: `ze-debug:set-active-name`
Usage: `set debug active name <profile-name>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `profile-name` | `string` | yes |  | Profile name. | A stored profile, as show debug profile lists it. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `set debug module`

The bare command enables the subsystem at its default level. A level, a
flag or a scope narrows what the subsystem writes. The profile is saved and applied.

Mode: daemon, offline | Wire: `ze-debug:set-module`
Usage: `set debug module <module-name> [level <level>] [flag <flag>] [scope <kind> <value>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `module-name` | `string` | yes |  | Subsystem name. | The subsystem name, as show debug lists it. A name holding a slash is refused. |
| `level` | `string` |  |  | Log level for the subsystem. | One of disabled, debug, info, warn or error. Any other word is refused. |
| `flag` | `string` |  |  | Debug flag to enable. | A flag the subsystem declares. A flag it does not declare is refused and the valid flags are listed. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `scope`

### `set debug profile name`

It copies what the daemon is writing now into a named slot. The default
slot is left as it is, so saving a profile does not change what the running daemon logs.

Mode: daemon, offline | Wire: `ze-debug:set-profile-name`
Usage: `set debug profile name <profile-name>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `profile-name` | `string` | yes |  | Profile name. | The slot the current state is saved under. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `set debug timeout`

The duration is written as 30m, 1h or 90s. Seconds are rounded up to
minutes, the longest accepted value is 24h, and zero disables the timer.

Mode: daemon, offline | Wire: `ze-debug:set-timeout`
Usage: `set debug timeout <duration>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `duration` | `string` | yes |  | How long debug stays enabled. | A duration such as 30m, 1h, 90s or 0. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `set sysctl`

Mode: daemon
Usage: `set sysctl <key> <value>`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `set system file-descriptors`

Pass a number or 'max' to go to the hard limit. Takes effect immediately.
Check current limits with 'show system file-descriptors'.

Mode: daemon | Wire: `ze-host:set-system-file-descriptors`
Usage: `set system file-descriptors [limit <limit|max>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `limit` | `union` |  | `max` | New limit or max for hard limit. | The value is the new soft limit on open descriptors, a count from 1 up to the hard limit, or the word max. Ze sets it with setrlimit and reports the previous, the current and the hard limit. Zero, or a count above the hard limit, is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

## show

| Command | Mode | Description |
|---------|------|-------------|
| `show aaa accounting` | read-only | Show AAA accounting counters and any dropped records. |
| `show agent context` | read-only, offline | Show what an agent session is told about this Ze. |
| `show agent skill` | read-only, offline | Show whether the ze skill is set up for each agent harness. |
| `show announcements` | read-only | List active on-demand announcements. |
| `show anomaly detect` | read-only | Show the recent behavioral anomaly incidents. |
| `show anomaly observe` | read-only | Show the behavioral anomaly incident lifecycle, newest first. |
| `show anomaly shape` | read-only | Show the shadow-first anomaly responder status. |
| `show arp` | read-only | Show the IPv4 ARP table (shortcut for 'show neighbor ipv4'). |
| `show as112` | read-only | AS112 node status. |
| `show audit` | read-only | Show who did what and when on this box. |
| `show bfd profile` | read-only | Show BFD timer profiles with effective values. |
| `show bfd session address` | read-only | Show full detail for one BFD session. |
| `show bfd sessions` | read-only | List all active BFD sessions. |
| `show bgp` | read-only | BGP peers, sessions, RIB, and protocol tools. |
| `show bgp decode` | read-only, offline | Decode a hex-encoded BGP message into readable JSON. |
| `show bgp encode` | read-only, offline | Turn a route announcement into wire-format hex. |
| `show bgp healthcheck` | read-only | Show healthcheck probe status |
| `show bgp irr` | read-only | Show IRR filter status and prefix lists. |
| `show bgp irr check` | read-only | Check if a prefix is accepted by the IRR filter. |
| `show bgp reject-asn` | read-only | Show reject-asn lists. |
| `show bgp reject-asn known transit-free` | read-only | Print the curated transit-free ASNs as a config block. |
| `show bgp rib` | read-only | Query routes, best paths, status, and Adj-RIB-In views in the BGP RIB. |
| `show bgp rib rpf` | read-only | Reverse-path forwarding lookup in the Loc-RIB. |
| `show bgp rpki` | read-only | Show RPKI validation counters, actions, and RTR cache servers |
| `show bgp rs` | read-only | Show route server status and peer states |
| `show bgp update-delay` | read-only | Show the startup convergence hold and what it waits for. |
| `show bmp collectors` | read-only | Show BMP collector connection status. |
| `show bmp peers` | read-only | Show BGP peers as seen through BMP monitoring. |
| `show bmp rib` | read-only | Show routes received via BMP monitoring sessions. |
| `show bmp sessions` | read-only | Show active BMP receiver sessions. |
| `show cache` | read-only | List the cached BGP UPDATE message IDs. |
| `show capture` | read-only | Show captured control-plane messages. |
| `show capture interface` | read-only | Capture live packets on an interface (like tcpdump). |
| `show capture raw` | read-only | Control raw byte capture for protocol debugging. |
| `show class-of-service` | read-only | Show each class-of-service profile with its ingress and egress marking maps. |
| `show command catalog` | read-only | List every command this binary carries with its summary. |
| `show command complete` | read-only | Get tab-completion candidates for a partial command. |
| `show command help` | read-only | Show usage and arguments for a specific command. |
| `show command list` | read-only | List every command the daemon knows about. |
| `show command reference` | read-only | Print the agent reference this binary builds from its own registries. |
| `show config activate` | read-only, offline | Return a detached file transformed by one activate command. |
| `show config artifact check` | read-only | Check a private artifact or binary source. |
| `show config artifact config list` | read-only | List artifact configuration records. |
| `show config artifact diff` | read-only | Compare artifact configurations or a revision. |
| `show config artifact history` | read-only | List artifact configuration history. |
| `show config artifact info` | read-only | Inspect one private artifact inventory. |
| `show config artifact key list` | read-only | List raw artifact keys. |
| `show config artifact list` | read-only | List private uploaded artifacts. |
| `show config artifact source` | read-only | Inspect masked committed configuration source. |
| `show config artifact transfer read` | read-only | Read one bounded immutable snapshot chunk. |
| `show config cat` | read-only, offline | Print the full text of one stored configuration snapshot. |
| `show config deactivate` | read-only, offline | Return a detached file transformed by one deactivate command. |
| `show config diff` | read-only, offline | Compare two configuration versions side by side. |
| `show config dump` | read-only, offline | Show the fully resolved configuration tree of a file. |
| `show config environment-validation` | read-only, offline | Check environment values the answering process cannot use. |
| `show config fix-plan` | read-only, offline | Plan configuration repairs without applying them. |
| `show config fmt` | read-only, offline | Pretty-print the configuration with consistent formatting. |
| `show config graph` | read-only, offline | Show how components and peers depend on each other, as JSON. |
| `show config history` | read-only, offline | List available configuration rollback points. |
| `show config list` | read-only, offline | List all configuration files stored in the database. |
| `show config migrate` | read-only, offline | Convert a configuration file between its two written forms. |
| `show config replace` | read-only, offline | Return a validated detached replacement of a file. |
| `show config running` | read-only | Show the configuration the running daemon applied. |
| `show config set` | read-only, offline | Return a detached file transformed by one set command. |
| `show config source` | read-only, offline | Display a file's masked source tree at an optional path. |
| `show config supplied activate` | read-only, offline | Transform detached configuration with one activate command. |
| `show config supplied completion` | read-only, offline | Complete literal editing input against supplied configuration. |
| `show config supplied deactivate` | read-only, offline | Transform detached configuration with one deactivate command. |
| `show config supplied diff` | read-only, offline | Compare two supplied configurations with secrets masked. |
| `show config supplied dump` | read-only, offline | Show the resolved tree from supplied configuration bytes. |
| `show config supplied fix-plan` | read-only, offline | Plan repairs for supplied configuration without applying them. |
| `show config supplied fmt` | read-only, offline | Format supplied configuration without writing a file. |
| `show config supplied graph` | read-only, offline | Show dependencies from supplied configuration bytes. |
| `show config supplied migrate` | read-only, offline | Convert supplied configuration between its two written forms. |
| `show config supplied replace` | read-only, offline | Validate and serialize a detached configuration replacement. |
| `show config supplied set` | read-only, offline | Transform detached configuration with one set command. |
| `show config supplied source` | read-only, offline | Read the masked source tree at an optional path. |
| `show config supplied validation` | read-only, offline | Validate supplied configuration without applying it. |
| `show config validation` | read-only, offline | Check a config for errors without applying it. |
| `show container image list` | read-only | Show the images in the store and the fetches in flight. |
| `show container list` | read-only | Show every configured container, its state and the image it runs. |
| `show container store` | read-only | Show the image store's place, its space and its layers. |
| `show container volume list` | read-only | Show the stored volumes, their size and their use. |
| `show crashes` | read-only | View saved crash reports, and whether kernel capture is armed. |
| `show data cat` | read-only, offline | Print the value of one storage key. |
| `show data check` | read-only, offline | Check the integrity of the store's entries and config history. |
| `show data encode` | read-only, offline | Encode supplied bytes as a ZeFS frame, header or checksum. |
| `show data list` | read-only, offline | List the keys in the selected store. |
| `show data registered` | read-only, offline | List the key patterns registered by all subsystems. |
| `show ddos flowspec` | read-only | Show the upstream FlowSpec and RTBH DDoS mitigation status. |
| `show ddos incidents` | read-only | Show the recent DDoS incident ring (newest first). |
| `show ddos local` | read-only | Show the on-host DDoS mitigation status. |
| `show ddos status` | read-only | Show the DDoS observation status. |
| `show debug` | read-only | Show live debug state from the running daemon. |
| `show debug profile` | read-only, offline | Show stored debug profiles, one by name, or one filtered to a module subtree. |
| `show diagnostic` | read-only, offline | Explain one diagnostic code Ze printed. |
| `show dns cache list` | read-only | List all non-expired DNS cache entries, sorted by shortest TTL first. |
| `show dns cache record` | read-only | Show DNS cache entries for one record name. |
| `show dns cache stats` | read-only | Show the DNS cache hit, miss, eviction, expiry, and hit-rate counters. |
| `show dns lookup` | read-only | Look up a DNS name from the router. |
| `show dns resolver` | read-only | LAN DNS resolver status, cache and counters. |
| `show doctor` | read-only | Check if this box is ready to run Ze. |
| `show ecmp-groups` | read-only | Show each prefix the system RIB holds equal-cost paths for, whether or not Ze programs them. |
| `show env get` | read-only, offline | Show one environment variable in detail. |
| `show env list` | read-only, offline | List all Ze environment variables with their current values. |
| `show env registered` | read-only, offline | List every registered environment variable with metadata. |
| `show errors` | read-only | Show recent errors across all subsystems, newest first. |
| `show event delivery` | read-only | Show which peers feed which bus participants. |
| `show event list` | read-only | List every event type you can subscribe to. |
| `show event namespaces` | read-only | List all event namespaces and how many events each has logged. |
| `show event recent` | read-only | Show recent events, newest first. |
| `show exabgp migration config` | read-only, offline | Convert supplied ExaBGP configuration to Ze configuration. |
| `show exabgp migration environment` | read-only, offline | Convert supplied ExaBGP INI environment to Ze configuration. |
| `show fib dummy` | read-only | Show the routes fib-dummy holds and programs nowhere. |
| `show fib dummy counters` | read-only | Show the route and label counters fib-dummy holds and programs nowhere. |
| `show fib kernel` | read-only | Show the routes this backend programmed into the Linux forwarding table. |
| `show fib p4` | read-only | Show the routes this backend programmed into the P4 forwarding pipeline. |
| `show fib vpp` | read-only | Show the routes this backend programmed into the VPP forwarding table. |
| `show firewall domain-group` | read-only | Show what each configured domain group's DNS names resolve to. |
| `show firewall group` | read-only | Show members of a firewall address/port group. |
| `show firewall irr` | read-only | Show the IRR lists the firewall enforces. |
| `show firewall irr prefix` | read-only | Show the prefixes the firewall enforces for configured references. |
| `show firewall ruleset` | read-only | Show live firewall rulesets with per-term counters. |
| `show firewall trace` | read-only | Trace a synthetic packet through applied firewall rules. |
| `show fleet alarm` | read-only | Show open hub-derived fleet alarms. |
| `show fleet alarm history` | read-only | Show retained alarm history for one managed device (use \| limit name \<name\>). |
| `show fleet audit` | read-only | Show centralized fleet audit log entries. |
| `show fleet device` | read-only | Show one managed device by name (use \| limit name \<name\>). |
| `show fleet device health` | read-only | Show one managed device's reported component health (use \| limit name \<name\>). |
| `show fleet device inventory` | read-only | Show one managed device's reported inventory (use \| limit name \<name\>). |
| `show fleet devices` | read-only | List the hub's managed devices. |
| `show fleet divergence` | read-only, offline | What differs for a managed client that holds (use \| limit name \<client\>). |
| `show fleet divergence list` | read-only, offline | The managed clients that hold, and what the hub keeps for each. |
| `show fleet health` | read-only | Show aggregated component health across declared managed devices. |
| `show fleet sample latest` | read-only | Show the latest metric observations reported by managed devices. |
| `show fleet sample series` | read-only | Show metric history time series for managed devices. |
| `show fleet sample storage` | read-only | Show hub metric history storage usage and retention. |
| `show fleet status` | read-only, offline | Whether this device follows a hub and matches its last configuration. |
| `show flow export` | read-only | Show flow export (NetFlow/IPFIX) collector status. |
| `show flow recent` | read-only | Show recent conntrack flow records from the bounded recent-flow ring. |
| `show geodns` | read-only | Show the GeoDNS server status. |
| `show gnmi` | read-only | Show whether the gNMI server is running and how it is configured. |
| `show health` | read-only | Show the health of every component and the overall status of this box. |
| `show host` | read-only | Hardware inventory for this box. |
| `show host all` | read-only | Show the full hardware inventory in one shot. |
| `show host cpu` | read-only | Show what CPUs are in this box. |
| `show host dmi` | read-only | Show the box's identity from SMBIOS/DMI. |
| `show host kernel` | read-only | Show the running kernel version and boot parameters. |
| `show host memory` | read-only | Show installed memory and ECC health. |
| `show host nic` | read-only | Show physical NICs installed in this box. |
| `show host platform` | read-only | Show platform capabilities and constraints. |
| `show host storage` | read-only | Show storage devices attached to this box. |
| `show host thermal` | read-only | Show temperature sensors and thermal throttle events. |
| `show host trend` | read-only | Show host resources heading for exhaustion. |
| `show interface` | read-only, offline | Show network interfaces on this box. |
| `show interface brief` | read-only | One-line summary per interface: name, state, IP, and MTU. |
| `show interface counters` | read-only | Show interface Rx and Tx counters. |
| `show interface delegated-prefix` | read-only | Show the /64 each LAN unit takes from a delegated prefix, and its source. |
| `show interface errors` | read-only | Show interfaces that have errors or drops. |
| `show interface pppoe-client` | read-only | Show PPPoE client sessions, the DNS servers they learned and their delegated prefixes. |
| `show interface rate` | read-only | Show per-second traffic rates on your interfaces. |
| `show interface scan` | read-only | Discover and classify all OS interfaces. |
| `show irr` | read-only | Show the stored IRR datasets and their refresh schedule. |
| `show isis database` | read-only | Show the IS-IS link-state database. |
| `show isis database detail` | read-only | Show the IS-IS link-state database with TLV detail. |
| `show isis hostname` | read-only | Show the IS-IS dynamic-hostname mapping (RFC 5301). |
| `show isis interface` | read-only | Show IS-IS-enabled circuits. |
| `show isis neighbor` | read-only | Show IS-IS adjacencies. |
| `show isis route` | read-only | Show IS-IS-computed routes. |
| `show isis route ipv6` | read-only | Show IS-IS-computed IPv6 routes (RFC 5308). |
| `show isis spf-log` | read-only | Show recent IS-IS SPF runs. |
| `show l2tp` | read-only | L2TP tunnel, session, and subscriber state. |
| `show l2tp config` | read-only | Show the resolved L2TP configuration. |
| `show l2tp cqm` | read-only | Show subscriber line quality (CQM latency buckets). |
| `show l2tp echo` | read-only | Show LCP echo health for a subscriber session. |
| `show l2tp health` | read-only | Find your worst L2TP sessions at a glance. |
| `show l2tp listeners` | read-only | Show which UDP sockets are listening for L2TP. |
| `show l2tp observer` | read-only | Show recent events for a session (narrow with \| limit id \<id\>). |
| `show l2tp observer all` | read-only | Summarize all current event rings. |
| `show l2tp pool` | read-only | Show the IPv4 and IPv6 subscriber address pools and what each has allocated. |
| `show l2tp reliable` | read-only | Show the reliable transport window for a tunnel. |
| `show l2tp session` | read-only | Show full detail for one L2TP session (narrow with \| limit id \<id\>). |
| `show l2tp session history` | read-only | Show state transitions for one L2TP session (narrow with \| limit id \<id\>). |
| `show l2tp session traffic` | read-only | Show traffic counters for subscriber PPP interfaces (narrow with \| limit id \<id\>). |
| `show l2tp sessions` | read-only | List all active L2TP sessions. |
| `show l2tp shaper` | read-only | Show each shaped subscriber session with its download and upload rate. |
| `show l2tp statistics` | read-only | Show aggregate L2TP protocol counters. |
| `show l2tp tunnel` | read-only | Show full detail for one L2TP tunnel (narrow with \| limit id \<id\>). |
| `show l2tp tunnel history` | read-only | Show state transitions for a tunnel over time. |
| `show l2tp tunnels` | read-only | List all active L2TP tunnels. |
| `show ldp binding` | read-only | Show LDP FEC-to-label bindings. |
| `show ldp neighbor` | read-only | Show LDP neighbors and their session state. |
| `show log levels` | read-only | Show what log level each subsystem is using. |
| `show log recent` | read-only | Show recent log entries from the in-memory ring. |
| `show metrics` | read-only | Query Prometheus metrics, optionally narrowed by label or \| limit name. |
| `show metrics list` | read-only | List all registered metric names (no values). |
| `show metrics pool` | read-only | Show attribute pool memory usage and dedup efficiency. |
| `show metrics values` | read-only | Dump all metrics in Prometheus text format. |
| `show mpls forwarding` | read-only | Show MPLS forwarding entries installed in the data plane. |
| `show mtu` | read-only | Measure path MTU and size IPsec and non-IPsec tunnels. |
| `show neighbor` | read-only | Show the ARP and neighbor discovery table. |
| `show nexthop-table` | read-only | Show each next hop the resolver tracks and the direct next hop it resolves to. |
| `show ospf` | read-only | Show the OSPFv2 process summary (RFC 2328). |
| `show ospf border-routers` | read-only | Show routes to OSPF area-border and AS-boundary routers. |
| `show ospf database` | read-only | Show the OSPF link-state database. |
| `show ospf database asbr-summary` | read-only | Show only ASBR-Summary-LSAs (Type 4). |
| `show ospf database external` | read-only | Show only AS-external-LSAs (Type 5). |
| `show ospf database network` | read-only | Show only Network-LSAs (Type 2). |
| `show ospf database nssa-external` | read-only | Show only NSSA-external-LSAs (Type 7, RFC 3101). |
| `show ospf database opaque-area` | read-only | Show only area-scope opaque-LSAs (Type 10, RFC 5250). |
| `show ospf database opaque-area detail` | read-only | Decode each area-scope opaque LSA body (RFC 5250). |
| `show ospf database opaque-as` | read-only | Show only AS-scope opaque-LSAs (Type 11, RFC 5250). |
| `show ospf database opaque-as detail` | read-only | Decode each AS-scope opaque LSA body (RFC 5250). |
| `show ospf database opaque-link` | read-only | Show only link-local opaque-LSAs (Type 9, RFC 5250). |
| `show ospf database opaque-link detail` | read-only | Decode each link-local opaque LSA body (RFC 5250). |
| `show ospf database router` | read-only | Show only Router-LSAs (Type 1). |
| `show ospf database router-information` | read-only | Show the Router Information LSAs (RFC 7770) for both address families. |
| `show ospf database summary` | read-only | Show only Summary-LSAs (Type 3, inter-area network). |
| `show ospf graceful-restart` | read-only | Show OSPFv2 (IPv4) Graceful Restart state (RFC 3623). |
| `show ospf instance` | read-only | Show the configured OSPFv2 instances (RFC 6549 Multi-Instance). |
| `show ospf interface` | read-only | Show OSPF-enabled interfaces. |
| `show ospf interface detail` | read-only | Show the full per-interface state (spec-ospf-ext-14). |
| `show ospf ipv6` | read-only | Show the OSPFv3 (IPv6) address-family instances (RFC 5838). |
| `show ospf ipv6 database` | read-only | Show the OSPFv3 (IPv6) link-state database with each native scope-aware LSA decoded (RFC 5340). |
| `show ospf ipv6 database detail` | read-only | Decode every OSPFv3 LSA body with its scope-aware header (RFC 5340 section A.4.2.1). |
| `show ospf ipv6 database extended` | read-only | Show the extended OSPFv3 LSAs (RFC 8362). |
| `show ospf ipv6 database router detail` | read-only | Decode each OSPFv3 Router-LSA body. |
| `show ospf ipv6 database router-information` | read-only | Show the OSPFv3 Router Information LSAs (RFC 7770). |
| `show ospf ipv6 database scope area` | read-only | Show only area-scope (S2/S1 = 01) LSAs. |
| `show ospf ipv6 database scope as` | read-only | Show only AS-scope (S2/S1 = 10) LSAs. |
| `show ospf ipv6 database scope link` | read-only | Show only link-local (S2/S1 = 00) LSAs, including the per-interface Link-LSA store. |
| `show ospf ipv6 database segment-routing` | read-only | Summarise the OSPFv3 Segment Routing content (RFC 8666) carried in the RI and extended LSAs. |
| `show ospf ipv6 graceful-restart` | read-only | Show OSPFv3 (IPv6) Graceful Restart state (RFC 5187). |
| `show ospf ipv6 instance` | read-only | Enumerate the active OSPFv3 address-family instances (RFC 5838 section 2). |
| `show ospf ipv6 interface` | read-only | Show OSPFv3 (IPv6-family) interfaces and their RFC 4552 IPsec status. |
| `show ospf ipv6 interface detail` | read-only | Show the full per-interface OSPFv3 state (spec-ospf-ext-14). |
| `show ospf ipv6 neighbor` | read-only | Show the OSPFv3 (IPv6) neighbors. |
| `show ospf ipv6 neighbor detail` | read-only | Show the full per-neighbor OSPFv3 state (spec-ospf-ext-14). |
| `show ospf ipv6 route` | read-only | Show the OSPFv3-computed routes of every address family (RFC 5838). |
| `show ospf ipv6 segment-routing` | read-only | Show OSPFv3 (IPv6) Segment Routing state (RFC 8666). |
| `show ospf ipv6 spf` | read-only | Show the OSPFv3 (IPv6) per-area SPF run history. |
| `show ospf ipv6 spf detail` | read-only | Explain why each OSPFv3 route won (spec-ospf-ext-14), AF/Instance-ID tagged. |
| `show ospf ldp-sync` | read-only | Show OSPF LDP-IGP synchronization state (RFC 5443, RFC 6138). |
| `show ospf neighbor` | read-only | Show OSPF neighbors. |
| `show ospf neighbor detail` | read-only | Show the full per-neighbor state (spec-ospf-ext-14). |
| `show ospf route` | read-only | Show OSPF-computed routes. |
| `show ospf route fast-reroute` | read-only | Show OSPF fast-reroute (LFA / TI-LFA) backups (RFC 5286). |
| `show ospf segment-routing` | read-only | Show OSPFv2 (IPv4) Segment Routing state (RFC 8665). |
| `show ospf spf` | read-only | Show recent OSPF SPF runs. |
| `show ospf spf detail` | read-only | Explain why each route won the SPF calculation (spec-ospf-ext-14). |
| `show ospf te-database` | read-only | Show the OSPF Traffic Engineering Database (RFC 3630 / RFC 5392). |
| `show ospf virtual-links` | read-only | Show OSPF virtual links (RFC 2328 section 15). |
| `show ping` | read-only, offline | Ping a target from the router itself. |
| `show pki certificate` | read-only | Inspect a specific certificate in detail or export forms (narrow with \| limit name \<name\>). |
| `show pki certificate bundle pem` | read-only | Export certificate, intermediates and private key as PEM (use \| limit name \<name\>). |
| `show pki certificate fingerprint` | read-only | Show a certificate's hash to verify its identity (use \| limit name \<name\>). |
| `show pki certificate pem` | read-only | Export a certificate and its intermediates as PEM (use \| limit name \<name\>). |
| `show pki certificates` | read-only | List all loaded certificates with expiry dates. |
| `show pki local-ca pem` | read-only | Export the root certificate of the local certificate authority as PEM. |
| `show plugin conformance run` | read-only, offline | Start a program in declare mode and check it behaves as a plugin. |
| `show plugin declarations` | read-only, offline | Show what each plugin declares about its command surface. |
| `show plugin declarations config` | read-only, offline | Read the plugin blocks of a config file as well. |
| `show plugin list` | read-only, offline | List the plugins compiled into this binary. |
| `show policy chain` | read-only | Show the effective filter chain for peers. |
| `show policy list` | read-only | List all available filter types and named instances. |
| `show policy routes` | read-only | Show policy-based routing rules. |
| `show policy test` | read-only | Dry-run a BGP UPDATE through a policy chain (read-only, safe). |
| `show pppoe` | read-only | PPPoE session and protocol state. |
| `show pppoe interfaces` | read-only | Show which interfaces are accepting PPPoE sessions. |
| `show pppoe session` | read-only | Show full detail for one PPPoE session (narrow with \| limit id \<id\>). |
| `show pppoe sessions` | read-only | List all active PPPoE sessions. |
| `show pppoe statistics` | read-only | Show PPPoE protocol message counters. |
| `show probe-round` | read-only | Run a parallel traceroute probe round to a target. |
| `show resolve rir` | read-only | Show which Regional Internet Registry holds an AS number. |
| `show rib` | read-only | Show each route the system RIB holds, with its family, next hop, protocol and equal-cost paths. |
| `show rib candidates` | read-only | Show every path each protocol offered the Loc-RIB, hidden ones included, with the import chain that hid each. |
| `show route` | read-only | Show the kernel routing table. |
| `show route lookup` | read-only | Look up which route the kernel would use for a given IP. |
| `show rr peers` | read-only | Show route reflector client peers. |
| `show rr status` | read-only | Show whether the route reflector is active. |
| `show rsvp-te fast-reroute` | read-only | Show RSVP-TE Fast Reroute (RFC 4090) protection state. |
| `show rsvp-te interface` | read-only | Show RSVP-TE bandwidth allocation per interface. |
| `show rsvp-te lsp` | read-only | Show RSVP-TE label-switched paths. |
| `show rsvp-te session` | read-only | Show each signaling session with its LSP state, role, bandwidth and labels. |
| `show rsvp-te tunnel` | read-only | Show configured RSVP-TE tunnels and their current state. |
| `show runtime memory` | read-only | Show the Go runtime allocator memory stats. |
| `show schema events` | read-only, offline | List all notification types defined in YANG API modules. |
| `show schema handlers` | read-only, offline | Show which handler serves each YANG module. |
| `show schema list` | read-only, offline | List all YANG schemas loaded by the daemon. |
| `show schema methods` | read-only, offline | List all RPC methods defined in YANG API modules. |
| `show schema protocol` | read-only, offline | Show the wire protocol version and format details. |
| `show secret decode` | read-only, offline | Decode a supplied $9$ value to its plaintext. |
| `show secret encode` | read-only, offline | Encode a supplied private value in the reversible $9$ form. |
| `show skill` | read-only, offline | Fetch one bundled agent skill narrowed with \| limit name \<name\>. |
| `show skills` | read-only, offline | List the agent skills this binary carries. |
| `show static` | read-only | Show static routes defined in the configuration. |
| `show status` | read-only | Show process status, uptime, and resource usage. |
| `show storage smart` | read-only | Show disk health via SMART data. |
| `show subscriber` | read-only | Show subscriber sessions (narrow with \| limit id \<id\>, full detail with \| extensive). |
| `show sysctl` | read-only | Show all active sysctl keys with source and persistence |
| `show sysctl key` | read-only | Show detail for one sysctl key |
| `show sysctl keys` | read-only | List all known sysctl keys with descriptions |
| `show sysctl profile` | read-only | Show detail for one sysctl profile |
| `show sysctl profiles` | read-only | List all registered sysctl profiles |
| `show system bad-packets` | read-only | Show recently captured malformed or offending wire packets. |
| `show system conntrack` | read-only | Show the kernel connection tracking table. |
| `show system cpu` | read-only | Show CPU utilization context for the daemon. |
| `show system date` | read-only | Show the daemon's current wall-clock time and timezone. |
| `show system dns` | read-only | Learned DNS resolvers and each consumer's dns-source selection. |
| `show system drift` | read-only | Check intended state against live dataplane state for drift. |
| `show system file-descriptors` | read-only | Show how many file descriptors the daemon has open. |
| `show system goroutines` | read-only | Dump goroutine stacks for debugging hangs or deadlocks. |
| `show system kernel-log` | read-only | Show kernel log messages (dmesg-style). |
| `show system memory` | read-only | Show how much memory the daemon is using, from the OS's view. |
| `show system ntp` | read-only | NTP clock synchronization status. |
| `show system ntp peers` | read-only | Show NTP peers with offset, RTT, stratum, and reachability. |
| `show system platform` | read-only | Show what kind of platform the daemon is running on. |
| `show system profile` | read-only | Capture a runtime profile for performance analysis. |
| `show system reload history` | read-only | Show recent configuration reload transactions and per-plugin timings. |
| `show system reload status` | read-only | Show how many config reloads the daemon has processed. |
| `show system sockets` | read-only | Show open TCP and UDP sockets on this box. |
| `show system subsystem list` | read-only | List every registered subsystem and whether it is running. |
| `show system trace` | read-only | Inspect flight-recorder status or fetch a trace snapshot. |
| `show system triage` | read-only | Show a single-call live runtime triage snapshot of the daemon. |
| `show system update` | read-only | Show firmware update status or package-manager ownership. |
| `show system update history` | read-only | Show recent firmware update activity. |
| `show system watchdog` | read-only | Show daemon liveness watchdog status, probes, and stall records. |
| `show tcp-check` | read-only | Test TCP connectivity to a remote host and port. |
| `show thanks licence` | read-only | Print the licence texts of the third-party works this binary carries. |
| `show thanks list` | read-only | List the third-party works this binary carries, with version, licence and copyright. |
| `show traceroute` | read-only, offline | Trace the network path from this router to a target. |
| `show traffic control` | read-only | Show traffic control (QoS) configuration per interface. |
| `show traffic feature` | read-only | Show neutral per-source traffic feature signals. |
| `show traffic stat` | read-only | Show aggregated traffic snapshot (interface rates, top talkers, top ports, severity). |
| `show traffic usage` | read-only | Show per-interface traffic byte counters captured by eBPF TCX. |
| `show uptime` | read-only | Show how long the daemon has been running. |
| `show version` | read-only, offline | Show the running Ze version and build date. |
| `show version list` | read-only, offline | List installed Ze releases and which one runs. |
| `show vpn ipsec dataplane drift` | read-only | Compare what the IKE engine believes against what the kernel holds. |
| `show vpn ipsec dataplane policy` | read-only | Show the Security Policy Database the kernel holds. |
| `show vpn ipsec dataplane sa` | read-only | Show the Security Association Database the kernel holds. |
| `show vpn ipsec peer` | read-only | Show IPsec peer detail. |
| `show vpn ipsec sa` | read-only | Show all IKE and Child Security Associations. |
| `show vpn ipsec status` | read-only | Quick IPsec health check. |
| `show vpp runtime` | read-only | Show VPP graph node processing statistics. |
| `show vpp trace clear` | read-only | Discard the captured VPP trace buffer. |
| `show vpp trace show` | read-only | Retrieve packets captured since the last trace start. |
| `show vpp trace start` | read-only | Start capturing packets in the VPP dataplane. |
| `show vrrp` | read-only | Show every VRRP virtual router. |
| `show vrrp interface` | read-only | Show the VRRP virtual routers hosted on one parent interface. |
| `show vrrp statistics` | read-only | Show per-virtual-router counters. |
| `show warnings` | read-only | Show active warnings across all subsystems. |
| `show yang completion` | read-only, offline | Show YANG paths available for tab completion. |
| `show yang doc` | read-only, offline | Generate command reference docs from YANG schemas. |
| `show yang tree` | read-only, offline | Print the YANG tree for a module in a readable hierarchy. |

### `show aaa accounting`

Tells you whether TACACS+ accounting is working or if records are being lost
due to server unreachability.

Mode: read-only | Wire: `ze-aaa:show-accounting`
Usage: `show aaa accounting`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show agent context`

The lines a session-start hook puts in front of the agent: the Ze
version, whether the daemon answers, and where the guide is. Through the daemon, the version
and that the caller reached the daemon.

Mode: read-only, offline | Wire: `ze-skills:show-agent-context`
Usage: `show agent context`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show agent skill`

At a shell, reports for each harness the plugin knows whether it was
found and whether the ze stub skill and, for Claude Code and Codex, the session-start hook are
installed, and changes no file. Through the daemon,
answers the stub a remote agent places, since the daemon cannot see the caller's home.

Mode: read-only, offline | Wire: `ze-skills:show-agent-skill`
Usage: `show agent <claude|codex|opencode|pi> skill`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `agent` | `enum` |  | `claude`, `codex`, `opencode`, `pi` | Agent harness. | The one harness to act on. Without it create acts on every harness whose configuration directory exists, and show reports every harness Ze knows. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show announcements`

Each row carries the id, the tag, the family, the peer selector, the
source and the creation time. An expiry time is present only when the announcement was made
with for.

Mode: read-only | Wire: `ze-bgp:show-announcements`
Usage: `show announcements [tag <tag>] [selector <selector>] [family <family>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `tag` | `string` |  |  | Show only announcements carrying this tag key | The value is a tag key, compared as text with the key each announcement was made with. Absent, announcements of every key are listed. |
| `selector` | `string` |  |  | Show only announcements whose peer selector matches this pattern | The value is compared as text with the selector the announcement was made with, so it MUST be spelled the way that announcement spelled it. Absent, announcements to every selector are listed. |
| `family` | `string` |  |  | Show only announcements of this address family | The value is an address family as the family column reports it, such as ipv4/unicast. Absent, announcements of every family are listed. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show anomaly detect`

Each incident carries the source entity, the cohort, the fired
features with their deviation z-scores, the combined score, and the severity.
The detector only reports. The anomaly shape responder (Spec 2b) acts on the
report.

Mode: read-only | Wire: `ze-anomaly:show-anomaly`
Usage: `show anomaly detect`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show anomaly observe`

Per incident: the source entity, cohort, fired features with their
deviation z-scores, combined score, severity, start time, end time, and whether
it is still active. Finalized incidents stay in the list, so this shows a
finished incident's duration, which \`show anomaly detect\` cannot.

Mode: read-only | Wire: `ze-anomaly:show-observe`
Usage: `show anomaly observe`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show anomaly shape`

Returns the mode (shadow or armed), the action, and the kill-switch
state. It also returns the armed source entities with their live firewall
actions.

Mode: read-only | Wire: `ze-anomaly:show-shape`
Usage: `show anomaly shape`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show arp`

Lists IPv4 ARP entries with MAC address and state. ARP is
IPv4-only. Use 'show neighbor' for both families or 'show neighbor ipv6' for
the IPv6 ND table.

Mode: read-only | Wire: `ze-iface:show-arp`
Usage: `show arp`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show as112`

Enabled, address-family, hostname/facility/location, allow-from count,
served zone count, and the current SOA serial.

Mode: read-only | Wire: `ze-as112:show-as112`
Usage: `show as112`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show audit`

Returns audit log entries with timestamps, actors, and actions.
Filters (all optional, combinable): action \<type\>, actor \<name\>,
surface \<name\> (cli, web, api), since/until \<RFC3339\>, count \<N\>.
Actions include config-commit, login, peer-teardown, and more.

Mode: read-only | Wire: `ze-cmd:show-audit`
Usage: `show audit [action <action>] [actor <actor>] [surface <surface>] [since <since>] [until <until>] [count <count>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `action` | `string` |  |  | Filter by action type | The value is an action name as the action column reports it, such as config-commit or login, compared as text. Absent, entries of every action are shown. |
| `actor` | `string` |  |  | Filter by actor name | The value is the name of the user or process that acted, compared as text with the actor column. Absent, entries of every actor are shown. |
| `surface` | `string` |  |  | Filter by surface name | The value is the surface the action came through: cli, web or api, compared as text. Absent, entries of every surface are shown. |
| `since` | `string` |  |  | Start time (RFC3339) | The value is an RFC 3339 timestamp such as 2026-09-15T08:00:00Z, and any other form is refused. Entries recorded before it are left out. |
| `until` | `string` |  |  | End time (RFC3339) | The value is an RFC 3339 timestamp such as 2026-09-15T18:00:00Z, and any other form is refused. Entries recorded after it are left out. |
| `count` | `uint` |  |  | Maximum number of entries | The value is a whole number of 1 or more. The query stops after that many matching entries, oldest first. Absent, every matching entry is shown. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `operation` `<value>` -- Filter entries by operation correlation ID

### `show bfd profile`

Returns min-tx, min-rx, and detect-multiplier after
inheritance. Use 'show bfd profile' for every profile or 'show bfd profile
\| limit name \<name\>' for one profile.

Mode: read-only | Wire: `ze-bfd:show-profile`
Usage: `show bfd profile`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Narrow BFD profiles by profile name

### `show bfd session address`

Pass the peer address. Returns local/remote
discriminators, negotiated timers, detection time, and packet counters.

Mode: read-only | Wire: `ze-bfd:show-session`
Usage: `show bfd session address <address>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address` | `string` | yes |  | Peer address | An IPv4 or IPv6 address in its usual text form. A value that does not parse fails with bfd: invalid peer address before any lookup. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show bfd sessions`

One line per session: peer address, state, negotiated
tx/rx intervals, and detect multiplier.

Mode: read-only | Wire: `ze-bfd:show-sessions`
Usage: `show bfd sessions`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show bgp`

Lists the BGP speaker aggregates and every configured peer as a JSON array of
peer rows holding address and configured peer name beside nested timers,
messages, capabilities, statistics, and last-notification branches.
Pipe to '\| limit peer \<selector\>' or '\| limit family \<afi/safi\>' to narrow on
the server; '\| status' for speaker health rollups; '\| summary' for compact peer
rows; '\| peers' for the peer array alone; '\| capabilities', '\| statistics',
'\| history', or '\| session-facts' (or '\| get \<branch\>') for per-peer views; and
'\| depth \<n\>' or '\| recursive' to expand lazy history and session-facts branches.

Mode: read-only | Wire: `ze-bgp:overview`
Usage: `show bgp`
Answer shape: `tab`
Address fields: `address`, `local-ip`
Column orders: `address`, `peer`, `remote-as`, `peer-type`, `state`, `peer-state`, `state-reason`, `administrative-down`, `up-down`, `bgp-version`, `local-as`, `uptime`, `description`, `group`, `updates-received`, `updates-sent`, `keepalives-received`, `keepalives-sent`, `eor-received`, `eor-sent`, `connections-established`, `connections-dropped`, `connect`, `accept`, `timers`, `messages`, `capabilities`, `statistics`; `router-id`, `local-as`, `uptime`, `peers-configured`, `peers-established`, `peers-not-established`, `peers`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Named chains:
- `peers` -- The peer rows, without the aggregate fields (`select peers`)

Command-specific:
- `status` -- Show BGP speaker health rollups and non-established peer count
- `summary` -- Router statistics and a compact per-peer session table
- `get` `<value>` -- Extract a nested branch or lazy peer view and re-root it
- `depth` `<value>` -- Expand nested structures and lazy peer branches up to depth N
- `recursive` -- Expand all nested structures including lazy peer history and session facts
- `capabilities` -- Show negotiated capabilities per peer
- `extensive` -- Include full peer detail
- `history` -- Show FSM state transitions across matched peers
- `limit` `<peer|family>` `<value>` -- Narrow peers by selector or address family
- `session-facts` -- Project per-session peer inspection facts in deterministic order
- `statistics` -- Show per-peer update statistics with rates

**Subcommands:** `decode`, `encode`, `irr`, `reject-asn`, `rib`, `update-delay`

### `show bgp decode`

Paste a hex BGP UPDATE and get back parsed attributes,
NLRI, and withdrawn prefixes. Use it to read pcap captures or to debug wire
issues. The web UI carries the same tool under tools.

Mode: read-only, offline | Wire: `ze-bgp:show-decode`
Usage: `show bgp decode [type <open|update|notification|keepalive>] [nlri <nlri>] [family <family>] [pcap <pcap>] [plugin <plugin>] [message <message>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `type` | `enum` |  | `open`, `update`, `notification`, `keepalive` | Message type to decode as | Reads the message as this type. Without it, a message with a BGP header is read as the type its header names, and one without a header as an UPDATE body. |
| `nlri` | `string` |  |  | Decode as NLRI of this family | Reads the payload as NLRI alone, of this address family (afi/safi). |
| `family` | `string` |  |  | Address family of an UPDATE | The address family an UPDATE body is decoded under (afi/safi). |
| `pcap` | `string` |  |  | Capture file to decode | A packet capture to read every BGP message from, in the order the messages completed on the wire. |
| `plugin` | `string` |  |  | Plugin that decodes first | A registered plugin that decodes capabilities and NLRI before the other registered decoders. The name alone forks the plugin, ze.\<name\> runs it in a goroutine and ze-\<name\> calls it in-process. A name no registered plugin decodes under is refused. A program path is taken only by the local ze bgp decode command's own option, since it names a program on the host the decode runs on. |
| `message` | `string` |  |  | Hexadecimal message | The message in hexadecimal. Colons and spaces between the digits are stripped, so it may span several words. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show bgp encode`

Takes a route in API syntax and returns the BGP UPDATE
as a hex string. Use it to build a test payload, to feed ze-test, or to verify
that an announcement encodes correctly.

Mode: read-only, offline | Wire: `ze-bgp:show-encode`
Usage: `show bgp encode [family <family>] [local-as <local-as>] [peer-as <peer-as>] [path-id <include|omit>] [part <message|body|nlri>] [asn-width <two-octet|four-octet>] [announcement <announcement>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `family` | `string` |  |  | Address family of the route | The address family the route is encoded for (afi/safi). Without it, ipv4/unicast. |
| `local-as` | `uint` |  |  | Local AS number | The local AS number the UPDATE is built for. Without it, 65533. |
| `peer-as` | `uint` |  |  | Peer AS number | The peer AS number. Equal to local-as, the UPDATE is built for an iBGP session. Without it, 65533. |
| `path-id` | `enum` |  | `include`, `omit` | ADD-PATH path identifier | Whether each NLRI carries an ADD-PATH path identifier (RFC 7911). Without it, omit. |
| `part` | `enum` |  | `message`, `body`, `nlri` | Part of the UPDATE to answer | Which part of the UPDATE the answer carries: the whole message with its 19-octet header, the body without the header, or the NLRI alone. Without it, message. |
| `asn-width` | `enum` |  | `two-octet`, `four-octet` | AS number encoding width | How AS numbers are encoded: in two octets (RFC 4271) or in four (RFC 6793). Without it, four-octet. |
| `announcement` | `string` |  |  | Route to encode | The route in the API announcement syntax, such as route 10.0.0.0/24 next-hop 192.0.2.1. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show bgp healthcheck`

Shows configured healthcheck probes, watchdog groups, FSM state, and probe timing parameters wrapped in a probes array. Narrow by probe name with \| limit name \<name\>, or view \| status or \| summary.

Mode: read-only
Usage: `show bgp healthcheck`
Answer shape: `tab`
Column orders: `name`, `group`, `state`, `command`, `interval`, `rise`, `fall`, `up-metric`, `down-metric`, `disabled-metric`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show healthcheck probe health rollups by state
- `summary` -- Show compact healthcheck probe counts
- `limit` `name` `<value>` -- Narrow healthcheck probes by probe name

**Examples:**
- `show bgp healthcheck` -- Show all healthcheck probes and their FSM state
- `show bgp healthcheck | limit name web` -- Show one healthcheck probe by name
- `show bgp healthcheck | status` -- Show healthcheck probe health rollups
- `show bgp healthcheck | summary` -- Show compact healthcheck probe counts

### `show bgp irr`

Lists each enrolled ASN with the AS-SET it is filtered by, the prefix
counts of the stored copy the filter enforces, which copy that is (server,
generation, checked-at, refreshed-at), and whether it could be read. Use
\| prefixes or \| get prefixes with \| limit peer or \| limit asn to materialize
resolved prefix lists. The irr plugin fetches and stores the copies; show irr
answers when each is due.

Mode: read-only | Wire: `ze-bgp:show-irr-status`
Usage: `show bgp irr`
Answer shape: `tab`
Column orders: `asn`, `as-set`, `status`, `error`, `ipv4-count`, `ipv6-count`, `server`, `generation`, `checked-at`, `refreshed-at`, `peers`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Named chains:
- `prefixes` -- Materialize resolved IRR prefix lists (narrow with \| limit peer or \| limit asn) (`get prefixes`)

Command-specific:
- `status` -- Show IRR filter health rollups and enforcement status
- `summary` -- Show compact IRR filter counts
- `get` `<value>` -- Extract a nested branch or lazy IRR prefix list
- `depth` `<value>` -- Expand nested structures up to depth N
- `recursive` -- Expand all nested structures including lazy IRR prefix lists
- `limit` `<asn|peer>` `<value>` -- Narrow IRR entries or prefix lists by ASN or peer

**Examples:**
- `show bgp irr` -- Show IRR filter enforcement status for all enrolled ASNs
- `show bgp irr | status` -- Show IRR filter health rollups and entries
- `show bgp irr | summary` -- Show concise IRR filter counts
- `show bgp irr | prefixes | limit peer 192.0.2.1` -- Show resolved IRR prefixes for one peer
- `show bgp irr | limit asn 65001` -- Show IRR filter status for one ASN

**Subcommands:** `check`

### `show bgp irr check`

Reports whether the
prefix would be accepted or rejected, and which entry matches.

Mode: read-only | Wire: `ze-bgp:show-irr-check`
Usage: `show bgp irr check <peer> <prefix>`
Answer shape: `doc`
Column orders: `prefix`, `asn`, `accepted`, `matched-entry`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `peer` | `string` | yes |  | Peer address. | The address of an IRR-filtered peer, spelled as the configuration spells it. The prefix is evaluated against the list of the ASN that peer is enrolled under. An address no enrolled ASN carries is refused. |
| `prefix` | `string` | yes |  | Prefix to check (CIDR). | An IPv4 or IPv6 prefix in CIDR form, which Ze parses before the check. The answer echoes it and reports accepted true or false, with the entry that matched when one did. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Examples:**
- `show bgp irr check peer 192.0.2.1 prefix 198.51.100.0/24` -- Check whether a peer's IRR filter accepts a prefix

### `show bgp reject-asn`

Lists each configured reject-asn list with every ASN it holds, the
effective position set for that ASN, the network the curated table
names for it, and how many peers name the list on import and on
export. Narrow to one list with 'show bgp reject-asn \| limit name \<name\>'.
An ASN the curated table does not know prints with no annotation.

Mode: read-only | Wire: `ze-bgp:show-reject-asn`
Usage: `show bgp reject-asn`
Answer shape: `tab`
Column orders: `name`, `import-peers`, `export-peers`, `entries`, `patterns`; `asn`, `positions`, `network`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Narrow reject-asn listing by list name

**Subcommands:** `known`

### `show bgp reject-asn known transit-free`

Prints the well-known transit-free ASNs as one \`indirect \[ ... \];\`
line to paste directly under \`reject-asn NAME { }\`, with the sources and
the curated date as comments. Ze acts on no ASN it was not configured
with, so this command is how the set reaches a config. After the paste
the config holds the numbers, and a later change to the curated table
cannot alter it.

Mode: read-only | Wire: `ze-bgp:show-reject-asn-known-transit-free`
Usage: `show bgp reject-asn known transit-free`
Answer shape: `doc`
Column orders: `curated`, `sources`, `networks`, `block`; `asn`, `name`, `contested`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show bgp rib`

Inspect BGP RIB, best-path, status, and Adj-RIB-In views through pipe
operations: \| received, \| sent (or \| advertised), \| best (with \| reason),
\| adj-rib-in, \| pre-policy, \| status, \| summary; server-side narrowing via
\| limit \<key\> \<value\> (peer, family, prefix, exact, covering, path, regexp,
community, community-list, as-path-list, protocol); lazy provenance via
\| recursive or \| depth 2 on exact and covering lookups; and \| count, \| first,
\| last, \| match, \| histogram, \| graph, or \| totals.

Mode: read-only | Wire: `ze-bgp:rib-routes`
Usage: `show bgp rib`
Answer shape: `tab`
Address fields: `address`, `peer`, `best-peer`, `next-hop`
Column orders: `address`, `peer`, `direction`, `family`, `prefix`, `path-id`, `next-hop`, `as-path`, `origin`, `local-preference`, `med`, `community`, `attributes`; `family`, `prefix`, `best-peer`, `multipath-peers`, `attributes`; `running`, `peers`, `routes-in`, `routes-out`, `stale-routes`, `route-counts`, `route-counts-by-owner`, `gr-state`
**Task support:** required

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show RIB or Adj-RIB-In status, peer counts, and graceful restart state
- `summary` -- Show compact RIB totals without dumping routes
- `depth` `<value>` -- Expand nested structures and route provenance up to depth N
- `recursive` -- Expand all nested structures including route provenance
- `match` `<value>` -- Cross-field structured match
- `count` -- Count matching routes without serializing rows
- `first` `<value>` -- Take first N routes
- `last` `<value>` -- Take last N routes
- `adj-rib-in` -- Show raw Adj-RIB-In routes from bgp-adj-rib-in
- `advertised` -- Select advertised routes
- `best` -- Show the winning best path for each prefix
- `candidates` -- Select accepted and locally originated route candidates
- `cidr-only` -- Select IPv4 unicast routes with non-classful masks
- `graph` -- Render AS-path topology graph
- `histogram` -- Count routes by family and prefix length
- `limit` `<peer|family|prefix|exact|covering|path|regexp|community|community-list|as-path-list|protocol>` `<value>` -- Narrow routes by peer, family, prefix, exact, covering, path, regexp, community, policy list, or protocol
- `pre-policy` -- Show pre-import routes retained by bgp-adj-rib-in
- `reason` -- Explain best-path selection (RFC 4271 Section 9.1.2)
- `received` -- Select received routes
- `sent` -- Select advertised routes, another spelling of advertised
- `sent-received` -- Select received and advertised routes, the default
- `totals` -- Count distinct destinations and individual matching paths

**Examples:**
- `show bgp rib | best | limit family ipv4/unicast | reason` -- Explain best-path selection for IPv4 unicast routes
- `show bgp rib | limit peer edge1 | limit prefix 192.0.2.0/24` -- Show routes for one peer matching a prefix
- `show bgp rib | limit exact 192.0.2.0/24 | recursive` -- Show route provenance, advertisements, and best-path detail for one prefix
- `show bgp rib | status` -- Show RIB peer counts, route totals, and graceful restart state
- `show bgp rib | adj-rib-in | limit peer edge1` -- Show raw Adj-RIB-In routes for one peer

**Subcommands:** `rpf`

### `show bgp rib rpf`

Performs a longest-prefix-match and returns the best-path entry.
Use this to verify RPF checks would pass for a given source.

Mode: read-only | Wire: `ze-bgp:rib-rpf`
Usage: `show bgp rib rpf family <family> address <address>`
Answer shape: `doc`
Address fields: `source`, `next-hop`
Column orders: `source`, `family`, `found`, `matched-prefix`, `next-hop`, `distance`, `metric`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `family` | `string` | yes |  | Address family, such as ipv4/unicast | Address family to look up, such as ipv4/unicast or ipv6/unicast. |
| `address` | `union` | yes |  | Source IP address | Source IP address to check against the Loc-RIB. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Examples:**
- `show bgp rib rpf family ipv4/unicast address 192.0.2.1` -- Run a reverse-path forwarding lookup in the Loc-RIB

### `show bgp rpki`

Shows RPKI validation counters, effective origin and ASPA actions, RTR cache server sessions, and lazy ROA/ASPA counts. Narrow or materialize branches with \| status, \| summary, \| cache, \| roas, \| aspas, and \| limit.

Mode: read-only
Usage: `show bgp rpki`
Answer shape: `tab`
Address fields: `address`
Column orders: `address`, `port`, `preference`, `state`, `synced`, `version`, `session-id`, `serial`, `refresh-interval`, `retry-interval`, `expire-interval`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Named chains:
- `aspas` -- Materialize ASPA records (narrow with \| limit asn) (`get aspas`)
- `cache` -- Show RTR cache server sessions with protocol details (`get cache-servers`)
- `roas` -- Materialize ROA table entries (narrow with \| limit prefix or \| limit asn) (`get roas`)

Command-specific:
- `status` -- Show RPKI health, cache session status, and effective actions
- `summary` -- The validation counters, without the cache server rows
- `get` `<value>` -- Extract a nested branch or lazy ROA/ASPA table
- `depth` `<value>` -- Expand nested structures up to depth N
- `recursive` -- Expand all nested structures including lazy ROA and ASPA tables
- `limit` `<prefix|asn>` `<value>` -- Narrow ROA or ASPA entries by prefix or ASN

**Examples:**
- `show bgp rpki` -- Show RPKI validation overview and RTR cache servers
- `show bgp rpki | status` -- Show RPKI health and cache session rollups
- `show bgp rpki | summary` -- Show concise RPKI validation counters
- `show bgp rpki | cache` -- Show RTR cache server sessions with protocol timers
- `show bgp rpki | roas | limit prefix 192.0.2.0/24` -- Show covering ROAs for a prefix
- `show bgp rpki | aspas | limit asn 65001` -- Show ASPA providers for a customer ASN

### `show bgp rs`

Shows route server running state, lifecycle diagnostics, and tracked peer rows holding both configured peer name and IP address. Narrow peers with \| limit peer \<sel\>, or view \| status or \| summary.

Mode: read-only
Usage: `show bgp rs`
Answer shape: `tab`
Address fields: `address`
Column orders: `peer`, `address`, `remote`, `up`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show route server lifecycle status and peer counts
- `summary` -- Show compact route server summary counts
- `limit` `peer` `<value>` -- Narrow route server peers by peer name or address

**Examples:**
- `show bgp rs` -- Show route server status and all tracked peers
- `show bgp rs | limit peer edge1` -- Show route server state narrowed to one peer
- `show bgp rs | status` -- Show route server lifecycle and peer count rollups
- `show bgp rs | summary` -- Show compact route server peer counts

### `show bgp update-delay`

The command takes no argument, because the hold belongs to the speaker and not to a
peer. configured says an operator set bgp update-delay max-delay. holding says this speaker is withholding its
first advertisement right now, and released says the hold has ended. reason names the condition that ended it:
converged, establish-wait or max-delay. expected-peers, peers-held and peers-converged say what the hold is
still waiting for, so you can name the neighbor that has not finished. Read this command when a speaker has come
up and advertised nothing: it separates a hold that is working from a daemon that is wedged.

Mode: read-only | Wire: `ze-bgp:update-delay`
Usage: `show bgp update-delay`
Answer shape: `doc`
Column orders: `configured`, `holding`, `released`, `reason`, `expected-peers`, `peers-held`, `peers-converged`, `max-delay-seconds`, `establish-wait-seconds`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show bmp collectors`

Lists configured collectors with connection state, sent message
counts, and error statistics. Check here if your collector is
not receiving data.

Mode: read-only | Wire: `ze-bgp:show-bmp-collectors`
Usage: `show bmp collectors`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show bmp peers`

Lists peers reported via BMP with their state and route statistics.

Mode: read-only | Wire: `ze-bgp:show-bmp-peers`
Usage: `show bmp peers`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show bmp rib`

Returns the BMP RIB content. Use this to verify what your
collector is seeing from remote peers.

Mode: read-only | Wire: `ze-bgp:show-bmp-rib`
Usage: `show bmp rib`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show bmp sessions`

Lists each session with connection state and message counters.
Check here to confirm your BMP collector is receiving data.

Mode: read-only | Wire: `ze-bgp:show-bmp-sessions`
Usage: `show bmp sessions`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show cache`

The answer carries two keys, 'ids' and 'count'. An ID is listed while its entry
is retained, or while that entry has not expired. The IDs come alone, with no
retain flag and no consumer state beside them.

Mode: read-only | Wire: `ze-bgp:cache-list`
Usage: `show cache`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show capture`

Returns protocol messages you previously enabled capture for. Without a
protocol keyword, shows all protocols. Use this to debug session establishment
issues.

Mode: read-only | Wire: `ze-diag:show-capture`
Usage: `show capture [protocol <l2tp|bgp>] [tunnel-id <tunnel-id>] [count <count>] [peer <peer>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `protocol` | `enum` |  | `l2tp`, `bgp` | Protocol filter. | Restricts the answer to one protocol key. Absent, the answer carries an l2tp key and a bgp key, each holding its messages or 'capture not enabled'. |
| `tunnel-id` | `string` |  |  | L2TP tunnel ID filter. | Keeps only the L2TP messages of the tunnel with this local tunnel ID. The BGP messages are not affected. |
| `count` | `uint` |  |  | Maximum number of messages. | At most this many messages are returned for each protocol. Absent or 0, every buffered message is returned. |
| `peer` | `string` |  |  | Peer address filter. | Keeps only the messages exchanged with this peer address, for L2TP and BGP alike. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `interface`, `raw`

### `show capture interface`

Uses AF\_PACKET for zero-copy capture. Filter by protocol and port. Limit with
count or duration. Output as pcap (for Wireshark) or text. Snap-len controls
how many bytes per packet are captured.

Mode: read-only | Wire: `ze-diag:show-capture-interface`
Usage: `show capture interface [iface <iface>] [count <count>] [duration <duration>] [snap-len <snap-len>] [format <pcap|text>] [protocol <protocol>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `iface` | `string` |  |  | Interface name. | The interface name as the configuration spells it. Ze resolves it to the kernel device before it opens the socket. One capture at a time runs per interface, and a second call on the same name is refused. |
| `count` | `uint` |  |  | Packet count. | The capture ends when this many packets have been read or when the duration has elapsed, whichever comes first. The default is 100. |
| `duration` | `string` |  |  | Capture duration. | The time the socket stays open, from 1s to 60s. The default is 10s. The capture ends earlier when the packet count is reached. |
| `snap-len` | `uint` |  |  | Snap length in bytes. | The number of bytes kept from the start of each packet. The default is 65535, which keeps whole packets. The value is written into the pcap file header. |
| `format` | `enum` |  | `pcap`, `text` | Output format. | The default is pcap. Both forms carry a packets count with the data. |
| `protocol` | `string` |  |  | Protocol filter. | A pcap-filter word such as tcp or udp. Ze joins it to every other word after the interface name and compiles the whole expression to a BPF program on the socket. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show capture raw`

Actions: start (begin capturing), stop (halt), dump (retrieve).
Protocols: l2tp, bgp, bfd. Output formats: pcap (for Wireshark), json. Limit with count \<N\>.

Mode: read-only | Wire: `ze-diag:show-capture-raw`
Usage: `show capture raw [action <start|stop|dump>] [protocol <l2tp|bgp|bfd>] [format <pcap|json>] [count <count>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `action` | `enum` |  | `start`, `stop`, `dump` | Capture action. | The verb the command performs. It is required, and a call without one is refused with the usage line. |
| `protocol` | `enum` |  | `l2tp`, `bgp`, `bfd` | Protocol to capture. | Narrows the action to one protocol. Absent, the action applies to every protocol with a raw capture, and the answer carries one key for each. |
| `format` | `enum` |  | `pcap`, `json` | Output format. | Read by dump alone. The default is json. With pcap the answer carries a \<protocol\>-pcap key holding the base64 file and a \<protocol\>-packets count. |
| `count` | `uint` |  |  | Maximum number of messages. | Read by dump alone. At most this many messages are returned for each protocol. Absent or 0, every captured message is returned. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show class-of-service`

Mode: read-only
Usage: `show class-of-service`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show command catalog`

Walks the YANG command tree and the local command registry, and prints one row
per command with its summary.

Mode: read-only | Wire: `ze-help:show-command-catalog`
Usage: `show command catalog [filter <filter>]`
Answer shape: `map`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `filter` | `string` |  |  | Text a command's path or description must hold. | Keep only the commands whose path or description holds this text. A bare first word is the filter too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show command complete`

Returns possible completions for the given input. Used internally by the CLI
editor, but also callable for scripting.

Mode: read-only | Wire: `ze-meta:bgp-command-complete`
Usage: `show command complete`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show command help`

Gives you the full description, expected arguments, and usage pattern for one
command.

Mode: read-only | Wire: `ze-meta:bgp-command-help`
Usage: `show command help`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show command list`

Returns dispatch key and description for each. Useful for scripting or
discovering commands not shown in the top-level help.

Mode: read-only | Wire: `ze-meta:bgp-command-list`
Usage: `show command list`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show command reference`

The reference is generated from the registries of this binary, so it always
matches the running version. With no section it prints a summary with counts.

Mode: read-only | Wire: `ze-help:show-command-reference`
Usage: `show command reference [cli] [api] [mcp] [dispatch] [all]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `cli` | `flag` |  |  | CLI subcommands. | Print the cli section: CLI subcommands. Sections combine. |
| `api` | `flag` |  |  | Daemon API commands with parameters, update syntax, families and plugins. | Print the api section: Daemon API commands with parameters, update syntax, families and plugins. Sections combine. |
| `mcp` | `flag` |  |  | MCP tools with parameters and examples. | Print the mcp section: MCP tools with parameters and examples. Sections combine. |
| `dispatch` | `flag` |  |  | Dispatch keys for daemon commands. | Print the dispatch section: Dispatch keys for daemon commands. Sections combine. |
| `all` | `flag` |  |  | Every section combined. | Print the all section: Every section combined. Sections combine. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config activate`

Read a confined source file and apply one base64-encoded activate command.
The transformed text is returned without changing the source or live candidate.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-activate`
Usage: `show config activate <content> <file> [dry-run]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `dry-run` | `flag` |  |  | Return only the masked change preview. | Return the masked difference without serializing a changed configuration. Every form remains detached and never publishes into a file or live candidate. |
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. The local route also accepts - for stdin. Daemon routes confine the path to configured directories. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config artifact check`

Run the native frame and history integrity checker on exactly one private artifact or completed binary source. Failed verdicts retain their finding rows.

Mode: read-only | Wire: `ze-config:artifact-check`
Usage: `show config artifact <artifact> check [transfer <transfer>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` |  |  | Private artifact to check. | Private artifact to inspect; select this or transfer, never both. |
| `transfer` | `string` |  |  | Complete source to check. | Completed private binary source, including a corrupt artifact; select this or artifact, never both. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config artifact config list`

List stored active and draft configuration records through the native configuration inventory.

Mode: read-only | Wire: `ze-config:artifact-configs`
Usage: `show config artifact <artifact> config list`
Answer shape: `tab`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config artifact diff`

Compare resolved configurations or one history revision, with the native secret masking and ordered-list semantics. Select exactly one of other or revision.

Mode: read-only | Wire: `ze-config:artifact-diff`
Usage: `show config artifact <artifact> diff <name> [other <other>] [revision <revision>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `other` | `string` |  |  | Other artifact configuration. | Another configuration in the same artifact. Select this or revision, never both. |
| `revision` | `uint` |  |  | History revision to compare. | One-based native history revision of name. Select this or other, never both. |
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config artifact history`

List native indexed configuration history and retained draft state in one artifact.

Mode: read-only | Wire: `ze-config:artifact-history`
Usage: `show config artifact <artifact> history <name>`
Answer shape: `tab`
Column orders: `revision`, `timestamp`, `path`, `state`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config artifact info`

Inspect one private artifact inventory. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: read-only | Wire: `ze-config:artifact-info`
Usage: `show config artifact <artifact> info`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config artifact key list`

List literal-prefix raw keys from the existing native store inventory. This private answer requires edit authorization.

Mode: read-only | Wire: `ze-config:artifact-key-list`
Usage: `show config artifact <artifact> key list [prefix <prefix>]`
Answer shape: `tab`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `prefix` | `string` |  |  | Literal raw-key prefix. | Optional literal raw-key prefix. Omission lists the entire selected artifact. |
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config artifact list`

List private uploaded artifacts. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: read-only | Wire: `ze-config:artifact-list`
Usage: `show config artifact list`
Answer shape: `tab`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config artifact source`

Inspect masked committed configuration source. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: read-only | Wire: `ze-config:artifact-source`
Usage: `show config artifact <artifact> source <name> [path <path>]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `path` | `string` |  |  | Path. | Path for this private operation; ownership comes only from authentication. |
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `implied` -- Include registered defaults and implied configuration beside written config

### `show config artifact transfer read`

Read one bounded immutable snapshot chunk. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: read-only | Wire: `ze-config:artifact-transfer-read`
Usage: `show config artifact transfer <transfer> read <offset>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `offset` | `uint` | yes |  | Offset. | Offset for this private operation; ownership comes only from authentication. |
| `transfer` | `string` | yes |  | Transfer. | Transfer for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config cat`

Outputs a stored configuration snapshot as-is. Narrow to one snapshot key
printed by show config list using \| limit id \<id\>.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-cat`
Usage: `show config cat`
Answer shape: `blob`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `id` `<value>` -- Select one stored configuration snapshot by id

### `show config deactivate`

Read a confined source file and apply one base64-encoded deactivate command.
The transformed text is returned without changing the source or live candidate.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-deactivate`
Usage: `show config deactivate <content> <file> [dry-run]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `dry-run` | `flag` |  |  | Return only the masked change preview. | Return the masked difference without serializing a changed configuration. Every form remains detached and never publishes into a file or live candidate. |
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. The local route also accepts - for stdin. Daemon routes confine the path to configured directories. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config diff`

Shows what was added, removed, or changed. Commonly used with rollback
revisions to review what changed before you roll back.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-diff`
Usage: `show config diff`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config dump`

Parses the config and outputs it after includes, defaults, and group
inheritance have been applied. It reads the file you name, so it shows what the
daemon would load from it. To see what a running daemon applied, use
show config running.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-dump`
Usage: `show config dump [strip-private]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `strip-private` | `flag` |  |  | Replace sensitive values with a marker. | Replace every sensitive value in the answer with a marker, so the tree can be shared without its secrets. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `implied` -- Include registered defaults and implied configuration beside written config

### `show config environment-validation`

Check explicitly set registered environment values against their types
and report range failures recorded by their readers. Only this process's
environment is judged; no configuration file or candidate is changed.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-environment-validation`
Usage: `show config environment-validation`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config fix-plan`

Read a confined configuration file and return its validation
diagnostics and repair candidates without applying a repair.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-fix-plan`
Usage: `show config fix-plan <file>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. The local route also accepts - for stdin. Daemon routes confine the path to configured directories. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config fmt`

Normalizes indentation and ordering. Output goes to stdout (read-only). To
rewrite the file in place, use 'ze config fmt -w' from the CLI.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-fmt`
Usage: `show config fmt [check] [diff]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `check` | `flag` |  |  | Report whether formatting is needed | Answers whether the file needs formatting instead of the formatted text: exit 0 when it is formatted, 1 with the file named when it is not. |
| `diff` | `flag` |  |  | Show what formatting would change | Answers the unified diff formatting would apply instead of the formatted text. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config graph`

Prints the dependency graph of a config file as JSON. Inactive blocks
are left out, so the graph is the one the daemon would build.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-graph`
Usage: `show config graph <file>`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Config file path, or - for stdin. | The config file to read, or - to read it on stdin. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config history`

Shows revisions with timestamps and commit metadata. Pair with 'show config
diff' to review changes before rolling back.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-history`
Usage: `show config history <file>`
Answer shape: `tab`
Column orders: `revision`, `timestamp`, `path`, `state`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Configuration file whose revisions are listed. | The configuration whose stored revision history is listed. Standard input has no revision history. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config list`

Shows archived snapshots and the active config.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-list`
Usage: `show config list`
Answer shape: `tab`
Column orders: `source`, `path`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config migrate`

Read a confined configuration file and convert its written form.
The result is returned as text; the source file is never rewritten.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-migrate`
Usage: `show config migrate <file> [format <set|hierarchical>]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. The local route also accepts - for stdin. Daemon routes confine the path to configured directories. |
| `format` | `enum` |  | `set`, `hierarchical` | Output form: set or hierarchical. | The output form. Both forms preserve values and hash plaintext passwords through the same producer used by ze config migrate. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config replace`

Read a confined source file and validate base64-encoded replacement bytes
against it. Return shared-editor serialization without publishing the replacement.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-replace`
Usage: `show config replace <content> <file> [dry-run]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `dry-run` | `flag` |  |  | Return only the masked change preview. | Return the masked difference without serializing a changed configuration. Every form remains detached and never publishes into a file or live candidate. |
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. The local route also accepts - for stdin. Daemon routes confine the path to configured directories. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config running`

The running daemon answers with the configuration it applied, from
memory, not from a file. A reload the daemon refused leaves this answer
unchanged, while the config file already holds the refused text. Secret values
are replaced with a placeholder.

Mode: read-only | Wire: `ze-config:show-config-running`
Usage: `show config running`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `implied` -- Include registered defaults and implied configuration beside written config

### `show config set`

Read a confined source file and apply one base64-encoded set command.
The transformed text is returned without changing the source or live candidate.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-set`
Usage: `show config set <content> <file> [dry-run]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `dry-run` | `flag` |  |  | Return only the masked change preview. | Return the masked difference without serializing a changed configuration. Every form remains detached and never publishes into a file or live candidate. |
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. The local route also accepts - for stdin. Daemon routes confine the path to configured directories. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config source`

Read a confined configuration file and display its unexpanded
source tree with parsed secret leaves masked, optionally at a selected path.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-source`
Usage: `show config source <file> [path <path>]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. The local route also accepts - for stdin. Daemon routes confine the path to configured directories. |
| `path` | `string` |  |  | Configuration path, such as bgp peer edge. | A quoted sequence of configuration path words, including quoted list keys where needed. It selects a subtree and never names a file. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `implied` -- Include registered defaults and implied configuration beside written config

### `show config supplied activate`

The content JSON contains before configuration and after holding exactly
one activate command. Return the changed text without publishing it anywhere.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-supplied-activate`
Usage: `show config supplied activate <content> [dry-run]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `dry-run` | `flag` |  |  | Return only the masked change preview. | Return the masked difference without serializing a changed configuration. Every form remains detached and never publishes into a file or live candidate. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config supplied completion`

Complete editing input against supplied configuration with the native
schema and completer. Content is one JSON object with required configuration and
input string fields. Duplicate, missing, unknown and nonstring fields, malformed
UTF-8 and trailing data are refused. The combined envelope has the byte limit.
Input is literal; plus characters are not changed to spaces. No declared program
is started to obtain a schema.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-supplied-completion`
Usage: `show config supplied completion content <content> [context <context>] [ghost]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Private configuration and editing input in one base64 JSON envelope. | One padded base64 JSON envelope with configuration and input strings, at most 195,840 decoded bytes. Both fields are masked in command records because editing input can itself contain a private value. |
| `context` | `string` |  |  | Slash-separated configuration context. | Optional slash-separated configuration path used by the native completer, such as bgp. Omission completes from the whole tree. |
| `ghost` | `flag` |  |  | Return the native ghost suffix. | Return the native ghost suffix followed by a newline instead of the completion document. The suffix is the text that extends the current input. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config supplied deactivate`

The content JSON contains before configuration and after holding exactly
one deactivate command. Return the changed text without publishing it anywhere.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-supplied-deactivate`
Usage: `show config supplied deactivate <content> [dry-run]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `dry-run` | `flag` |  |  | Return only the masked change preview. | Return the masked difference without serializing a changed configuration. Every form remains detached and never publishes into a file or live candidate. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config supplied diff`

Compare two caller-held sources with the existing resolved diff and
secret masking. Decode content as one JSON object with required before and after
string fields, each holding native configuration text. Duplicate, missing,
unknown or nonstring fields and trailing data are refused. The combined JSON
envelope, not each individual source, has the content byte limit.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-supplied-diff`
Usage: `show config supplied diff <content>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config supplied dump`

Parse and resolve supplied configuration bytes with the same producer
as show config dump. Sensitive values retain its encoded or stripped display.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-supplied-dump`
Usage: `show config supplied dump <content> [strip-private] [name <name>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `strip-private` | `flag` |  |  | Replace sensitive values with a marker. | Replace sensitive values with the same placeholder as the file-based dump, so the resolved tree can be shared without its secrets. |
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `name` | `string` |  |  | Filename label for diagnostics; no file is opened. | An optional filename label for diagnostics, without a directory or control characters. The default is supplied.conf. No file is opened or written. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config supplied fix-plan`

Validate supplied bytes and report diagnostic repair candidates.
An invalid configuration still answers its plan; nothing is applied.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-supplied-fix-plan`
Usage: `show config supplied fix-plan <content> [name <name>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `name` | `string` |  |  | Filename label for diagnostics; no file is opened. | An optional filename label for diagnostics, without a directory or control characters. The default is supplied.conf. No file is opened or written. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config supplied fmt`

Format supplied configuration through the existing formatter. The
answer is formatted configuration text, or the selected check or diff diagnostic.
This command has no file-write option.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-supplied-fmt`
Usage: `show config supplied fmt <content> [check] [diff] [name <name>]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `check` | `flag` |  |  | Report whether formatting is needed. | Report whether formatting would change the supplied bytes, with the same verdict as show config fmt check. |
| `diff` | `flag` |  |  | Show what formatting would change. | Show the formatting changes as the same diagnostic hunks as show config fmt diff, using the supplied name as a label. |
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `name` | `string` |  |  | Filename label for diagnostics; no file is opened. | An optional filename label for diagnostics, without a directory or control characters. The default is supplied.conf. No file is opened or written. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config supplied graph`

Build the dependency graph from supplied bytes through the existing
graph producer. Inactive configuration contributes no dependency.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-supplied-graph`
Usage: `show config supplied graph <content> [name <name>]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `name` | `string` |  |  | Filename label for diagnostics; no file is opened. | An optional filename label for diagnostics, without a directory or control characters. The default is supplied.conf. No file is opened or written. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config supplied migrate`

Convert current configuration bytes between set commands and nested
blocks through the local converter. No file or candidate is written.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-supplied-migrate`
Usage: `show config supplied migrate <content> [format <set|hierarchical>] [name <name>]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `format` | `enum` |  | `set`, `hierarchical` | Output form: set or hierarchical. | The output form. Both forms preserve values and hash plaintext passwords through the same producer used by ze config migrate. |
| `name` | `string` |  |  | Filename label for diagnostics; no file is opened. | An optional filename label for diagnostics, without a directory or control characters. The default is supplied.conf. No file is opened or written. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config supplied replace`

The content JSON contains before and after configuration text.
Validate the replacement transition and return shared-editor serialization.
No source file, store or live candidate is changed.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-supplied-replace`
Usage: `show config supplied replace <content> [dry-run]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `dry-run` | `flag` |  |  | Return only the masked change preview. | Return the masked difference without serializing a changed configuration. Every form remains detached and never publishes into a file or live candidate. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config supplied set`

The content JSON contains before configuration and after holding exactly
one set command. Both sources and assigned values stay inside masked content.
Return the transformed text without changing a file or live candidate.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-supplied-set`
Usage: `show config supplied set <content> [dry-run]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `dry-run` | `flag` |  |  | Return only the masked change preview. | Return the masked difference without serializing a changed configuration. Every form remains detached and never publishes into a file or live candidate. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config supplied source`

Display a source tree before inheritance resolution, with parsed
secret leaves masked. An unparseable whole source is returned for repair.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-supplied-source`
Usage: `show config supplied source <content> [name <name>] [path <path>]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `name` | `string` |  |  | Filename label for diagnostics; no file is opened. | An optional filename label for diagnostics, without a directory or control characters. The default is supplied.conf. No file is opened or written. |
| `path` | `string` |  |  | Configuration path, such as bgp peer edge. | A quoted sequence of configuration path words, including quoted list keys where needed. It selects a subtree and never names a file. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `implied` -- Include registered defaults and implied configuration beside written config

### `show config supplied validation`

Check supplied configuration with the existing full validation producer.
An invalid configuration retains its diagnostics and failed verdict. Nothing is applied.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-supplied-validation`
Usage: `show config supplied validation <content> [name <name>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `name` | `string` |  |  | Filename label for diagnostics; no file is opened. | An optional filename label for diagnostics, without a directory or control characters. The default is supplied.conf. No file is opened or written. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config validation`

Both the grammar of the file and the meaning of its values are checked,
and each problem is reported with the diagnostic code that explains it. Nothing is
applied.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-validation`
Usage: `show config validation <file> [pending]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Config file path, or - for stdin. | The config file to check, or - to read it on stdin. |
| `pending` | `flag` |  |  | Validate the saved draft beside the selected file. | Check the saved \<file\>.draft source instead of the committed file. The daemon confines the draft path itself, including symbolic links. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show container image list`

One row for each image in the store, each fetch in flight and each fetch
that failed: the whole reference, the digest, the size and the fetch time, the
state (present, fetching, failed or previous), the bytes a fetch received so
far, and the containers that hold the image. A failed row carries the error
and its doctor code.

Mode: read-only | Wire: `ze-container:show-image-list`
Usage: `show container image list`
Answer shape: `tab`
Column orders: `reference`, `digest`, `size`, `fetched`, `state`, `received`, `used-by`, `error`, `code`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show container list`

One row for each configured container: its name, its state (running,
waiting-image, restarting, stopped, disabled or failed), a reason sentence, the
whole reference its image leaf completes to, and, while it runs, the digest of
the image it runs and when its entrypoint was released. A container waiting
for its image names the reference and why the store does not hold it: never
fetched, a fetch running, a fetch that failed, or an image the store lost. A
failed container names the step that failed.

Mode: read-only | Wire: `ze-container:show-list`
Usage: `show container list`
Answer shape: `tab`
Column orders: `name`, `state`, `reason`, `image`, `digest`, `since`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show container store`

The store's folder, the total and free bytes of its filesystem, the reserve
a fetch never takes, whether the kernel enforces the size caps, and one row
for each writable layer with its cap and its use.

Mode: read-only | Wire: `ze-container:show-store`
Usage: `show container store`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show container volume list`

One row for each stored volume: the container, the volume, its cap, its
use, and whether the configuration still declares it (in-use) or not (orphan).

Mode: read-only | Wire: `ze-container:show-volume-list`
Usage: `show container volume list`
Answer shape: `tab`
Column orders: `instance`, `name`, `size`, `used`, `state`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show crashes`

Without arguments, lists every stored report with its kind: 'panic' for a Go
panic this daemon caught, 'kernel' for a kernel fault recovered from the
reserved region on the following boot. The listing also carries a readiness
block, which reports configured and armed separately because the reservation
is a kernel boot argument and a commit alone does not arm it. Use 'latest' to
see the newest report or 'name \<filename\>' to print one. Send the output to
support when reporting a crash.

Mode: read-only | Wire: `ze-crashes:show-crashes`
Usage: `show crashes [name <name>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` |  |  | Crash report name (used with 'name \<filename\>'). | The file name of one stored report, as the listing prints it. Ze reads that file from the crash directory and prints it. A name holding a slash or '..' is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show data cat`

Outputs the decoded value for one storage key. Narrow to one key printed
by show data list using \| limit key \<key\>.

Mode: read-only, offline | Wire: `ze-config-storage:show-data-cat`
Usage: `show data cat`
Answer shape: `blob`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `key` `<value>` -- Select one storage key to print

### `show data check`

Checks every entry of the store and, when every entry decodes, its config
history. The answer is the entry count and one row per corrupt entry and
per history finding, with an error status when any row is an error. It
reads the store and changes nothing, so it runs while ze runs; the
daemon holds its own writes for the walk. ze data check prints the same
rows on the host that holds the store.

Mode: read-only, offline | Wire: `ze-config-storage:show-data-check`
Usage: `show data check`
Answer shape: `doc`
Column orders: `path`, `entries`, `corrupt-entries`, `vanished-entries`, `history-checked`, `findings`; `severity`, `check`, `kind`, `key`, `detail`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show data encode`

Encode supplied bytes with the same netcapstring producer as ze data encode.
No store is read or changed. The answer is the exact frame, header or CRC bytes.

Mode: read-only, offline | Wire: `ze-config-storage:show-data-encode`
Usage: `show data encode <content> [part <full|header|crc>] [capacity <capacity>]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Padded base64 input bytes | The bytes to encode, in padded base64. Empty input encodes an empty frame. The encoded bound leaves space for the command within one SSH request. |
| `part` | `enum` |  | `full`, `header`, `crc` | Frame part to return | Choose the complete frame, its header or its checksum. Header and checksum answers end with a newline, as the standalone command does. |
| `capacity` | `uint` |  |  | Reserved frame capacity in bytes | Reserved frame bytes, at least the input length. The default adds ten percent to the input length. The maximum leaves room for a header in one remote answer. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show data list`

Lists the keys in the selected store. Use 'show data cat \| limit key \<key\>' to read one value.

Mode: read-only, offline | Wire: `ze-config-storage:show-data-list`
Usage: `show data list [prefix <prefix>]`
Answer shape: `tab`
Column orders: `key`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `prefix` | `string` |  |  | Storage key prefix | Return only keys beginning with this prefix. Omit it to list every key. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show data registered`

Lists the storage key patterns registered by subsystems.

Mode: read-only, offline | Wire: `ze-config-storage:show-data-registered`
Usage: `show data registered [pattern <pattern>]`
Answer shape: `tab`
Column orders: `pattern`, `description`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `pattern` | `string` |  |  | Exact registered key pattern | Read one exact registered key pattern. An unknown pattern is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ddos flowspec`

The status names whether a rule is announced now, the
target vector that rule covers, and whether the leak-probe is running.

Mode: read-only | Wire: `ze-ddos:show-flowspec`
Usage: `show ddos flowspec`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ddos incidents`

Per incident: the target vector (prefix/proto/port), attack family, top
source addresses, peak pps/bps, start/end time, and whether it is still active.

Mode: read-only | Wire: `ze-ddos:show-incidents`
Usage: `show ddos incidents`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ddos local`

The answer states whether an nftables drop rule is installed
now, and the target vector it covers: prefix, protocol, or port.

Mode: read-only | Wire: `ze-ddos:show-local`
Usage: `show ddos local`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ddos status`

Returns whether the incident store is running, the number of active
attacks, and the number of incidents the ring retains.

Mode: read-only | Wire: `ze-ddos:show-status`
Usage: `show ddos status`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show debug`

Lists every registered subsystem with its current log level and any active
flag or scope filters. Unlike 'debug show' (which reads the stored profile),
this reflects actual runtime state.

Mode: read-only | Wire: `ze-debug:debug-state`
Usage: `show debug`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `profile`

### `show debug profile`

Reads debug.zefs and asks no daemon. With no argument it lists the
profile names. name \<name\> prints that profile as a table of module, level, flags and
scopes, and module \<prefix\> then keeps the rows under one subsystem subtree. Any other
trailing word is refused rather than ignored.

Mode: read-only, offline | Wire: `ze-debug:show-profile`
Usage: `show debug profile [name <name>] [module <module>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` |  |  | Profile name. | The stored profile to print. Absent, the command lists the profile names. |
| `module` | `string` |  |  | Subsystem subtree to keep. | A subsystem prefix. Only the rows at or under that subtree are printed, and the keyword is read only after name. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show diagnostic`

The answer gives the meaning of the code, its likely cause and the recommended
fix. It is read from the diagnostic catalog this binary carries and asks no daemon.

Mode: read-only, offline | Wire: `ze-explain:show-diagnostic`
Usage: `show diagnostic <code>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `code` | `string` | yes |  | Diagnostic code. | A diagnostic code as a log line or an error message printed it. An unknown code is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show dns cache list`

An entry whose TTL has run out is left out rather than reported
as expired. The count beside the list is the number of entries reported.

Mode: read-only | Wire: `ze-resolve:show-dns-cache-list`
Usage: `show dns cache list`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show dns cache record`

Select one cache key with 'show dns cache record \| limit name \<name\>'.
The name must match the cache key exactly, and a reverse lookup is held under its in-addr.arpa
or ip6.arpa name. A name that is not cached answers an empty list and a count of zero.

Mode: read-only | Wire: `ze-resolve:show-dns-cache-record`
Usage: `show dns cache record`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one DNS cache record by exact cache key name

### `show dns cache stats`

It reads the counters and does not change the
cache contents.

Mode: read-only | Wire: `ze-resolve:show-dns-cache-stats`
Usage: `show dns cache stats`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show dns lookup`

Resolves \<hostname\> using the daemon's DNS resolver (falls back to the system
resolver if no DNS component is configured). Default type is A. Returns
records, TTL, and query time. Supports A, AAAA, MX, NS, TXT, CNAME, and PTR.

Mode: read-only | Wire: `ze-resolve:show-dns-lookup`
Usage: `show dns lookup <hostname> [type <A|AAAA|MX|NS|TXT|CNAME|PTR>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `hostname` | `string` | yes |  | Hostname to resolve. | A DNS name of at most 253 characters. The first word that is not the type keyword is taken as the name, and a call with no name is refused. |
| `type` | `enum` |  | `A`, `AAAA`, `MX`, `NS`, `TXT`, `CNAME`, `PTR` | DNS record type. | The record type to query, written after the type keyword. The default is A. Ze upper-cases the value, and a type outside this list is refused with the list of accepted ones. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show dns resolver`

Enabled, mode, listeners, allow-from count, upstreams, limits, the
answer and negative cache entry counts, cache hits, misses and hit rate, the queries
refused (by reason), rate-limited and dropped, and the upstream exchanges by result.

Mode: read-only | Wire: `ze-dnsresolver:show-dns-resolver`
Usage: `show dns resolver`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show doctor`

Verifies runtime dependencies: required files, sockets, ports, and kernel
modules, and the checks the daemon's plugins declare. Each check reports pass
or fail with a reason. ze doctor runs the same checks with no daemon, before
first start or after changing the platform setup.

Mode: read-only | Wire: `ze-doctor:show-doctor`
Usage: `show doctor [config <config>] [kernel-capabilities]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `config` | `string` |  |  | Config file to check instead of the active config. | Check this config file instead of the active config in the store. On the daemon the file must lie in a config directory of the daemon's host. |
| `kernel-capabilities` | `flag` |  |  | Probe every kernel feature Ze enrolls. | Probe every kernel feature Ze enrolls, whatever the configuration uses. The answer is ready only when every feature is present. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ecmp-groups`

Mode: read-only
Usage: `show ecmp-groups`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show env get`

Returns the variable name, current value, default, and what it controls.
Narrow to one registered variable name using \| limit name \<name\>. A name Ze never
declared is refused, even when the process inherited it.

Mode: read-only, offline | Wire: `ze-env:show-get`
Usage: `show env get`
Answer shape: `tab`
Column orders: `key`, `type`, `default`, `current`, `description`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one registered environment variable by name

### `show env list`

Shows which env vars are set and their defaults.

Mode: read-only, offline | Wire: `ze-env:show-list`
Usage: `show env list`
Answer shape: `tab`
Column orders: `key`, `type`, `default`, `current`, `description`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show env registered`

Includes type, default, description, and whether it is currently set.

Mode: read-only, offline | Wire: `ze-env:show-registered`
Usage: `show env registered`
Answer shape: `tab`
Column orders: `key`, `type`, `default`, `current`, `description`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show errors`

This is the first place to look when something goes wrong. Filter
with source \<name\> to narrow to one subsystem, count \<N\> to limit
output.

Mode: read-only | Wire: `ze-cmd:show-errors`
Usage: `show errors`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `operation` `<value>` -- Filter entries by operation correlation ID

### `show event delivery`

One block per peer, one row per \`bus\` delivery participant on it: the
event types that participant is fed, and the message types it may send
toward that peer. A token the event registry does not know is listed
as unresolved and carries no edge. Answer to 'why does my program
see nothing from this peer'.

Mode: read-only | Wire: `ze-cmd:show-event-delivery`
Usage: `show event delivery`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show event list`

Shows event name, category, and payload structure. Use this to discover what
events are available before subscribing.

Mode: read-only | Wire: `ze-meta:bgp-event-list`
Usage: `show event list`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show event namespaces`

Tells you which subsystems are generating events and how active
they are.

Mode: read-only | Wire: `ze-cmd:show-event-namespaces`
Usage: `show event namespaces`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show event recent`

Each event includes timestamp, namespace, and event-type, plus source,
subject, and direction when present. Filter with namespace \<name\> to focus
on one area, count \<N\> to limit output. Useful for reconstructing what
happened before an incident.

Mode: read-only | Wire: `ze-cmd:show-event-recent`
Usage: `show event recent`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `operation` `<value>` -- Filter entries by operation correlation ID

### `show exabgp migration config`

Convert an ExaBGP configuration with the existing ExaBGP parser,
migration and serializer. The default diagnostic name is supplied.conf.

Mode: read-only, offline | Wire: `ze-exabgp:show-exabgp-migration-config`
Usage: `show exabgp migration config <content> [dry-run] [name <name>]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `dry-run` | `flag` |  |  | Preview conversion diagnostics without returning converted bytes. | Run the conversion and retain its warnings and process information, but answer no converted bytes, matching a standalone configuration conversion preview. |
| `content` | `string` | yes |  | ExaBGP input bytes in padded base64, at most 195,840 bytes. | ExaBGP source bytes in padded base64, bounded to 195,840 decoded bytes. Content is withheld from command history and accounting. No file is opened or written. |
| `name` | `string` |  |  | Filename label for diagnostics; no file is opened. | Optional filename label without a directory or control characters. Used only in diagnostics; it never selects a daemon file. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show exabgp migration environment`

Parse, validate and map an ExaBGP INI environment file to Ze
configuration. Values are returned, never installed in the daemon environment.
The default diagnostic name is supplied.env.

Mode: read-only, offline | Wire: `ze-exabgp:show-exabgp-migration-environment`
Usage: `show exabgp migration environment <content> [dry-run] [name <name>]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `dry-run` | `flag` |  |  | Report the unsupported dry-run choice and return the conversion. | Retain the standalone environment conversion behavior: report that dry-run is not supported for environment conversion and still return the converted bytes. |
| `content` | `string` | yes |  | ExaBGP input bytes in padded base64, at most 195,840 bytes. | ExaBGP source bytes in padded base64, bounded to 195,840 decoded bytes. Content is withheld from command history and accounting. No file is opened or written. |
| `name` | `string` |  |  | Filename label for diagnostics; no file is opened. | Optional filename label without a directory or control characters. Used only in diagnostics; it never selects a daemon file. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show fib dummy`

Lists every best route the system RIB selected and handed to fib-dummy. Each row is held in memory only and written to no forwarding table, so every row carries programmed=no. Named-table static routes, policy routing, the IPsec tunnel-source guard, and interface addresses are outside the system RIB and untouched.

Mode: read-only
Usage: `show fib dummy`
Answer shape: `tab`
Address fields: `prefix`, `next-hop`
Column orders: `table`, `prefix`, `protocol`, `route-type`, `next-hop`, `interface`, `paths`, `programmed`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show fib dummy counters`

Reports the count of routes fib-dummy holds in memory, the install, replace, removal, invalid-change and refused MPLS label totals since startup, and forwarding=none to confirm no route is written to any forwarding table.

Mode: read-only
Usage: `show fib dummy counters`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show fib kernel`

Mode: read-only
Usage: `show fib kernel`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show fib p4`

Mode: read-only
Usage: `show fib p4`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show fib vpp`

Mode: read-only
Usage: `show fib vpp`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show firewall domain-group`

Lists each group with its names, the addresses Ze is enforcing for
them, when each name last resolved, and what the last answer said.
Read this before a commit to confirm a group has data.

Mode: read-only | Wire: `ze-firewall:show-domain-group-status`
Usage: `show firewall domain-group [name <name>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` |  |  | Group name; omit to list every group | A group from the firewall configuration. A name no group carries is an error that lists the groups present. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show firewall group`

Without arguments, lists all known groups. With a name,
shows the set elements. Reads from the last applied config, not the
kernel.

Mode: read-only | Wire: `ze-firewall:show-group`
Usage: `show firewall group`

**Requires backend:** `kernel`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show firewall irr`

Lists each configured reference with the stored
copy the firewall enforces for it: its status, prefix counts, server,
generation, check and refresh times. Use this to confirm that IRR prefix-lists
are stored and current before committing firewall config.

Mode: read-only | Wire: `ze-firewall:show-irr-status`
Usage: `show firewall irr`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `prefix`

### `show firewall irr prefix`

Without a pipe filter, lists all IPv4 and IPv6 prefixes the
firewall enforces for every configured reference. Narrow to one ASN or AS-SET with
'show firewall irr prefix \| limit name \<asn-or-as-set\>'.

Mode: read-only | Wire: `ze-firewall:show-irr-prefix`
Usage: `show firewall irr prefix`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Narrow enforced prefixes by ASN or AS-SET name

### `show firewall ruleset`

Joins applied desired state with kernel counters from
the kernel backend. Without a pipe filter, returns every applied table. Narrow
to one table with 'show firewall ruleset \| limit name \<name\>' (the bare table
name without the ze\_ backend prefix).

Mode: read-only | Wire: `ze-firewall:show-ruleset`
Usage: `show firewall ruleset`

**Requires backend:** `kernel`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Narrow firewall rulesets by table name

### `show firewall trace`

Evaluates a synthetic packet against the last applied
firewall tables without sending traffic or mutating dataplane state. Works across
all firewall backends and returns per-term match steps, actions, and final verdict.

Mode: read-only | Wire: `ze-firewall:show-trace`
Usage: `show firewall trace <table> [chain <chain>] [protocol <tcp|udp|icmp|icmpv6>] [source-address <source-address>] [destination-address <destination-address>] [source-port <source-port>] [destination-port <destination-port>] [input-interface <input-interface>] [output-interface <output-interface>] [connection-state <new|established|related|invalid>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `table` | `string` | yes |  | Applied firewall table name. | Bare name of the applied firewall table to trace, without the ze\_ backend prefix. |
| `chain` | `string` |  |  | Entry chain name to start evaluation. | Optional entry chain name within the table. Defaults to the lowest-priority base chain when omitted. |
| `protocol` | `enum` |  | `tcp`, `udp`, `icmp`, `icmpv6` | Packet L4 protocol. | L4 protocol of the synthetic packet. |
| `source-address` | `string` |  |  | Packet source IP address. | Source IPv4 or IPv6 host address of the synthetic packet. |
| `destination-address` | `string` |  |  | Packet destination IP address. | Destination IPv4 or IPv6 host address of the synthetic packet. |
| `source-port` | `uint` |  |  | Packet source transport port. | Source transport port of the synthetic packet. |
| `destination-port` | `uint` |  |  | Packet destination transport port. | Destination transport port of the synthetic packet. |
| `input-interface` | `string` |  |  | Packet input interface name. | Input interface name of the synthetic packet. |
| `output-interface` | `string` |  |  | Packet output interface name. | Output interface name of the synthetic packet. |
| `connection-state` | `enum` |  | `new`, `established`, `related`, `invalid` | Packet connection tracking state. | Connection tracking state of the synthetic packet. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show fleet alarm`

Show open hub-derived fleet alarms across authorized managed devices, including occurrence identity, severity, subject, opening time, authorized totals, and continuation paging. Narrow or page with \| severity, \| kind, \| device, \| hidden, \| cursor, and \| first \<N\>.

Mode: read-only | Wire: `ze-managed:show-fleet-alarm`
Usage: `show fleet alarm`
Answer shape: `tab`
Column orders: `total`, `counts`, `has-more`, `cursor`, `snapshot-id`, `degraded`, `degraded-reason`, `alarms`; `id`, `kind`, `severity`, `scope`, `device`, `subject`, `summary`, `detail`, `since`, `hidden-behind`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `first` `<value>` -- Limit open alarms returned per page (1 to 1024)
- `cursor` `<value>` -- Continue an open-alarm listing from a prior page cursor
- `device` `<value>` -- Filter open alarms by managed device name
- `hidden` `<value>` -- Filter open alarms by hidden state: true or false
- `kind` `<value>` -- Filter open alarms by registered alarm kind
- `severity` `<value>` -- Filter open alarms by severity: critical, warning, or informational

**Subcommands:** `history`

### `show fleet alarm history`

Show one managed device's retained alarm openings and clearings over the hub retention period, with earliest retained time, truncation status, and continuation paging. Select the device with \| limit name \<name\> and page with \| first \<N\> and \| cursor \<token\>.

Mode: read-only | Wire: `ze-managed:show-fleet-alarm-history`
Usage: `show fleet alarm history`
Answer shape: `tab`
Column orders: `device`, `total`, `has-more`, `cursor`, `snapshot-id`, `retained-since`, `truncated`, `degraded`, `degraded-reason`, `events`; `id`, `kind`, `severity`, `scope`, `device`, `subject`, `summary`, `detail`, `opened`, `cleared`, `cleared-at`, `hidden`, `hidden-behind`, `hidden-unknown`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `first` `<value>` -- Limit history events returned per page (1 to 512)
- `cursor` `<value>` -- Continue alarm history from a prior page cursor
- `limit` `name` `<value>` -- Select one managed device by name

### `show fleet audit`

Show centralized hub-side fleet audit entries newest first across authorized managed devices. Narrow entries with command-specific pipe filters: device, type, since, and until.

Mode: read-only | Wire: `ze-managed:show-fleet-audit`
Usage: `show fleet audit`
Answer shape: `tab`
Column orders: `seq`, `event-time`, `receipt-time`, `type`, `device`, `actor`, `surface`, `outcome`, `version`, `previous-version`, `diagnostic-code`, `summary`, `metadata`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `device` `<value>` -- Select fleet audit entries for one managed device
- `since` `<value>` -- Select fleet audit entries at or after an RFC 3339 timestamp
- `type` `<value>` -- Select fleet audit entries by dot-separated event type
- `until` `<value>` -- Select fleet audit entries at or before an RFC 3339 timestamp

### `show fleet device`

Show one managed device's connection and configuration history on this hub. Narrow to a device with \| limit name \<name\>.

Mode: read-only | Wire: `ze-managed:fleet-device`
Usage: `show fleet device`
Answer shape: `doc`
Column orders: `name`, `connected`, `config-state`, `labels`, `hub-version`, `device-version`, `last-fetch`, `last-fetch-result`, `connected-since`, `last-seen`, `source-address`, `ever-connected`, `diverged`, `removed`, `first-connected`, `last-ack`, `ack-version`, `ack-result`, `ack-error`, `last-fetch-error`, `persisted`, `unreadable`, `removed-at`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one managed device by name

**Subcommands:** `health`, `inventory`

### `show fleet device health`

Show one managed device's latest reported component health status and per-component results, or report that none has been received. Narrow to a device with \| limit name \<name\>.

Mode: read-only | Wire: `ze-managed:fleet-device-health`
Usage: `show fleet device health`
Answer shape: `doc`
Column orders: `name`, `connected`, `reported`, `status`, `received-at`, `checked-at`, `components`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one managed device by name

### `show fleet device inventory`

Show one managed device's latest reported hardware and software inventory, or report that none has been received. Narrow to a device with \| limit name \<name\>.

Mode: read-only | Wire: `ze-managed:fleet-device-inventory`
Usage: `show fleet device inventory`
Answer shape: `doc`
Column orders: `name`, `connected`, `reported`, `status`, `received-at`, `collected-at`, `software-version`, `model`, `serial`, `cpu`, `nic`, `memory`, `storage`, `dmi`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one managed device by name

### `show fleet devices`

List the devices this hub declares or remembers.

Mode: read-only | Wire: `ze-managed:fleet-devices`
Usage: `show fleet devices`
Answer shape: `tab`
Column orders: `name`, `connected`, `config-state`, `labels`, `hub-version`, `device-version`, `last-fetch`, `last-fetch-result`, `connected-since`, `last-seen`, `source-address`, `ever-connected`, `diverged`, `removed`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `label` `<value>` -- Select devices with this key=value label

### `show fleet divergence`

On a hub: what differs between the configuration this hub serves a
managed client and the one the client holds, as a list of changes
with every secret masked, their count, both hashes, when the
client's configuration became active and when the hub received it,
and any revert decision. Select the client with \| limit name \<client\>.
It answers no configuration text.

Mode: read-only, offline | Wire: `ze-managed:fleet-divergence-show`
Usage: `show fleet divergence`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one managed client by name

**Subcommands:** `list`

### `show fleet divergence list`

On a hub: every managed client whose held configuration this hub
keeps, with both hashes, the two times, the revert decision and
whether a server block still declares the client.

Mode: read-only, offline | Wire: `ze-managed:fleet-divergence-list`
Usage: `show fleet divergence list`
Answer shape: `tab`
Column orders: `client`, `declared`, `device-version`, `hub-version`, `edited-at`, `received-at`, `revert`, `unreadable`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show fleet health`

Show aggregated component health across declared managed devices, including healthy, degraded, down, and unreported counts plus the degraded or down devices.

Mode: read-only | Wire: `ze-managed:fleet-health`
Usage: `show fleet health`
Answer shape: `doc`
Column orders: `total`, `healthy`, `degraded`, `down`, `unreported`, `devices`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show fleet sample latest`

Show the latest metric observations reported by authorized managed devices, with hub receipt time, age, availability status, and registered figures. Narrow, rank, or fold observations with command-specific pipe filters such as device, label, figure, reduce, and rank.

Mode: read-only | Wire: `ze-managed:show-fleet-sample-latest`
Usage: `show fleet sample latest`
Answer shape: `tab`
Column orders: `device`, `status`, `connected`, `declared`, `has-report`, `received-at`, `age-seconds`, `device-time`, `labels`, `figures`, `unsupported`; `figure`, `unit`, `aggregation`, `value`, `ratio`, `contributors`, `missing`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `device` `<value>` -- Select one managed device by exact registry name
- `figure` `<value>` -- Select one registered sample figure
- `label` `<value>` -- Select managed devices with this key=value label
- `rank` `<value>` -- Sort measured devices descending by one figure
- `reduce` -- Fold selected observations across matching devices

### `show fleet sample series`

Show dual-resolution metric history series across authorized managed devices over a half-open UTC time range, preserving offline gaps, bucket coverage, weighted averages, and exact aligned peaks. Narrow or fold observations with command-specific pipe filters such as device, label, figure, from, until, reduce, and points.

Mode: read-only | Wire: `ze-managed:show-fleet-sample-series`
Usage: `show fleet sample series`
Answer shape: `tab`
Column orders: `device`, `figure`, `unit`, `resolution`, `start`, `end`, `value`, `sum`, `max`, `ratio`, `count`, `observed-minutes`, `total-minutes`, `coverage`, `gap`, `contributors`, `missing`, `labels`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `device` `<value>` -- Select one managed device by exact registry name
- `figure` `<value>` -- Select one registered sample figure
- `from` `<value>` -- Set series start time as an RFC 3339 UTC instant
- `label` `<value>` -- Select managed devices with this key=value label
- `points` `<value>` -- Limit each series to at most N points (1 to 2112)
- `reduce` -- Fold matching devices per figure and UTC slot
- `until` `<value>` -- Set series end time as an RFC 3339 UTC instant

### `show fleet sample storage`

Show hub-wide metric history storage usage, configured and effective retention, budget caps, capacity pressure, checkpoint health, and caller-scoped per-device byte usage.

Mode: read-only | Wire: `ze-managed:show-fleet-sample-storage`
Usage: `show fleet sample storage`
Answer shape: `doc`
Column orders: `interval-seconds`, `configured-retention-days`, `effective-retention-seconds`, `used-bytes`, `hub-budget-bytes`, `device-budget-bytes`, `capacity-pressure`, `oldest-sample`, `device-count`, `last-checkpoint-at`, `last-checkpoint-age-seconds`, `checkpoint-failed`, `last-checkpoint-error`, `corrupt-shards`, `rejected-reports`, `rate-limited-reports`, `devices`; `device`, `used-bytes`, `latest-bytes`, `shard-bytes`, `oldest-sample`, `newest-sample`, `capacity-pressure`, `effective-retention-seconds`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show fleet status`

Reports whether this device is managed and frozen, the hub its
configuration declares, the hash of the last configuration the hub
gave it (the baseline), the hash of the configuration it runs, and
whether the two differ. It reads the store and changes nothing, so
ze show fleet status answers with no daemon too, and the answer
says whether a running daemon gave it.

Mode: read-only, offline | Wire: `ze-managed:show-fleet-status`
Usage: `show fleet status`
Answer shape: `doc`
Column orders: `managed`, `frozen`, `hub-declared`, `hub-name`, `hub-address`, `baseline-recorded`, `baseline-hash`, `active-recorded`, `active-hash`, `diverged`, `daemon-answered`, `client`, `connection`, `holding`, `held-by-hub`, `revert-offered`, `chain-hash`, `chain-state`, `last-resync`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show flow export`

Without arguments, lists all configured collectors. With 'name \<name\>', shows
details for that collector including protocol stats and errors. Returns
not-configured when no exporter is active.

Mode: read-only | Wire: `ze-flowexport:show-flow-export`
Usage: `show flow export [name <name>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` |  |  | Collector name (used with 'name \<name\>'). | The value is the key of a configured collector. Ze returns that one collector with its protocol counters and errors, and answers 'collector not found' for any other value. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show flow recent`

Without arguments, returns every ring record (oldest to newest, up to the
configured recent-flow-ring capacity). With 'dst \<prefix\>', filters to flows
whose destination is inside that prefix. The ring is fed only while conntrack
export is enabled; the filter is by destination prefix (conntrack is
host-global and carries no ingress interface).

Mode: read-only | Wire: `ze-flowexport:show-flow-recent`
Usage: `show flow recent [dst <dst>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `dst` | `string` |  |  | Destination prefix or address to filter by (used with 'dst \<prefix\>'). | The value is an IPv4 or IPv6 prefix in CIDR form, or a bare address, which Ze reads as a /32 or a /128. Ze keeps only the ring records whose destination is inside that prefix. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show geodns`

Returns whether the server is enabled, the bind addresses and
port, and the client-IP source mode. It also returns the zones, the nameserver,
host-set and source counts, and the current SOA serial.

Mode: read-only | Wire: `ze-geodns:show-geodns`
Usage: `show geodns`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show gnmi`

Returns listen address, TLS details, authentication mode, and the number of
active streaming subscribers.

Mode: read-only | Wire: `ze-gnmi:show-gnmi`
Usage: `show gnmi`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show health`

Returns per-component health (bgp, fib, iface, plugins, l2tp, etc.)
plus an overall status. Each component reports healthy, degraded, or
unhealthy with a reason. Start here when troubleshooting.
This runs a probe NOW and reports what the daemon is doing at this
moment. 'show plugin list' answers the other question, by replaying the setup
outcome each plugin recorded once, before main(), when it set itself up.

Mode: read-only | Wire: `ze-cmd:show-health`
Usage: `show health`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show host`

Sections: cpu, nic, dmi, memory, thermal, storage, kernel, platform. Use a
subcommand for one section, or 'show host all' for everything. The bare 'show
host' is an alias of 'show host all'. 'show host trend' lists the host
resources the daemon watches for growth that ends in exhaustion.

Mode: read-only | Wire: `ze-host:show-all`
Usage: `show host`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `all`, `cpu`, `dmi`, `kernel`, `memory`, `nic`, `platform`, `storage`, `thermal`, `trend`

### `show host all`

Returns every section (cpu, nic, dmi, memory, thermal, storage, kernel,
platform) as a single JSON response. Ideal for support bundles or automated
inventory collection.

Mode: read-only | Wire: `ze-host:show-all`
Usage: `show host all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show host cpu`

Returns vendor, model, core/thread topology, hybrid layout, scaling driver,
current/min/max frequencies, and throttle counts.

Mode: read-only | Wire: `ze-host:show-cpu`
Usage: `show host cpu`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show host dmi`

Returns system vendor, board name, BIOS version, and chassis type. Useful for
inventory or confirming which hardware model you are on.

Mode: read-only | Wire: `ze-host:show-dmi`
Usage: `show host dmi`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show host kernel`

Returns kernel release, command line, CPU microcode revision, boot time, and
security-relevant CPU flags (spectre mitigations, etc.).

Mode: read-only | Wire: `ze-host:show-kernel`
Usage: `show host kernel`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show host memory`

Returns DIMM sizes and, when the edac driver is present, correctable and
uncorrectable error counters. Non-zero ECC counts mean you should plan a DIMM
replacement.

Mode: read-only | Wire: `ze-host:show-memory`
Usage: `show host memory`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show host nic`

Returns driver, PCI vendor/device IDs, link speed, queue counts, and firmware
version. Virtual interfaces are excluded. Use this to confirm NIC firmware
before an upgrade.

Mode: read-only | Wire: `ze-host:show-nic`
Usage: `show host nic`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show host platform`

Reports read-only root, privilege level, systemd presence, gokrazy update
socket, reboot-allowed flag, persistent-storage writability, and fd limits.
Helps you understand what operations are possible on this particular
deployment.

Mode: read-only | Wire: `ze-host:show-platform`
Usage: `show host platform`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show host storage`

Returns size, model, transport type (nvme, sata, mmc, virtio), rotational
flag, and NVMe firmware version where applicable.

Mode: read-only | Wire: `ze-host:show-storage`
Usage: `show host storage`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show host thermal`

Returns hwmon sensor readings and per-CPU throttle counters. Non-zero throttle
counts mean the box has been running hot enough to slow down.

Mode: read-only | Wire: `ze-host:show-thermal`
Usage: `show host thermal`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show host trend`

Lists every host resource rule the daemon's trend monitor runs, such as
kernel-memory. Each entry gives the rule's state (not-present, warming-up,
quiet, confirming, active or unreadable), its level and limit with their unit,
how long it has been observed, the growth over the window it judged, and the
projected time to exhaustion when one exists. An active rule also carries the
warning it raised. The trend monitor runs only inside the daemon, so this
command needs a running daemon. It is not part of 'show host all'.

Mode: read-only | Wire: `ze-host:show-trend`
Usage: `show host trend`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show interface`

Without arguments, returns all interfaces with full detail.
Narrow with '\| limit name \<name\>' or '\| limit type \<type\>', and request full
detail with '\| extensive'. Subcommands: brief, counters, errors, rate \[\<name\>\],
scan, pppoe-client, delegated-prefix.

Mode: read-only, offline | Wire: `ze-iface:show-interface`
Usage: `show interface`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `extensive` -- Show full detail for matched interfaces
- `limit` `<name|type>` `<value>` -- Narrow interfaces by name or type

**Subcommands:** `brief`, `counters`, `delegated-prefix`, `errors`, `pppoe-client`, `rate`, `scan`

### `show interface brief`

It is the quick way to see what is up and what
addresses are assigned.

Mode: read-only | Wire: `ze-iface:show-interface-brief`
Usage: `show interface brief`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show interface counters`

Without a pipe filter, returns Rx and Tx statistics for every
interface. Narrow to one interface with 'show interface counters \| limit name \<name\>'.
A backend that keeps no statistics for an interface answers no counters available rather
than an error.

Mode: read-only | Wire: `ze-iface:show-interface-counters`
Usage: `show interface counters`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Narrow interface counters by interface name

### `show interface delegated-prefix`

One object per delegated-prefix entry of every enabled
unit, sorted by interface, unit and source: interface, unit, source (the
pppoe-client whose lease delegates the prefix), subnet-id, and state. state is
installed when the unit holds its address, which adds device, address (the
unit's address with its /64 length), prefix (the derived /64), delegated (the
whole delegated prefix), valid-lifetime and preferred-lifetime (whole seconds
remaining, 4294967295 meaning infinite). waiting means the source holds no
delegated prefix; too-small means the delegated prefix cannot hold the
subnet-id; not-installed means the address install failed. Each of those
three carries a reason, and the last two name the delegated prefix.

Mode: read-only | Wire: `ze-iface:show-interface-delegated-prefix`
Usage: `show interface delegated-prefix`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show interface errors`

Filters to only interfaces with non-zero Rx/Tx error or
drop counters. It is the quick way to find troubled links.

Mode: read-only | Wire: `ze-iface:show-interface-errors`
Usage: `show interface errors`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show interface pppoe-client`

One object per configured PPPoE client: its state, source
interface, session id, local and peer address, uptime, and the DNS servers
learned from IPCP (RFC 1877), primary first. dns-servers is an empty list
when the access concentrator supplied none; a configured system name-server
still takes precedence in resolv.conf. delegated-prefixes lists each prefix
the client's DHCPv6 lease holds (RFC 9915 IA\_PD) as prefix, valid-lifetime and
preferred-lifetime, sorted by prefix: the lifetimes are the whole seconds that
remain at the moment of the answer, 4294967295 meaning infinite, and the list
is empty when no prefix is delegated.

Mode: read-only | Wire: `ze-iface:show-interface-pppoe-client`
Usage: `show interface pppoe-client`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show interface rate`

Returns rx/tx bytes and packets per second. Pass an
interface name to narrow the output. Requires the rate tracker. For continuous
monitoring, use 'monitor interface rate' instead.

Mode: read-only | Wire: `ze-iface:show-interface-rate`
Usage: `show interface rate`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show interface scan`

Returns name, Ze type (ethernet, bridge, vxlan, etc.),
and MAC for each interface found. Pipe to table, yaml, or json for different
views. Use it during initial setup to see what the box has.

Mode: read-only | Wire: `ze-iface:show-interface-scan`
Usage: `show interface scan`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show irr`

One row per stored AS-SET: the server it came from, the prefix
counts, when the server last answered, when the next refresh is due, and the
consumers that enforce it. With refresh-interval 0 the schedule reads manual.

Mode: read-only | Wire: `ze-irr:show-irr`
Usage: `show irr`
Answer shape: `tab`
Column orders: `as-set`, `server`, `status`, `ipv4-count`, `ipv6-count`, `refreshed-at`, `checked-at`, `stale-since`, `next-refresh`, `generation`, `consumers`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show isis database`

Lists each LSP with its LSP ID, sequence number, remaining lifetime, checksum,
and overload bit, across Level-1 and Level-2. The own field is true on the
LSPs this node originated and false on the LSPs it learned from a neighbor.

Mode: read-only | Wire: `ze-isis:show-database`
Usage: `show isis database`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `detail`

### `show isis database detail`

Expands each LSP into its decoded TLVs (type, length, value) so you can read
exactly what each node advertises. It carries the same fields as the summary
view, the own field included.

Mode: read-only | Wire: `ze-isis:show-database-detail`
Usage: `show isis database detail`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show isis hostname`

Maps each System ID to the hostname it advertises in TLV 137.

Mode: read-only | Wire: `ze-isis:show-hostname`
Usage: `show isis hostname`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show isis interface`

Returns level, circuit type, metric, hello interval, hold multiplier, passive
flag, DIS state, and the count of Up adjacencies per circuit.

Mode: read-only | Wire: `ze-isis:show-interface`
Usage: `show isis interface`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show isis neighbor`

Returns the neighbor System ID, interface, level, adjacency state, and hold
time for each IS-IS neighbor.

Mode: read-only | Wire: `ze-isis:show-neighbor`
Usage: `show isis neighbor`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show isis route`

Lists each prefix the SPF installed with its metric, level, up/down bit, and
next-hops (address and outgoing interface).

Mode: read-only | Wire: `ze-isis:show-route`
Usage: `show isis route`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `ipv6`

### `show isis route ipv6`

Lists each IPv6 prefix the SPF installed with its metric, level, and next-hops
(link-local address and outgoing interface).

Mode: read-only | Wire: `ze-isis:show-route-ipv6`
Usage: `show isis route ipv6`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show isis spf-log`

Returns the most recent SPF runs with their timestamp, level, trigger,
duration, and node count.

Mode: read-only | Wire: `ze-isis:show-spf-log`
Usage: `show isis spf-log`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp`

Without a subcommand, shows a summary of tunnels and
sessions.

Mode: read-only | Wire: `ze-l2tp:summary`
Usage: `show l2tp`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `config`, `cqm`, `echo`, `health`, `listeners`, `observer`, `reliable`, `session`, `sessions`, `statistics`, `tunnel`, `tunnels`

### `show l2tp config`

Returns the effective config after defaults and
overrides. Confirms what the daemon uses.

Mode: read-only | Wire: `ze-l2tp:config`
Usage: `show l2tp config`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp cqm`

Pass a login name for one subscriber or 'summary' for
an overview. Use it to diagnose a poor subscriber experience.

Mode: read-only | Wire: `ze-l2tp:cqm`
Usage: `show l2tp cqm`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp echo`

Returns echo request and reply counters and round-trip
times. Rising loss or high RTT indicates a degraded line.

Mode: read-only | Wire: `ze-l2tp:echo`
Usage: `show l2tp echo`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp health`

Sorts sessions by echo loss ratio (worst first). Shows
subscriber login, session state, echo count, average RTT, and CQM bucket count.
Reports how many sessions are degraded.

Mode: read-only | Wire: `ze-l2tp:show-health`
Usage: `show l2tp health`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp listeners`

Lists each bound address, port, and the number of
tunnels on it.

Mode: read-only | Wire: `ze-l2tp:listeners`
Usage: `show l2tp listeners`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp observer`

Returns the summary of all current event rings when run bare, or
the bounded event ring of one captured original when narrowed with '\| limit id \<id\>'
and optional tunnel-id/listener qualifiers.

Mode: read-only | Wire: `ze-l2tp:observer`
Usage: `show l2tp observer [expected-id <expected-id>] [listener <listener>] [tunnel-id <tunnel-id>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `expected-id` | `string` |  |  | Require the displayed immutable session reference. | Require the displayed immutable original reference. An ended original refuses instead of selecting a replacement with the same numeric IDs. |
| `listener` | `string` |  |  | Configured listener name or bound IP:port. | Configured listener name or bound IP:port from the listener inventory. Equal session and tunnel IDs on different listeners require this qualifier. |
| `tunnel-id` | `string` |  |  | Original local tunnel ID. | Restrict selection to the local tunnel carrying the original session. A session ID shared by several tunnels requires this qualifier. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `id` `<value>` -- Narrow L2TP display output by local tunnel or session ID

**Subcommands:** `all`

### `show l2tp observer all`

Return the summary of every current event ring with its original identity.

Mode: read-only | Wire: `ze-l2tp:observer`
Usage: `show l2tp observer all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp pool`

Mode: read-only
Usage: `show l2tp pool`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp reliable`

Returns send and receive sequence numbers, window size,
and retransmit queue depth. Check here when tunnel control messages stop
moving.

Mode: read-only | Wire: `ze-l2tp:reliable`
Usage: `show l2tp reliable`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp session`

Capture one original by session ID with '\| limit id \<id\>', adding
tunnel-id, listener, or expected-id qualifiers when the ID is shared. Returns
its PPP state and assigned addresses. List all sessions with show l2tp sessions.

Mode: read-only | Wire: `ze-l2tp:session`
Usage: `show l2tp session [expected-id <expected-id>] [listener <listener>] [tunnel-id <tunnel-id>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `expected-id` | `string` |  |  | Require the displayed immutable session reference. | Require the displayed immutable original reference. An ended original refuses instead of selecting a replacement with the same numeric IDs. |
| `listener` | `string` |  |  | Configured listener name or bound IP:port. | Configured listener name or bound IP:port from the listener inventory. Equal session and tunnel IDs on different listeners require this qualifier. |
| `tunnel-id` | `string` |  |  | Original local tunnel ID. | Restrict selection to the local tunnel carrying the original session. A session ID shared by several tunnels requires this qualifier. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `id` `<value>` -- Narrow L2TP display output by local tunnel or session ID

**Subcommands:** `history`, `traffic`

### `show l2tp session history`

Read the timestamped FSM transition history of one captured
original selected with '\| limit id \<id\>'. Qualify an ambiguous session ID with
tunnel-id and listener.

Mode: read-only | Wire: `ze-l2tp:session-history`
Usage: `show l2tp session history [expected-id <expected-id>] [listener <listener>] [tunnel-id <tunnel-id>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `expected-id` | `string` |  |  | Require the displayed immutable session reference. | Require the displayed immutable original reference. An ended original refuses instead of selecting a replacement with the same numeric IDs. |
| `listener` | `string` |  |  | Configured listener name or bound IP:port. | Configured listener name or bound IP:port from the listener inventory. Equal session and tunnel IDs on different listeners require this qualifier. |
| `tunnel-id` | `string` |  |  | Original local tunnel ID. | Restrict selection to the local tunnel carrying the original session. A session ID shared by several tunnels requires this qualifier. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `id` `<value>` -- Narrow L2TP display output by local tunnel or session ID

### `show l2tp session traffic`

Returns byte and packet counts, error counters, and current
rates for all current sessions, or for one captured original PPP control when
narrowed with '\| limit id \<id\>' and optional tunnel-id/listener qualifiers.

Mode: read-only | Wire: `ze-l2tp:session-traffic`
Usage: `show l2tp session traffic [expected-id <expected-id>] [listener <listener>] [tunnel-id <tunnel-id>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `expected-id` | `string` |  |  | Require the displayed immutable session reference. | Require the displayed immutable original reference. An ended original refuses instead of selecting a replacement with the same numeric IDs. |
| `listener` | `string` |  |  | Configured listener name or bound IP:port. | Configured listener name or bound IP:port from the listener inventory. Equal session and tunnel IDs on different listeners require this qualifier. |
| `tunnel-id` | `string` |  |  | Original local tunnel ID. | Restrict selection to the local tunnel carrying the original session. A session ID shared by several tunnels requires this qualifier. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `id` `<value>` -- Narrow L2TP display output by local tunnel or session ID

### `show l2tp sessions`

One line per session: local/remote ID, parent tunnel,
subscriber login, and uptime.

Mode: read-only | Wire: `ze-l2tp:sessions`
Usage: `show l2tp sessions`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp shaper`

Mode: read-only
Usage: `show l2tp shaper`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp statistics`

Tunnels and sessions established, control messages
sent and received, retransmits, and errors. It is the first command to run for
L2TP health.

Mode: read-only | Wire: `ze-l2tp:statistics`
Usage: `show l2tp statistics`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp tunnel`

Narrow by local tunnel ID with '\| limit id \<id\>'. Returns control channel
state, peer endpoint, hello interval, and all assigned sessions. Zero is refused
because RFC 2661 reserves it, and an unknown ID is refused with 'no tunnel with
local-tid'.

Mode: read-only | Wire: `ze-l2tp:tunnel`
Usage: `show l2tp tunnel`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `id` `<value>` -- Narrow L2TP display output by local tunnel or session ID

**Subcommands:** `history`

### `show l2tp tunnel history`

Timestamped FSM entries showing how the tunnel
reached its current state. Use this to diagnose a tunnel establishment
failure.

Mode: read-only | Wire: `ze-l2tp:tunnel-history`
Usage: `show l2tp tunnel history`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp tunnels`

One line per tunnel: local/remote ID, peer address,
session count, and uptime.

Mode: read-only | Wire: `ze-l2tp:tunnels`
Usage: `show l2tp tunnels`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ldp binding`

Lists local and remote label bindings for each FEC (prefix). Use this to
verify label distribution is working.

Mode: read-only | Wire: `ze-ldp:show-binding`
Usage: `show ldp binding`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ldp neighbor`

Returns peer address, transport address, session state, and hold time for each
LDP neighbor.

Mode: read-only | Wire: `ze-ldp:show-neighbor`
Usage: `show ldp neighbor`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show log levels`

Lists every registered logger with its current level. Use 'request log level'
to change a level at runtime without restarting.

Mode: read-only | Wire: `ze-log:bgp-log-levels`
Usage: `show log levels`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show log recent`

Filters (all optional): level \<lvl\>, component \<name\>, count \<N\>. Newest
entries first. Useful when you cannot access the log file directly.

Mode: read-only | Wire: `ze-log:bgp-log-recent`
Usage: `show log recent [level <disabled|debug|info|warn|err>] [component <component>] [count <count>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `level` | `enum` |  | `disabled`, `debug`, `info`, `warn`, `err` | Filter by log level | Keeps the entries whose level equals this value, and no other level. Without it every level is shown. |
| `component` | `string` |  |  | Filter by component name | Keeps the entries whose component name equals this value exactly. Without it every component is shown. |
| `count` | `uint` |  |  | Maximum number of entries | Stops the answer after this many entries, newest first. It MUST be 1 or more, and without it every buffered entry is shown. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `operation` `<value>` -- Filter entries by operation correlation ID
- `plugin` `<value>` -- Inspect recent logs from a running plugin process by endpoint name instead of the daemon

### `show metrics`

Returns matching Prometheus time series from the internal registry. Narrow to
one metric by name with \| limit name \<name\> and filter by labels with repeatable
label \<key\> \<value\> clauses (multiple label filters are ANDed).

Mode: read-only | Wire: `ze-cmd:show-metrics-query`
Usage: `show metrics [label <key> <value> ...]`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Filter Prometheus metrics to one metric by name

**Subcommands:** `label`, `list`, `pool`, `values`

### `show metrics list`

Useful for discovering what metrics exist before querying them.

Mode: read-only | Wire: `ze-cmd:bgp-metrics-list`
Usage: `show metrics list`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show metrics pool`

Returns allocated entries, reference counts, and deduplication hit
rates per attribute type. Watch the dedup rate to gauge how much
memory pooling is saving you.

Mode: read-only | Wire: `ze-bgp:pool-stats`
Usage: `show metrics pool`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show metrics values`

Outputs every registered metric with labels and values. Suitable
for feeding into Prometheus, Grafana, or curl-based monitoring.

Mode: read-only | Wire: `ze-cmd:bgp-metrics-values`
Usage: `show metrics values`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show mpls forwarding`

Each entry shows the incoming label, swap/push/pop operation, and outgoing
next-hop. Ze reads the data plane that 'interface backend' selects: the kernel MPLS
table, or VPP MPLS table 0. Pass 'limit N' to cap large tables.

Mode: read-only | Wire: `ze-mpls:show-forwarding`
Usage: `show mpls forwarding [limit <limit>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `limit` | `uint` |  |  | Maximum number of entries. | The value is a positive integer. Ze returns at most that many entries and sets truncated to true when the data plane holds more. Absent, the value is 100000. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show mtu`

Measures the path MTU to every IPsec, GRE, VXLAN, WireGuard, and IP-in-IP
tunnel endpoint and to the reference address. It derives each tunnel ceiling
from live encapsulation state. It reports each tunnel interface as oversized,
tight, under-utilized, or correct, with the commands that fix it. The run
changes nothing on the router. With host \<address\>, Ze measures one address
instead of the tunnels.

Mode: read-only | Wire: `ze-mtu:show-mtu`
Usage: `show mtu [host <host>] [search <exhaustive>] [view <detail>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `host` | `union` |  |  | Measure one address instead of the tunnel endpoints. | The value follows the host keyword and names one IPv4 or IPv6 address. Ze measures the path MTU to that address alone and skips all tunnels and the reference address. Ze refuses a hostname because probes go to the typed address. |
| `search` | `enum` |  | `exhaustive` | exhaustive: a slower run that probes every size and discards the cached and reported path MTU. | The bare word exhaustive makes the run slower and its figure comes from probing every size on the wire: the path MTU the kernel remembered and the value a router reported are both discarded, so a stale or poisoned cache value cannot reach the answer. |
| `view` | `enum` |  | `detail` | detail: report every probe sent and every reply received. | The bare word detail adds, per target, the size of every probe sent and the answer each one received, so an operator can follow how the value was found. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show neighbor`

Lists IPv4 ARP and IPv6 ND entries with MAC addresses and
states. Pass ipv4 or ipv6 to filter by address family. No argument shows both.
For the IPv4-only view, 'show arp' is a shortcut.

Mode: read-only | Wire: `ze-iface:show-neighbor`
Usage: `show neighbor [family <ipv4|ipv6|any|all>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `family` | `enum` |  | `ipv4`, `ipv6`, `any`, `all` | Address family filter | Selects the address family the answer carries. The default when it is absent is both families. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show nexthop-table`

Mode: read-only
Usage: `show nexthop-table`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf`

Returns the router-id, the areas, the ABR and ASBR status, and the
stub-router (max-metric) state.

Mode: read-only | Wire: `ze-ospf:show-ospf`
Usage: `show ospf`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `border-routers`, `database`, `graceful-restart`, `instance`, `interface`, `ipv6`, `ldp-sync`, `neighbor`, `route`, `segment-routing`, `spf`, `te-database`, `virtual-links`

### `show ospf border-routers`

Lists each reachable ABR/ASBR with its router-id, cost, next-hops, and area.

Mode: read-only | Wire: `ze-ospf:show-border-routers`
Usage: `show ospf border-routers`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf database`

Lists each LSA with its LS Type, Link State ID, Advertising Router, sequence
number, age, and checksum.

Mode: read-only | Wire: `ze-ospf:show-database`
Usage: `show ospf database`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `asbr-summary`, `external`, `network`, `nssa-external`, `opaque-area`, `opaque-as`, `opaque-link`, `router`, `router-information`, `summary`

### `show ospf database asbr-summary`

RFC 2328 Section 12.4.3 states that a Type 4 Summary-LSA describes a route
to an AS boundary router. A Type 3 describes a route to a network instead.
Both come from an area border router, and both are flooded through one area.

Mode: read-only | Wire: `ze-ospf:show-database-asbr-summary`
Usage: `show ospf database asbr-summary`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf database external`

RFC 2328 Section 12.4.4 states that an AS boundary router originates an
AS-external-LSA. The LSA describes a route to a destination in another
Autonomous System, and it is flooded throughout the AS. Ze reads the AS-wide
store for it, so no area appears in the answer.

Mode: read-only | Wire: `ze-ospf:show-database-external`
Usage: `show ospf database external`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf database network`

RFC 2328 Section 12.4.2 states that the Designated Router originates a
Network-LSA for a broadcast or NBMA network. The LSA lists the routers
connected to that network. It is flooded throughout a single area only. A
point-to-point link has no Designated Router, so it produces none.

Mode: read-only | Wire: `ze-ospf:show-database-network`
Usage: `show ospf database network`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf database nssa-external`

RFC 3101 Section 2.3 states that a Type 7 LSA is advertised only within a
single NSSA. A border router does not flood it into the backbone. It
translates selected Type 7 LSAs into Type 5 instead, so a translated route
appears under the AS-external view and not here.

Mode: read-only | Wire: `ze-ospf:show-database-nssa-external`
Usage: `show ospf database nssa-external`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf database opaque-area`

RFC 5250 Section 3 gives link-state type-10 an area-local scope: a
type-10 opaque LSA is not flooded beyond the borders of its area.
So this view is per area, and an area border router does not carry
what it lists into the backbone.

Mode: read-only | Wire: `ze-ospf:show-database-opaque-area`
Usage: `show ospf database opaque-area`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `detail`

### `show ospf database opaque-area detail`

A body with a typed decoder returns its TLVs, which are TE,
Router-Information, Extended and Segment-Routing. Every other body returns a
generic type, length and hex view (spec-ospf-ext-14).

Mode: read-only | Wire: `ze-ospf:show-database-opaque-area-detail`
Usage: `show ospf database opaque-area detail`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf database opaque-as`

RFC 5250 Section 3 floods link-state type-11 throughout the
autonomous system. It takes the scope of an AS-external (type-5)
LSA. A type-11 opaque LSA reaches every transit area. It is not
flooded into a stub area or an NSSA. A router does not originate
one into a connected stub area or NSSA. One received from a
neighbor inside such an area is rejected.

Mode: read-only | Wire: `ze-ospf:show-database-opaque-as`
Usage: `show ospf database opaque-as`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `detail`

### `show ospf database opaque-as detail`

A body with a typed decoder returns its TLVs, which are TE,
Router-Information, Extended and Segment-Routing. Every other body returns a
generic type, length and hex view (spec-ospf-ext-14).

Mode: read-only | Wire: `ze-ospf:show-database-opaque-as-detail`
Usage: `show ospf database opaque-as detail`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf database opaque-link`

RFC 5250 Section 3 gives link-state type-9 a link-local scope. A
type-9 opaque LSA is not flooded beyond the local subnetwork. This
view is therefore per link. No other link holds an LSA listed here,
and no router past the local segment holds one.

Mode: read-only | Wire: `ze-ospf:show-database-opaque-link`
Usage: `show ospf database opaque-link`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `detail`

### `show ospf database opaque-link detail`

A body with a typed decoder returns its TLVs, which are TE,
Router-Information, Extended and Segment-Routing. Every other body returns a
generic type, length and hex view (spec-ospf-ext-14).

Mode: read-only | Wire: `ze-ospf:show-database-opaque-link-detail`
Usage: `show ospf database opaque-link detail`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf database router`

RFC 2328 Section 12.4.1 states that every router originates a Router-LSA.
The LSA describes the collected states of the router's interfaces to one area.
It is flooded throughout a single area only, and Ze reads the per-area store
for it.

Mode: read-only | Wire: `ze-ospf:show-database-router`
Usage: `show ospf database router`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf database router-information`

OSPFv2 opaque type 4 and OSPFv3 function code 12, decoded into the
advertised informational capability bits and the TLV list. The address-family keyword
narrows the OSPFv3 part to one address family and leaves the OSPFv2 part whole.

Mode: read-only | Wire: `ze-ospf:show-database-router-information`
Usage: `show ospf database router-information [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `af`, `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf database summary`

RFC 2328 Section 12.4.3 states that an area border router originates a
Summary-LSA. A Type 3 Summary-LSA describes a route to a network outside the
area and inside the AS. Ze reads the per-area store for it.

Mode: read-only | Wire: `ze-ospf:show-database-summary`
Usage: `show ospf database summary`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf graceful-restart`

The restarter state (in-restart or not, grace end, reason) and the
per-neighbor helper sessions (which neighbors are being helped and their
remaining grace).

Mode: read-only | Wire: `ze-ospf:show-graceful-restart`
Usage: `show ospf graceful-restart`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf instance`

Lists each Instance ID with its router-id and the size of its isolated area,
interface, neighbor, and link-state database state.

Mode: read-only | Wire: `ze-ospf:show-instance`
Usage: `show ospf instance`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf interface`

Returns area, network-type, cost, ISM state, DR/BDR, hello/dead intervals,
priority, and passive flag per interface.

Mode: read-only | Wire: `ze-ospf:show-interface`
Usage: `show ospf interface`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `detail`

### `show ospf interface detail`

Returns the ISM state, the DR and BDR election detail, all three
timers, and the opaque-capable neighbor count.

Mode: read-only | Wire: `ze-ospf:show-interface-detail`
Usage: `show ospf interface detail`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf ipv6`

Lists each configured address family (ipv6-unicast, ipv6-multicast,
ipv4-unicast, ipv4-multicast) with its Instance ID, router-id, and
neighbor/interface counts, so multiple AF instances on a link are
distinguishable.

Mode: read-only | Wire: `ze-ospf:show-ipv6`
Usage: `show ospf ipv6`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `database`, `graceful-restart`, `instance`, `interface`, `neighbor`, `route`, `segment-routing`, `spf`

### `show ospf ipv6 database`

Base types decode into named fields; unknown function codes fall back to a
scope-aware header + body-hex view (spec-ospf-ext-14).

Mode: read-only | Wire: `ze-ospf:show-ospfv3-database`
Usage: `show ospf ipv6 database [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `detail`, `extended`, `router`, `router-information`, `scope`, `segment-routing`

### `show ospf ipv6 database detail`

The parent command decodes the base types only. This form decodes
every LSA body. An unknown function code then arrives as a scope-aware header
beside its body hex, rather than as a named record.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-database-detail`
Usage: `show ospf ipv6 database detail [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf ipv6 database extended`

Covers E-Router, E-Network, E-Inter-Area, E-AS-External, E-Link and
E-Intra-Area-Prefix. Each LSA decodes into named TLVs.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-database-extended`
Usage: `show ospf ipv6 database extended [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf ipv6 database router detail`

Each body decodes into its interface records: the type, the metric, the
Interface ID, the neighbor Interface ID and the neighbor Router ID. RFC 5340
Section 2.2 states that a Router-LSA no longer contains a network address and
expresses topology only.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-database-router-detail`
Usage: `show ospf ipv6 database router detail [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf ipv6 database router-information`

The LSA carries function code 12. Each one decodes into its
capability bits and its TLVs.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-database-router-information`
Usage: `show ospf ipv6 database router-information [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `af`, `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf ipv6 database scope area`

RFC 5340 Section 2.3 gives area scope to the router-LSA, the network-LSA,
the inter-area-prefix-LSA, the inter-area-router-LSA and the
intra-area-prefix-LSA. Ze reads the per-area store for them.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-database-scope-area`
Usage: `show ospf ipv6 database scope area [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf ipv6 database scope as`

RFC 5340 Section 2.3 states that an AS-scope LSA is flooded throughout the
routing domain, and that a router which originates one is an AS Boundary
Router. Ze reads the AS-wide store for it, and no area appears in the answer.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-database-scope-as`
Usage: `show ospf ipv6 database scope as [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf ipv6 database scope link`

Ze reads the per-interface Link-LSA store as well as the area store, so a
Link-LSA appears here beside its interface. RFC 5340 Section 2.3 states that a
link-local LSA is flooded on the local link and no further.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-database-scope-link`
Usage: `show ospf ipv6 database scope link [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf ipv6 database segment-routing`

This is a summary rather than a decode. The Segment Routing content lives in
the Router Information LSA and in the extended LSAs, and the two commands
above decode those LSAs in full.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-database-segment-routing`
Usage: `show ospf ipv6 database segment-routing [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf ipv6 graceful-restart`

The restarter state (in-restart or not, grace end, reason) and the
per-neighbor helper sessions (which neighbors are being helped and their
remaining grace).

Mode: read-only | Wire: `ze-ospf:show-ipv6-graceful-restart`
Usage: `show ospf ipv6 graceful-restart [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf ipv6 instance`

Each instance carries its address family, its Instance ID, its area
count, and its neighbor count.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-instance`
Usage: `show ospf ipv6 instance`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf ipv6 interface`

Returns per interface whether IPsec is configured, the protocol (ah/esp) and
SPI, and whether the kernel SA is installed. The key is never shown.

Mode: read-only | Wire: `ze-ospf:show-ipv6-interface`
Usage: `show ospf ipv6 interface [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `detail`

### `show ospf ipv6 interface detail`

Returns the ISM state, the DR and BDR by Router ID, the timers, the
local Interface ID, and the Instance ID.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-interface-detail`
Usage: `show ospf ipv6 interface detail [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf ipv6 neighbor`

Each neighbor carries the link-local address as its identity, the
adjacency state, the DR and BDR by Router ID, and the dead time.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-neighbor`
Usage: `show ospf ipv6 neighbor [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `detail`

### `show ospf ipv6 neighbor detail`

Returns the advertised Interface ID, the DD sequence, the decoded
Options (R/V6/E/N/AF), the list sizes, the last NSM event, and the timers.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-neighbor-detail`
Usage: `show ospf ipv6 neighbor detail [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf ipv6 route`

Lists each prefix an OSPFv3 SPF run computed, with its path type, cost,
next-hops and area. Each row names the address-family and instance-id of the
engine that computed it, so an IPv4-unicast instance's routes sit beside the
IPv6-unicast ones. show ospf route answers the OSPFv2 routes.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-route`
Usage: `show ospf ipv6 route [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf ipv6 segment-routing`

The configured SRGB/SRLB label ranges, the advertised SR-Algorithm,
this node's node Prefix-SIDs, and the Adjacency-SIDs allocated per adjacency.

Mode: read-only | Wire: `ze-ospf:show-ipv6-segment-routing`
Usage: `show ospf ipv6 segment-routing [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf ipv6 spf`

The history is read from every running OSPFv3 address family, and
each run names its address-family and instance-id. A router that
runs no OSPFv3 engine answers an empty list rather than an error.
That reads the same as a router whose engines have run no SPF yet.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-spf`
Usage: `show ospf ipv6 spf [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `detail`

### `show ospf ipv6 spf detail`

The command is read-only.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-spf-detail`
Usage: `show ospf ipv6 spf detail [address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `address-family` | `enum` |  | `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast`, `ipv4-multicast` | Limit the answer to one OSPFv3 address family. | Without it the view answers for every running OSPFv3 address family, and each row names its address-family and instance-id. With it the view answers for that one family. A family that is not running is refused, and the refusal names the running ones; show ospf ipv6 instance lists them too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf ldp-sync`

Lists each ldp-sync interface with its state (not-synchronized / hold-down /
synchronized), remaining hold-down, effective metric, and whether it is stuck
not-synchronized after having been synchronized.

Mode: read-only | Wire: `ze-ospf:show-ldp-sync`
Usage: `show ospf ldp-sync`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf neighbor`

Returns each neighbor's router-id, interface, adjacency state, DR/BDR,
priority, dead time, and address.

Mode: read-only | Wire: `ze-ospf:show-neighbor`
Usage: `show ospf neighbor`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `detail`

### `show ospf neighbor detail`

Returns the DD sequence, the decoded Options including the RFC 5250
O-bit, the request and summary list sizes, the last NSM event, and the
timers.

Mode: read-only | Wire: `ze-ospf:show-neighbor-detail`
Usage: `show ospf neighbor detail`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf route`

Lists each prefix with its path type (intra/inter/external-1/2), cost,
next-hops, and area.

Mode: read-only | Wire: `ze-ospf:show-route`
Usage: `show ospf route`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `fast-reroute`

### `show ospf route fast-reroute`

Lists each prefix's primary next-hops with their pre-computed loop-free
backup, protection class (node/link/downstream), and TI-LFA repair label
stack. Unprotected primaries are shown as unprotected.

Mode: read-only | Wire: `ze-ospf:show-route-fast-reroute`
Usage: `show ospf route fast-reroute`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf segment-routing`

The configured SRGB/SRLB label ranges, the advertised SR-Algorithm,
this node's node Prefix-SIDs, and the Adjacency-SIDs allocated per adjacency.

Mode: read-only | Wire: `ze-ospf:show-segment-routing`
Usage: `show ospf segment-routing`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf spf`

Returns the most recent per-area SPF runs with their timestamp, duration, node
count, and pending state.

Mode: read-only | Wire: `ze-ospf:show-spf`
Usage: `show ospf spf`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `detail`

### `show ospf spf detail`

Returns the candidate paths considered for each prefix, the winning
cost, and the RFC 2328 section 16.4 path-preference tie-break. The command is
read-only, so the route table and the SPF run count do not change.

Mode: read-only | Wire: `ze-ospf:show-spf-detail`
Usage: `show ospf spf detail`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf te-database`

Router addresses plus TE links with their Link ID, local/remote address,
link type, TE metric, bandwidths, admin group, and (for inter-AS links) remote
AS and remote ASBR.

Mode: read-only | Wire: `ze-ospf:show-te-database`
Usage: `show ospf te-database`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf virtual-links`

Lists each configured virtual link with its transit area, remote router-id,
adjacency state, computed cost, and transit next hop.

Mode: read-only | Wire: `ze-ospf:show-virtual-links`
Usage: `show ospf virtual-links`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ping`

Sends ICMP echo requests to \<dest\> (IP or hostname). Default count is 5.
Timeout uses Go duration syntax (e.g. 3s, 500ms). Confirms reachability from
this box, not from your workstation.

Mode: read-only, offline | Wire: `ze-ping:show-ping`
Usage: `show ping [dest <dest>] [count <count>] [size <size>] [timeout <timeout>] [do-not-fragment <honor-cache|bypass-cache>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `dest` | `string` |  |  | Target host or IP address. | The value is the first bare word of the command. A host name is resolved in either address family, and the family of the answer selects ICMPv4 or ICMPv6. |
| `count` | `uint` |  |  | Number of ping packets. | The value is the number of echo requests Ze sends, 1 to 100, paced 10 milliseconds apart. Absent, the value is 5. |
| `size` | `uint` |  |  | ICMP echo payload size in bytes (1-65507). Omit for the engine default. | Ze fills the payload to exactly this many bytes, with its marker copied into the front so a capture still identifies the sender. |
| `timeout` | `string` |  |  | Timeout duration. | The value is the time Ze waits for each reply, in Go duration syntax, 1s to 30s. Absent, the value is 5s. |
| `do-not-fragment` | `enum` |  | `honor-cache`, `bypass-cache` | Set the Don't Fragment bit; honor-cache obeys the cached path MTU, bypass-cache ignores it. | The keyword takes one of two values. honor-cache sets the Don't Fragment bit and honors the kernel's cached path MTU: a probe larger than the cached value is refused at send time, and a router's Fragmentation Needed answer updates the cache. bypass-cache sets the bit and ignores the cached value, so the probe is put on the wire at its full size. Absent, the kernel fragments a probe larger than the path, which is the behavior of before the keyword existed. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show pki certificate`

The detail view decodes one certificate narrowed with '\| limit name \<name\>'.
An export form writes it in a shape another program consumes, and each export form
is a command of its own.

Mode: read-only | Wire: `ze-pki:show-certificate`
Usage: `show pki certificate`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one certificate by configured store name

**Subcommands:** `bundle`, `fingerprint`, `pem`

### `show pki certificate bundle pem`

Device certificates only, selected with '\| limit name \<name\>': a CA certificate in the store holds no private key.

Mode: read-only | Wire: `ze-pki:show-certificate-bundle-pem`
Usage: `show pki certificate bundle pem confirm`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `confirm` | `flag` | yes |  | Confirm cleartext private-key export. | Confirm exporting the private key in cleartext; also requires an explicit RBAC grant. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one certificate by configured store name

### `show pki certificate fingerprint`

Select one certificate with '\| limit name \<name\>'. Without an algorithm, SHA-256.

Mode: read-only | Wire: `ze-pki:show-certificate-fingerprint`
Usage: `show pki certificate fingerprint [sha256|sha384|sha512]`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one certificate by configured store name

### `show pki certificate pem`

Use this form with '\| limit name \<name\>' to give the certificate to another system.

Mode: read-only | Wire: `ze-pki:show-certificate-pem`
Usage: `show pki certificate pem`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one certificate by configured store name

### `show pki certificates`

Shows name, type (CA or device), subject, issuer, expiry, and validity status.
Check here to find certificates approaching expiration.

Mode: read-only | Wire: `ze-pki:show-certificates`
Usage: `show pki certificates`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show pki local-ca pem`

Give this text to each client that must trust this node, in its
\`pki ca \<name\> certificate\` block. The output holds the certificate only:
the root private key never leaves the daemon.

Mode: read-only | Wire: `ze-pki:show-local-ca-pem`
Usage: `show pki local-ca pem`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show plugin conformance run`

The program is started in declare mode, the way 'show plugin
declarations' starts a configured plugin, and what it writes is judged with the
checks the daemon applies at Stage 1. One row is written for each check: its
name, the stage it belongs to, a verdict of pass, fail or not-judged, the
reason, and the change that fixes a failure. A behavior this version does not
judge keeps its row with the verdict not-judged, so an answer with no failure
is not full conformance. The command exits 1 when a check failed.
It runs in your own ze process only: the daemon starts no program a remote
caller names, and answers with the command to run in your own shell.

Mode: read-only, offline | Wire: `ze-plugin:show-conformance-run`
Usage: `show plugin conformance run <command> [name <name>]`
Answer shape: `tab`
Column orders: `check`, `stage`, `verdict`, `reason`, `fix`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `command` | `string` | yes |  | Run string of the program to check, as one quoted token | The run string an operator would configure under plugin external \<name\> run, as one quoted token. A shell starts it, and a relative path is read from the caller's directory. |
| `name` | `string` |  |  | Plugin name the report is written for | The plugin name the checks name in their refusals. It defaults to the file name of the program the run string starts. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show plugin declarations`

Each row names one plugin, says whether its code is in this
binary or in another one, and carries the commands it serves and the pipe
aliases it puts on them. Add 'config \<path\>' and the plugins that file
declares gain a row too, external ones included.
A plugin whose declaration could not be read keeps its row and says why in
the state field, so a plugin is never missing from the answer.
'show plugin list' answers the other question, which plugins this binary
carries and what each plugin's own init() recorded.

Mode: read-only, offline | Wire: `ze-plugin:show-declarations`
Usage: `show plugin declarations`
Answer shape: `tab`
Column orders: `name`, `kind`, `state`, `commands`, `pipes`, `reason`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `config`

### `show plugin declarations config`

The keyword types the value after it, so the reader of the
command line knows the token is a config file and not a plugin name. The file is
read with the daemon's own loader, so the answer covers the plugins the daemon
would start from it.

Mode: read-only, offline | Wire: `ze-plugin:show-declarations-config`
Usage: `show plugin declarations config <path>`
Answer shape: `tab`
Column orders: `name`, `kind`, `state`, `commands`, `pipes`, `reason`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `path` | `string` | yes |  | Path of the config file whose plugin blocks are read | One filesystem path, or - for a config arriving on stdin. A path that names no readable file is refused before the read, and a second path after it is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show plugin list`

Each row carries the plugin name, what it does, the address
families it handles, the RFCs it implements, the BGP capability codes it owns,
the config roots that load it, the plugins it depends on, uses when present or
starts after, its features, whether it carries a YANG schema, an NLRI decoder
or an NLRI encoder, the setup outcome its own init() recorded (succeeded, soft-failure,
hard-failure or unknown) and the reason the plugin gave. A plugin that
recorded nothing is listed as unknown, never omitted, and a plugin that
recorded and then did not register keeps its row.
The outcome replays a past event: it was recorded once, before main(),
and this command reads it back. 'show health' answers the other question,
by running a probe now and reporting what the daemon is doing at this
moment.

Mode: read-only, offline | Wire: `ze-plugin:show-list`
Usage: `show plugin list`
Answer shape: `tab`
Column orders: `name`, `description`, `outcome`, `families`, `rfcs`, `capabilities`, `config-roots`, `dependencies`, `optional-dependencies`, `start-after`, `features`, `yang`, `nlri-decoder`, `nlri-encoder`, `reason`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show policy chain`

Shows the effective import and export filter chains after group inheritance
is resolved. Without a direction keyword, shows both import and export.
Narrow to specific peers with '\| limit peer \<selector\>' (IP, peer name,
AS pattern such as as65001, or \*).

Mode: read-only | Wire: `ze-bgp:show-policy-chain`
Usage: `show policy chain [import|export]`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `peer` `<value>` -- Narrow policy inspection by peer selector

### `show policy list`

Shows each filter type and its implementing plugin. Check here
when building a new policy chain to see what filters you can use.

Mode: read-only | Wire: `ze-cmd:show-policy-list`
Usage: `show policy list`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show policy routes`

Lists PBR rules with match criteria and routing actions.

Mode: read-only | Wire: `ze-policyroute:show-policy-routes`
Usage: `show policy routes`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show policy test`

Feed a hex-encoded BGP UPDATE through a peer's external policy chain and
see its final decision and attribute modifications. Named in-process protocol
checks are marked not-evaluated, not simulated; the result does not establish
that those checks would accept a live UPDATE. Selecting one as a single-filter
override is refused. Read-only: no routes are actually forwarded.
Select the peer with '\| limit peer \<selector\>' (IP, peer name, or AS pattern
matching exactly one peer). The direction, filter, update, source-asn4 and
route-kind tokens can arrive in any order.

Mode: read-only | Wire: `ze-bgp:show-policy-test`
Usage: `show policy test <import|export> [filter <name>] update <hex> [route-kind <learned|local>] [source-asn4 <true|false>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `direction` | `enum` | yes | `import`, `export` | Which half of the chain to test | The word is required, and a call without it is refused. It picks which of the peer's two chains the UPDATE is fed through. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `peer` `<value>` -- Narrow policy inspection by peer selector

**Subcommands:** `filter`, `route-kind`, `source-asn4`, `update`

### `show pppoe`

Without a subcommand, shows a summary of active
sessions.

Mode: read-only | Wire: `ze-l2tp:pppoe-summary`
Usage: `show pppoe`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `interfaces`, `session`, `sessions`, `statistics`

### `show pppoe interfaces`

Lists each PPPoE-enabled interface with its service
name, session limit, and how many sessions are active now.

Mode: read-only | Wire: `ze-l2tp:pppoe-interfaces`
Usage: `show pppoe interfaces`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show pppoe session`

Narrow by local session ID with '\| limit id \<id\>'. Returns
discovery tags, LCP/NCP state, assigned addresses, and traffic counters. Zero is
refused because RFC 2516 reserves it, and an unknown id is refused with 'no
session with sid'. List all sessions with show pppoe sessions.

Mode: read-only | Wire: `ze-l2tp:pppoe-session`
Usage: `show pppoe session`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `id` `<value>` -- Narrow PPPoE session detail by local session ID

### `show pppoe sessions`

One line per session: session ID, MAC, subscriber
login, uptime, and assigned addresses.

Mode: read-only | Wire: `ze-l2tp:pppoe-sessions`
Usage: `show pppoe sessions`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show pppoe statistics`

Returns PADI, PADO, PADR, PADS, PADT counts, active
sessions, and errors. A rising PADI count with flat PADS means sessions are not
completing.

Mode: read-only | Wire: `ze-l2tp:pppoe-statistics`
Usage: `show pppoe statistics`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show probe-round`

Sends all probes concurrently for faster results than sequential traceroute.
Returns per-hop RTT and IP. Use probes and max-hops to tune accuracy vs speed.

Mode: read-only | Wire: `ze-traceroute:show-probe-round`
Usage: `show probe-round [dest <dest>] [probes <probes>] [max-hops <max-hops>] [timeout <timeout>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `dest` | `string` |  |  | Target host or IP address. | The value is the first bare word of the command. A host name is resolved in either address family, and the family of the answer selects ICMPv4 or ICMPv6. |
| `probes` | `uint` |  |  | Number of probes per hop. | The value is accepted in the range 1 to 10 and then not read: a probe round sends one probe at each time-to-live. |
| `max-hops` | `uint` |  |  | Maximum number of hops. | The value is the largest time-to-live Ze probes, 1 to 64. Absent, or set to 30, the round probes 16 hops. |
| `timeout` | `string` |  |  | Timeout duration. | The value is accepted in Go duration syntax, 1s to 30s, and then not read: a probe round waits one second for every answer. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show resolve rir`

Reads the RIR delegation table that ships with the binary, or the newer
copy an earlier 'update resolve rir' stored. Reaches no network. Reports the
registry, its whois server, and the delegated range that holds the AS number.
An AS number in no delegated range and a table that cannot be read are two
different answers.

Mode: read-only | Wire: `ze-resolve:show-rir`
Usage: `show resolve rir <asn>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `asn` | `union` | yes |  | AS number to look up. | The AS number in plain decimal or in asdot notation, which Ze parses to one 32-bit value before it searches the delegation table. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show rib`

Mode: read-only
Usage: `show rib`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show rib candidates`

Lists, per prefix, every path a protocol offered: the selected one, the ones standing by, and the ones an import chain hid. Each path shows its source, next hop, distance and metric, its tag, IS-IS level or OSPF route type when it carries one, and for a hidden path the chain that hid it: \`source\` (the protocol's own \`filter import\`) or \`central\` (\`rib filter import\`). \`prefix \<prefix\>\` limits the answer to one prefix.

Mode: read-only
Usage: `show rib candidates prefix <prefix>`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show route`

Lists installed routes with next-hop, interface, protocol,
and metric. Pass a CIDR prefix or 'default' to filter, or a route limit to cap
the output.

Mode: read-only | Wire: `ze-iface:show-route`
Usage: `show route [prefix <prefix>] [limit <limit>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `prefix` | `string` |  |  | CIDR prefix filter | A prefix in CIDR form, or the word default. Only routes for that prefix are listed, and every route is listed when it is absent. |
| `limit` | `uint` |  |  | Maximum number of routes | The largest number of routes the answer carries, given after the word limit. The default is 100000, and the answer says when it was truncated. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `lookup`

### `show route lookup`

Performs a longest-prefix-match and returns the
matching route with gateway, interface, protocol, and metric.

Mode: read-only | Wire: `ze-iface:show-route-lookup`
Usage: `show route lookup <ip>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `ip` | `string` | yes |  | Destination IP address to look up | One IPv4 or IPv6 address without a prefix length. The kernel answers with the route it selects for a packet to that address. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show rr peers`

Lists each RR client with session state and reflected route counts.

Mode: read-only | Wire: `ze-bgp:show-rr-peers`
Usage: `show rr peers`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show rr status`

Returns cluster ID, running state, and summary statistics
(reflected routes, client count).

Mode: read-only | Wire: `ze-bgp:show-rr-status`
Usage: `show rr status`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show rsvp-te fast-reroute`

Returns each configured facility-backup bypass LSP and each protected LSP with
its armed bypass, mode, and whether local protection is available and in use.

Mode: read-only | Wire: `ze-rsvpte:show-rsvp-te-fast-reroute`
Usage: `show rsvp-te fast-reroute`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show rsvp-te interface`

Returns reserved, available, and maximum bandwidth for each TE-enabled
interface.

Mode: read-only | Wire: `ze-rsvpte:show-rsvp-te-interface`
Usage: `show rsvp-te interface`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show rsvp-te lsp`

Returns state, role (ingress/transit/egress, or unspecified while the message or
configuration that created the LSP is still being handled), reserved bandwidth, and in/out labels for each LSP.

Mode: read-only | Wire: `ze-rsvpte:show-rsvp-te-lsp`
Usage: `show rsvp-te lsp`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show rsvp-te session`

Mode: read-only
Usage: `show rsvp-te session`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show rsvp-te tunnel`

Returns tunnel name, endpoints, signaling state, and active LSP.

Mode: read-only | Wire: `ze-rsvpte:show-rsvp-te-tunnel`
Usage: `show rsvp-te tunnel`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show runtime memory`

Returns allocated bytes, heap in-use, total allocations, GC cycles, and
last GC pause duration. Compare over time to spot leaks. For the OS-level
process memory (RSS/VSZ) use 'show system memory'.

Mode: read-only | Wire: `ze-cmd:show-system-memory`
Usage: `show runtime memory`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `plugin` `<value>` -- Inspect a running plugin process by endpoint name instead of the daemon

### `show schema events`

Shows which events a plugin can subscribe to.

Mode: read-only, offline | Wire: `ze-config-schema:show-schema-events`
Usage: `show schema events`
Answer shape: `tab`
Column orders: `method`, `module`, `description`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show schema handlers`

Maps module names to their implementing Go handler.

Mode: read-only, offline | Wire: `ze-config-schema:show-schema-handlers`
Usage: `show schema handlers`
Answer shape: `tab`
Column orders: `handler`, `module`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show schema list`

Shows module name, namespace, and revision for each schema.

Mode: read-only, offline | Wire: `ze-config-schema:show-schema-list`
Usage: `show schema list`
Answer shape: `tab`
Column orders: `module`, `namespace`, `wants-config`, `imports`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show schema methods`

Useful for plugin developers to discover available operations.

Mode: read-only, offline | Wire: `ze-config-schema:show-schema-methods`
Usage: `show schema methods`
Answer shape: `tab`
Column orders: `method`, `module`, `description`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show schema protocol`

Useful for checking compatibility between Ze versions.

Mode: read-only, offline | Wire: `ze-config-schema:show-schema-protocol`
Usage: `show schema protocol`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show secret decode`

Decode a supplied $9$ value to plaintext with the native codec.
Malformed values and one-way password hashes are refused. The plaintext is
returned to the requesting caller with the standalone final newline.

Mode: read-only, offline | Wire: `ze-config-cli:show-secret-decode`
Usage: `show secret decode content <content> [trim-line-ending]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Private operand in padded base64, at most 195,840 decoded bytes. | Private operand encoded as padded base64, at most 195,840 decoded bytes. The bytes are masked in history and accounting. No host file or key is read. |
| `trim-line-ending` | `flag` |  |  | Apply the standalone stdin trailing line-ending rule. | Remove at most one trailing LF and then one CR, as the standalone secret command does for stdin. Without this flag every input byte is preserved. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show secret encode`

Encode the literal supplied operand in the reversible $9$ form.
Empty values and values already carrying the $9$ prefix are refused. The result
is returned to the requesting caller with the standalone final newline.

Mode: read-only, offline | Wire: `ze-config-cli:show-secret-encode`
Usage: `show secret encode content <content> [trim-line-ending]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Private operand in padded base64, at most 195,840 decoded bytes. | Private operand encoded as padded base64, at most 195,840 decoded bytes. The bytes are masked in history and accounting. No host file or key is read. |
| `trim-line-ending` | `flag` |  |  | Apply the standalone stdin trailing line-ending rule. | Remove at most one trailing LF and then one CR, as the standalone secret command does for stdin. Without this flag every input byte is preserved. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show skill`

Prints one bundled skill's Markdown document. Select a skill name printed
by show skills using \| limit name \<name\>. An unknown name is refused.

Mode: read-only, offline | Wire: `ze-skills:show-skill`
Usage: `show skill [full]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `full` | `flag` |  |  | Return expanded content (with examples and patterns). | Print the expanded document, with examples and patterns, where the skill carries one. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one bundled agent skill by name

### `show skills`

Each skill is a Markdown document bundled with the binary, so it always
matches the running version. Prints each bundled skill with its one-line description.

Mode: read-only, offline | Wire: `ze-skills:show-skills`
Usage: `show skills`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show static`

Lists each static route with its prefix, next-hop, and interface.

Mode: read-only | Wire: `ze-static:show-static`
Usage: `show static`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show status`

The answer carries the uptime, the peer count and the daemon start time. This
command needs a running reactor, so a daemon that has none refuses it.

Mode: read-only | Wire: `ze-plugin:system-daemon-status`
Usage: `show status`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show storage smart`

Returns health status, temperature, power-on hours, and self-test schedule for
each block device. Replace drives that report failing health before they cause
data loss.

Mode: read-only | Wire: `ze-storage:show-smart`
Usage: `show storage smart`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show subscriber`

Counts by access type (PPPoE, L2TP, IPoE) with lightweight session rows.
Narrow to one session with '\| limit id \<id\>' and request full per-session detail
(assigned addresses, DNS, authentication state, rates, and accounting session ID)
with '\| extensive'.

Mode: read-only | Wire: `ze-l2tp:subscriber-summary`
Usage: `show subscriber`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `extensive` -- Show full detail for subscriber sessions
- `limit` `id` `<value>` -- Narrow subscriber sessions by subscriber ID

### `show sysctl`

Mode: read-only
Usage: `show sysctl`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show sysctl key`

Mode: read-only
Usage: `show sysctl key <key>`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show sysctl keys`

Mode: read-only
Usage: `show sysctl keys`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show sysctl profile`

Mode: read-only
Usage: `show sysctl profile <name>`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show sysctl profiles`

Mode: read-only
Usage: `show sysctl profiles`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system bad-packets`

Returns the bounded in-memory ring of recent offending wire frames captured
on malformed-message, RFC 7606, and task-panic recovery paths (newest first,
up to 16 records, each payload capped at 4096 bytes). Pipe through
'\| protocol \<name\>' to filter to one protocol.

Mode: read-only | Wire: `ze-cmd:show-system-bad-packets`
Usage: `show system bad-packets [count <count>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `count` | `uint` |  |  | Maximum number of bad packet records to return (1-16). | Maximum number of bad packet records to return (1 to 16, default 16). |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `protocol` `<value>` -- Filter captured bad packets to one protocol

### `show system conntrack`

Returns conntrack entry count, table size, timeouts,
and loaded modules. Requires the kernel backend. Check this when you suspect
conntrack table exhaustion is dropping traffic.

Mode: read-only | Wire: `ze-firewall:show-system-conntrack`
Usage: `show system conntrack`

**Requires backend:** `kernel`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system cpu`

Returns goroutine count, logical CPU count, and GOMAXPROCS setting.
Useful when the box feels sluggish and you want to see if Ze is
hogging threads.

Mode: read-only | Wire: `ze-cmd:show-system-cpu`
Usage: `show system cpu`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system date`

Useful for correlating log timestamps when the box is in a
different timezone than you are.

Mode: read-only | Wire: `ze-cmd:show-system-date`
Usage: `show system date`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system dns`

The answer lists every learned resolver record (its origin, interface,
unit, addresses, when it was received and when it expires), then
every dns-source consumer's selection: the router's own under the
consumer name system, and each consumer that published one (the LAN
resolver, each DHCP subnet, each RA unit, each subscriber pool). Each
selection carries its config path, the instance it belongs to, the
sources and mode evaluated, default true while the built-in default
list applies, the classes used and the servers handed on. A consumer
that has not published yet is absent: its plugin is not running or
has not received the first snapshot. A plugin removed while the
daemon runs withdraws its selection, so it is absent too.

Mode: read-only | Wire: `ze-system-dns:show-system-dns`
Usage: `show system dns`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system drift`

Runs read-only dataplane drift checks comparing Ze's intended state against
live programmed kernel or VPP state across every registered subsystem. Pipe
through '\| subsystem \<name\>' to inspect one registered subsystem.

Mode: read-only | Wire: `ze-cmd:show-system-drift`
Usage: `show system drift`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `subsystem` `<value>` -- Filter drift check to one registered subsystem

### `show system file-descriptors`

Summary mode: totals by type (socket, pipe, file). Detail mode: every
fd with its path and type. Linux only (reads /proc/self/fd). Check
this when you suspect fd exhaustion.

Mode: read-only | Wire: `ze-cmd:show-system-file-descriptors`
Usage: `show system file-descriptors [mode <summary|detail>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `mode` | `enum` |  | `summary`, `detail` | Display mode. | The word is optional and the default is summary. Detail keeps the totals and appends the descriptor rows, so the output grows with the number of open files. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system goroutines`

Modes: summary (groups by state), blocked (only lock/channel waiters),
full (all stacks). Default: summary. Share the output with support
when the daemon stops responding.

Mode: read-only | Wire: `ze-cmd:show-system-goroutines`
Usage: `show system goroutines [mode <summary|blocked|full>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `mode` | `enum` |  | `summary`, `blocked`, `full` | Display mode. | The word is optional and the default is summary. The blocked list carries each waiting goroutine with its id, its state and its stack, after the same totals. A full dump is one text block of up to 16 MB, so keep it for a hang. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `plugin` `<value>` -- Inspect a running plugin process by endpoint name instead of the daemon

### `show system kernel-log`

Reads from /dev/kmsg. Filter by syslog level (emerg through debug) and limit
with count. Without count, you get the newest 50 messages. Linux only. Useful
for spotting NIC errors or OOM events.

Mode: read-only | Wire: `ze-host:show-system-kernel-log`
Usage: `show system kernel-log [level <emerg|alert|crit|err|warning|notice|info|debug>] [count <count>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `level` | `enum` |  | `emerg`, `alert`, `crit`, `err`, `warning`, `notice`, `info`, `debug` | Filter by syslog level. | The word is the highest syslog level to show, and every more severe level is included with it. A digit from 0 to 7 is accepted in its place. Absent, or not a known level, nothing is filtered. |
| `count` | `uint` |  |  | Maximum number of messages. | The value is from 1 to 10000 and the default is 50. Ze reads the whole ring buffer, applies the level filter, then keeps the newest count messages. A value outside the range is ignored and the default applies. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system memory`

Returns VmRSS, VmSize, VmSwap, and thread count from /proc/self/status
(Linux only). This is what the operating system reports the process is
using. For the Go runtime allocator view (heap, GC), use
'show runtime memory'.

Mode: read-only | Wire: `ze-cmd:show-system-memory-map`
Usage: `show system memory`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `plugin` `<value>` -- Inspect a running plugin process by endpoint name instead of the daemon

### `show system ntp`

The answer carries enabled false alone when NTP is off. It carries the
same when the daemon has recorded no state yet, so the two cases read
alike. An enabled client answers whether it is synced, its source, the
offset, the stratum and the poll interval. The last-sync time is
present only after a synchronization has happened.

Mode: read-only | Wire: `ze-ntp:show-system-ntp`
Usage: `show system ntp`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `peers`

### `show system ntp peers`

Tells you whether your clock is synced and how far off each NTP server thinks
you are.

Mode: read-only | Wire: `ze-ntp:show-system-ntp-peers`
Usage: `show system ntp peers`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system platform`

Reports whether this is gokrazy, systemd, container, plain-linux, or
darwin, along with platform-specific capabilities.

Mode: read-only | Wire: `ze-cmd:show-system-platform`
Usage: `show system platform`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system profile`

Types: cpu (requires duration, e.g. 30s), heap, goroutine, allocs, mutex,
and block (instant snapshots). Bare output is pprof format you can open with
'go tool pprof'; pipe through '\| summary' for top functions in JSON.

Mode: read-only | Wire: `ze-cmd:show-system-profile`
Usage: `show system profile [type <cpu|heap|goroutine|allocs|mutex|block>] [duration <duration>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `type` | `enum` |  | `cpu`, `heap`, `goroutine`, `allocs`, `mutex`, `block` | Profile type. | The word is optional and the default is heap. Only cpu runs for a time and reads duration. The five others return at once. Bare output carries pprof bytes as base64 in data with format pprof-base64; pipe through '\| summary' for top functions in JSON. |
| `duration` | `string` |  |  | Profile duration. | The value is a Go duration with a unit, from 1s to 60s, and the default is 10s. Only a cpu profile reads it. A second cpu profile is refused while one runs. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `summary`; with-rows: `status`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `summary` -- Summarize top functions from the captured pprof profile
- `plugin` `<value>` -- Inspect a running plugin process by endpoint name instead of the daemon

### `show system reload history`

Returns the bounded circular history of recent configuration reload
transactions (newest first, up to 32 entries), including generation, operation
ID, trigger, outcome, duration, changed roots, transaction state, per-plugin
verify/apply/rollback timings, and errors. Pipe through '\| operation \<id\>' to
filter to one operation.

Mode: read-only | Wire: `ze-cmd:show-system-reload-history`
Usage: `show system reload history [count <count>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `count` | `uint` |  |  | Limit number of reload history entries. | Maximum number of reload history entries to return (1 to 32, default 32). |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `operation` `<value>` -- Filter entries by operation correlation ID

### `show system reload status`

Returns a generation counter, the outcome of the most recent reload
(applied or failed), when it finished, and the last operation ID when recorded.
The counter advances on every processed reload, including one that rejected or
changed nothing, so you can confirm a SIGHUP was acted on even when it
deliberately left the running config alone.

Mode: read-only | Wire: `ze-cmd:show-system-reload-status`
Usage: `show system reload status`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system sockets`

Every filter is optional and they combine. States use
kernel names (ESTABLISHED, LISTEN, TIME\_WAIT).
Linux only. Good for confirming listeners or spotting stuck connections.

Mode: read-only | Wire: `ze-cmd:show-system-sockets`
Usage: `show system sockets [protocol <tcp|udp>] [state <state>] [port <port>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `protocol` | `enum` |  | `tcp`, `udp` | Filter by protocol. | The word is optional. Absent, the list carries both protocols. Ze reads /proc/net/tcp and /proc/net/tcp6 for tcp, and the udp pair for udp. |
| `state` | `string` |  |  | Filter by socket state. | The value is a kernel state name such as established, listen or time\_wait, in any letter case. Only sockets in that state are listed. A UDP socket has no state to match. |
| `port` | `uint` |  |  | Filter by port number. | The value is a port number from 1 to 65535. A socket is listed when its local port or its remote port equals it. A value outside that range is ignored and the list is not filtered. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system subsystem list`

Shows you which components (bgp, dns, web, l2tp, etc.) are active,
stopped, or failed. Each row carries name, stage, running, command-count,
and process-mode ('internal' for in-daemon plugins or 'external' for forked
processes), plus pid for forked processes with a live OS PID (omitted for
in-daemon rows).

Mode: read-only | Wire: `ze-cmd:show-system-subsystem-list`
Usage: `show system subsystem list`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system trace`

Inspect the always-on Go execution flight recorder and its in-memory
snapshot ring. Without an id, returns recorder status and snapshot metadata
without raw trace bytes. With 'id \<id\>', returns one snapshot with base64
Go execution trace bytes for 'go tool trace'.

Mode: read-only | Wire: `ze-cmd:show-system-trace`
Usage: `show system trace [id <id>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `id` | `string` |  |  | Snapshot identifier to fetch. | Snapshot identifier returned by 'show system trace' or 'request system trace snapshot'. When present, returns that snapshot's metadata and base64-encoded Go trace payload. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system triage`

Returns a single bounded JSON snapshot combining build identity, component
health, daemon doctor findings, recent errors, active warnings, crash records,
unhealthy plugins, reload status, recent warning/error logs, and runtime vitals.
Start here when investigating a runtime bug.

Mode: read-only | Wire: `ze-cmd:show-system-triage`
Usage: `show system triage`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system update`

Shows the active update backend, running version, latest available version, and
last check time. Package-managed DEB, RPM, and Homebrew installs report
package-manager ownership, refuse in-place binary mutations, and return the
host package-manager upgrade command.

Mode: read-only | Wire: `ze-update:show-system-update`
Usage: `show system update`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `history`

### `show system update history`

Lists the last 20 update events (checks, downloads, installs, and rollbacks)
with timestamps and outcomes. Package-managed DEB, RPM, and Homebrew installs
keep package upgrade history in the host package manager.

Mode: read-only | Wire: `ze-update:show-system-update-history`
Usage: `show system update history`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system watchdog`

Reports the always-on daemon liveness watchdog state, tick interval,
stall threshold, registered health probes, active hung command handlers, and
recent automatically captured stall records with bounded goroutine stacks.

Mode: read-only | Wire: `ze-cmd:show-system-watchdog`
Usage: `show system watchdog`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show tcp-check`

Tries to open a TCP connection and reports success or failure with the
connection time. Use 'source \<IP\>' to bind a specific local address. Quick way
to verify a peer's BGP port is reachable.

Mode: read-only | Wire: `ze-diag:show-tcp-check`
Usage: `show tcp-check <host> <port> [source <source>] [timeout <timeout>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `host` | `string` | yes |  | Target host. | An IP address or a DNS name of at most 253 characters, which the dialer resolves. The answer echoes it in the host key. |
| `port` | `uint` | yes |  | Target port. | The TCP port to connect to, from 1 to 65535. Ze joins it to the host and dials that one endpoint. |
| `source` | `string` |  |  | Source IP address. | A local IP address the connection binds to before it dials. An address the host does not hold makes the dial fail. Absent, the kernel picks the source. |
| `timeout` | `string` |  |  | Connection timeout. | How long the dial waits before it reports timeout, from 1s to 30s. The default is 5s. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show thanks licence`

Prints one document: for each distinct licence text, the works it covers with
their copyright lines and source location, then the text as the works ship it.
The name pipe operation narrows it to one work.

Mode: read-only | Wire: `ze-thanks:show-licence`
Usage: `show thanks licence`
Answer shape: `blob`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `name` `<value>` -- Print the licence of the one work with this exact name.

### `show thanks list`

Prints one row per third-party work this binary carries, under the group
headings of the curated list, with its version, licence, copyright holder and
the reason Ze uses it.

Mode: read-only | Wire: `ze-thanks:show-list`
Usage: `show thanks list`
Answer shape: `tab`
Column orders: `group`, `name`, `version`, `licence`, `copyright`, `why`, `source`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show traceroute`

Shows each hop with its IP and round-trip time. Dest can be an IP or hostname.
Defaults: 30 max hops, 3 probes per hop. Increase probes for more reliable RTT
measurements.

Mode: read-only, offline | Wire: `ze-traceroute:show-traceroute`
Usage: `show traceroute [dest <dest>] [max-hops <max-hops>] [timeout <timeout>] [probes <probes>] [do-not-fragment <honor-cache|bypass-cache>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `dest` | `string` |  |  | Target host or IP address. | The value is the first bare word of the command. A host name is resolved in either address family, and the family of the answer selects ICMPv4 or ICMPv6. |
| `max-hops` | `uint` |  |  | Maximum number of hops. | The value is the largest time-to-live Ze probes, 1 to 64. The trace stops early when the target answers. Absent, the value is 30. |
| `timeout` | `string` |  |  | Timeout duration. | The value is the time Ze waits for one probe, in Go duration syntax, 1s to 30s. Absent, the value is 3s. |
| `probes` | `uint` |  |  | Number of probes per hop. | The value is the number of probes Ze sends at each time-to-live, 1 to 10, and each probe reports its own round-trip time. Absent, the value is 3. |
| `do-not-fragment` | `enum` |  | `honor-cache`, `bypass-cache` | Set the Don't Fragment bit; honor-cache obeys the cached path MTU, bypass-cache ignores it. | The keyword takes one of two values. honor-cache sets the Don't Fragment bit and honors the kernel's cached path MTU: a probe larger than the cached value is refused at send time, and a router's Fragmentation Needed answer updates the cache. bypass-cache sets the bit and ignores the cached value, so the probe is put on the wire at its full size. Absent, the kernel fragments a probe larger than the path, which is the behavior of before the keyword existed. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show traffic control`

Without arguments, lists every interface with its qdisc type and class/filter
counts. With an interface name, shows the full qdisc and class breakdown. Use
this to verify your shaping is applied.

Mode: read-only | Wire: `ze-traffic:show-traffic`
Usage: `show traffic control`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show traffic feature`

The signals are fan-out (distinct destinations), out/in
byte ratio (exfiltration), destination-port entropy, new-peer, rare-port/proto,
and coarse beaconing.
Without arguments, shows the top source entities. With 'name \<address\>',
filters to one source.

Mode: read-only | Wire: `ze-trafficfeature:show-traffic-feature`
Usage: `show traffic feature [name <name>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` |  |  | Source address filter | A source IP address, compared as text against each entry's address. Only the entries with that exact address are listed. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show traffic stat`

Without arguments, shows all interfaces. With
'name \<interface\>', filters to one interface.

Mode: read-only | Wire: `ze-trafficstat:show-traffic-stat`
Usage: `show traffic stat [name <name>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` |  |  | Interface name filter | The name of one interface, matched exactly against the interface names in the snapshot. A name in no row leaves the answer empty. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show traffic usage`

Per destination/source port and protocol counters are always present; per-IP
top-talker counters appear when track-ip is enabled. Without arguments, lists
all monitored interfaces. With 'name \<interface\>', shows that one interface.

Mode: read-only | Wire: `ze-trafficusage:show-traffic-usage`
Usage: `show traffic usage [name <name>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` |  |  | Interface name (used with 'name \<interface\>') | The kernel interface name, as configured under traffic usage. An interface the plugin does not monitor fails with interface not monitored. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show uptime`

Returns the start time and elapsed uptime. Handy after a maintenance
window to confirm the process restarted.

Mode: read-only | Wire: `ze-cmd:show-uptime`
Usage: `show uptime`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show version`

You can verify which release is deployed on this box.

Mode: read-only, offline | Wire: `ze-cmd:show-version`
Usage: `show version`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `list`

### `show version list`

Returns one row per installed Ze release with whether it is the latest, whether this command would run it, whether a daemon runs it, its owner, and its path. On a package install or appliance it returns one row.

Mode: read-only, offline | Wire: `ze-cmd:show-version-list`
Usage: `show version list`
Answer shape: `tab`
Column orders: `release`, `latest`, `selected`, `daemon-running`, `owner`, `path`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show vpn ipsec dataplane drift`

Reports each Child SA the engine counts as
installed whose expected identity the kernel SAD does not hold. The command exits non-zero
when it finds drift, so a script CAN test it. A rekey window holds two SPIs and
is not drift.

Mode: read-only | Wire: `ze-ike:show-vpn-ipsec-dataplane-drift`
Usage: `show vpn ipsec dataplane drift`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show vpn ipsec dataplane policy`

Lists each policy with its selector prefixes
and ports, direction, priority, upper-layer protocol, if\_id, interface index,
tunnel endpoints, and the peer that installed it. Each policy also names the SPD
that holds it (spd: node for if\_id 0, the bound XFRM interface, or if-id and the
number) and the job Ze installed it for (role), which reads unknown for a policy
Ze did not install. A per-socket policy, which overrides every SPD entry for its one
socket, reads spd socket, its direction in, out or fwd, and role esp-form-socket for
Ze's own ESP form reader or socket-override for any other process's. A policy with no matching SA is the failure
this command exists to show. RFC 4301 Section 4.4 keeps the SPD and the SAD
separate, and so does this tree.

Mode: read-only | Wire: `ze-ike:show-vpn-ipsec-dataplane-policy`
Usage: `show vpn ipsec dataplane policy`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show vpn ipsec dataplane sa`

Lists each installed ESP SA with its SPI,
addresses, mode, algorithms, replay window, byte and packet counters, and
timestamps. Give 'spi \<spi\>' to show all matching SAs. Without a selector the command
dumps every SA, which on a device with many tunnels is one row per SA.

Mode: read-only | Wire: `ze-ike:show-vpn-ipsec-dataplane-sa`
Usage: `show vpn ipsec dataplane sa [spi <spi>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `spi` | `uint` |  |  | Show all SAs with this SPI. | The value is decimal. Ze keeps only the SAs whose SPI equals it, and the inbound SA and the outbound SA of one tunnel carry different SPIs, so one value names one direction. The value 0 is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show vpn ipsec peer`

This is the IKE layer, so it reports the negotiation and the
authentication rather than the traffic selectors the kernel enforces. Without a pipe
filter, lists every active IPsec peer with its IKE SAs and child SAs. Narrow to one
peer with 'show vpn ipsec peer \| limit name \<name\>'.

Mode: read-only | Wire: `ze-ike:show-vpn-ipsec-peer`
Usage: `show vpn ipsec peer`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Narrow IPsec peer display by peer name

### `show vpn ipsec sa`

Lists every SA with peer, negotiated algorithms,
byte counts, rekey timers, and uptime. Includes SPIs, NAT detection, and child
SA traffic selectors. It is the main IPsec status command.

Mode: read-only | Wire: `ze-ike:show-vpn-ipsec-sa`
Usage: `show vpn ipsec sa`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show vpn ipsec status`

Reports whether the IKE engine is running, how many
peers are configured, and how many IKE SAs are Established.

Mode: read-only | Wire: `ze-ike:show-vpn-ipsec-status`
Usage: `show vpn ipsec status`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show vpp runtime`

Returns per-node packet counts, vectors, clocks, and suspends. Helps you find
which node is the bottleneck. Requires the VPP backend.

Mode: read-only | Wire: `ze-iface:show-vpp-runtime`
Usage: `show vpp runtime`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show vpp trace clear`

Clears all packets so you can start a fresh trace. Requires the VPP backend.

Mode: read-only | Wire: `ze-iface:show-vpp-trace-clear`
Usage: `show vpp trace clear`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show vpp trace show`

Shows per-packet VPP graph node traversal. Requires the VPP backend.

Mode: read-only | Wire: `ze-iface:show-vpp-trace-show`
Usage: `show vpp trace show`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show vpp trace start`

Default input node is dpdk-input, default count is 100 (max 10000). After
starting, use 'show vpp trace show' to retrieve the captured packets. Requires
the VPP backend.

Mode: read-only | Wire: `ze-iface:show-vpp-trace-start`
Usage: `show vpp trace start`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show vrrp`

Per router: its group name, VRID, address family, state (initialize,
backup, master), configured and effective priority, virtual addresses, and the
macvlan device that carries the virtual MAC.

Mode: read-only | Wire: `ze-vrrp:show-vrrp`
Usage: `show vrrp`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `interface`, `statistics`

### `show vrrp interface`

One interface can host several virtual routers. Each one has its own
VRID and its own election. Select the parent interface with
'show vrrp interface \| limit name \<interface\>'.

Mode: read-only | Wire: `ze-vrrp:show-interface`
Usage: `show vrrp interface`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one parent interface by name

### `show vrrp statistics`

Advertisements sent and received, priority-zero advertisements,
gratuitous ARP and unsolicited neighbor advertisement bursts,
receive-validation errors by reason, and the derived skew and master-down
timers in microseconds (a VRRPv3 skew is sub-millisecond).

Mode: read-only | Wire: `ze-vrrp:show-statistics`
Usage: `show vrrp statistics`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show warnings`

Displays any conditions that need your attention (degraded peers,
resource limits approaching, etc.). Use 'source \<name\>' to filter
to a single subsystem.

Mode: read-only | Wire: `ze-cmd:show-warnings`
Usage: `show warnings`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show yang completion`

Lists every valid completion point in the command tree.

Mode: read-only, offline | Wire: `ze-config-yang:show-yang-completion`
Usage: `show yang completion [min-prefix <min-prefix>]`
Answer shape: `tab`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `min-prefix` | `uint` |  |  | Minimum disambiguation depth to report | The shortest disambiguation depth a collision is reported at. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show yang doc`

Produces structured documentation with descriptions, arguments, and usage
patterns for every registered command.

Mode: read-only, offline | Wire: `ze-config-yang:show-yang-doc`
Usage: `show yang doc [list] [command <command>]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `list` | `flag` |  |  | List every documented command | Answers the list of every documented command instead of one command's page. |
| `command` | `string` |  |  | Command to document | The command whose page is answered, as its words are typed. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show yang tree`

Shows node types, data types, and config-vs-state annotations. Similar to
'pyang -f tree'. Useful for understanding the config or command structure.

Mode: read-only, offline | Wire: `ze-config-yang:show-yang-tree`
Usage: `show yang tree [commands] [config]`
Answer shape: `tab`
Column orders: `name`, `kind`, `source`, `description`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `commands` | `flag` |  |  | Show only the command nodes | Answers only the command nodes of the tree. Giving it with config is refused. |
| `config` | `flag` |  |  | Show only the config nodes | Answers only the config nodes of the tree. Giving it with commands is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

## system

| Command | Mode | Description |
|---------|------|-------------|
| `system command complete` | read-only | List the completion candidates for a partial command. |
| `system command help` | read-only | Show the detailed help for one command. |
| `system command list` | read-only | List every command the daemon knows. |
| `system dispatch` | read-only | Dispatch a text command through the command dispatcher. |
| `system help` | read-only | List the subcommands the system verb accepts. |
| `system subsystem list` | read-only | List the subsystems registered in the daemon. |
| `system version api` | read-only | Show the IPC protocol version. |
| `system version software` | read-only | Show the ze software version. |

### `system command complete`

Ze completes a command NAME from the partial text. Write 'args' before the
command name to complete an ARGUMENT of that command instead, in the form
'system command complete args \<cmd\> \[\<completed\>...\] \[\<partial\>\]'. With no partial
it lists every candidate. A builtin answers from the daemon's own state, a plugin
command from the plugin that registered it.

Mode: read-only | Wire: `ze-plugin:system-command-complete`
Usage: `system command complete <partial>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `partial` | `string` | yes |  | Partial command text | The text typed so far. The candidates match it on a case-insensitive prefix, and a prefix that matches nothing answers an empty list. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `system command help`

The answer carries command, short-help, description and source. A command a
plugin registered also carries args and its timeout. An unknown name fails
with 'unknown command: \<name\>'.

Mode: read-only | Wire: `ze-plugin:system-command-help`
Usage: `system command help <name>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Command name | The full command name, as command list prints it. A name in neither registry fails with unknown command. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Examples:**
- `system command help name "system command list"` -- Show detailed help, arguments, and pipe operations for system command list.
- `system command help name "system command list" | json` -- Show detailed help for system command list as JSON.

### `system command list`

The rows carry the built-in commands first, then the commands the plugins
registered. Each row carries the command name, its summary and its long
explanation. Add the word verbose to put the source of each row beside it.

Mode: read-only | Wire: `ze-plugin:system-command-list`
Usage: `system command list`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `system dispatch`

Ze joins the words after the keyword into one command string and runs it
through the text dispatcher the CLI uses. A plugin command is reachable this
way. With no dispatcher, the command fails with 'dispatcher not available'.

Mode: read-only | Wire: `ze-plugin:system-dispatch`
Usage: `system dispatch`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `system help`

The list carries the built-in commands first, then the commands the plugins
registered, each written as 'name - description'. A plugin command marked
hidden is left out. With no dispatcher, Ze answers a short fixed list
instead.

Mode: read-only | Wire: `ze-plugin:system-help`
Usage: `system help`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `system subsystem list`

Each row carries the process name, its stage, a running flag, a command
count, and process-mode ('internal' for in-daemon plugins or 'external' for
forked processes). Forked processes with a live OS process also carry pid.
In-daemon rows omit pid. The command count comes from the dispatcher
registry, which is what counts the commands the process actually registered.

Mode: read-only | Wire: `ze-plugin:system-subsystem-list`
Usage: `system subsystem list`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `system version api`

The answer carries one version key. It holds the IPC protocol number that the
daemon and its clients agree on, and it is not the ze software version.

Mode: read-only | Wire: `ze-plugin:system-version-api`
Usage: `system version api`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `system version software`

The answer carries a version key and a build-date key. Both come from the
values the build stamped into the binary, so a daemon that was never rebuilt
reports the same pair after a restart.

Mode: read-only | Wire: `ze-plugin:system-version-software`
Usage: `system version software`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

## thanks

| Command | Mode | Description |
|---------|------|-------------|
| `thanks` | offline | List the third-party works this binary carries, with version, licence and copyright. |
| `thanks licence` | offline | Print the licence texts of the third-party works this binary carries. |

### `thanks`

Each row names one work Ze is built on, the version this binary carries, its licence, its copyright holder and why Ze uses it.

Mode: offline

**Pipes:** not available

This command runs offline.

### `thanks licence`

The document holds each licence text as its work ships it, after the works it covers and their copyright lines. The name pipe operation narrows it to one work.

Mode: offline

**Pipes:** not available

This command runs offline.

## update

| Command | Mode | Description |
|---------|------|-------------|
| `update bgp config` | daemon | Write the running peer set to the configuration file. |
| `update bgp peer prefix` | daemon | Refresh max-prefix limits from PeeringDB. |
| `update container image` | daemon | Update a container's image: name \<container\>, or rollback. |
| `update container image name` | daemon | Fetch the named container's image again and move it to a new digest. |
| `update container image rollback` | daemon | Return a container to its previous image: name \<container\>. |
| `update container image rollback name` | daemon | Return the named container to its previous image and its writes. |
| `update data config` | daemon | Import one config into the daemon's store as a new version. |
| `update data key` | daemon | Write one runtime-state key into the daemon's store. |
| `update firewall domain-group` | daemon | Resolve a domain group's DNS names now and program its set. |
| `update fleet divergence name adopt` | daemon, offline | Make the configuration a client holds the hub's configuration for it. |
| `update irr all` | daemon | Fetch every referenced IRR dataset now. |
| `update irr as-set` | daemon | Fetch the IRR dataset of an AS-SET now. |
| `update irr asn` | daemon | Fetch the IRR dataset of an AS number now. |
| `update resolve rir` | daemon | Refresh the RIR delegation table from the five registry delegation files. |
| `update serve` | daemon, offline | Show the update server's status, or start, stop and pause it. |
| `update serve pause` | daemon | Toggle the update server's pause. |
| `update serve start` | daemon | Start the update server and answer its listen address. |
| `update serve stop` | daemon | Stop the update server. |
| `update system firmware apply` | daemon | Run full upgrade or report package-manager upgrade ownership. |
| `update system firmware check` | daemon | Check for a new firmware version right now. |
| `update system firmware download` | daemon | Download the latest firmware image right now. |
| `update system firmware restart` | daemon | Reboot into the already-staged firmware. |
| `update system firmware rollback` | daemon | Roll back to the previous firmware and restart. |

### `update bgp config`

Ze writes the running peer set into the configuration file. A peer
'create bgp peer' built is added to the file, and a peer the file declares that
'delete bgp peer' removed is taken out of it. A peer both sides already hold is
left exactly as it was written. The running daemon does not change: the file is
brought to it. The command takes no selector, because after a delete no peer is
left to name and that absence is half of what the command persists. A created
peer is written under a name derived from its address, such as
'peer-192.0.2.7', because a peer name cannot start with a digit. The answer
names what was added, what was removed, and the file that was written.

Mode: daemon | Wire: `ze-bgp:peer-save`
Usage: `update bgp config`
Answer shape: `doc`
Column orders: `added`, `removed`, `config`, `message`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update bgp peer prefix`

Queries PeeringDB for each matched peer's ASN, applies the configured
margin, and writes the result to the config draft. Run 'config commit'
to apply.

Mode: daemon | Wire: `ze-bgp:update-peer-prefix`
Usage: `update bgp peer <selector> prefix`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | \* for every peer, or an address, a peer name or an AS pattern | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. 'prefix' refreshes the maximums of each peer it matches. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update container image`

An update needs the name of one container, after the name keyword:
update container image name \<container\>. rollback returns it to its previous
image.

Mode: daemon
Usage: `update container image name <container>`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `name`, `rollback`

### `update container image name`

The reference the container's configuration names is fetched again. When it
resolves to another digest, the container restarts on it with an empty
writable layer, and the image it ran stays as its previous generation. When
the digest is the same, nothing changes.

Mode: daemon | Wire: `ze-container:update-image`
Usage: `update container image name <value>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `value` | `string` | yes |  | Name of the container. | The name of a configured container, as its instance entry spells it. The word after the name keyword is the value. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update container image rollback`

A rollback needs the name of one container, after the name keyword:
update container image rollback name \<container\>.

Mode: daemon
Usage: `update container image rollback name <container>`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `name`

### `update container image rollback name`

The container's current and previous generations swap, and the container
restarts on the image it ran before, with the writes it had. Ze never rolls
back on its own. A container with no previous generation is refused.

Mode: daemon | Wire: `ze-container:update-image-rollback`
Usage: `update container image rollback name <value>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `value` | `string` | yes |  | Name of the container. | The name of a configured container, as its instance entry spells it. The word after the name keyword is the value. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update data config`

Imports one config through the store the daemon owns, so it works while ze
runs. For the daemon's own config, the content is staged as the candidate and
the same reload a SIGHUP runs promotes it: the config becomes active only when
the reload accepts it, and a refused config leaves the active config, its
pointers and the daemon unchanged, with the reload's reason in the refusal.
The import is refused while a confirmed-commit window is open, with the
window's own refusal, and while another change is staged. For any other name,
the content is committed as a new active version, the previous one kept as
rollback, and nothing reloads. The answer carries the name, the version stamp
and the byte count. The content is never recorded: the audit log, the
accounting record, the SSH exec log and the session transcript hold a
placeholder in its place.

Mode: daemon | Wire: `ze-config:data-config-update`
Usage: `update data config <name> content <content>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Config file name, with no directory | The config's file name with no directory, as show config list prints it. A path, . and .. are refused. |
| `content` | `string` | yes |  | Config bytes in base64, at most 195,840 bytes | The config's bytes, base64-encoded (RFC 4648 Section 4, with padding): 1 to 195,840 bytes, at most 261,120 characters. The value is never recorded. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update data key`

Writes one runtime-state key (a key under meta/ outside meta/config/) through
the store the daemon owns, so it works while ze runs. The key is created, or
replaced when it exists, with the bytes content decodes to, and the answer
carries the key and the byte count. A configuration key (under file/ or
meta/config/, or outside both) is refused before the store is touched, because
a raw write bypasses its versions, pointers and history. A key a plugin is
granted is refused while that plugin runs, because the plugin manages the key
while it runs; the refusal names the plugin and its restart. Until the daemon
has started its plugins, such a key is refused, because the daemon cannot tell
yet whether the plugin runs. The content is never recorded: the audit log, the
accounting record, the SSH exec log and the session transcript hold a
placeholder in its place.

Mode: daemon | Wire: `ze-config:data-key-update`
Usage: `update data key <key> content <content>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `key` | `string` | yes |  | Store key, as show data list prints it | The key to write, as show data list prints it. |
| `content` | `string` | yes |  | Key bytes in base64, at most 195,840 bytes | The bytes to write, base64-encoded (RFC 4648 Section 4, with padding): 1 to 195,840 bytes, at most 261,120 characters. The value is never recorded. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update firewall domain-group`

Asks for each name in the group at once rather than waiting for
its TTL. A name that fails to resolve keeps the addresses Ze
already had for it, and only a name that answers NXDOMAIN empties
its own contribution.

Mode: daemon | Wire: `ze-firewall:update-domain-group`
Usage: `update firewall domain-group <name>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Domain group name | A group from the firewall configuration. Every name in that group is resolved, and a name no group carries is an error that lists the groups present. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update fleet divergence name adopt`

Makes the configuration the client holds this hub's configuration
for that client, as a new version of client-\<name\>.conf, and
removes the held copy. The client already runs it, so its next
fetch is answered current and its hold ends. The hash given here
must be the held copy's.

Mode: daemon, offline | Wire: `ze-managed:fleet-divergence-adopt`
Usage: `update fleet divergence name <name> adopt <version>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Managed client name | The name of a managed client, as the client entry of a hub server block names it. The hub keeps one held copy for each client. |
| `version` | `string` | yes |  | Device configuration hash | The version hash of the client's configuration, as show fleet divergence \| limit name \<client\> answers it. A held copy with another hash is refused, so a decision is made only on the copy the operator saw. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update irr all`

Fetches every AS-SET a consumer enforces, and answers the counts
of each one.

Mode: daemon | Wire: `ze-irr:update-irr-all`
Usage: `update irr all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update irr as-set`

Fetches and stores the prefixes of one AS-SET. A firewall commit
naming an AS-SET with nothing stored is refused until this has run.

Mode: daemon | Wire: `ze-irr:update-irr-as-set`
Usage: `update irr as-set <as-set>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `as-set` | `string` | yes |  | AS-SET name. | The RPSL set name, for example AS-EXAMPLE or RIPE::AS-EXAMPLE. Letters, digits, hyphen, underscore, colon and period are accepted. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update irr asn`

Asks PeeringDB for the AS-SET of the AS number, stores that
binding, then fetches and stores the AS-SET's prefixes.

Mode: daemon | Wire: `ze-irr:update-irr-asn`
Usage: `update irr asn <asn>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `asn` | `union` | yes |  | AS number. | The AS number in plain decimal or in asdot notation, which Ze parses to one 32-bit value: 0 to 4294967295 in plain decimal, 0.0 to 65535.65535 in asdot. A spelling that parses to no AS number is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update resolve rir`

Fetches the delegation file of each of the five Regional Internet
Registries, parses them, and stores one table under the meta/rir/delegation key.
All-or-nothing: a run in which any fetch or parse fails stores nothing and
leaves the previous copy in place.

Mode: daemon | Wire: `ze-resolve:update-rir`
Usage: `update resolve rir`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update serve`

The daemon serves a signed release archive (or binary) and a version manifest for update checks,
until it is told to stop. A daemon runs one such server at a time. Through the daemon,
'update serve' alone answers that server's status: whether it runs, the address it
listens on and whether it is paused. The foreground 'ze update serve', given a listen
address and an optional archive path, runs the same server in the operator's own process instead.

Mode: daemon, offline | Wire: `ze-update:update-serve`
Usage: `update serve`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `pause`, `start`, `stop`

### `update serve pause`

Each call toggles the pause, and the answer says which state it left. A paused
server still answers, and its manifest says paused, so update clients hold off. The
update-paused file beside the binary pauses it too, whatever this state says.

Mode: daemon | Wire: `ze-update:update-serve-pause`
Usage: `update serve pause`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update serve start`

The answer names the address the server listens on, the bound port included
when the listen leaf asked for port 0. Pass archive to serve an explicit signed release
.tar.gz archive with its .statement and .statement.sig sidecars. A second start while
one server runs is refused: stop it first with 'update serve stop'. Meant for build
infrastructure rather than for a router in production.

Mode: daemon | Wire: `ze-update:update-serve-start`
Usage: `update serve start [listen <listen>] [archive <archive>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `listen` | `string` |  |  | Listen on this host:port (default :8080). | The address the server listens on, as host:port, an IPv6 host in brackets. An empty host listens on every address. Without it, the server listens on :8080. |
| `archive` | `string` |  |  | Serve this signed release archive path. | Path to a signed release archive (.tar.gz) to serve together with its \<archive\>.statement and \<archive\>.statement.sig sidecars. When omitted, update serve looks for \<executable\>.tar.gz and falls back to the running executable. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update serve stop`

Requests in flight get five seconds to finish before their connections are
closed. The command answers once the server has ended.

Mode: daemon | Wire: `ze-update:update-serve-stop`
Usage: `update serve stop`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update system firmware apply`

Runs the complete update cycle in one command on platforms where Ze owns
the update lifecycle (direct Linux installs and gokrazy). On DEB, RPM, and
Homebrew installs, package-manager ownership applies: in-place binary mutations
are refused and the host package-manager upgrade command is returned.

Mode: daemon | Wire: `ze-update:system-firmware-apply`
Usage: `update system firmware apply`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update system firmware check`

Bypasses the scheduled interval timer and contacts the update server
immediately on direct or gokrazy installs. Package-managed DEB, RPM, and
Homebrew installs keep package-manager ownership, refuse the check, and return
the host package-manager upgrade command. Compare with 'show system update'.

Mode: daemon | Wire: `ze-update:system-firmware-check`
Usage: `update system firmware check`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update system firmware download`

Bypasses the maintenance window and spread timers on direct Linux
installs so the release is staged without restarting. Package-managed DEB, RPM,
and Homebrew installs keep package-manager ownership, refuse in-place downloads,
and return the host package-manager upgrade command.

Mode: daemon | Wire: `ze-update:system-firmware-download`
Usage: `update system firmware download`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update system firmware restart`

Activates an already-staged version on direct or appliance installs
without downloading. Package-managed DEB, RPM, and Homebrew installs keep
package-manager ownership, refuse in-place restart mutations, and return the
host package-manager upgrade command.

Mode: daemon | Wire: `ze-update:system-firmware-restart`
Usage: `update system firmware restart`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update system firmware rollback`

Reverts to the prior image on platforms with A/B partitioning (gokrazy) or
prints version removal steps on direct installs. Package-managed DEB, RPM, and
Homebrew installs keep package-manager ownership, refuse in-place rollback, and
return the host package-manager upgrade command.

Mode: daemon | Wire: `ze-update:system-firmware-rollback`
Usage: `update system firmware rollback`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

---

*617 commands total.*

## Hidden commands

### `request bgp adj-rib-in replay-routes`

Answer one page of stored routes for one target peer, optionally scoped to one address family.

Owner: `bgp-adj-rib-in`

**Failures:**

| Error | Why | Fix |
|-------|-----|-----|
| request bgp adj-rib-in replay-routes requires \<target\> \<from-index\> \[\<max-msg-id\>\] | Supply a target peer IP address and cursor, with optional max-msg-id or trailing family \<afi/safi\>. | `ze request bgp adj-rib-in replay-routes <peer> <cursor> [<max-msg-id>] [family <afi/safi>]` |
| adj-rib-in replay-routes: invalid target peer address \<target\> (expected an IP address) | The target peer argument must parse as an IPv4 or IPv6 address. | `ze request bgp adj-rib-in replay-routes <peer> <cursor> [<max-msg-id>] [family <afi/safi>]` |
| adj-rib-in replay-routes: source-progress requires exact form \<target\> 0 source-progress \<json\> | The source-progress projection takes exactly four arguments and cannot be combined with a family suffix. | `ze request bgp adj-rib-in replay-routes <peer> 0 source-progress <json>` |
| adj-rib-in replay-routes: invalid from-index \<from-index\> (expected a non-negative integer) | The sequence cursor must parse as an unsigned 64-bit integer. | `ze request bgp adj-rib-in replay-routes <peer> <from-index> [<max-msg-id>]` |
| adj-rib-in replay-routes: family requires \<afi/safi\> | The trailing family selector must name a registered address family. | `ze request bgp adj-rib-in replay-routes <peer> 0\|<msg-id>:<store-sequence> [<max-msg-id>] family <afi/safi>` |
| adj-rib-in replay-routes: invalid max-msg-id \<max-msg-id\> (expected a non-negative integer) | The upper message ID cut must parse as an unsigned 64-bit integer. | `ze request bgp adj-rib-in replay-routes <peer> <cursor> <max-msg-id> [family <afi/safi>]` |
| adj-rib-in replay-routes: invalid family replay cursor \<cursor\> (expected 0 or \<msg-id\>:\<store-sequence\>) | A family-scoped replay cursor must be 0 or two nonzero unsigned integers separated by a colon. | `ze request bgp adj-rib-in replay-routes <peer> 0\|<msg-id>:<store-sequence> [<max-msg-id>] family <afi/safi>` |
| adj-rib-in replay-routes: unknown family \<afi/safi\> | The requested address family is not registered. | `ze request bgp adj-rib-in replay-routes <peer> 0\|<msg-id>:<store-sequence> [<max-msg-id>] family <afi/safi>` |
| adj-rib-in replay-routes: eligible \<afi/safi\> route from source \<source\> has no receive message ID | Family-scoped replay orders routes by ascending receive message ID and cannot order a route without one. | `ze show bgp rib \| adj-rib-in \| status` |
| adj-rib-in replay source progress requires cursor zero | The source-progress projection reads committed source progress rather than resuming a route cursor. | `ze request bgp adj-rib-in replay-routes <peer> 0 source-progress <json>` |
| decode adj-rib-in replay sources: invalid JSON payload | The source-progress payload must be a JSON array of ReplaySource objects. | `ze request bgp adj-rib-in replay-routes <peer> 0 source-progress <json>` |
| adj-rib-in replay source progress batch exceeds its limit | One source-progress request may inspect at most ReplaySourceBatchMax sources at once. | `ze request bgp adj-rib-in replay-routes <peer> 0 source-progress <json>` |
| adj-rib-in replay source progress requires a source address | Each source-progress entry must carry a valid IP address. | `ze request bgp adj-rib-in replay-routes <peer> 0 source-progress <json>` |
| adj-rib-in replay source progress requires an original peer owner | Each source-progress entry must carry a nonzero original peer owner. | `ze request bgp adj-rib-in replay-routes <peer> 0 source-progress <json>` |
| adj-rib-in replay source progress requires an original physical connection | Each source-progress entry must carry a nonzero connection ID. | `ze request bgp adj-rib-in replay-routes <peer> 0 source-progress <json>` |
| adj-rib-in replay source progress requires a received UPDATE ID | Each source-progress entry must carry a nonzero received message ID. | `ze request bgp adj-rib-in replay-routes <peer> 0 source-progress <json>` |
| adj-rib-in replay source progress: receive store was removed | The Adj-RIB-In store was removed and can no longer report committed source progress. | `ze show doctor` |
| adj-rib-in replay source progress: receive store entered terminal state | The Adj-RIB-In store stopped or failed terminally and can no longer report committed source progress. | `ze request restart` |
| adj-rib-in replay source progress names a different original address | The source-progress request named a different IP address than the live session recorded for that original peer owner. | `ze show bgp rib \| adj-rib-in \| status` |

### `request bgp rib refeed-local`

Rebuild direct local Adj-RIB-Out rows for one captured session and family

Owner: `bgp-rib`

**Failures:**

| Error | Why | Fix |
|-------|-----|-----|
| request bgp rib refeed-local: expected 7 arguments (\<peer\> owner \<peer-owner\> session \<destination-session\> family \<afi/safi\>) | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refeed-local <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refeed-local: peer address is not a valid IP address | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refeed-local <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refeed-local: expected keyword "owner" before peer owner | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refeed-local <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refeed-local: peer owner must be an unsigned integer | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refeed-local <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refeed-local: peer owner must be nonzero | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refeed-local <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refeed-local: expected keyword "session" before destination session | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refeed-local <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refeed-local: destination session must be an unsigned integer | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refeed-local <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refeed-local: destination session must be nonzero | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refeed-local <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refeed-local: expected keyword "family" before address family | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refeed-local <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refeed-local: unknown address family \<afi/safi\> | The requested address family is not registered. | `ze request bgp rib refeed-local <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| the captured destination session is no longer current | Direct-row refeed must preserve the destination's live captured owner and session. | `ze show bgp rib \| status` |
| direct-row refeed has no bound update-route sender | The RIB process cannot issue bound rebuild requests without an engine RPC sender. | `ze request plugin restart <configured-name>` |
| direct-row refeed did not complete before the deadline: \<cause\> | The command deadline expired before every direct row was rebuilt. | `ze show bgp rib \| status` |
| the captured destination session has ended | The destination session ended before direct-row refeed completed; its replacement session advertises current routes from scratch. | `ze show bgp \| limit peer <peer> \| extensive` |
| direct row \<prefix\> has no stored sent receipt | A bound Expected rebuild requires the row's stored sent message receipt. | `ze show bgp rib \| status` |
| the captured destination session has ended: \<cause\> | The destination session retired before direct-row refeed completed; its replacement session advertises current routes from scratch. | `ze show bgp \| limit peer <peer> \| extensive` |
| direct-row refeed request failed: \<cause\> | The bound rebuild request for \<prefix\> failed on the engine or transport. | `ze show bgp rib \| status` |
| direct-row refeed received no bound update-route output | The bound rebuild for \<prefix\> returned no writer output. | `ze show bgp rib \| status` |
| direct-row refeed failed for \<prefix\>: \<failure\> | The engine refused the bound rebuild for this direct row. | `ze show bgp rib \| status` |
| direct row \<prefix\> was not rebuilt: \<warnings\> | The final writer left the bound rebuild off the wire because its sent receipt was overtaken or its path is no longer current. | `ze show bgp rib \| status` |

### `request bgp rib refresh-selected`

Run a settled selected-output refresh for one captured ordinary session and family

Owner: `bgp-rib`

**Failures:**

| Error | Why | Fix |
|-------|-----|-----|
| request bgp rib refresh-selected: expected 7 arguments (\<peer\> owner \<peer-owner\> session \<destination-session\> family \<afi/safi\>) | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refresh-selected <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refresh-selected: peer address is not a valid IP address | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refresh-selected <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refresh-selected: expected keyword "owner" before peer owner | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refresh-selected <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refresh-selected: peer owner must be an unsigned integer | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refresh-selected <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refresh-selected: peer owner must be nonzero | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refresh-selected <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refresh-selected: expected keyword "session" before destination session | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refresh-selected <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refresh-selected: destination session must be an unsigned integer | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refresh-selected <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refresh-selected: destination session must be nonzero | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refresh-selected <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refresh-selected: expected keyword "family" before address family | Supply a peer IP address followed by owner \<nonzero-owner\>, session \<nonzero-session\>, and family \<afi/safi\>. | `ze request bgp rib refresh-selected <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| request bgp rib refresh-selected: unknown address family \<afi/safi\> | The requested address family is not registered. | `ze request bgp rib refresh-selected <peer> owner <peer-owner> session <destination-session> family <afi/safi>` |
| an ordinary destination has no deciding refresh worker | Selected family refresh requires an active deciding refresh dispatcher. | `ze request plugin restart <configured-name>` |
| the captured ordinary destination session is no longer current | Selected refresh must preserve the destination's live captured owner and session. | `ze show bgp rib \| status` |
| selected family refresh was refused: selected refresh dispatcher has stopped; reconnect the deciding process | The deciding dispatcher could not queue a refresh for the captured destination and family. | `ze show bgp rib \| status` |
| selected family refresh was refused: selected refresh names no admitted destination Session; use its current ordinary UP receipt | The deciding dispatcher could not queue a refresh for the captured destination and family. | `ze show bgp rib \| status` |
| selected family refresh was refused: selected refresh owner differs from its captured destination; preserve the original Peer owner | The deciding dispatcher could not queue a refresh for the captured destination and family. | `ze show bgp rib \| status` |
| selected family refresh was refused: selected output to \<peer\> Session \<destination-session\> was refused because the engine retired that Session (\<cause\>); its routes leave with the Session's DOWN and its successor Session sends its own initial sync, so repeat the operation once the peer is established again | The deciding dispatcher could not queue a refresh for the captured destination and family. | `ze show bgp rib \| status` |
| selected family refresh was refused: selected refresh family was not registered for this captured Session; use a family from its OPEN | The deciding dispatcher could not queue a refresh for the captured destination and family. | `ze show bgp rib \| status` |
| selected family refresh was refused: selected refresh marker writer is unavailable; bind the SDK refresh operation before admitting destinations | The deciding dispatcher could not queue a refresh for the captured destination and family. | `ze show bgp rib \| status` |
| selected family refresh was refused: selected refresh owner differs from the active captured Session; preserve the original peer owner | The deciding dispatcher could not queue a refresh for the captured destination and family. | `ze show bgp rib \| status` |
| selected family refresh was refused: selected refresh owner differs from the queued captured Session; preserve the original peer owner | The deciding dispatcher could not queue a refresh for the captured destination and family. | `ze show bgp rib \| status` |
| the selected refresh dispatcher failed fatally: \<cause\> | The dispatcher stopped deciding output for every destination, so no refresh can settle. | `ze request plugin restart <configured-name>` |
| selected family refresh did not settle: \<cause\> | The destination refresh did not finish before the command deadline or its captured session ended. | `ze show bgp rib \| status` |
