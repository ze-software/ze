> **Pre-Alpha.** This page is auto-generated from `ze help command '|' json`.

# Command Catalog

## Contents

- [clear](#clear) (39)
- [create](#create) (12)
- [debug](#debug) (4)
- [delete](#delete) (13)
- [doctor](#doctor) (1)
- [help](#help) (3)
- [monitor](#monitor) (10)
- [plugin](#plugin) (9)
- [request](#request) (122)
- [resolve](#resolve) (11)
- [send](#send) (9)
- [set](#set) (6)
- [show](#show) (297)
- [system](#system) (7)
- [thanks](#thanks) (2)
- [update](#update) (21)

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
| `clear bgp healthcheck <name>` | daemon | Reset a healthcheck probe to INIT. |
| `clear bgp rib advertised <selector>` | daemon | Withdraw every route advertised to a peer. |
| `clear bgp rib in <selector>` | daemon | Remove all routes received from a peer. |
| `clear bgp rib out <selector>` | daemon | Re-advertise all routes to a peer. |
| `clear bgp rib out-excluding-owner owner <owner>` | daemon | Replay while excluding one original destination owner. |
| `clear container layer name <name>` | daemon | Empty the named container's writable layer. |
| `clear cymru cache address <ip-address>` | daemon | Remove the cached Cymru origin of one IP address. |
| `clear cymru cache all` | daemon | Remove every cached Cymru answer. |
| `clear debug` | daemon, offline | Clear the default debug profile. |
| `clear dns cache all` | daemon | Flush all DNS cache entries and reset all DNS cache counters. |
| `clear dns cache record <hostname>` | daemon | Evict DNS cache entries for one record name, or one name and type when a type is provided. |
| `clear dns cache stats` | daemon | Reset DNS cache hit, miss, eviction, and expiry counters without removing cached entries. |
| `clear dns resolver cache all` | daemon | Empty every LAN DNS resolver cache. |
| `clear interface counters all` | daemon | Zero the Rx/Tx counters for every managed interface. |
| `clear interface name <name> counters` | daemon | Zero the Rx/Tx counters for one interface. |
| `clear irr as-set <as-set>` | daemon | Remove the stored IRR dataset of an AS-SET. |
| `clear irr asn <asn>` | daemon | Remove the stored IRR dataset of an AS number. |
| `clear irr cache all` | daemon | Remove every cached IRR answer. |
| `clear irr cache as-set <as-set>` | daemon | Remove the cached IRR answers of one AS-SET. |
| `clear isis adjacency all` | daemon | Tear down every IS-IS adjacency so neighbors re-form. |
| `clear isis counters` | daemon | Reset IS-IS observational counters and the SPF log. |
| `clear l2tp session address <assigned-address>` | daemon | Disconnect the subscriber session holding one IPv4 address. |
| `clear l2tp session all` | daemon | Disconnect every L2TP session on this box. |
| `clear l2tp session id <session-id>` | daemon | Disconnect one subscriber session. |
| `clear l2tp session user <username>` | daemon | Disconnect the subscriber session of one user name. |
| `clear l2tp tunnel all` | daemon | Tear down every L2TP tunnel on this box. |
| `clear l2tp tunnel id <tunnel-id>` | daemon | Gracefully tear down one L2TP tunnel. |
| `clear ospf counters` | daemon | Reset the OSPF SPF-run history. |
| `clear ospf neighbor all` | daemon | Tear down every OSPF adjacency so neighbors re-form. |
| `clear ospf process all` | daemon | Full OSPF reset: tear down every adjacency and re-run SPF. |
| `clear peeringdb cache all` | daemon | Remove every cached PeeringDB answer. |
| `clear peeringdb cache asn <as-number>` | daemon | Remove the cached PeeringDB answers of one AS number. |
| `clear policy address-group <name>` | daemon | Clear stored members of a sourced policy address group. |
| `clear pppoe session address <assigned-address>` | daemon | Disconnect a PPPoE session by assigned IP address. |
| `clear pppoe session id <session-id>` | daemon | Disconnect a PPPoE session by session ID. |
| `clear pppoe session user <username>` | daemon | Disconnect a PPPoE session by user name. |
| `clear vpn ipsec sa all` | daemon | Tear down every IKE Security Association. |
| `clear vpn ipsec sa peer <name>` | daemon | Tear down one peer's IKE Security Associations. |
| `clear vrrp statistics all` | daemon | Reset every VRRP virtual router's counters to zero. |

### `clear bgp healthcheck`

The probe's route is withdrawn and its state machine restarts at INIT. It checks
again once the old probe's exit has finished, so the reply can return before the withdraw
has run. A disabled probe is refused. A word typed after the probe name is refused.

Mode: daemon | Wire: `ze-bgp:clear-healthcheck`
Usage: `clear bgp healthcheck <name>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Probe name. | The name of a configured probe, as show bgp healthcheck lists it. |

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
| `selector` | `string` | yes |  | \* for every peer, or an address, a peer name or an AS pattern | Give an address, a peer name, an AS pattern such as as65001, a glob, a comma-separated list of these, or \* for every peer. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear bgp rib out`

Triggers a full Adj-RIB-Out replay to the selected peers. Useful
after a policy change to push updated attributes without tearing down the session. The
selector is mandatory: clear bgp rib out alone is refused, and \* is the explicit form for
every peer. A family typed after its keyword, as family ipv4/unicast, limits the replay to
that family. A route that export policy withdrew earlier is offered again, and is sent if
policy now permits it. The answer lists a family under postponed, with the reason and what
ends the wait, when its End-of-RIB is not sent yet on the session (RFC 7313 Section 4), when
Ze has not recorded all the routes that it sent before, when a route election has not
decided one of its routes, or while clear bgp rib out-excluding-owner sends it. For a peer
whose routes bgp-rib selects, the command only queues the refresh and lists nothing, and
the refresh waits in the same way. When the refresh of a family fails, the other peers and
families are served, and the command then answers an error that names the peer, the family
and the reason.

Mode: daemon | Wire: `ze-bgp:rib-clear-out`
Usage: `clear bgp rib out <selector> [family <family>]`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | \* for every peer, or an address, a peer name or an AS pattern | Give an address, a peer name, an AS pattern such as as65001, a glob, a comma-separated list of these, or \* for every peer. |
| `family` | `string` |  |  | Address family to replay, such as ipv4/unicast | Write the family after its keyword, as family ipv4/unicast. Omit it to replay every family the session negotiated. |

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
| `owner` | `uint` | yes |  | Original destination owner to exclude | Original configured Peer owner excluded from replay. |
| `family` | `string` |  |  | Address family to replay, such as ipv4/unicast | Write the family after its keyword, as family ipv4/unicast. Omit it to replay every family the session negotiated. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Failures:**

| Error | Why | Fix |
|-------|-----|-----|
| The owner-excluded route replay has an invalid scope | Supply one nonzero original owner and an optional registered address family | `ze clear bgp rib out-excluding-owner owner <nonzero-owner> [family <afi/safi>]` |
| The owner-excluded route replay could not complete: context deadline exceeded | Replay must preserve each destination's original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner-excluded route replay could not complete: a live destination has no original owner | Replay must preserve each destination's original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner-excluded route replay could not complete: a live destination has no captured control metadata | Replay must preserve each destination's original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner-excluded route replay could not complete: a live destination has no observed address | Replay must preserve each destination's original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner-excluded route replay could not complete: a live destination has no matching original owner | Replay must preserve each destination's original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner-excluded route replay could not complete: a live destination has no captured UP receipt | Replay must preserve each destination's original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner-excluded route replay could not complete: a retained sent route has no immutable attribute snapshot | Replay must preserve each destination's original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner-excluded route replay could not complete: an ordinary destination has no deciding refresh worker | Replay must preserve each destination's original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner-excluded route replay could not complete: the captured ordinary destination has ended | Replay must preserve each destination's original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner-excluded route replay could not complete: the captured ordinary destination has another owner | Replay must preserve each destination's original owner and live UP receipt | `ze show rib bgp \| status` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): selected dispatcher failed fatally | The dispatcher stopped deciding output for every destination, so no refresh can settle and the bracket was left open with no EoRR. | `ze request plugin restart <configured-name>` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): selected refresh dispatcher has stopped | The deciding dispatcher stopped before queueing the family refresh, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again. | `ze clear bgp rib out <peer> family <afi/safi>` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): selected refresh family was not registered for this captured Session | The requested family was registered after the destination's session came up, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again. | `ze clear bgp rib out <peer> family <afi/safi>` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): selected refresh marker writer is unavailable | The deciding dispatcher has no marker writer bound, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again. | `ze clear bgp rib out <peer> family <afi/safi>` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): selected refresh owner differs from the captured Session | An active or queued refresh on the destination carries a different owner, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again. | `ze clear bgp rib out <peer> family <afi/safi>` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): ordinary destination did not queue or settle before the deadline | The command deadline expired before every ordinary destination family was queued and settled, leaving the bracket open with no EoRR so the peer may hold stale routes until sent again. | `ze clear bgp rib out <peer> family <afi/safi>` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): captured ordinary destination session ended | The captured session ended, and the new session's initial advertisement sends this family again. | `ze show bgp peer \| limit ip <peer>` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): captured auxiliary destination session ended | The captured session ended, and the new session's initial advertisement sends this family again. | `ze show bgp peer \| limit ip <peer>` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): auxiliary BoRR, bound replay, or EoRR request failed | When the BoRR was refused, nothing of the family was sent and the peer keeps the routes it has. When a bound replay or EoRR request failed or expired, or the BoRR got no answer, no EoRR follows and the peer may hold stale routes until sent again. | `ze clear bgp rib out <peer> family <afi/safi>` |
| The owner-excluded route replay failed for \<count\> destination(s) (\<family\>): overtaken row did not settle before the command deadline | One or more captured sent rows stayed overtaken when the 30 s budget ended (the first is named, the others are counted), leaving the bracket open with no EoRR so the peer may hold stale routes until sent again. | `ze clear bgp rib out <peer> family <afi/safi>` |
| The owner-excluded route replay failed for 1 destination (all families) | Two or more families of one live destination failed and got no EoRR. The line of each family says what the destination was sent. | `ze clear bgp rib out <peer>` |
| The owner-excluded route replay failed for \<count\> destinations (\<family\>) | Two or more live destinations failed and got no EoRR. The line of each destination says what it was sent; repeat the owner-excluded replay as typed. | `ze clear bgp rib out-excluding-owner owner <owner> [family <afi/safi>]` |

### `clear container layer name`

The container's writable layer is emptied. A running container is stopped
first and started again on the empty layer. The name of a container the
configuration no longer holds is accepted, and its stored layer is removed.

Mode: daemon | Wire: `ze-container:clear-layer`
Usage: `clear container layer name <name>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Name of the container. | The name of a container, configured or not. It is typed after the name keyword, which the leaf repeats. |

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
Usage: `clear dns cache record <hostname> [type <A|AAAA|MX|NS|TXT|CNAME|PTR>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `hostname` | `string` | yes |  | Hostname to look up. | A DNS name of 1 to 253 characters, which the router's own resolver queries. The first word after the command is the name, and a call with no name is refused with a usage line. |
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
| `as-set` | `string` | yes |  | IRR AS-SET name. | Use an AS-SET name such as AS-EXAMPLE or a qualified name such as AS64500:AS-EXAMPLE. |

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
| `asn` | `union` | yes |  | AS number. | Ze reads the AS number in plain decimal or dotted notation and converts it to a 32-bit value before the lookup. |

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
Usage: `clear irr cache as-set <as-set>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `as-set` | `string` | yes |  | IRR AS-SET name. | Use an AS-SET name such as AS-EXAMPLE or a qualified name such as AS64500:AS-EXAMPLE. |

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
Usage: `clear l2tp session address <assigned-address> [actor <actor>] [cause <cause>] [reason <reason>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `assigned-address` | `string` | yes |  | Assigned IPv4 address. | The IPv4 address IPCP assigned to the session. The handler refuses any other address, an IPv6 one included. |
| `actor` | `string` |  |  | Audit actor label for this disconnect request. | The actor label recorded with the disconnect request. Authorization continues to use the authenticated caller. |
| `cause` | `uint` |  |  | RADIUS Disconnect-Cause audit value. | The RADIUS Disconnect-Cause audit value. |
| `reason` | `string` |  |  | Audit reason for clearing this session. | The free-text disconnect reason. The handler reads it up to the next audit keyword, so quote text that contains one. |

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
Usage: `clear l2tp session id <session-id> [tunnel-id <tunnel-id>] [listener <listener>] [expected-id <expected-id>] [actor <actor>] [cause <cause>] [reason <reason>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `session-id` | `string` | yes |  | Local session ID (1..65535). | The ID Ze assigned to the session. Zero is refused because RFC 2661 reserves it. |
| `tunnel-id` | `string` |  |  | Original local tunnel ID. | Restrict selection to the local tunnel carrying the original session. A session ID shared by several tunnels requires this qualifier. |
| `listener` | `string` |  |  | Configured listener name or bound IP:port. | Configured listener name or bound IP:port from the listener inventory. Equal session and tunnel IDs on different listeners require this qualifier. |
| `expected-id` | `string` |  |  | Require the displayed immutable session reference. | Require the displayed immutable original reference. An ended original refuses instead of selecting a replacement with the same numeric IDs. |
| `actor` | `string` |  |  | Audit actor label for this disconnect request. | The actor label recorded with the disconnect request. Authorization continues to use the authenticated caller. |
| `cause` | `uint` |  |  | RADIUS Disconnect-Cause audit value. | The RADIUS Disconnect-Cause audit value. |
| `reason` | `string` |  |  | Audit reason for clearing this session. | The free-text disconnect reason. The handler reads it up to the next audit keyword, so quote text that contains one. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear l2tp session user`

Clears the one live session whose user name equals the given name exactly:
clear l2tp session user \<name\> \[actor \<label\>\] \[reason \<text\>\] \[cause \<code\>\].
When several sessions carry the name, nothing is cleared and the refusal lists
one clear l2tp session id command for each, as a RADIUS Disconnect-Request
matching several sessions is refused.

Mode: daemon | Wire: `ze-l2tp:session-teardown-user`
Usage: `clear l2tp session user <username> [actor <actor>] [cause <cause>] [reason <reason>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `username` | `string` | yes |  | Subscriber user name. | The user name of the session, compared byte for byte. |
| `actor` | `string` |  |  | Audit actor label for this disconnect request. | The actor label recorded with the disconnect request. Authorization continues to use the authenticated caller. |
| `cause` | `uint` |  |  | RADIUS Disconnect-Cause audit value. | The RADIUS Disconnect-Cause audit value. |
| `reason` | `string` |  |  | Audit reason for clearing this session. | The free-text disconnect reason. The handler reads it up to the next audit keyword, so quote text that contains one. |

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
Usage: `clear l2tp tunnel id <tunnel-id>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `tunnel-id` | `string` | yes |  | Local tunnel ID (1..65535). | The ID Ze assigned to the tunnel, the local-tid of a tunnels row. Zero is refused because RFC 2661 reserves it. |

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

### `clear policy address-group`

Cancels any in-flight fetch, writes a durable clear
tombstone that pauses automatic polling, removes the
stored dataset and DNS answers, notifies consumers,
and waits for firewall enforcement withdrawal. Polling
resumes only on an explicit 'update policy address-group \<name\>'.

Mode: daemon | Wire: `ze-addressgroup:clear`
Usage: `clear policy address-group <name>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Sourced policy address-group name. | Name of a configured URL- or DNS-sourced policy address group. Static cidr-only groups and unknown names are refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear pppoe session address`

Disconnects the single live PPPoE session holding the assigned IP address:
clear pppoe session address \<ip\> \[cause \<code\>\] \[reason \<text\>\].

Mode: daemon | Wire: `ze-l2tp:pppoe-clear-session-address`
Usage: `clear pppoe session address <assigned-address> [cause <cause>] [reason <reason>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `assigned-address` | `string` | yes |  | Assigned subscriber IP address. | Assigned IPv4 or delegated IPv6 address. |
| `cause` | `uint` |  |  | RADIUS Acct-Terminate-Cause value. | RFC 2866 Acct-Terminate-Cause value (defaults to Admin Reset). |
| `reason` | `string` |  |  | Teardown reason. | Operator reason logged with the teardown. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear pppoe session id`

Disconnects the active PPPoE session matching the decimal session ID:
clear pppoe session id \<sid\> \[interface \<name\>\] \[cause \<code\>\] \[reason \<text\>\].
When multiple access interfaces share the same session ID, specify interface \<name\>.

Mode: daemon | Wire: `ze-l2tp:pppoe-clear-session-id`
Usage: `clear pppoe session id <session-id> [interface <interface>] [cause <cause>] [reason <reason>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `session-id` | `string` | yes |  | PPPoE session ID (1..65535). | PPPoE session ID (1..65534 active sessions; RFC 2516 reserves 0). |
| `interface` | `string` |  |  | Access interface name. | Optional access interface name when multiple interfaces use the same SID. |
| `cause` | `uint` |  |  | RADIUS Acct-Terminate-Cause value. | RFC 2866 Acct-Terminate-Cause value (defaults to Admin Reset). |
| `reason` | `string` |  |  | Teardown reason. | Operator reason logged with the teardown. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear pppoe session user`

Disconnects the single live PPPoE session matching username byte for byte:
clear pppoe session user \<username\> \[cause \<code\>\] \[reason \<text\>\].

Mode: daemon | Wire: `ze-l2tp:pppoe-clear-session-user`
Usage: `clear pppoe session user <username> [cause <cause>] [reason <reason>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `username` | `string` | yes |  | Subscriber user name. | Subscriber user name, matched byte for byte. |
| `cause` | `uint` |  |  | RADIUS Acct-Terminate-Cause value. | RFC 2866 Acct-Terminate-Cause value (defaults to Admin Reset). |
| `reason` | `string` |  |  | Teardown reason. | Operator reason logged with the teardown. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `clear vpn ipsec sa all`

Every IKE SA and its Child SAs are terminated, and the answer
counts them. Each tunnel whose config is still active WILL renegotiate.

Mode: daemon | Wire: `ze-ike:clear-vpn-ipsec-sa`
Usage: `clear vpn ipsec sa all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Failures:**

| Error | Why | Fix |
|-------|-----|-----|
| ipsec engine not running | the IKEv2 engine is not running, so IPsec security associations cannot be read or cleared; this is not an empty SA table. Configure vpn ipsec and commit to start it, or run show doctor if vpn ipsec is already configured | `show vpn ipsec \| status` |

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

**Failures:**

| Error | Why | Fix |
|-------|-----|-----|
| ipsec engine not running | the IKEv2 engine is not running, so IPsec security associations cannot be read or cleared; this is not an empty SA table. Configure vpn ipsec and commit to start it, or run show doctor if vpn ipsec is already configured | `show vpn ipsec \| status` |

### `clear vrrp statistics all`

Protocol state is untouched: clearing counters never triggers a failover.

Mode: daemon | Wire: `ze-vrrp:clear-statistics`
Usage: `clear vrrp statistics all`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

## create

| Command | Mode | Description |
|---------|------|-------------|
| `create agent <claude\|codex\|opencode\|pi> skill` | daemon, offline | Install the ze skill for the operator's agent harnesses. |
| `create bgp peer <selector> <asn> local-address <local-address\|auto>` | daemon | Add a peer to the running daemon. |
| `create container image reference <reference>` | daemon | Fetch the named image into the store. |
| `create interface bridge name <name>` | daemon | Create a Linux bridge for L2 forwarding. |
| `create interface bridge name <name> address <prefix>` | daemon | Add an IP address to the interface. |
| `create interface bridge name <name> unit <vid>` | daemon | Add a VLAN sub-interface to the interface. |
| `create interface dummy name <name>` | daemon | Create a dummy (loopback-style) interface. |
| `create interface dummy name <name> address <prefix>` | daemon | Add an IP address to the interface. |
| `create interface dummy name <name> unit <vid>` | daemon | Add a VLAN sub-interface to the interface. |
| `create interface name <name> address <prefix>` | daemon | Add an IP address to an interface. |
| `create interface name <name> unit <vid>` | daemon | Add a VLAN sub-interface (802.1Q tagged). |
| `create interface veth name <name> <peer>` | daemon | Create a veth pair (two linked virtual Ethernet interfaces). |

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

The peer address, 'asn' and 'local-address' are required. Every other keyword is
optional. Ze builds the peer, starts it, and dials the address unless 'connect
false' says otherwise. Ze writes nothing to the configuration file, and a
commit or a reload whose configuration does not declare the peer keeps it
running. 'delete bgp peer' is how it leaves, and it does not change the file on
disk either; 'update bgp config' writes the running peers to the file. An
address that already names a peer is refused, and so is a keyword Ze cannot
honor.

Mode: daemon | Wire: `ze-bgp:peer-create`
Usage: `create bgp peer <selector> <asn> local-address <local-address|auto> [local-as <local-as>] [router-id <router-id>] [receive-hold-time <receive-hold-time>] [send-hold-time <send-hold-time>] [connect-retry <connect-retry>] [connect <true|false>] [accept <true|false>] [family <family>] [graceful-restart <graceful-restart>] [group-updates <true|false>] [endpoint <endpoint>]`
Column orders: `peer`, `remote-as`, `message`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `union` | yes |  | Address of the peer to create | The token typed after 'peer' is an IPv4 or IPv6 address and nothing else. A name, a glob or an AS pattern is refused, because a peer that does not exist yet matches none of them. An address that already names a peer is refused. |
| `asn` | `union` | yes |  | Remote AS of the peer, in any notation RFC 5396 names | The value is 1 to 4294967295, in asplain or asdot notation. Ze stores the decimal form whichever notation you typed. AS 0 is refused, because RFC 7607 reserves it. |
| `local-as` | `union` |  |  | Local AS for this session, overriding the router's, in any notation RFC 5396 names | The value is 1 to 4294967295, in asplain or asdot notation. Absent, the session uses the router's own AS. AS 0 is refused. |
| `local-address` | `union` | yes | `auto` | Local address to bind the session to (IP address or 'auto') | The value is an IPv4 or IPv6 address of this router, or 'auto' to let the operating system choose. Ze binds the TCP session to it. An unspecified address (0.0.0.0, ::, ::0, ::ffff:0:0) is refused when 'accept' is false. |
| `router-id` | `string` |  |  | BGP Identifier for this session, overriding the router's | The value is a dotted quad and it MUST NOT be 0.0.0.0. Ze sends it as the BGP Identifier in the OPEN for this session. Absent, the session uses the router's own. |
| `receive-hold-time` | `uint` |  |  | Hold time in seconds (RFC 4271) | The value is 0 to 65535 seconds and Ze puts it in the Hold Time field of its OPEN. The two peers then hold the lower of the two proposals. Absent, the value is 90. |
| `send-hold-time` | `uint` |  |  | Send hold time in seconds, 0 for automatic (RFC 9687) | The value is 0 to 65535 seconds. A non-zero value MUST be at least 480 and more than the receive hold time, or the peer is refused. 0 derives it as the larger of 480 and twice the negotiated hold time. |
| `connect-retry` | `uint` |  |  | ConnectRetry interval in seconds | The value is 0 to 65535 seconds and Ze reads it for a dynamic peer alone. A disconnected dynamic peer is removed after this delay when no connection comes back and Graceful Restart retains none of its routes. A static peer reconnects on its own backoff, which this value does not change. Absent, the value is 120. |
| `connect` | `enum` |  | `true`, `false` | Dial the peer, default true | The value is true or false and nothing else. With false, the session comes up only when the peer opens the TCP connection and 'accept' lets it in. |
| `accept` | `enum` |  | `true`, `false` | Accept a connection from the peer, default true | The value is true or false and nothing else. With false, the session comes up only when 'connect' lets Ze dial the peer. |
| `family` | `string` |  |  | Address families to negotiate, comma separated | Each name is an AFI/SAFI pair such as ipv4/unicast, and a name Ze does not know is refused. Ze negotiates each family in the OPEN. Absent, the session uses the configured default families. |
| `graceful-restart` | `uint` |  |  | Graceful restart time in seconds (RFC 4724) | The value is 0 to 4095 seconds. It is the Restart Time Ze advertises in the graceful restart capability of its OPEN. Absent, the session advertises none. |
| `group-updates` | `enum` |  | `true`, `false` | Group this peer's UPDATEs with other peers, default true | The value is true or false and nothing else. Packing reduces the number of UPDATE messages from one per route to one per set of path attributes. Use false for a peer that requires one prefix per UPDATE. |
| `endpoint` | `string` |  |  | Bus endpoint names granted send access, comma separated | One or more bus endpoint names, comma separated, granted send access to the created peer beside their written send rules. Every named endpoint MUST exist in the running configuration, or the command is refused and no peer is created. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `create container image reference`

The image is fetched from its registry, each byte checked against its digest
and size, and stored in one folder named by its digest. A name with no
registry host is fetched from the default registry, and a name with no tag
means the tag latest. The command answers once, at the end; the image
listing shows the fetch meanwhile. Every container that waited for the image
then starts.

Mode: daemon | Wire: `ze-container:create-image`
Usage: `create container image reference <reference>`
Answer shape: `doc`
**Task support:** required

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `reference` | `string` | yes |  | Image reference. | The image reference: a name, optionally with a registry host first and a tag or a digest last. It is typed after the reference keyword, which the leaf repeats. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `create interface bridge name`

The command is idempotent. When a unit or address command under
it fails, and this command created the bridge, the bridge is deleted again.

Mode: daemon | Wire: `ze-iface:interface-create-bridge`
Usage: `create interface bridge name <name>`

**Requires backend:** `kernel`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Interface name. | The name identifies the interface on the local system. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `address`, `unit`

### `create interface bridge name address`

The address is written in CIDR form, for example
10.0.0.1/32. The interface is created first when it is absent, and deleted again when
this step fails.

Mode: daemon | Wire: `ze-iface:interface-addr-add`
Usage: `create interface bridge name <name> address <prefix>`

**Requires backend:** `kernel`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Interface name. | The name identifies the interface on the local system. |
| `prefix` | `union` | yes |  | Interface address in CIDR form. | Supply the interface address and prefix length, for example 10.0.0.1/24. Use the same value to remove it. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `create interface bridge name unit`

For a VLAN unit, give the parent interface name. The
VLAN id is 1 to 4094, and the new interface is named \<name\>.\<vid\>. The parent interface is
created first when it is absent, and deleted again when this step fails.

Mode: daemon | Wire: `ze-iface:interface-unit-add`
Usage: `create interface bridge name <name> unit <vid>`

**Requires backend:** `kernel`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Interface name. | The name identifies the interface on the local system. |
| `vid` | `uint` | yes |  | VLAN ID. | The 802.1Q tag identifies the unit named \<name\>.\<vid\>. The valid range is 1 to 4094. |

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
| `name` | `string` | yes |  | Interface name. | The name identifies the interface on the local system. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `address`, `unit`

### `create interface dummy name address`

The address is written in CIDR form, for example
10.0.0.1/32. The interface is created first when it is absent, and deleted again when
this step fails.

Mode: daemon | Wire: `ze-iface:interface-addr-add`
Usage: `create interface dummy name <name> address <prefix>`

**Requires backend:** `kernel`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Interface name. | The name identifies the interface on the local system. |
| `prefix` | `union` | yes |  | Interface address in CIDR form. | Supply the interface address and prefix length, for example 10.0.0.1/24. Use the same value to remove it. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `create interface dummy name unit`

For a VLAN unit, give the parent interface name. The
VLAN id is 1 to 4094, and the new interface is named \<name\>.\<vid\>. The parent interface is
created first when it is absent, and deleted again when this step fails.

Mode: daemon | Wire: `ze-iface:interface-unit-add`
Usage: `create interface dummy name <name> unit <vid>`

**Requires backend:** `kernel`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Interface name. | The name identifies the interface on the local system. |
| `vid` | `uint` | yes |  | VLAN ID. | The 802.1Q tag identifies the unit named \<name\>.\<vid\>. The valid range is 1 to 4094. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `create interface name address`

The interface must already exist.

Mode: daemon | Wire: `ze-iface:interface-addr-add`
Usage: `create interface name <name> address <prefix>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Interface name. | The name identifies the interface on the local system. |
| `prefix` | `union` | yes |  | Interface address in CIDR form. | Supply the interface address and prefix length, for example 10.0.0.1/24. Use the same value to remove it. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `create interface name unit`

The parent interface must already exist.

Mode: daemon | Wire: `ze-iface:interface-unit-add`
Usage: `create interface name <name> unit <vid>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Interface name. | The name identifies the interface on the local system. |
| `vid` | `uint` | yes |  | VLAN ID. | The 802.1Q tag identifies the unit named \<name\>.\<vid\>. The valid range is 1 to 4094. |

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
| `name` | `string` | yes |  | Interface name. | The name identifies the interface on the local system. |
| `peer` | `string` | yes |  | Peer interface name | The name of the second end. Both ends appear in the kernel after the one command. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

## debug

| Command | Mode | Description |
|---------|------|-------------|
| `debug ip ospf inject opaque scope <link\|area\|as> id <opaque-id>` | daemon | Inject a crafted IPv4 opaque LSA into the local LSDB (RFC 5250). |
| `debug ipv6 ospf inject lsa type <ls-type> id <link-state-id>` | daemon | Inject a crafted OSPFv3 LSA into the local LSDB (RFC 5340). |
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
rejected). For link scope Ze injects on the first OSPFv3 interface, in name order, that is up
and neither passive nor a loopback, and refuses the command when there is none. Requires
\`debug ospf inject enable\`.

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
| `delete agent <claude\|codex\|opencode\|pi\|all> skill` | daemon, offline | Remove the ze skill from the operator's agent harnesses. |
| `delete bgp peer <selector>` | daemon | Remove a peer from the running config. |
| `delete config artifact <artifact>` | daemon | Remove one private artifact workspace. |
| `delete container image all` | daemon | Delete every stored image no configured container holds. |
| `delete container image digest <digest>` | daemon | Delete the stored image a digest names. |
| `delete container session id <id>` | daemon | Close the shell session with the given id. |
| `delete container volume name <name> instance <instance>` | daemon | Delete a stored volume the configuration no longer declares. |
| `delete data key <key>` | daemon | Remove one runtime-state key from the daemon's store. |
| `delete debug module <module-name>` | daemon, offline | Disable debug for a subsystem, or remove one of its flags or scopes. |
| `delete debug profile name <profile-name>` | daemon, offline | Delete a named debug profile. |
| `delete interface name <name>` | daemon | Delete an interface from the kernel. |
| `delete interface name <name> address <prefix>` | daemon | Remove an IP address from an interface. |
| `delete interface name <name> unit <vid>` | daemon | Remove a VLAN sub-interface. |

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
Usage: `delete container image digest <digest>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `digest` | `string` | yes |  | Digest of the image. | A digest, or a prefix of at least 12 hexadecimal digits that names one image, typed after the digest keyword. The leaf repeats the command's last keyword, so the usage line writes delete container image digest \<digest\>. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `delete container session id`

Closes only the named shell session with reason operator-closed,
leaving all other sessions and the container running. An unknown id is refused
with ze show container session list.

Mode: daemon | Wire: `ze-container:delete-session`
Usage: `delete container session id <id>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `id` | `string` | yes |  | Identifier of the shell session to close. | Identifier of an open shell session, a decimal number as shown by show container session list. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `delete container volume name`

The volume's folder and everything the container wrote in it are removed.
A volume the configuration still declares is refused, and the refusal names
the statement to remove.

Mode: daemon | Wire: `ze-container:delete-volume`
Usage: `delete container volume name <name> instance <instance>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Name of the volume. | The name of the volume, as the container's volume entry spelled it. It is typed after the name keyword, which the leaf repeats. |
| `instance` | `string` | yes |  | Name of the container. | The container the volume belongs to: two containers may each hold a volume of the same name. It is typed after the instance keyword and never by position, so a word typed after the volume with no keyword in front of it is refused rather than taken for the container. |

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
| `key` | `string` | yes |  | Store key, as show data list prints it | The key, as show data list prints it. |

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
| `name` | `string` | yes |  | Interface name. | The name identifies the interface on the local system. |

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
| `name` | `string` | yes |  | Interface name. | The name identifies the interface on the local system. |
| `prefix` | `union` | yes |  | Interface address in CIDR form. | Supply the interface address and prefix length, for example 10.0.0.1/24. Use the same value to remove it. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `delete interface name unit`

For a VLAN unit, give the parent interface name. The
VLAN id is 1 to 4094. The interface deleted is \<name\>.\<vid\>, so the parent interface stays.

Mode: daemon | Wire: `ze-iface:interface-unit-del`
Usage: `delete interface name <name> unit <vid>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Interface name. | The name identifies the interface on the local system. |
| `vid` | `uint` | yes |  | VLAN ID. | The 802.1Q tag identifies the unit named \<name\>.\<vid\>. The valid range is 1 to 4094. |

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

**Examples:**
- `help ai api` -- Print the daemon API section of the agent reference.
- `help ai | json` -- Print the whole agent reference as JSON.

### `help command`

A filter word keeps the commands whose path holds it, and the answer renders as JSON for a program to read.

Mode: offline

**Pipes:** not available

This command runs offline.

**Examples:**
- `help command` -- List every command this binary carries with its summary.
- `help command | json` -- Print the full command catalog as JSON.

## monitor

| Command | Mode | Description |
|---------|------|-------------|
| `monitor bgp` | read-only | Live BGP peer dashboard that refreshes automatically. |
| `monitor container log` | read-only | Stream live stdout and stderr rows from a container. |
| `monitor event` | read-only | Stream live events as they happen. |
| `monitor fleet command device <name> run <line>` | read-only | Stream a monitor command on a managed device. |
| `monitor interface rate` | read-only | Stream per-second traffic rates for your interfaces. |
| `monitor ping <destination>` | read-only, offline | Continuous ping with live loss and RTT statistics. |
| `monitor system netlink` | read-only | Watch kernel networking changes in real time. |
| `monitor traceroute <destination>` | read-only, offline | Live mtr-style traceroute that updates continuously. |
| `monitor traffic stat` | read-only | Start streaming traffic monitor (per-second snapshots). |
| `monitor vpn ipsec` | read-only | Watch IPsec SA events as they happen. |

### `monitor bgp`

Shows all peers with state, uptime, and prefix counts. State changes
highlight as they happen. Ctrl-C to stop. The event stream is narrowed with
\| limit peer \<selector\>, \| limit event \<types\> and \| limit direction
received or sent; one word after the command is the peer.

Mode: read-only | Wire: `ze-bgp:monitor`
Usage: `monitor bgp`
Answer shape: `map`
Address fields: `address`, `next-hop`
Column orders: `type`, `bgp`
**Task support:** required

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `<peer|event|direction>` `<value>` -- Stream only the events of the peers, BGP event types or direction named

### `monitor container log`

Streams new stdout and stderr rows from containers' bounded log
buffers as they arrive: name, sequence, time, stream, and sanitized line. Use
\| limit name \<name\> (or the container name as the default key) to select one
container; omit it to follow all containers that retain output. One-shot
surfaces return the newest 100 rows.

Mode: read-only | Wire: `ze-container:monitor-log`
Usage: `monitor container log`
Answer shape: `tab`
Column orders: `name`, `sequence`, `time`, `stream`, `line`
**Task support:** required

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Stream live log rows for one container

### `monitor event`

Shows a real-time feed of internal events. Narrow it with \| limit event
\<types\> to keep the listed event types, or \| limit event !\<types\> to leave
them out, and with \| limit peer \<selector\> and \| limit direction received or
sent. One word after the command is the event selection.

Mode: read-only | Wire: `ze-meta:event-monitor`
Usage: `monitor event`
Answer shape: `map`
Column orders: `type`, `bgp`
**Task support:** required

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `<peer|event|direction>` `<value>` -- Stream only the events of the peers, event types or direction named

### `monitor fleet command device run`

Stream one read-only monitor command from the named managed device until stopped.

Mode: read-only | Wire: `ze-managed:monitor-fleet-command-device-run`
Usage: `monitor fleet command device <name> run <line>`
Answer shape: `blob`
**Task support:** required

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Managed device name | A device cannot be named run, operate or help here; rename the device on the hub and on the device before a command can reach it. |
| `line` | `string` | yes |  | Command line to run on the device. | The command line to run on the managed device, passed as one argument. Quote multi-word lines or pipes so they are sent to the device. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `monitor interface rate`

Shows rx/tx bytes and packets per second, updating
every second. Narrow to one interface with '\| limit name \<name\>'.

Mode: read-only | Wire: `ze-iface:monitor-interface-rate`
Usage: `monitor interface rate`
Answer shape: `tab`
Column orders: `name`, `rx-bps`, `tx-bps`, `rx-pps`, `tx-pps`
**Task support:** required

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Stream traffic rates for one interface

### `monitor ping`

Pings \<destination\> until you stop it. Adjust interval and timeout as needed. Shows
running min/avg/max RTT and packet loss.

Mode: read-only, offline | Wire: `ze-ping:monitor-ping`
Usage: `monitor ping <destination> [interval <interval>] [timeout <timeout>] [count <count>] [size <size>]`
Answer shape: `tab`
Address fields: `target`
Column orders: `seq`, `status`, `rtt-ms`, `target`, `next-hop-mtu`
**Task support:** required

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `destination` | `string` | yes |  | Host or IP address to probe. | The value is the first bare word of the command, or follows the destination keyword. Give a hostname or IP address. |
| `interval` | `string` |  |  | Time between two echo requests. | The value is the time between two echo requests, in Go duration syntax, 100ms to 30s. Absent, the value is 1s. |
| `timeout` | `string` |  |  | Timeout duration. | The value is the time Ze waits for each reply, in Go duration syntax, 1s to 30s. Absent, the value is 5s. |
| `count` | `uint` |  |  | Number of echo requests before the stream stops. | Ze sends this many echo requests and stops. Absent, the stream runs until you stop it, and the one-shot answer of the API surfaces sends 5. |
| `size` | `uint` |  |  | ICMP echo payload size in bytes. | Set the number of bytes in each echo payload. The default is the engine's standard payload size. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `monitor system netlink`

Streams netlink events: route adds and deletes, link
state changes, address assignments. Filter with route, link, address, or
all.

Mode: read-only | Wire: `ze-iface:monitor-system-netlink`
Usage: `monitor system netlink [route|link|address|all]`
Answer shape: `tab`
Address fields: `prefix`, `gateway`, `address`
Column orders: `timestamp`, `type`, `action`, `interface`, `prefix`, `gateway`, `address`, `state`, `mtu`, `mac`, `table`, `protocol`, `scope`, `priority`, `interface-index`, `loopback`
**Task support:** required

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `monitor traceroute`

Shows each hop with running RTT statistics. Keeps probing so you can watch
path changes and latency shifts over time.

Mode: read-only, offline | Wire: `ze-traceroute:monitor-traceroute`
Usage: `monitor traceroute <destination> [max-hops <max-hops>] [timeout <timeout>]`
Answer shape: `tab`
Address fields: `addr`
Column orders: `ttl`, `addr`, `rtt-ms`
**Task support:** required

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `destination` | `string` | yes |  | Host or IP address to probe. | The value is the first bare word of the command, or follows the destination keyword. Give a hostname or IP address. |
| `max-hops` | `uint` |  |  | Maximum number of hops. | The value is the largest time-to-live the stream probes. Absent, the stream probes 30 hops, and the live view and the one-shot round of the API surfaces probe 16. |
| `timeout` | `string` |  |  | Longest wait of each round, 1s to 30s. | The value is the longest time each round waits for its answers, in Go duration syntax, 1s to 30s. A hop that has not answered by then reads \*. A round ends sooner once every hop up to the target has answered. A streamed round lasts at least one second. Absent, the value is 1s. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `monitor traffic stat`

Streams per-second traffic snapshots for all interfaces. Narrow to
one interface with '\| limit name \<interface\>'.

Mode: read-only | Wire: `ze-trafficstat:monitor-traffic-stat`
Usage: `monitor traffic stat`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Narrow traffic statistics to one interface

### `monitor vpn ipsec`

Streams sa-up, sa-down, child-up, child-down, and
child-rekey events. Use it to debug a tunnel flap or a rekey problem.

Mode: read-only | Wire: `ze-ike:monitor-vpn-ipsec`
Usage: `monitor vpn ipsec`
Answer shape: `tab`
Address fields: `remote-address`
Column orders: `timestamp`, `type`, `peer-name`, `initiator-spi`, `responder-spi`, `remote-address`, `auth-method`, `inbound-spi`, `outbound-spi`, `if-id`
**Task support:** required

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

## plugin

| Command | Mode | Description |
|---------|------|-------------|
| `plugin ack` | read-only | Choose sync or async event delivery. |
| `plugin command complete <partial>` | read-only | List the completion candidates for a partial plugin command. |
| `plugin command help <name>` | read-only | Show one plugin command's summary, explanation, arguments, and source plugin. |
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
| `partial` | `string` | yes |  | Partial command text | The text typed so far: every word after complete, or after the keyword partial, joined by one space. No word in it is read as a keyword. The candidates match it on a case-insensitive prefix over the plugin command names. |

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
| `name` | `string` | yes |  | Plugin command name | The full command name, as system command list prints it: every word after help, or after the keyword name, joined by one space. No word in it is read as a keyword. A name no plugin registered fails with unknown plugin command. |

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
| `request ai chat` | daemon | Open the multi-turn interactive AI chat overlay. |
| `request ai prompt <text>` | daemon | Run a prompt against the SSH-forwarded AI assistant. |
| `request as112 healthcheck` | daemon | Send one authoritative query and check the AS112 answer. |
| `request bgp adj-rib-in accept-routes <peer> <family> <prefix> <path-id> <state>` | daemon | Install one pending route under a validation state. |
| `request bgp adj-rib-in batch-validate` | daemon | Apply a batch of validation decisions. |
| `request bgp adj-rib-in disable-validation` | daemon | Remove RPKI gating without changing independent route authorization. |
| `request bgp adj-rib-in enable-validation` | daemon | Turn the validation gate on. |
| `request bgp adj-rib-in reject-routes <peer> <family> <prefix> <path-id>` | daemon | Discard one pending route. |
| `request bgp adj-rib-in replay peer <peer>` | daemon | Replay stored routes to one peer. |
| `request bgp adj-rib-in revalidate <family> <prefix>` | daemon | List the installed routes of one prefix for revalidation. |
| `request bgp reset all` | daemon | Hard reset all BGP sessions. |
| `request bgp reset external <afi> <safi>` | daemon | Hard reset external peers for one family. |
| `request bgp reset peer-group hard <group> <afi> <safi>` | daemon | Hard reset group members for one family. |
| `request bgp reset peer-group soft both <group> <afi> <safi>` | daemon | Refresh routes in both directions for group members. |
| `request bgp reset peer-group soft in <group> <afi> <safi>` | daemon | Ask group members to re-advertise to Ze. |
| `request bgp reset peer-group soft out <group> <afi> <safi>` | daemon | Re-advertise Ze routes to group members. |
| `request bgp rib attach-community <peer> <family> <community>` | daemon | Attach a community to a peer's stale routes. |
| `request bgp rib delete-with-community <peer> <family> <community>` | daemon | Delete a peer's stale routes that carry a community. |
| `request bgp rib fastpath <enable\|disable\|status>` | daemon | Switch or report the zero-copy forward-handle fast path. |
| `request bgp rib inject <peer> <family> <prefix>` | daemon | Inject a synthetic route into the Adj-RIB-In. |
| `request bgp rib mark-stale <peer> <restart-time>` | daemon | Mark a peer's routes stale. |
| `request bgp rib purge-stale <peer>` | daemon | Purge a peer's stale routes. |
| `request bgp rib release-routes <selector>` | daemon | Release a peer's retained routes. |
| `request bgp rib retain-routes <selector>` | daemon | Retain the routes of a peer across its restart. |
| `request bgp rib withdraw peer <peer> <family> <prefix>` | daemon | Withdraw a route from the Adj-RIB-In. |
| `request bgp rib withdraw protocol <protocol> <peer-key>` | daemon | Withdraw all routes of a peer under a protocol. |
| `request bgp rib withdraw router <protocol> <router-prefix>` | daemon | Withdraw all routes of a router under a protocol. |
| `request bgp rpki validate <prefix> <origin-asn>` | daemon | Validate a prefix and its origin AS against the ROA cache. |
| `request bgp watchdog announce <name>` | daemon | Announce the routes of a watchdog. |
| `request bgp watchdog forget <owner>` | daemon | Withdraw and forget the routes an owner gave watchdogs. |
| `request bgp watchdog give <name> <owner>` | daemon | Give a route to a watchdog, sent now or held. |
| `request bgp watchdog withdraw <name>` | daemon | Withdraw the routes of a watchdog. |
| `request cache expire <id>` | daemon | Remove a cached message immediately. |
| `request cache release <id>` | daemon | Ack without forwarding (cache consumer) or undo retain (API). |
| `request cache retain <id>` | daemon | Prevent eviction of a cached message. |
| `request class-of-service cleanup` | daemon | Retry failed cleanup with the original access owners. |
| `request commit <list\|start\|end\|eor\|rollback\|show\|withdraw\|announce>` | daemon | Hold route changes in a named commit and send them when it ends. |
| `request config archive <name>` | daemon | Copy the daemon's configuration to a named archive block. |
| `request config artifact <artifact> activate name <name> text <text>` | daemon | Activate an artifact configuration path. |
| `request config artifact bytes begin name <name>` | daemon | Begin a private binary source transfer. |
| `request config artifact <artifact> deactivate name <name> text <text>` | daemon | Deactivate an artifact configuration path. |
| `request config artifact <artifact> download begin` | daemon | Snapshot a complete private artifact. |
| `request config artifact <artifact> import name <name> transfer <transfer>` | daemon | Import private bytes into an artifact configuration. |
| `request config artifact <artifact> key <key> delete` | daemon | Remove one raw artifact key. |
| `request config artifact <artifact> key <key> read` | daemon | Snapshot one raw artifact key. |
| `request config artifact <artifact> key <key> write transfer <transfer>` | daemon | Write one raw artifact key. |
| `request config artifact repair transfer <transfer>` | daemon | Salvage a source into a new private artifact. |
| `request config artifact <artifact> replace name <name> text <text>` | daemon | Replace an artifact configuration. |
| `request config artifact <artifact> restore config` | daemon | Restore one selected artifact configuration. |
| `request config artifact <artifact> restore full` | daemon | Restore the whole store after clean shutdown. |
| `request config artifact <artifact> review name <name> text <text> base <base>` | daemon | Review a masked offline configuration difference. |
| `request config artifact <artifact> rollback name <name> revision <revision>` | daemon | Roll back an artifact configuration. |
| `request config artifact <artifact> save name <name> text <text> base <base> review <review>` | daemon | Save reviewed text into its private artifact. |
| `request config artifact <artifact> session activate name <name> text <text>` | daemon | Activate a saved artifact candidate path. |
| `request config artifact <artifact> session changes name <name>` | daemon | Inspect this account's pending changes. |
| `request config artifact <artifact> session commit name <name>` | daemon | Commit this account's artifact session. |
| `request config artifact <artifact> session deactivate name <name> text <text>` | daemon | Deactivate a saved artifact candidate path. |
| `request config artifact <artifact> session delete name <name> text <text>` | daemon | Delete a saved artifact candidate path. |
| `request config artifact <artifact> session diff name <name>` | daemon | Inspect this account's saved difference. |
| `request config artifact <artifact> session discard name <name>` | daemon | Discard this account's artifact edits. |
| `request config artifact <artifact> session history name <name>` | daemon | Inspect native artifact session history. |
| `request config artifact <artifact> session merge name <name> text <text>` | daemon | Merge into this account's artifact candidate. |
| `request config artifact <artifact> session replace name <name> text <text>` | daemon | Replace this account's artifact candidate. |
| `request config artifact <artifact> session resume name <name>` | daemon | Resume this account's saved artifact edits. |
| `request config artifact <artifact> session save name <name>` | daemon | Save this account's artifact draft changes. |
| `request config artifact <artifact> session set name <name> text <text>` | daemon | Set this account's artifact candidate value. |
| `request config artifact <artifact> set name <name> text <text>` | daemon | Set a value in an artifact configuration. |
| `request config artifact <artifact> source begin name <name>` | daemon | Snapshot raw committed configuration text. |
| `request config artifact system snapshot` | daemon | Create a complete private system backup transfer. |
| `request config artifact text begin` | daemon | Begin bounded configuration text upload. |
| `request config artifact upload abort transfer <transfer>` | daemon | Remove a private transfer and its retained bytes. |
| `request config artifact upload append transfer <transfer> offset <offset> content <content>` | daemon | Append bytes at the expected upload offset. |
| `request config artifact upload begin name <name>` | daemon | Begin a private artifact upload. |
| `request config artifact upload finish transfer <transfer>` | daemon | Verify and retain a completed upload. |
| `request config artifact <artifact> validate name <name> text <text> base <base>` | daemon | Validate supplied offline configuration text. |
| `request container restart name <name>` | daemon | Stop the named container, then start it again. |
| `request container shell name <name>` | daemon | Run a shell or command inside the named running container. |
| `request data backup <path>` | daemon | Write a backup of the whole store to a file on the daemon's host. |
| `request data config rename <old> <new>` | daemon | Rename a stored configuration and preserve all its saved state. |
| `request data config rollback <name> <revision>` | daemon | Restore one stored revision through the configuration owner. |
| `request data repair <path>` | daemon | Write a salvage copy of the store to a new path on the daemon's host. |
| `request data restore <path>` | daemon | Restore a configuration now or accept full-store recovery after shutdown. |
| `request fleet command device <name> help` | daemon | Show command help from a managed device. |
| `request fleet command device <name> operate <line>` | daemon | Run an operational command on a managed device. |
| `request fleet command device <name> run <line>` | daemon | Run a read-only command on a managed device. |
| `request fleet command label <label> run <line>` | daemon | Run a read-only command on a labeled group of devices. |
| `request fleet disable` | daemon, offline | Leave the fleet: end the hub connection and stop following the hub. |
| `request fleet divergence name <name> revert <version> <hub-version>` | daemon, offline | Make a client that holds take the hub's configuration. |
| `request fleet enable` | daemon, offline | Rejoin the fleet: follow the hub again. |
| `request fleet task id <id> cancel` | daemon | Cancel outstanding work for a fleet task. |
| `request fleet task id <id> retry` | daemon | Retry failed targets of a fleet task. |
| `request fleet tool id <id> run <devices>` | daemon | Run a registered read-only diagnostic tool on managed devices. |
| `request halt` | daemon | Dump goroutine stacks to stderr, then shut down as 'request shutdown' does. |
| `request l2tp outgoing-call remote <remote> called <called>` | daemon | Place an LNS-side outgoing call (RFC 2661 S10.4). |
| `request log level <logger> <disabled\|debug\|info\|warn\|err>` | daemon | Change a subsystem's log level without restarting. |
| `request mrt dump-rib` | daemon | Write the current RIB to the MRT table dump file. |
| `request ospf graceful-restart` | daemon | Trigger a planned OSPFv2 graceful restart (RFC 3623 section 2.1). |
| `request peer <selector> borr <family>` | daemon | Start an Enhanced Route Refresh cycle (RFC 7313). |
| `request peer <selector> clear soft` | daemon | Soft-clear a peer without dropping the session. |
| `request peer <selector> disable` | daemon | Hold a peer administratively down. |
| `request peer <selector> enable` | daemon | Release a peer's administrative hold. |
| `request peer <selector> eorr <family>` | daemon | Finish an Enhanced Route Refresh cycle (RFC 7313). |
| `request peer <selector> flush` | daemon | Wait until all queued updates for a peer are sent. |
| `request peer <selector> notify <code> <subcode>` | daemon | Close a peer session with a NOTIFICATION of any code and subcode. |
| `request peer <selector> pause` | daemon | Pause reading from a peer's TCP socket. |
| `request peer <selector> plugin session <session> ready` | daemon | Signal that per-peer plugin setup is complete. |
| `request peer <selector> refresh <family>` | daemon | Ask a peer to re-send all routes (RFC 2918). |
| `request peer <selector> resume` | daemon | Resume reading from a previously paused peer. |
| `request peer <selector> teardown <cease-subcode>` | daemon | Tear down a peer session. |
| `request plugin conformance <name>` | daemon | Check a configured external plugin against the plugin protocol. |
| `request plugin restart <name>` | daemon | Restart a plugin, stopping it first if it runs. |
| `request quiesce` | daemon | Block until every subsystem has drained pending async work, then reply. |
| `request reboot` | daemon | Gracefully shutdown then reboot the system. |
| `request reload` | daemon | Reload the configuration without restarting. |
| `request restart` | daemon | Restart the daemon with graceful-restart state while keeping the host running. |
| `request shutdown` | daemon | Gracefully shutdown: drain routing protocols (when configured), close peers, exit. |
| `request subscribe event <event>` | daemon | Start receiving events of one or more types. |
| `request support archive` | daemon, offline | Collect logs, config, state and diagnostics into one archive. |
| `request system storage grow` | daemon | Grow the persistent storage to the size of its disk. |
| `request system trace snapshot` | daemon | Capture an execution trace snapshot from the flight recorder now. |
| `request unsubscribe event <event>` | daemon | Stop receiving events you previously subscribed to. |
| `request wireguard keypair` | daemon, offline | Generate a WireGuard keypair. |

### `request ai chat`

Opens an interactive multi-turn chat overlay against the LLM forwarded over the current interactive ze cli SSH session. Any configuration edits are staged in the session candidate tree and are never committed automatically. On builds without ze\_ai, or on non-interactive surfaces without AI forwarding, Ze refuses the command with the exact fix.

Mode: daemon | Wire: `ze-ai:chat`
Usage: `request ai chat`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request ai prompt`

Runs one prompt against the LLM forwarded over the current interactive ze cli SSH session. Any configuration edits are staged in the session candidate tree and are never committed automatically. On builds without ze\_ai, or on non-interactive surfaces without AI forwarding, Ze refuses the command with the exact fix.

Mode: daemon | Wire: `ze-ai:request`
Usage: `request ai prompt <text>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `text` | `string` | yes |  | Prompt text to send to the forwarded AI assistant. | Free-text prompt sent to the forwarded AI assistant: every word after 'request ai prompt', joined by one space. No word in it is interpreted as a command keyword. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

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

Installs one pending route under the validation state given. The peer,
the family, the prefix, the path ID and the state come in that order, then an optional
message ID, then an optional pair of peer owner and connection ID.

Mode: daemon | Wire: `ze-bgp:adj-rib-in-accept-routes`
Usage: `request bgp adj-rib-in accept-routes <peer> <family> <prefix> <path-id> <state> [msg-id <msg-id>] [peer-owner <peer-owner>] [connection-id <connection-id>]`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `peer` | `union` | yes |  | Peer address | The address of the peer that sent the route. |
| `family` | `string` | yes |  | Address family | The family of the route, such as ipv4/unicast. |
| `prefix` | `string` | yes |  | Route prefix | The route's prefix as the store keys it. |
| `path-id` | `string` | yes |  | Path ID | The ADD-PATH path ID, 0 when the session negotiated none. |
| `state` | `uint` | yes |  | Validation state: 1, 2 or 3 | 1 for Valid, 2 for NotFound, 3 for Invalid. |
| `msg-id` | `string` |  |  | Message ID of the decision | The message the decision is for. Absent or 0, the decision is unversioned. |
| `peer-owner` | `uint` |  |  | Peer owner of the source | Typed after the message ID, with the connection ID: the source the route came from. |
| `connection-id` | `string` |  |  | Connection ID of the source | Typed after the peer owner. Both are 0, or both are nonzero. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp adj-rib-in batch-validate`

Applies several validation decisions at once, at most 256 in one call; a
larger batch is refused. Each decision is nine words: the action, the peer, the family,
the prefix, the path ID, the state, the message ID, the peer owner and the connection ID.

Mode: daemon | Wire: `ze-bgp:adj-rib-in-batch-validate`
Usage: `request bgp adj-rib-in batch-validate [decision <decision>]`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `decision` | `string` |  |  | Validation decisions | The decisions, nine words each. The command refuses a word count that is not a multiple of nine. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp adj-rib-in disable-validation`

Turns the validation gate off, so a new route no longer waits for a validator,
and installs the routes pending a decision as not validated. Route authorization that does not come from
validation is unchanged. The command takes no argument: a word typed after it is refused.

Mode: daemon | Wire: `ze-bgp:adj-rib-in-disable-validation`
Usage: `request bgp adj-rib-in disable-validation`
**Task support:** forbidden

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp adj-rib-in enable-validation`

Turns the validation gate on, so each new route waits in the pending state
until a validator decides it.

Mode: daemon | Wire: `ze-bgp:adj-rib-in-enable-validation`
Usage: `request bgp adj-rib-in enable-validation [refresh] [timeout <timeout>]`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `refresh` | `flag` |  |  | Revalidate the installed routes too | Given, the installed routes are suspended for validation again and listed in the answer. |
| `timeout` | `uint` |  |  | Validation timeout in seconds | Seconds a route waits for a decision before it is installed. Absent, the current timeout stays. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp adj-rib-in reject-routes`

Discards one pending route. The peer, the family, the prefix and the path ID
come in that order, then an optional message ID, then an optional pair of peer owner and
connection ID.

Mode: daemon | Wire: `ze-bgp:adj-rib-in-reject-routes`
Usage: `request bgp adj-rib-in reject-routes <peer> <family> <prefix> <path-id> [msg-id <msg-id>] [peer-owner <peer-owner>] [connection-id <connection-id>]`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `peer` | `union` | yes |  | Peer address | The address of the peer that sent the route. |
| `family` | `string` | yes |  | Address family | The family of the route, such as ipv4/unicast. |
| `prefix` | `string` | yes |  | Route prefix | The route's prefix as the store keys it. |
| `path-id` | `string` | yes |  | Path ID | The ADD-PATH path ID, 0 when the session negotiated none. |
| `msg-id` | `string` |  |  | Message ID of the decision | The message the decision is for. Absent or 0, the decision is unversioned. |
| `peer-owner` | `uint` |  |  | Peer owner of the source | Typed after the message ID, with the connection ID: the source the route came from. |
| `connection-id` | `string` |  |  | Connection ID of the source | Typed after the peer owner. Both are 0, or both are nonzero. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp adj-rib-in replay peer`

Sends one peer the stored routes every other peer sent. The target peer
comes first, then an optional index to start from, then an optional highest message ID.

Mode: daemon | Wire: `ze-bgp:adj-rib-in-replay`
Usage: `request bgp adj-rib-in replay peer <peer> [from-index <from-index>] [max-msg-id <max-msg-id>]`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `peer` | `union` | yes |  | Target peer address | The peer the routes are replayed to. |
| `from-index` | `uint` |  |  | Store index to start from | The store index to start from. Absent, 0: every stored route. |
| `max-msg-id` | `string` |  |  | Highest message ID replayed | Typed after the index. Given, a route received after that message is left out. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp adj-rib-in revalidate`

Answers the installed routes of one prefix, so a validator can validate
them again. The family comes first, then the prefix.

Mode: daemon | Wire: `ze-bgp:adj-rib-in-revalidate`
Usage: `request bgp adj-rib-in revalidate <family> <prefix>`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `family` | `string` | yes |  | Address family | The family of the prefix, such as ipv4/unicast. |
| `prefix` | `string` | yes |  | Route prefix | The prefix whose installed routes are answered. |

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
| `group` | `string` | yes |  | Configured peer group name. | The exact name of the configured peer group to reset or refresh. |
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
| `group` | `string` | yes |  | Configured peer group name. | The exact name of the configured peer group to reset or refresh. |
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
| `group` | `string` | yes |  | Configured peer group name. | The exact name of the configured peer group to reset or refresh. |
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
| `group` | `string` | yes |  | Configured peer group name. | The exact name of the configured peer group to reset or refresh. |
| `afi` | `string` | yes |  | Address family name. | Registered address family identifier, such as ipv4, ipv6 or l2vpn. |
| `safi` | `string` | yes |  | Subsequent address family name. | Registered subsequent address family, such as unicast or evpn. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib attach-community`

Long-lived graceful restart (RFC 9494) attaches a community to the stale
routes of one peer and family. The peer, the family and the community come in that order.

Mode: daemon | Wire: `ze-bgp:rib-attach-community`
Usage: `request bgp rib attach-community <peer> <family> <community>`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `peer` | `union` | yes |  | Peer address | The address of the peer whose stale routes take the community. |
| `family` | `string` | yes |  | Address family | The family of the stale routes, such as ipv4/unicast. |
| `community` | `string` | yes |  | Community in hex | The community in hexadecimal, as the wire carries it. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib delete-with-community`

Removes the stale routes of one peer and family that carry a community,
as long-lived graceful restart does for NO\_LLGR. The peer, the family and the community
come in that order.

Mode: daemon | Wire: `ze-bgp:rib-delete-with-community`
Usage: `request bgp rib delete-with-community <peer> <family> <community>`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `peer` | `union` | yes |  | Peer address | The address of the peer whose stale routes are deleted. |
| `family` | `string` | yes |  | Address family | The family of the stale routes, such as ipv4/unicast. |
| `community` | `string` | yes |  | Community in hex | The community in hexadecimal, as the wire carries it. |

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
testing policy filters or simulating route announcements. The peer, the family and the
prefix come first, in that order; each attribute after them is typed after its keyword.

Mode: daemon | Wire: `ze-bgp:rib-inject`
Usage: `request bgp rib inject <peer> <family> <prefix> [origin <origin>] [nhop <nhop>] [nexthop <nexthop>] [aspath <aspath>] [localpref <localpref>] [med <med>]`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `peer` | `union` | yes |  | Peer address label | The address the route is filed under. A link-local IPv6 address can include its interface zone. |
| `family` | `string` | yes |  | Address family, such as ipv4/unicast | The family of the route, such as ipv4/unicast. |
| `prefix` | `string` | yes |  | CIDR prefix, such as 10.0.0.0/24 | The prefix in CIDR form, encoded as the route's NLRI. |
| `origin` | `string` |  |  | Origin: igp, egp or incomplete | igp, egp or incomplete. Absent, the route carries igp. |
| `nhop` | `union` |  |  | Next-hop IP address | The next hop. An IPv6 value for an IPv4 prefix needs extended-nexthop. |
| `nexthop` | `union` |  |  | Next-hop IP address | The next hop under its long spelling. Give nhop or nexthop, not both. |
| `aspath` | `string` |  |  | AS path, such as 64500,64501 | The ASNs of the AS\_PATH in order, separated by commas. |
| `localpref` | `uint` |  |  | LOCAL\_PREF value | The LOCAL\_PREF value. Absent, the route carries none. |
| `med` | `uint` |  |  | MULTI\_EXIT\_DISC value | The MULTI\_EXIT\_DISC value. Absent, the route carries none. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib mark-stale`

Graceful restart (RFC 4724) marks the routes of a restarting peer stale
rather than removing them. The peer and the restart time come first, then an optional
stale level, then an optional family that limits the mark to one family.

Mode: daemon | Wire: `ze-bgp:rib-mark-stale`
Usage: `request bgp rib mark-stale <peer> <restart-time> [level <level>] [family <family>]`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `peer` | `union` | yes |  | Peer address | The address of the peer whose routes are marked. |
| `restart-time` | `uint` | yes |  | Restart time in seconds | Seconds the stale routes are kept before they are purged. |
| `level` | `uint` |  |  | Stale level | The stale level to mark at. Absent, level 1. Level 0 means fresh, so it is refused. |
| `family` | `string` |  |  | Address family, such as ipv4/unicast | Typed after the level. Given, only the routes of that family are marked. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib purge-stale`

Removes the routes of a peer still marked stale, as graceful restart does
when the restart time runs out. The peer comes first, then an optional family, then
an optional stale level.

Mode: daemon | Wire: `ze-bgp:rib-purge-stale`
Usage: `request bgp rib purge-stale <peer> [family <family>] [level <level>]`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `peer` | `union` | yes |  | Peer address | The address of the peer whose stale routes are purged. |
| `family` | `string` |  |  | Address family, such as ipv4/flow | Given, only that family is purged. Absent, every family the peer holds. |
| `level` | `uint` |  |  | Lowest stale level to purge | Typed after the family. Given, only the routes at that stale level or above it are purged: level 2 leaves the routes that are still in their ordinary restart time. Absent, every stale route. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib release-routes`

Ends the retention graceful restart asked for, so the peer's routes
are treated as any other peer's again.

Mode: daemon | Wire: `ze-bgp:rib-release-routes`
Usage: `request bgp rib release-routes <selector>`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | Peer address or selector | The peers whose retained routes are released. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib retain-routes`

Graceful restart (RFC 4724) keeps a restarting peer's routes rather than
removing them when its session drops. The peers come first, then on-down, then the families
to keep, each a word of its own. on-down hands the withdrawals of the routes not kept to the
forwarding owner.

Mode: daemon | Wire: `ze-bgp:rib-retain-routes`
Usage: `request bgp rib retain-routes <selector> [on-down] [family <family>]`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | Peer address or selector | The peers whose routes are retained. |
| `on-down` | `flag` |  |  | Delegate the withdrawals of unretained routes | Given, the routes not retained are withdrawn by the forwarding owner. |
| `family` | `string` |  |  | Address families, such as ipv4/unicast ipv6/unicast | The families retained, each a word of its own. Absent, every family. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib withdraw peer`

Removes a previously injected or received route from a peer's
Adj-RIB-In, triggering best-path recomputation. The peer, the family and the prefix are
typed in that order.

Mode: daemon | Wire: `ze-bgp:rib-withdraw`
Usage: `request bgp rib withdraw peer <peer> <family> <prefix>`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `peer` | `union` | yes |  | Peer address label | The address the route is filed under. A link-local IPv6 address can include its interface zone. |
| `family` | `string` | yes |  | Address family, such as ipv4/unicast | The family of the route, such as ipv4/unicast. |
| `prefix` | `string` | yes |  | CIDR prefix, such as 10.0.0.0/24 | The prefix in CIDR form, encoded as the route's NLRI. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib withdraw protocol`

Removes every route a protocol filed under one peer key, as BMP does when
a monitored peer goes down. The protocol comes first, then the peer key.

Mode: daemon | Wire: `ze-bgp:rib-withdraw-protocol`
Usage: `request bgp rib withdraw protocol <protocol> <peer-key>`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `protocol` | `string` | yes |  | Protocol name | The protocol the routes were filed under. |
| `peer-key` | `string` | yes |  | Peer key | The key the protocol filed the peer's routes under. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rib withdraw router`

Removes every route a protocol filed under one router, as BMP does when
a monitored router goes away. The protocol comes first, then the router prefix.

Mode: daemon | Wire: `ze-bgp:rib-withdraw-router`
Usage: `request bgp rib withdraw router <protocol> <router-prefix>`
**Task support:** forbidden

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `protocol` | `string` | yes |  | Protocol name | The protocol the routes were filed under. |
| `router-prefix` | `string` | yes |  | Router key prefix | The prefix of the keys the protocol filed the router's routes under. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp rpki validate`

The prefix and the origin AS are validated against the ROAs the RTR caches
sent (RFC 6811 Section 2), and the answer names the state and the covering
VRPs. Nothing is announced or changed. A not-found answer while no cache has
synchronized is no verdict about the prefix, which the synced field says.

Mode: daemon | Wire: `ze-bgp:rpki-validate`
Usage: `request bgp rpki validate <prefix> <origin-asn>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `prefix` | `union` | yes |  | Prefix to validate. | The IPv4 or IPv6 prefix in CIDR notation. |
| `origin-asn` | `union` | yes |  | Origin AS number. | The origin AS number in plain decimal or in asdot notation. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request bgp watchdog announce`

Ze announces every route of the watchdog to each peer that carries it, and
the routes stay announced across a reconnect. The peer is every peer, \*, or
one address. A watchdog whose routes a process gave refuses med, because Ze
cannot change the MED of an update text it did not write. A watchdog none
of the selected peers carries is refused, and the refusal names the ones Ze
knows. One whose routes are already announced is a success.

Mode: daemon | Wire: `ze-bgp:watchdog-announce`
Usage: `request bgp watchdog announce <name> [med <med>] [peer <peer>] [if-exists]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Watchdog name | The watchdog's name. A name that is also a keyword of this command, such as med, is typed after the keyword name. |
| `med` | `uint` |  |  | MED override | The MED the configured routes are announced with, in place of their own. Absent, each route keeps its configured MED. |
| `peer` | `string` |  |  | Peer address, or \* for every peer | The peer the routes are announced to, or \* for every peer that carries the watchdog. Absent, the peer the command was sent for. |
| `if-exists` | `flag` |  |  | Succeed when no selected peer has the watchdog | Given, a watchdog the selected peer does not carry is a success that moves no route, even when another peer carries it. With every peer selected, that is a watchdog no peer carries. The ExaBGP bridge sends it, because ExaBGP answers done for such a watchdog. |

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
holds them withdrawn across a reconnect until the next announce. A watchdog
none of the selected peers carries is refused, and the refusal names the ones
Ze knows. One whose routes are already withdrawn is a success.

Mode: daemon | Wire: `ze-bgp:watchdog-withdraw`
Usage: `request bgp watchdog withdraw <name> [peer <peer>] [if-exists]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Watchdog name | The watchdog's name. A name that is also a keyword of this command, such as peer, is typed after the keyword name. |
| `peer` | `string` |  |  | Peer address, or \* for every peer | The peer the routes are withdrawn from, or \* for every peer that carries the watchdog. Absent, the peer the command was sent for. |
| `if-exists` | `flag` |  |  | Succeed when no selected peer has the watchdog | Given, a watchdog the selected peer does not carry is a success that moves no route, even when another peer carries it. With every peer selected, that is a watchdog no peer carries. The ExaBGP bridge sends it, because ExaBGP answers done for such a watchdog, and a healthcheck probe sends it when it stops, because the reload that stops it can remove the watchdog too. |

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
RIB), rollback (undo), show (inspect), withdraw (queue a route withdrawal), announce
(hold a route announcement), list (show all commits). Nothing is sent before end or eor.
Grammar: request commit \<action\> \[\<name\>\] \[route \<prefix\>\], and
request commit announce \<name\> peer \<selector\> text \<update text\>.

Mode: daemon | Wire: `ze-bgp:commit`
Usage: `request commit <list|start|end|eor|rollback|show|withdraw|announce> [name <name>] [route <route>] [peer <peer>] [text <text>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `action` | `enum` | yes | `list`, `start`, `end`, `eor`, `rollback`, `show`, `withdraw`, `announce` | Commit action. | What to do with the commit. Every action except list needs a name. |
| `name` | `string` |  |  | Commit name. | The name of the commit the action operates on. start is what first creates it. list takes none. |
| `route` | `string` |  |  | Prefix to withdraw. | The IPv4 or IPv6 prefix whose withdrawal withdraw queues. Only withdraw takes it, and withdraw needs it. |
| `peer` | `string` |  |  | \* for every peer, or an address, a peer name or an AS pattern | The peers announce holds the routes for: an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. Only announce takes it, and announce needs it. |
| `text` | `string` |  |  | The routes to announce, as send bgp update text reads them | The update text announce holds, in the grammar send bgp \<selector\> update text reads: attributes, then sections that add routes. It is checked when it is typed. Only announce takes it, and announce needs it. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config archive`

Ze reads the configuration the daemon runs from and writes one copy to the
location of the named archive block, whatever trigger that block has. The
answer names the location, with no credentials in it. A name that matches no
block under system archive is refused with the names that exist.

Mode: daemon | Wire: `ze-config:archive-trigger`
Usage: `request config archive <name>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Archive block name | The archive block under system archive whose location receives the copy. It does not label the copy: the block's filename format names the file. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact activate`

Apply one native activate statement to an artifact configuration, preserving the complete surrounding artifact.

Mode: daemon | Wire: `ze-config:artifact-activate`
Usage: `request config artifact <artifact> activate name <name> text <text> [dry-run]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Completed private editing text transfer. | Completed private text transfer. It holds one editing statement or a whole configuration, as the command states. The transfer belongs to the authenticated account. |
| `dry-run` | `flag` |  |  | Preview without publishing. | Return the native masked difference without changing the retained artifact. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact bytes begin`

Begin a bounded binary source transfer. Unlike a workspace upload, finishing retains arbitrary bytes for raw-key writes or native check and repair.

Mode: daemon | Wire: `ze-config:artifact-bytes-begin`
Usage: `request config artifact bytes begin name <name> [total <total>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Private source display label. | Display label without a directory or control characters. |
| `total` | `uint` |  |  | Optional exact length in bytes. | Optional exact byte count, checked before completion. Omission permits bounded unknown-length streaming. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact deactivate`

Apply one native deactivate statement to an artifact configuration, preserving the complete surrounding artifact.

Mode: daemon | Wire: `ze-config:artifact-deactivate`
Usage: `request config artifact <artifact> deactivate name <name> text <text> [dry-run]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Completed private editing text transfer. | Completed private text transfer. It holds one editing statement or a whole configuration, as the command states. The transfer belongs to the authenticated account. |
| `dry-run` | `flag` |  |  | Preview without publishing. | Return the native masked difference without changing the retained artifact. |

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
Usage: `request config artifact <artifact> import name <name> transfer <transfer>`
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
Usage: `request config artifact <artifact> key <key> write transfer <transfer>`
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
Usage: `request config artifact repair transfer <transfer>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `transfer` | `string` | yes |  | Transfer. | Transfer for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact replace`

Validate and replace one committed configuration using a complete private text transfer. The native tree editor and serializer preserve warnings and validate the result.

Mode: daemon | Wire: `ze-config:artifact-replace`
Usage: `request config artifact <artifact> replace name <name> text <text> [dry-run]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Completed private editing text transfer. | Completed private text transfer. It holds one editing statement or a whole configuration, as the command states. The transfer belongs to the authenticated account. |
| `dry-run` | `flag` |  |  | Preview without publishing. | Return the native masked difference without changing the retained artifact. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact restore config`

Read a checked active configuration from the private artifact and publish it through the current live reload or configured managed-client owner. Refuse ambiguous source selection and targets without a reload owner.

Mode: daemon | Wire: `ze-config:artifact-restore-config`
Usage: `request config artifact <artifact> restore config [name <name>] [client <client>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` |  |  | Configuration name inside the artifact. | Optional source configuration basename. Omission uses native restore selection: only configuration, then the current target's name, otherwise refusal. |
| `client` | `string` |  |  | Configured managed client to restore. | Optional managed client this hub is configured to serve. Its configuration is published without reloading the hub. |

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
Usage: `request config artifact <artifact> review name <name> text <text> base <base>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Completed private editing text transfer. | Completed private text transfer. It holds one editing statement or a whole configuration, as the command states. The transfer belongs to the authenticated account. |
| `base` | `string` | yes |  | Base. | Base for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact rollback`

Publish one verified native history revision inside the private artifact. Pending candidate and interrupted publication fences remain enforced.

Mode: daemon | Wire: `ze-config:artifact-rollback`
Usage: `request config artifact <artifact> rollback name <name> revision <revision>`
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
Usage: `request config artifact <artifact> save name <name> text <text> base <base> review <review>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Completed private editing text transfer. | Completed private text transfer. It holds one editing statement or a whole configuration, as the command states. The transfer belongs to the authenticated account. |
| `base` | `string` | yes |  | Base. | Base for this private operation; ownership comes only from authentication. |
| `review` | `string` | yes |  | Review. | Review for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session activate`

Apply one native activate statement to this account's resumed artifact candidate.

Mode: daemon | Wire: `ze-config:artifact-session-activate`
Usage: `request config artifact <artifact> session activate name <name> text <text>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Completed private editing text transfer. | Completed private text transfer. It holds one editing statement or a whole configuration, as the command states. The transfer belongs to the authenticated account. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session changes`

Resume this account's native session and inspect its pending change summaries with secret masking.

Mode: daemon | Wire: `ze-config:artifact-session-changes`
Usage: `request config artifact <artifact> session changes name <name>`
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
Usage: `request config artifact <artifact> session commit name <name> [force]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `force` | `flag` |  |  | Accept native advisories and conflict overrides. | Explicitly accept native validation advisories and native saved-session conflict override behavior. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session deactivate`

Apply one native deactivate statement to this account's resumed artifact candidate.

Mode: daemon | Wire: `ze-config:artifact-session-deactivate`
Usage: `request config artifact <artifact> session deactivate name <name> text <text>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Completed private editing text transfer. | Completed private text transfer. It holds one editing statement or a whole configuration, as the command states. The transfer belongs to the authenticated account. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session delete`

Apply one native delete statement to this account's resumed artifact candidate.

Mode: daemon | Wire: `ze-config:artifact-session-delete`
Usage: `request config artifact <artifact> session delete name <name> text <text>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Completed private editing text transfer. | Completed private text transfer. It holds one editing statement or a whole configuration, as the command states. The transfer belongs to the authenticated account. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session diff`

Resume this account's saved edits and return the native masked difference from committed configuration.

Mode: daemon | Wire: `ze-config:artifact-session-diff`
Usage: `request config artifact <artifact> session diff name <name>`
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
Usage: `request config artifact <artifact> session discard name <name>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Failures:**

| Error | Why | Fix |
|-------|-----|-----|
| discarding all your changes takes away the entry \<entry\>, in which \<user\> changed settings, so nothing was discarded | The change is not saved, or the change file of that user cannot be read. This command cannot ask you. The refusal lists the changes that would be lost, and one command for each file that holds them. Run its commands in their order, and then the same discard again. Nobody is told what they remove. | `ze request config artifact key delete artifact <artifact> key file/active/<name>.change.<user>` |
| discarding all your changes takes away the entry \<entry\>, in which \<user\> changed settings, so nothing was discarded | The change is in the saved draft, which holds the saved settings of every user. This command cannot ask you. The refusal lists the changes that would be lost, and one command for each file that holds them. Run its commands in their order, and then the same discard again. Nobody is told what they remove. | `ze request config artifact key delete artifact <artifact> key file/active/<name>.draft` |

### `request config artifact session history`

Resume this account's native session and inspect the existing indexed stored history.

Mode: daemon | Wire: `ze-config:artifact-session-history`
Usage: `request config artifact <artifact> session history name <name>`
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
Usage: `request config artifact <artifact> session merge name <name> text <text>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Completed private editing text transfer. | Completed private text transfer. It holds one editing statement or a whole configuration, as the command states. The transfer belongs to the authenticated account. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session replace`

Load complete replacement configuration through the native session load producer, without committing it.

Mode: daemon | Wire: `ze-config:artifact-session-replace`
Usage: `request config artifact <artifact> session replace name <name> text <text>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Completed private editing text transfer. | Completed private text transfer. It holds one editing statement or a whole configuration, as the command states. The transfer belongs to the authenticated account. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact session resume`

Resume only the authenticated account's native local-origin records and inspect its isolated candidate.

Mode: daemon | Wire: `ze-config:artifact-session-resume`
Usage: `request config artifact <artifact> session resume name <name>`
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
Usage: `request config artifact <artifact> session save name <name>`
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
Usage: `request config artifact <artifact> session set name <name> text <text>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Completed private editing text transfer. | Completed private text transfer. It holds one editing statement or a whole configuration, as the command states. The transfer belongs to the authenticated account. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact set`

Apply one native set statement to a committed artifact configuration. Complete text comes from the authenticated account's private text transfer. Existing drafts and pending candidates remain separate.

Mode: daemon | Wire: `ze-config:artifact-set`
Usage: `request config artifact <artifact> set name <name> text <text> [dry-run]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Completed private editing text transfer. | Completed private text transfer. It holds one editing statement or a whole configuration, as the command states. The transfer belongs to the authenticated account. |
| `dry-run` | `flag` |  |  | Preview without publishing. | Return the native masked difference without changing the retained artifact. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact source begin`

Snapshot raw committed configuration text. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: daemon | Wire: `ze-config:artifact-source-begin`
Usage: `request config artifact <artifact> source begin name <name>`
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
| `total` | `uint` |  |  | Optional exact length in bytes. | Optional exact byte count, checked before completion. Omission permits bounded unknown-length streaming. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact upload abort`

Remove a private transfer and its retained bytes. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: daemon | Wire: `ze-config:artifact-upload-abort`
Usage: `request config artifact upload abort transfer <transfer>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `transfer` | `string` | yes |  | Transfer. | Transfer for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact upload append`

Append bytes at the expected upload offset. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: daemon | Wire: `ze-config:artifact-upload-append`
Usage: `request config artifact upload append transfer <transfer> offset <offset> content <content>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `transfer` | `string` | yes |  | Transfer. | Transfer for this private operation; ownership comes only from authentication. |
| `offset` | `uint` | yes |  | Offset. | Offset for this private operation; ownership comes only from authentication. |
| `content` | `string` | yes |  | Padded base64 bytes, at most 195,840 decoded bytes. | Padded base64 content, at most 195,840 decoded bytes. Content is masked from history and accounting. Empty content is a valid empty append. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact upload begin`

Begin a private artifact upload. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: daemon | Wire: `ze-config:artifact-upload-begin`
Usage: `request config artifact upload begin name <name> [total <total>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Private source display label. | Display label without a directory or control characters. |
| `total` | `uint` |  |  | Optional exact length in bytes. | Optional exact byte count, checked before completion. Omission permits bounded unknown-length streaming. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact upload finish`

Verify and retain a completed upload. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: daemon | Wire: `ze-config:artifact-upload-finish`
Usage: `request config artifact upload finish transfer <transfer>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `transfer` | `string` | yes |  | Transfer. | Transfer for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request config artifact validate`

Validate supplied offline configuration text. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: daemon | Wire: `ze-config:artifact-validate`
Usage: `request config artifact <artifact> validate name <name> text <text> base <base>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `text` | `string` | yes |  | Completed private editing text transfer. | Completed private text transfer. It holds one editing statement or a whole configuration, as the command states. The transfer belongs to the authenticated account. |
| `base` | `string` | yes |  | Base. | Base for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request container restart name`

A running container is stopped, with its stop signal and then a kill
after its stop timeout, and started again as a new process. A container in the
stopped or failed state is started. A disabled container and one that waits for
its image are refused, with the statement or command that lets it run.

Mode: daemon | Wire: `ze-container:request-restart`
Usage: `request container restart name <name>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Name of the container. | The name of a configured container, as its instance entry spells it. It is typed after the name keyword, which the leaf repeats. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request container shell name`

Opens a live session on terminal surfaces (SSH, ze cli, gRPC
stream) or runs one bounded command on one-shot surfaces (REST, MCP, web, gRPC
Execute). Defaults to /bin/sh when command is omitted. Refuses stopped, disabled,
waiting-image, missing-program, missing-pts (when a terminal is requested), and
trace-capable containers.

Mode: daemon | Wire: `ze-container:request-shell`
Usage: `request container shell name <name> [command <command>] [input <input>] [timeout <timeout>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Name of the container. | The name of a running container, typed after the name keyword. |
| `command` | `string` |  |  | Program and arguments to execute directly. | Program and arguments to run directly inside the container, split by Ze's quoted-word grammar without invoking a shell wrapper. |
| `input` | `string` |  |  | Input sent to the program on bounded runs. | Input text delivered to the program's standard input before closing input on bounded one-shot surfaces. |
| `timeout` | `uint` |  |  | Timeout in seconds for bounded runs (default 30). | Time bound for bounded one-shot runs, in seconds (1 to 600). |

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
| `path` | `string` | yes |  | Absolute path on the daemon's host | Absolute path on the daemon's host. A relative path, a '..' element, a symlink, and every name the store owns in its folder are refused, each naming the rule it broke. |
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
recovered and skipped counts and the path. A path that exists and a path inside
the live tree are refused. The live store is not changed: installing the copy
needs ze stopped.

Mode: daemon | Wire: `ze-config:data-repair`
Usage: `request data repair <path>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `path` | `string` | yes |  | Absolute path on the daemon's host | Absolute path on the daemon's host. A relative path, a '..' element, a symlink, and every name the store owns in its folder are refused, each naming the rule it broke. |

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
| `path` | `string` | yes |  | Absolute path on the daemon's host | Absolute path on the daemon's host. A relative path, a '..' element, a symlink, and every name the store owns in its folder are refused, each naming the rule it broke. |
| `config` | `flag` |  |  | Restore the config only | Restore one selected configuration through the normal reload. Select exactly one mode, config or full. |
| `full` | `flag` |  |  | Accept full-store recovery after a clean shutdown and owner close. | Accept a verified complete store replacement for the outer daemon lifetime. It runs only after all runtime borrowers finish, the original store closes successfully and the daemon returns its existing restart result. The response confirms acceptance rather than completion. It cannot be combined with config, name or client. |
| `name` | `string` |  |  | Config name inside the artifact | The config to take from an artifact that holds several. Without it, the artifact's only config, or the config named like this device, is taken. |
| `client` | `string` |  |  | Managed client whose served config is restored | The managed client whose served config (client-\<name\>.conf) the restore writes. The daemon MUST be a hub with a client entry of this name. Without it, the restore replaces this daemon's own config through the reload. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request fleet command device help`

Return the managed device's own help for an optional command prefix or command path. Answers its caller at once and opens no task.

Mode: daemon | Wire: `ze-managed:fleet-command-device-help`
Usage: `request fleet command device <name> help [line <line>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Managed device name | A device cannot be named run, operate or help here; rename the device on the hub and on the device before a command can reach it. |
| `line` | `string` |  |  | Optional command line on the device. | The optional command prefix or path on the managed device to describe, passed as one argument. Omit to list top-level commands. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request fleet command device operate`

Run one state-changing command on the named managed device under the profile that device grants. Answers its caller at once and opens no task.

Mode: daemon | Wire: `ze-managed:fleet-command-device-operate`
Usage: `request fleet command device <name> operate <line>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Managed device name | A device cannot be named run, operate or help here; rename the device on the hub and on the device before a command can reach it. |
| `line` | `string` | yes |  | Command line to run on the device. | The command line to run on the managed device, passed as one argument. Quote multi-word lines or pipes so they are sent to the device. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request fleet command device run`

Run one read-only command on the named managed device and return its typed data. Answers its caller at once and opens no task.

Mode: daemon | Wire: `ze-managed:fleet-command-device-run`
Usage: `request fleet command device <name> run <line>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Managed device name | A device cannot be named run, operate or help here; rename the device on the hub and on the device before a command can reach it. |
| `line` | `string` | yes |  | Command line to run on the device. | The command line to run on the managed device, passed as one argument. Quote multi-word lines or pipes so they are sent to the device. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request fleet command label run`

Run one read-only command on each authorized managed device carrying the named label and return one result per device.

Mode: daemon | Wire: `ze-managed:fleet-command-label-run`
Usage: `request fleet command label <label> run <line>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `label` | `string` | yes |  | Device label selector (key=value). | A label selector (key=value) matching declared managed devices on this hub. |
| `line` | `string` | yes |  | Command line to run on the device. | The command line to run on the managed device, passed as one argument. Quote multi-word lines or pipes so they are sent to the device. |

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

### `request fleet task id cancel`

Stops outstanding active work for a cancellable fleet task across authorized devices while keeping completed targets' results.

Mode: daemon | Wire: `ze-managed:fleet-task-cancel`
Usage: `request fleet task id <id> cancel`
Answer shape: `doc`
Column orders: `id`, `state`, `canceled`, `devices`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `id` | `string` | yes |  | Fleet task identifier. | Fleet task identifier (task-\<n\> or task-x\<32 hex\>). |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request fleet task id retry`

Starts a linked retry task over the original failed or unknown targets after checking per-device rights and preconditions.

Mode: daemon | Wire: `ze-managed:fleet-task-retry`
Usage: `request fleet task id <id> retry`
Answer shape: `doc`
Column orders: `id`, `retry-of`, `state`, `retried`, `devices`, `left-out`, `covered-by`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `id` | `string` | yes |  | Fleet task identifier. | Fleet task identifier (task-\<n\> or task-x\<32 hex\>). |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request fleet tool id run`

Runs one registered read-only diagnostic tool on 1 to 200 managed devices as one diagnostic-run fleet task. Pass one device name or a quoted space-separated list of device names.

Mode: daemon | Wire: `ze-managed:fleet-tool-run`
Usage: `request fleet tool id <id> run <devices>`
Answer shape: `doc`
Column orders: `id`, `tool`, `command`, `state`, `targets`, `devices`, `failed-without-read`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `id` | `string` | yes |  | Diagnostic tool identifier. | Registered read-only diagnostic tool identifier (1 to 64 bytes). |
| `devices` | `string` | yes |  | Target managed device names. | One device name or a quoted space-separated list of 1 to 200 managed device names. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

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

Writes the current RIB to the MRT table dump file the mrt configuration names.
The command takes no argument: a word typed after it is refused.

Mode: daemon | Wire: `ze-mrt:dump-rib`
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
Usage: `request peer <selector> borr <family>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | An address or peer name; \* or a pattern for refresh, borr, eorr and flush | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. 'refresh', 'borr', 'eorr' and 'flush' act on every peer it matches. 'teardown', 'notify', 'disable', 'enable', 'pause', 'resume' and 'clear soft' act on one session: they refuse \*, an exclusion such as !edge1, and a selector that matches more than one peer, and they accept a pattern or glob that matches exactly one peer. |
| `family` | `string` | yes |  | Address family, such as ipv4/unicast | The address family the BoRR marker opens the cycle for, such as ipv4/unicast. |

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
| `message` | `string` |  |  | Shutdown communication | Ze joins the remaining words with one space, including words that match a keyword. A Shutdown Communication must fit in 128 UTF-8 octets. |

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
Usage: `request peer <selector> eorr <family>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | An address or peer name; \* or a pattern for refresh, borr, eorr and flush | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. 'refresh', 'borr', 'eorr' and 'flush' act on every peer it matches. 'teardown', 'notify', 'disable', 'enable', 'pause', 'resume' and 'clear soft' act on one session: they refuse \*, an exclusion such as !edge1, and a selector that matches more than one peer, and they accept a pattern or glob that matches exactly one peer. |
| `family` | `string` | yes |  | Address family, such as ipv4/unicast | The address family the EoRR marker closes the cycle for, such as ipv4/unicast. |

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
Usage: `request peer <selector> refresh <family>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | An address or peer name; \* or a pattern for refresh, borr, eorr and flush | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. 'refresh', 'borr', 'eorr' and 'flush' act on every peer it matches. 'teardown', 'notify', 'disable', 'enable', 'pause', 'resume' and 'clear soft' act on one session: they refuse \*, an exclusion such as !edge1, and a selector that matches more than one peer, and they accept a pattern or glob that matches exactly one peer. |
| `family` | `string` | yes |  | Address family, such as ipv4/unicast | The address family the ROUTE-REFRESH asks the peer to re-send, such as ipv4/unicast. |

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
Usage: `request peer <selector> teardown <cease-subcode> [message <message>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | An address or peer name; \* or a pattern for refresh, borr, eorr and flush | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, or \* for every peer. 'refresh', 'borr', 'eorr' and 'flush' act on every peer it matches. 'teardown', 'notify', 'disable', 'enable', 'pause', 'resume' and 'clear soft' act on one session: they refuse \*, an exclusion such as !edge1, and a selector that matches more than one peer, and they accept a pattern or glob that matches exactly one peer. |
| `cease-subcode` | `uint` | yes |  | BGP cease NOTIFICATION subcode | The value is a whole number from 0 to 255, and a value outside that range is refused. Ze puts it in the Cease NOTIFICATION it sends before it closes the session. |
| `message` | `string` |  |  | Shutdown communication | Ze joins the remaining words with one space, including words that match a keyword. A Shutdown Communication must fit in 128 UTF-8 octets. |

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
Usage: `request subscribe event <event> [peer <peer>] [plugin <plugin>] [namespace <namespace>] [direction <received|sent|both>]`
**Task support:** required

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `peer` | `string` |  |  | Peer selector. | Restricts the subscription to the peers the selector names: \* for every peer, an address or a peer name, or ! before either to exclude it. With a peer the namespace may be left out and is bgp. It cannot be combined with plugin. |
| `plugin` | `string` |  |  | Plugin name. | Restricts the subscription to the events the named plugin emits. It cannot be combined with peer. |
| `namespace` | `string` |  |  | Event namespace. | The event namespace, as show event list names it, such as bgp or bgp-rib. It is required unless peer is given, which implies bgp. |
| `event` | `string` | yes |  | Event type. | The event type within the namespace, as show event list names it. A type the namespace does not register is refused with the valid types. |
| `direction` | `enum` |  | `received`, `sent`, `both` | Message direction. | Which messages of the event type are delivered. Absent, both directions are. |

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
and nothing is written. Read the current sizes with 'show host \| storage'.

Mode: daemon | Wire: `ze-host:request-system-storage-grow`
Usage: `request system storage grow`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request system trace snapshot`

Captures an execution trace snapshot from the daemon's rolling Go
flight recorder into the in-memory snapshot ring and returns its identifier
and metadata. Fetch the trace bytes with 'show system trace \| limit id \<id\>'.

Mode: daemon | Wire: `ze-cmd:request-system-trace-snapshot`
Usage: `request system trace snapshot`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `request unsubscribe`

Removes the subscription for the specified event type from your
current plugin session. Name it with the same words it was subscribed with.

Mode: daemon | Wire: `ze-cmd:bgp-unsubscribe`
Usage: `request unsubscribe event <event> [peer <peer>] [plugin <plugin>] [namespace <namespace>] [direction <received|sent|both>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `peer` | `string` |  |  | Peer selector. | Restricts the subscription to the peers the selector names: \* for every peer, an address or a peer name, or ! before either to exclude it. With a peer the namespace may be left out and is bgp. It cannot be combined with plugin. |
| `plugin` | `string` |  |  | Plugin name. | Restricts the subscription to the events the named plugin emits. It cannot be combined with peer. |
| `namespace` | `string` |  |  | Event namespace. | The event namespace, as show event list names it, such as bgp or bgp-rib. It is required unless peer is given, which implies bgp. |
| `event` | `string` | yes |  | Event type. | The event type within the namespace, as show event list names it. A type the namespace does not register is refused with the valid types. |
| `direction` | `enum` |  | `received`, `sent`, `both` | Message direction. | Which messages of the event type are delivered. Absent, both directions are. |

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
| `resolve cymru asn-name <asn>` | read-only | Find out who owns an AS number. |
| `resolve dns a <hostname>` | read-only | Look up IPv4 addresses (A records) for a hostname. |
| `resolve dns aaaa <hostname>` | read-only | Look up IPv6 addresses (AAAA records) for a hostname. |
| `resolve dns ptr <ip-address>` | read-only | Reverse-lookup an IP address to its hostname (PTR). |
| `resolve dns txt <hostname>` | read-only | Look up TXT records for a hostname. |
| `resolve irr expand <as-set>` | read-only | Expand an AS-SET into its member AS numbers. |
| `resolve irr prefix <as-set>` | read-only | Get all prefixes announced by an AS-SET's members. |
| `resolve peeringdb as-set <asn>` | read-only | Find the IRR AS-SET registered for an ASN in PeeringDB. |
| `resolve peeringdb max-prefix <asn>` | read-only | Get max-prefix limits for an ASN from PeeringDB. |
| `resolve ping <destination>` | read-only | Ping from the router with optional source binding. |
| `resolve traceroute <destination>` | read-only | Traceroute from the router with optional source binding. |

### `resolve cymru asn-name`

Queries Team Cymru DNS to return the organization name for the ASN.

Mode: read-only | Wire: `ze-resolve:cymru-asn-name`
Usage: `resolve cymru asn-name <asn>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `asn` | `union` | yes |  | AS number. | Ze reads the AS number in plain decimal or dotted notation and converts it to a 32-bit value before the lookup. |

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
Usage: `resolve irr expand <as-set>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `as-set` | `string` | yes |  | IRR AS-SET name. | Use an AS-SET name such as AS-EXAMPLE or a qualified name such as AS64500:AS-EXAMPLE. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `resolve irr prefix`

Expands the AS-SET, then returns every route/route6 object for each member
ASN. Use this to build or verify prefix filters.

Mode: read-only | Wire: `ze-resolve:irr-prefix`
Usage: `resolve irr prefix <as-set>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `as-set` | `string` | yes |  | IRR AS-SET name. | Use an AS-SET name such as AS-EXAMPLE or a qualified name such as AS64500:AS-EXAMPLE. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `resolve peeringdb as-set`

Feed the result into 'resolve irr expand' to get the full member list.

Mode: read-only | Wire: `ze-resolve:peeringdb-as-set`
Usage: `resolve peeringdb as-set <asn>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `asn` | `union` | yes |  | AS number. | Ze reads the AS number in plain decimal or dotted notation and converts it to a 32-bit value before the lookup. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `resolve peeringdb max-prefix`

Returns IPv4 and IPv6 prefix limits. Apply via the config editor.

Mode: read-only | Wire: `ze-resolve:peeringdb-max-prefix`
Usage: `resolve peeringdb max-prefix <asn>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `asn` | `union` | yes |  | AS number. | Ze reads the AS number in plain decimal or dotted notation and converts it to a 32-bit value before the lookup. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `resolve ping`

Send ICMP echo requests from an optional local address. A link-local IPv6 address can include its zone, for example fe80::1%eth0.

Mode: read-only | Wire: `ze-ping:resolve-ping`
Usage: `resolve ping <destination> [source <source>] [count <count>] [size <size>] [do-not-fragment <honor-cache|bypass-cache>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `destination` | `string` | yes |  | Host or IP address to probe. | The value is the first bare word of the command, or follows the destination keyword. Give a hostname or IP address. |
| `source` | `string` |  |  | Source IP address to bind. | Bind the probe socket to this local IP address, with an optional IPv6 zone. Without it the kernel chooses the source. |
| `count` | `uint` |  |  | Number of echo requests. | Ze sends this many echo requests and waits 5 seconds for each reply. Absent, the value is 4. |
| `size` | `uint` |  |  | ICMP echo payload size in bytes. | Set the number of bytes in each echo payload. The default is the engine's standard payload size. |
| `do-not-fragment` | `enum` |  | `honor-cache`, `bypass-cache` | Set the Don't Fragment bit; honor-cache obeys the cached path MTU, bypass-cache ignores it. | The keyword takes one of two values. honor-cache sets the Don't Fragment bit and honors the kernel's cached path MTU: a probe larger than the cached value is refused at send time, and a router's Fragmentation Needed answer updates the cache. bypass-cache sets the bit and ignores the cached value, so the probe is put on the wire at its full size. Absent, the kernel fragments a probe larger than the path, which is the behavior of before the keyword existed. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `resolve traceroute`

The options are source, max-hops, timeout and probes, each one a
keyword and a value, and do-not-fragment, a keyword with one of two values. max-hops is 1 to 64 and defaults to 30, probes is 1 to 10 and defaults
to 3, and timeout is 1s to 30s and defaults to 3s. The source also selects the address
family: a target name is resolved in the family of the source, and a target with no
address in that family is refused.

Mode: read-only | Wire: `ze-traceroute:resolve-traceroute`
Usage: `resolve traceroute <destination> [source <source>] [max-hops <max-hops>] [timeout <timeout>] [probes <probes>] [do-not-fragment <honor-cache|bypass-cache>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `destination` | `string` | yes |  | Host or IP address to probe. | The value is the first bare word of the command, or follows the destination keyword. Give a hostname or IP address. |
| `source` | `string` |  |  | Source IP address to bind. | Bind the probe socket to this local IP address, with an optional IPv6 zone. Without it the kernel chooses the source. |
| `max-hops` | `uint` |  |  | Maximum number of hops. | The value is the largest time-to-live Ze probes, 1 to 64. The trace stops early when the target answers. Absent, the value is 30. |
| `timeout` | `string` |  |  | Timeout duration. | The value is the time Ze waits for one probe, in Go duration syntax, 1s to 30s. Absent, the value is 3s. |
| `probes` | `uint` |  |  | Number of probes per hop. | The value is the number of probes Ze sends at each time-to-live, 1 to 10. A hop reports the round-trip time of the last probe it answered. Absent, the value is 3. |
| `do-not-fragment` | `enum` |  | `honor-cache`, `bypass-cache` | Set the Don't Fragment bit; honor-cache obeys the cached path MTU, bypass-cache ignores it. | The keyword takes one of two values. honor-cache sets the Don't Fragment bit and honors the kernel's cached path MTU: a probe larger than the cached value is refused at send time, and a router's Fragmentation Needed answer updates the cache. bypass-cache sets the bit and ignores the cached value, so the probe is put on the wire at its full size. Absent, the kernel fragments a probe larger than the path, which is the behavior of before the keyword existed. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

## send

| Command | Mode | Description |
|---------|------|-------------|
| `send bgp <selector> blackhole <prefix>` | daemon | Originate a blackhole route on demand. |
| `send bgp <selector> cached <id>` | daemon | Send a cached UPDATE to the peers the selector matches. |
| `send bgp <selector> flowspec (community <value>\|rate-limit <bytes-per-second>\|discard)` | daemon | Originate a FlowSpec rule on demand (RFC 8955). |
| `send bgp <selector> raw <hex\|b64> <data>` | daemon | Send raw bytes into a peer's TCP stream (dangerous). |
| `send bgp <selector> unicast <prefix>` | daemon | Originate a unicast route on demand. |
| `send bgp <selector> update <text\|hex\|b64\|cursor>` | daemon | Send a pre-built BGP UPDATE to a peer. |
| `send bgp <selector> withdraw all` | daemon | Withdraw every on-demand announcement. |
| `send bgp <selector> withdraw id <id>` | daemon | Withdraw one announcement by the id that show announcements reports. |
| `send bgp <selector> withdraw tag <key>` | daemon | Withdraw the announcements carrying a tag. |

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
cursor replays a stored position. 'show bgp encode' builds a hex payload. The words after
the encoding word are the message, in that encoding's own grammar, which update-syntax.md
states: it is recursive, so this model declares it as one leaf that takes the rest of the
line.

Mode: daemon | Wire: `ze-bgp:peer-update`
Usage: `send bgp <selector> update <text|hex|b64|cursor> [message <message>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `selector` | `string` | yes |  | \* for every peer, or an address, a peer name or an AS pattern | The value is an IP address, a peer name, an AS pattern such as as65001, a glob, a comma-separated list of those, or \* for every peer. The message goes to each session the selector matches. |
| `encoding` | `enum` | yes | `text`, `hex`, `b64`, `cursor` | How the tokens after this word are read. | The word is required and any other word there is refused before the handler runs. hex and b64 keep the structure of text with the octets in place of the words. cursor keeps the attributes of the last command per process and peer, so a later command names only what changed, and 'cursor done' clears them. |
| `message` | `string` |  |  | The update, in the encoding's grammar | Every word after the encoding, joined by one space, read in the grammar the encoding names. No word in it is read as a keyword of this command, so a message can hold the words encoding or message. Absent, the encoding reads no word. |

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

An announcement with a tag or lifetime carries an ID. The withdraw acts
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
| `set debug active name <profile-name>` | daemon, offline | Load a named debug profile and apply it to the running daemon. |
| `set debug module <module-name>` | daemon, offline | Enable debug output for one subsystem. |
| `set debug profile name <profile-name>` | daemon, offline | Save the current debug state as a named profile. |
| `set debug timeout <duration>` | daemon, offline | Set how long debug output stays enabled. |
| `set sysctl <key> <value>` | daemon | Set a transient sysctl value. |
| `set system file-descriptors <limit\|max>` | daemon | Raise the file descriptor limit for the daemon process. |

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

The value is written to the kernel at once and held as a transient value: it
overrides a default a component declared, and it is refused for a key the
configuration sets. Nothing is written to the configuration, so a restart
returns the key to what the configuration and the defaults state. A word typed
after the value is refused, so a value of several words is quoted.

Mode: daemon | Wire: `ze-sysctl:set-sysctl`
Usage: `set sysctl <key> <value>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `key` | `string` | yes |  | Sysctl key. | The kernel-native name of the tunable, for example net.ipv4.conf.all.forwarding. A key Ze knows is checked against its type and range; the kernel refuses a value it cannot take for any other. |
| `value` | `string` | yes |  | Value to write. | The value written to the key. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `set system file-descriptors`

Pass a number or 'max' to go to the hard limit. Takes effect immediately.
Check current limits with 'show system file-descriptors'.

Mode: daemon | Wire: `ze-host:set-system-file-descriptors`
Usage: `set system file-descriptors <limit|max>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `limit` | `union` | yes | `max` | New limit or max for hard limit. | The value is the new soft limit on open descriptors, a count from 1 up to the hard limit, or the word max. Ze sets it with setrlimit and reports the previous, the current and the hard limit. Zero, or a count above the hard limit, is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

## show

| Command | Mode | Description |
|---------|------|-------------|
| `show aaa accounting` | read-only | Show AAA accounting counters and any dropped records. |
| `show aaa servers` | read-only | Show which RADIUS and TACACS+ servers are up or down. |
| `show agent context` | read-only, offline | Show what an agent session is told about this Ze. |
| `show agent <claude\|codex\|opencode\|pi> skill` | read-only, offline | Show whether the ze skill is set up for each agent harness. |
| `show announcements` | read-only | List active on-demand announcements. |
| `show anomaly detect` | read-only | Show the recent behavioral anomaly incidents. |
| `show anomaly observe` | read-only | Show the behavioral anomaly incident lifecycle, newest first. |
| `show anomaly shape` | read-only | Show the shadow-first anomaly responder status. |
| `show arp` | read-only | Show the IPv4 ARP table (shortcut for 'show neighbor \| limit family ipv4'). |
| `show as112` | read-only | AS112 node status. |
| `show audit` | read-only | Show who did what and when on this box. |
| `show bfd` | read-only | Show BFD session state and timer configuration. |
| `show bfd profile` | read-only | Show BFD timer profiles with effective values. |
| `show bgp` | read-only | BGP data, peers, sessions, RIB, and protocol tools. |
| `show bgp decode` | read-only, offline | Decode a hex-encoded BGP message into readable JSON. |
| `show bgp encode` | read-only, offline | Turn a route announcement into wire-format hex. |
| `show bgp healthcheck` | read-only | Show healthcheck probe status. |
| `show bgp irr` | read-only | Show IRR filter status and prefix lists. |
| `show bgp irr check <peer> <prefix>` | read-only | Check if a prefix is accepted by the IRR filter. |
| `show bgp peer` | read-only | Show the BGP peers and their sessions. |
| `show bgp reject-asn` | read-only | Show reject-asn lists. |
| `show bgp reject-asn known transit-free` | read-only | Print the curated transit-free ASNs as a config block. |
| `show bgp rpki` | read-only | Show RPKI validation counters, actions and RTR cache servers. |
| `show bgp rs` | read-only | Show route server status and peer states. |
| `show bgp update-delay` | read-only | Show the startup convergence hold and what it waits for. |
| `show bmp` | read-only | BMP sessions, monitored peers, collectors, and routes. |
| `show cache` | read-only | List the cached BGP UPDATE message IDs. |
| `show capture` | read-only | Show captured control-plane messages. |
| `show capture interface <iface>` | read-only | Capture live packets on an interface (like tcpdump). |
| `show capture raw <start\|stop\|dump>` | read-only | Control raw byte capture for protocol debugging. |
| `show class-of-service` | read-only | Show each class-of-service profile with its marking maps. |
| `show command catalog` | read-only | List every command this binary carries with its summary. |
| `show command complete <partial>` | read-only | Get tab-completion candidates for a partial command. |
| `show command help <path>` | read-only | Show usage and arguments for a specific command. |
| `show command reference` | read-only | Print the agent reference this binary builds from its own registries. |
| `show config activate <file> <content>` | read-only, offline | Return a detached file transformed by one activate command. |
| `show config artifact <artifact> check` | read-only | Check a private artifact or binary source. |
| `show config artifact <artifact> config list` | read-only | List artifact configuration records. |
| `show config artifact <artifact> diff name <name>` | read-only | Compare artifact configurations or a revision. |
| `show config artifact <artifact> history name <name>` | read-only | List artifact configuration history. |
| `show config artifact <artifact> info` | read-only | Inspect one private artifact inventory. |
| `show config artifact <artifact> key list` | read-only | List raw artifact keys. |
| `show config artifact list` | read-only | List private uploaded artifacts. |
| `show config artifact <artifact> source name <name>` | read-only | Inspect masked committed configuration source. |
| `show config artifact transfer <transfer> read offset <offset>` | read-only | Read one bounded immutable snapshot chunk. |
| `show config cat` | read-only, offline | Print the full text of one stored configuration snapshot. |
| `show config deactivate <file> <content>` | read-only, offline | Return a detached file transformed by one deactivate command. |
| `show config diff <from> <to>` | read-only, offline | Compare two configuration versions side by side. |
| `show config dump <file>` | read-only, offline | Show the fully resolved configuration tree of a file. |
| `show config environment-validation` | read-only, offline | Check environment values the answering process cannot use. |
| `show config fix-plan <file>` | read-only, offline | Plan configuration repairs without applying them. |
| `show config fmt <file>` | read-only, offline | Pretty-print the configuration with consistent formatting. |
| `show config graph <file>` | read-only, offline | Show how components and peers depend on each other, as JSON. |
| `show config history <file>` | read-only, offline | List available configuration rollback points. |
| `show config list` | read-only, offline | List all configuration files stored in the database. |
| `show config migrate <file>` | read-only, offline | Convert a configuration file between its two written forms. |
| `show config replace <file> <content>` | read-only, offline | Return a validated detached replacement of a file. |
| `show config running` | read-only | Show the configuration the running daemon applied. |
| `show config set <file> <content>` | read-only, offline | Return a detached file transformed by one set command. |
| `show config source <file>` | read-only, offline | Display a file's masked source tree at an optional path. |
| `show config supplied activate <content>` | read-only, offline | Transform detached configuration with one activate command. |
| `show config supplied completion content <content>` | read-only, offline | Complete literal editing input against supplied configuration. |
| `show config supplied deactivate <content>` | read-only, offline | Transform detached configuration with one deactivate command. |
| `show config supplied diff <content>` | read-only, offline | Compare two supplied configurations with secrets masked. |
| `show config supplied dump <content>` | read-only, offline | Show the resolved tree from supplied configuration bytes. |
| `show config supplied fix-plan <content>` | read-only, offline | Plan repairs for supplied configuration without applying them. |
| `show config supplied fmt <content>` | read-only, offline | Format supplied configuration without writing a file. |
| `show config supplied graph <content>` | read-only, offline | Show dependencies from supplied configuration bytes. |
| `show config supplied migrate <content>` | read-only, offline | Convert supplied configuration between its two written forms. |
| `show config supplied replace <content>` | read-only, offline | Validate and serialize a detached configuration replacement. |
| `show config supplied set <content>` | read-only, offline | Transform detached configuration with one set command. |
| `show config supplied source <content>` | read-only, offline | Read the masked source tree at an optional path. |
| `show config supplied validation <content>` | read-only, offline | Validate supplied configuration without applying it. |
| `show config validation <file>` | read-only, offline | Check a config for errors without applying it. |
| `show container image list` | read-only | Show the images in the store and the fetches in flight. |
| `show container interface list` | read-only | Show every container attachment, its address and its link state. |
| `show container list` | read-only | Show every configured container, its state and the image it runs. |
| `show container log` | read-only | Show recent stdout and stderr rows from a container's log buffer. |
| `show container network list` | read-only | Show every configured container network and its attachment count. |
| `show container session list` | read-only | List open shell sessions across containers. |
| `show container store` | read-only | Show the image store's place, its space and its layers. |
| `show container volume list` | read-only | Show the stored volumes, their size and their use. |
| `show crashes` | read-only | View saved crash reports, and whether kernel capture is armed. |
| `show data cat` | read-only, offline | Print the value of one storage key. |
| `show data check` | read-only, offline | Check the integrity of the store's entries and config history. |
| `show data encode <content>` | read-only, offline | Encode supplied bytes as a ZeFS frame, header or checksum. |
| `show data list` | read-only, offline | List the keys in the selected store. |
| `show data registered` | read-only, offline | List the key patterns registered by all subsystems. |
| `show ddos` | read-only | Show DDoS observation status and recent incidents. |
| `show ddos flowspec` | read-only | Show the upstream FlowSpec and RTBH DDoS mitigation status. |
| `show ddos local` | read-only | Show the on-host DDoS mitigation status. |
| `show debug` | read-only | Show live debug state from the running daemon. |
| `show debug profile` | read-only, offline | Show stored debug profiles, one by name (\| limit name \<name\>), or filtered by module subtree. |
| `show diagnostic <code>` | read-only, offline | Explain one diagnostic code Ze printed. |
| `show dns cache list` | read-only | List all non-expired DNS cache entries, sorted by shortest TTL first. |
| `show dns cache record` | read-only | Show DNS cache entries for one record name. |
| `show dns lookup <hostname>` | read-only | Look up a DNS name from the router. |
| `show dns resolver` | read-only | LAN DNS resolver status, cache and counters. |
| `show doctor` | read-only | Check if this box is ready to run Ze. |
| `show env get` | read-only, offline | Show one environment variable in detail. |
| `show env list` | read-only, offline | List all Ze environment variables with their current values. |
| `show env registered` | read-only, offline | List every registered environment variable with metadata. |
| `show errors` | read-only | Show recent errors across all subsystems, newest first. |
| `show event delivery` | read-only | Show which peers feed which bus participants. |
| `show event list` | read-only | List every event type you can subscribe to. |
| `show event namespaces` | read-only | Count the recent events Ze still holds, by namespace. |
| `show event recent` | read-only | Show recent events, newest first. |
| `show exabgp migration config <content>` | read-only, offline | Convert supplied ExaBGP configuration to Ze configuration. |
| `show exabgp migration environment <content>` | read-only, offline | Convert supplied ExaBGP INI environment to Ze configuration. |
| `show fib dummy` | read-only | Show the routes fib-dummy holds and programs nowhere. |
| `show fib kernel` | read-only | Show the routes this backend programmed into the Linux forwarding table. |
| `show fib p4` | read-only | Show the routes the P4 backend installed. |
| `show fib vpp` | read-only | Show the routes this backend programmed into the VPP forwarding table. |
| `show firewall group` | read-only | Show members of a firewall address/port group. |
| `show firewall irr` | read-only | Show the IRR lists the firewall enforces. |
| `show firewall irr prefix` | read-only | Show the prefixes the firewall enforces for configured references. |
| `show firewall ruleset` | read-only | Show live firewall rulesets with per-term counters. |
| `show firewall trace <table>` | read-only | Trace a synthetic packet through applied firewall rules. |
| `show fleet` | read-only, offline | Whether this device follows a hub and matches its last configuration. |
| `show fleet alarm` | read-only | Show open hub-derived fleet alarms. |
| `show fleet alarm history` | read-only | Show retained alarm history for one managed device (use \| limit name \<name\>). |
| `show fleet audit` | read-only | Show centralized fleet audit log entries. |
| `show fleet device` | read-only | Show one managed device by name (use \| limit name \<name\>). |
| `show fleet device health` | read-only | List the component health each managed device reported to this hub. |
| `show fleet device inventory` | read-only | List the inventory each managed device reported to this hub. |
| `show fleet devices` | read-only | List the hub's managed devices. |
| `show fleet divergence` | read-only, offline | What differs for a managed client that holds (use \| limit name \<client\>). |
| `show fleet divergence list` | read-only, offline | The managed clients that hold, and what the hub keeps for each. |
| `show fleet health` | read-only | Show aggregated component health across declared managed devices. |
| `show fleet sample latest` | read-only | Show the latest metric observations reported by managed devices. |
| `show fleet sample series` | read-only | Show metric history time series for managed devices. |
| `show fleet sample storage` | read-only | Show hub metric history storage usage and retention. |
| `show fleet task` | read-only | Show centralized fleet tasks and per-device target results. |
| `show flow export` | read-only | Show flow export (NetFlow/IPFIX) collector status. |
| `show flow recent` | read-only | Show recent conntrack flow records from the bounded recent-flow ring. |
| `show geodns` | read-only | Show the GeoDNS server status. |
| `show gnmi` | read-only | Show whether the gNMI server is running and how it is configured. |
| `show health` | read-only | Show the health of every component and the overall status of this box. |
| `show host` | read-only | Hardware inventory for this box. |
| `show host trend` | read-only | Show host resources heading for exhaustion. |
| `show interface` | read-only, offline | Show network interfaces on this box. |
| `show interface delegated-prefix` | read-only | Show the /64 each LAN unit takes from a delegated prefix, and its source. |
| `show interface pppoe-client` | read-only | Show PPPoE client sessions, the DNS servers they learned and their delegated prefixes. |
| `show interface rate` | read-only | Show per-second traffic rates on your interfaces. |
| `show interface scan` | read-only | Discover and classify all OS interfaces. |
| `show irr` | read-only | Show the stored IRR datasets and their refresh schedule. |
| `show isis` | read-only | Show IS-IS speaker overview and status. |
| `show isis database` | read-only | Show the IS-IS link-state database. |
| `show isis hostname` | read-only | Show the IS-IS dynamic-hostname mapping (RFC 5301). |
| `show isis interface` | read-only | Show IS-IS-enabled circuits. |
| `show isis neighbor` | read-only | Show IS-IS adjacencies. |
| `show isis spf-log` | read-only | Show recent IS-IS SPF runs. |
| `show l2tp` | read-only | L2TP tunnel, session, and subscriber state. |
| `show l2tp config` | read-only | Show the resolved L2TP configuration. |
| `show l2tp cqm` | read-only | Show subscriber line quality (CQM latency buckets), narrowed by \| limit login \<login\>. |
| `show l2tp echo` | read-only | Show LCP echo health for one subscriber (narrow with \| limit login \<login\>). |
| `show l2tp health` | read-only | Find your worst L2TP sessions at a glance. |
| `show l2tp listeners` | read-only | Show which UDP sockets are listening for L2TP. |
| `show l2tp observer` | read-only | Show recent events for a session (narrow with \| limit id \<id\>). |
| `show l2tp pool` | read-only | Show the subscriber address pools and their allocations. |
| `show l2tp reliable` | read-only | Show the reliable transport window for one L2TP tunnel (narrow with \| limit id \<id\>). |
| `show l2tp session` | read-only | List L2TP sessions (narrow to one with \| limit id \<id\>). |
| `show l2tp session history` | read-only | Show state transitions for one L2TP session (narrow with \| limit id \<id\>). |
| `show l2tp session traffic` | read-only | Show traffic counters for subscriber PPP interfaces (narrow with \| limit id \<id\>). |
| `show l2tp shaper` | read-only | Show each shaped subscriber session and its rates. |
| `show l2tp tunnel` | read-only | List L2TP tunnels (narrow to one with \| limit id \<id\>). |
| `show l2tp tunnel history` | read-only | Show state transitions for one L2TP tunnel (narrow with \| limit id \<id\>). |
| `show ldp binding` | read-only | Show LDP FEC-to-label bindings. |
| `show ldp neighbor` | read-only | Show LDP neighbors and their session state. |
| `show log levels` | read-only | Show what log level each subsystem is using. |
| `show log recent` | read-only | Show recent log entries from the in-memory ring. |
| `show metrics` | read-only | Query Prometheus metrics, optionally narrowed by label or \| limit name. |
| `show metrics list` | read-only | List all registered metric names (no values). |
| `show metrics pool` | read-only | Show the memory use and sharing of the BGP attribute tables. |
| `show metrics values` | read-only | Dump all metrics in Prometheus text format. |
| `show mpls forwarding` | read-only | Show MPLS forwarding entries installed in the data plane. |
| `show mtu` | read-only | Measure path MTU and size IPsec and non-IPsec tunnels. |
| `show neighbor` | read-only | Show the ARP and neighbor discovery table. |
| `show network instance` | read-only | Show the network instances with their routing tables and interfaces. |
| `show ospf` | read-only | Show the OSPFv2 process summary (RFC 2328). |
| `show ospf border-routers` | read-only | Show routes to OSPF area-border and AS-boundary routers. |
| `show ospf database` | read-only | Show the OSPF link-state database. |
| `show ospf database router-information` | read-only | Show the Router Information LSAs (RFC 7770) for both address families. |
| `show ospf graceful-restart` | read-only | Show OSPFv2 (IPv4) Graceful Restart state (RFC 3623). |
| `show ospf instance` | read-only | Show the configured OSPFv2 instances (RFC 6549 Multi-Instance). |
| `show ospf interface` | read-only | Show OSPF-enabled interfaces. |
| `show ospf ipv6` | read-only | Show the OSPFv3 (IPv6) address-family instances (RFC 5838). |
| `show ospf ipv6 database` | read-only | Show the OSPFv3 (IPv6) link-state database, where \| recursive decodes each LSA (RFC 5340). |
| `show ospf ipv6 database router-information` | read-only | Show the OSPFv3 Router Information LSAs (RFC 7770). |
| `show ospf ipv6 graceful-restart` | read-only | Show OSPFv3 (IPv6) Graceful Restart state (RFC 5187). |
| `show ospf ipv6 instance` | read-only | Enumerate the active OSPFv3 address-family instances (RFC 5838 section 2). |
| `show ospf ipv6 interface` | read-only | Show OSPFv3 (IPv6-family) interfaces and their RFC 4552 IPsec status. |
| `show ospf ipv6 neighbor` | read-only | Show the OSPFv3 (IPv6) neighbors. |
| `show ospf ipv6 segment-routing` | read-only | Show OSPFv3 (IPv6) Segment Routing state (RFC 8666). |
| `show ospf ipv6 spf` | read-only | Show the OSPFv3 (IPv6) per-area SPF run history. |
| `show ospf ldp-sync` | read-only | Show OSPF LDP-IGP synchronization state (RFC 5443, RFC 6138). |
| `show ospf neighbor` | read-only | Show OSPF neighbors. |
| `show ospf segment-routing` | read-only | Show OSPFv2 (IPv4) Segment Routing state (RFC 8665). |
| `show ospf spf` | read-only | Show recent OSPF SPF runs. |
| `show ospf te-database` | read-only | Show the OSPF Traffic Engineering Database (RFC 3630 / RFC 5392). |
| `show ospf virtual-links` | read-only | Show OSPF virtual links (RFC 2328 section 15). |
| `show ping <destination>` | read-only, offline | Ping a target from the router itself. |
| `show pki certificate` | read-only | Inspect a specific certificate in detail or export forms (narrow with \| limit name \<name\>). |
| `show pki certificate bundle pem confirm` | read-only | Export certificate, intermediates and private key as PEM (use \| limit name \<name\>). |
| `show pki certificate fingerprint` | read-only | Show a certificate's hash to verify its identity (use \| limit name \<name\>). |
| `show pki certificate pem` | read-only | Export a certificate and its intermediates as PEM (use \| limit name \<name\>). |
| `show pki certificates` | read-only | List all loaded certificates with expiry dates. |
| `show pki local-ca pem` | read-only | Export the root certificate of the local certificate authority as PEM. |
| `show plugin conformance run <command>` | read-only, offline | Start a program in declare mode and check it behaves as a plugin. |
| `show plugin declarations` | read-only, offline | Show what each plugin declares about its command surface. |
| `show plugin declarations config <path>` | read-only, offline | Read the plugin blocks of a config file as well. |
| `show plugin list` | read-only, offline | List the plugins compiled into this binary. |
| `show policy address-group` | read-only | Show sourced policy address-group status, members, and history. |
| `show policy chain` | read-only | Show the effective filter chain for peers. |
| `show policy list` | read-only | List all available filter types and named instances. |
| `show policy routes` | read-only | Show policy-based routing rules. |
| `show policy test <import\|export> update <hex>` | read-only | Dry-run a BGP UPDATE through a policy chain (read-only, safe). |
| `show pppoe` | read-only | PPPoE session and protocol state. |
| `show pppoe interfaces` | read-only | Show which interfaces are accepting PPPoE sessions. |
| `show pppoe session` | read-only | List PPPoE sessions, or show one (narrow with \| limit id \<id\>). |
| `show probe-round <destination>` | read-only | Run a parallel traceroute probe round to a target. |
| `show resolve rir <asn>` | read-only | Show which Regional Internet Registry holds an AS number. |
| `show rib` | read-only | Show every path each protocol offered the Loc-RIB. |
| `show rib nexthop` | read-only | Show each tracked next hop and how it resolves. |
| `show rib rpf family <family> address <address>` | read-only | Reverse-path forwarding lookup in the Loc-RIB. |
| `show route` | read-only | Show the kernel routing table. |
| `show route lookup <ip>` | read-only | Look up which route the kernel would use for a given IP. |
| `show routing rule` | read-only | Show active standalone fwmark routing rules. |
| `show rr` | read-only | Route reflector status and client peers. |
| `show rr peers` | read-only | Show route reflector client peers. |
| `show rsvp-te fast-reroute` | read-only | Show RSVP-TE Fast Reroute (RFC 4090) protection state. |
| `show rsvp-te interface` | read-only | Show RSVP-TE bandwidth allocation per interface. |
| `show rsvp-te lsp` | read-only | Show RSVP-TE label-switched paths. |
| `show rsvp-te tunnel` | read-only | Show configured RSVP-TE tunnels and their current state. |
| `show runtime memory` | read-only | Show the Go runtime allocator memory stats. |
| `show schema events` | read-only, offline | List all notification types defined in YANG API modules. |
| `show schema handlers` | read-only, offline | Show which handler serves each YANG module. |
| `show schema list` | read-only, offline | List all YANG schemas loaded by the daemon. |
| `show schema methods` | read-only, offline | List all RPC methods defined in YANG API modules. |
| `show schema protocol` | read-only, offline | Show the wire protocol version and format details. |
| `show secret decode content <content>` | read-only, offline | Decode a supplied $9$ value to its plaintext. |
| `show secret encode content <content>` | read-only, offline | Encode a supplied private value in the reversible $9$ form. |
| `show skill` | read-only, offline | Fetch one bundled agent skill narrowed with \| limit name \<name\>. |
| `show skills` | read-only, offline | List the agent skills this binary carries. |
| `show status` | read-only | Show process status, uptime, and resource usage. |
| `show storage smart` | read-only | Show disk health via SMART data. |
| `show subscriber` | read-only | Show subscriber sessions (narrow with \| limit id \<id\>, full detail with \| extensive). |
| `show sysctl` | read-only | Show all active sysctl keys with source and persistence. |
| `show sysctl keys` | read-only | List all known sysctl keys with descriptions. |
| `show sysctl profiles` | read-only | List all registered sysctl profiles. |
| `show system bad-packets` | read-only | Show recently captured malformed or offending wire packets. |
| `show system conntrack` | read-only | Show the kernel connection tracking table. |
| `show system cpu` | read-only | Show CPU utilization context for the daemon. |
| `show system date` | read-only | Show the daemon's current wall-clock time and timezone. |
| `show system diagnostics` | read-only | Show daemon health, recent errors, crashes, and runtime statistics. |
| `show system dns` | read-only | Learned DNS resolvers and each consumer's dns-source selection. |
| `show system drift` | read-only | Check intended state against live dataplane state for drift. |
| `show system file-descriptors` | read-only | Show how many file descriptors the daemon has open. |
| `show system goroutines` | read-only | Dump goroutine stacks for debugging hangs or deadlocks. |
| `show system kernel` | read-only | Show running Linux kernel metadata, mitigations, and provenance. |
| `show system kernel log` | read-only | Show kernel log messages (dmesg-style). |
| `show system memory` | read-only | Show how much memory the daemon is using, from the OS's view. |
| `show system ntp` | read-only | NTP clock synchronization status. |
| `show system ntp peers` | read-only | Show NTP peers with offset, RTT, stratum, and reachability. |
| `show system profile` | read-only | Capture a runtime profile for performance analysis. |
| `show system reload` | read-only | Show configuration reload status and transaction history. |
| `show system sockets` | read-only | Show open TCP and UDP sockets on this box. |
| `show system subsystem list` | read-only | List every registered subsystem and whether it is running. |
| `show system trace` | read-only | Inspect flight-recorder status or fetch a trace snapshot. |
| `show system update` | read-only | Show firmware update status or package-manager ownership. |
| `show system update history` | read-only | Show recent firmware update activity. |
| `show system watchdog` | read-only | Show daemon liveness watchdog status, probes, and stall records. |
| `show tcp-check <host> <port>` | read-only | Test TCP connectivity to a remote host and port. |
| `show thanks licence` | read-only | Print the licence texts of the third-party works this binary carries. |
| `show thanks list` | read-only | List the third-party works this binary carries, with version, licence and copyright. |
| `show traceroute <destination>` | read-only, offline | Trace the network path from this router to a target. |
| `show traffic control` | read-only | Show traffic control (QoS) configuration per interface. |
| `show traffic feature` | read-only | Show neutral per-source traffic feature signals. |
| `show traffic stat` | read-only | Show aggregated traffic snapshot (interface rates, top talkers, top ports, severity). |
| `show traffic usage` | read-only | Show per-interface traffic byte counters captured by eBPF TCX. |
| `show uptime` | read-only | Show how long the daemon has been running. |
| `show version` | read-only, offline | Show the running Ze version and build date. |
| `show version list` | read-only, offline | List installed Ze releases and which one runs. |
| `show vpn ipsec` | read-only | Show IPsec IKE and Child Security Associations. |
| `show vpn ipsec dataplane drift` | read-only | Compare what the IKE engine believes against what the kernel holds. |
| `show vpn ipsec dataplane policy` | read-only | Show the Security Policy Database the kernel holds. |
| `show vpn ipsec dataplane sa` | read-only | Show the Security Association Database the kernel holds. |
| `show vpp` | read-only | Show VPP lifecycle and stats-segment telemetry status. |
| `show vpp runtime` | read-only | Show VPP graph node processing statistics. |
| `show vpp trace clear` | read-only | Discard the captured VPP trace buffer. |
| `show vpp trace show` | read-only | Retrieve packets captured since the last trace start. |
| `show vpp trace start` | read-only | Start capturing packets in the VPP dataplane. |
| `show vrrp` | read-only | Show VRRP virtual routers and counters. |
| `show warnings` | read-only | Show active warnings across all subsystems. |
| `show yang completion` | read-only, offline | Show YANG paths available for tab completion. |
| `show yang doc` | read-only, offline | Generate command reference docs from YANG schemas. |
| `show yang tree` | read-only, offline | Print the YANG tree for a module in a readable hierarchy. |

### `show aaa accounting`

Tells you whether TACACS+ accounting is working or if records are being lost
due to server unreachability.

Mode: read-only | Wire: `ze-aaa:show-accounting`
Usage: `show aaa accounting`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show aaa servers`

Lists the RADIUS and TACACS+ servers in use, with the state of each one and the time
of its last change. A server that did not answer a request is down, and its row
says why. Ze does not wait for it at a login while another method can decide. It
checks the server at once, then every 30 seconds, and uses it again when it
answers.

Mode: read-only | Wire: `ze-aaa:show-servers`
Usage: `show aaa servers`
Answer shape: `tab`
Column orders: `protocol`, `purpose`, `server`, `state`, `cause`, `since`, `next-check`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show agent context`

The lines a session-start hook puts in front of the agent: the Ze
version, whether the daemon answers, and where the guide is. Through the daemon, the version
and that the caller reached the daemon.

Mode: read-only, offline | Wire: `ze-skills:show-agent-context`
Usage: `show agent context`
Answer shape: `doc`
Column orders: `version`, `daemon`, `config-directory`, `skill`, `guide-command`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show agent skill`

At a shell, reports for each harness the plugin knows whether it was
found and whether the ze stub skill and, for Claude Code and Codex, the session-start hook are
installed, and changes no file. Through the daemon,
answers the stub a remote agent places, since the daemon cannot see the caller's home.

Mode: read-only, offline | Wire: `ze-skills:show-agent-skill`
Usage: `show agent <claude|codex|opencode|pi> skill`
Answer shape: `doc`
Column orders: `note`, `rows`; `agent`, `item`, `harness`, `state`, `path`, `note`, `content`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `agent` | `enum` |  | `claude`, `codex`, `opencode`, `pi` | Agent harness. | The one harness to act on. Without it create acts on every harness whose configuration directory exists, and show reports every harness Ze knows. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show announcements`

Each row carries the id, the tag, the family, the peer selector, the
source and the creation time. An expiry time is present only when the announcement was made
with for.

Mode: read-only | Wire: `ze-bgp:show-announcements`
Usage: `show announcements [tag <tag>] [selector <selector>] [family <family>]`
Answer shape: `tab`
Column orders: `id`, `family`, `selector`, `tag-key`, `tag-value`, `source`, `created`, `expires`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `tag` | `string` |  |  | Show only announcements carrying this tag key | The value is a tag key, compared as text with the key each announcement was made with. Absent, announcements of every key are listed. |
| `selector` | `string` |  |  | Show only announcements whose peer selector matches this pattern | The value is compared as text with the selector the announcement was made with, so it MUST be spelled the way that announcement spelled it. Absent, announcements to every selector are listed. |
| `family` | `string` |  |  | Show only announcements of this address family | The value is an address family as the family column reports it, such as ipv4/unicast. Absent, announcements of every family are listed. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show anomaly detect`

Each incident carries the source entity, the cohort, the fired
features with their deviation z-scores, the combined score, and the severity.
The detector only reports. The anomaly shape responder (Spec 2b) acts on the
report.

Mode: read-only | Wire: `ze-anomaly:show-anomaly`
Usage: `show anomaly detect`
Answer shape: `tab`
Address fields: `entity`
Column orders: `entity`, `entity-kind`, `cohort`, `score`, `severity`, `at`, `fired-features`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show anomaly observe`

Per incident: the source entity, cohort, fired features with their
deviation z-scores, combined score, severity, start time, end time, and whether
it is still active. Finalized incidents stay in the list, so this shows a
finished incident's duration, which \`show anomaly detect\` cannot.

Mode: read-only | Wire: `ze-anomaly:show-observe`
Usage: `show anomaly observe`
Answer shape: `tab`
Address fields: `entity`
Column orders: `id`, `entity`, `score`, `active`, `start-time`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show anomaly shape`

Returns the mode (shadow or armed), the action, and the kill-switch
state. It also returns the armed source entities with their live firewall
actions.

Mode: read-only | Wire: `ze-anomaly:show-shape`
Usage: `show anomaly shape`
Answer shape: `doc`
Address fields: `armed`, `unconfirmed`, `withdrawing`, `refused`
Column orders: `enabled`, `armed`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show arp`

Lists IPv4 ARP entries with MAC address and state. ARP is
IPv4-only. Use 'show neighbor' for both families or 'show neighbor \| limit family ipv6'
for the IPv6 ND table.

Mode: read-only | Wire: `ze-iface:show-arp`
Usage: `show arp`
Answer shape: `tab`
Address fields: `address`
Column orders: `address`, `mac-address`, `device`, `family`, `state`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show as112`

Enabled, address-family, hostname/facility/location, allow-from and
deny-from counts, source refusal counts, served zone count, and the current SOA serial.

Mode: read-only | Wire: `ze-as112:show-as112`
Usage: `show as112`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show audit`

Returns audit log entries with timestamps, actors, and actions.
Narrow with '\| limit action \<type\>', '\| limit actor \<name\>', '\| limit surface \<name\>',
'\| limit since \<RFC3339\>', '\| limit until \<RFC3339\>', '\| limit operation \<id\>', and
'\| first \<N\>'. Actions include config-commit, login, peer-teardown, and more.

Mode: read-only | Wire: `ze-cmd:show-audit`
Usage: `show audit`
Answer shape: `tab`
Address fields: `remote-addr`
Column orders: `timestamp`, `action`, `actor`, `surface`, `outcome`, `remote-addr`, `operation-id`, `detail`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `first` `<value>` -- Limit returned audit entries to the first N matching records
- `limit` `<action|actor|surface|since|until|operation>` `<value>` -- Filter audit entries by action, actor, surface, since, until, or operation ID

### `show bfd`

List live BFD sessions with peer address, state, negotiated
timers, detect multiplier, and packet counters. The timers reported are the
negotiated ones and not the configured ones; BFD takes the slower of the two
peers' intervals. Narrow to one peer with '\| limit address \<peer\>', or project
views with '\| status' or '\| summary'. Subcommand: profile.

Mode: read-only | Wire: `ze-bfd:show-bfd`
Usage: `show bfd`
Answer shape: `tab`
Address fields: `peer`
Column orders: `peer`, `state`, `mode`, `network-instance`, `diag`, `detect-multiplier`, `tx-interval`, `rx-interval`, `detection-interval`, `tx-packets`, `rx-packets`, `local-discriminator`, `remote-discriminator`, `refcount`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show BFD session operational status summary
- `summary` -- Show compact one-line summary per BFD session
- `limit` `address` `<value>` -- Narrow BFD sessions by peer address

**Subcommands:** `profile`

### `show bfd profile`

Returns min-tx, min-rx, and detect-multiplier after
inheritance. Use 'show bfd profile' for every profile or 'show bfd profile
\| limit name \<name\>' for one profile.

Mode: read-only | Wire: `ze-bfd:show-profile`
Usage: `show bfd profile`
Answer shape: `tab`
Column orders: `name`, `detect-multiplier`, `desired-min-tx-us`, `required-min-rx-us`, `passive`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Narrow BFD profiles by profile name

### `show bgp`

Answers the whole BGP data: the router id, the local AS, the peer counts over
every configured peer (administratively down peers counted apart), the RIB
figures, and every configured peer's row under peers, each holding address and
the configured name under name. It takes no peer word: a word typed after it
names one of its subjects ('show bgp peer' for the peer rows, and the RIB, the
startup hold and the BGP protocol tools) or one of its two views. Pipe to
'\| summary' for the BGP summary, the router figures above a compact table of
every configured peer, or '\| status' for the health check; '\| depth \<n\>' or
'\| recursive' expand the lazy history and session-facts branches.

Mode: read-only | Wire: `ze-bgp:overview`
Usage: `show bgp`
Answer shape: `tab`
Address fields: `address`, `local-ip`
Column orders: `router-id`, `local-as`, `uptime`, `table-version`, `rib-entries`, `peers-configured`, `peers-established`, `peers-not-established`, `peers-down`, `peers-admin-down`, `healthy`, `count`, `rib-record-bytes`, `peer-record-bytes`, `peer-outgoing-buffer-bytes`, `peers`; `address`, `name`, `remote-as`, `peer-type`, `state`, `peer-state`, `state-reason`, `reason-detail`, `next-retry`, `administrative-down`, `up-down`, `established-at`, `bgp-version`, `local-as`, `router-id`, `uptime`, `hostname`, `domain`, `description`, `group`, `state-changed`, `last-error`, `messages-received`, `messages-sent`, `session-messages-received`, `session-messages-sent`, `incoming-queue-updates`, `outgoing-queue-work-items`, `outgoing-buffer-bytes`, `accepted-prefixes`, `sent-prefixes`, `routes-received`, `routes-accepted`, `routes-sent`, `updates-received`, `updates-sent`, `keepalives-received`, `keepalives-sent`, `eor-received`, `eor-sent`, `connections-established`, `connections-dropped`, `flap-count`, `connect-retry-counter`, `connect`, `accept`, `timers`, `messages`, `capabilities`, `statistics`; `address`, `name`, `remote-as`, `bgp-version`, `state`, `peer-state`, `state-reason`, `up-down`, `established-at`, `messages-received`, `messages-sent`, `incoming-queue-updates`, `outgoing-queue-work-items`, `outgoing-buffer-bytes`, `accepted-prefixes`, `sent-prefixes`, `routes-received`, `routes-accepted`, `routes-sent`, `administrative-down`, `flap-count`, `last-error`, `description`; `address`, `name`, `remote-as`, `state`, `peer-state`, `state-reason`, `reason-detail`, `next-retry`, `administrative-down`, `up-down`, `description`, `last-error`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- BGP health: every configured peer, administratively down peers counted apart
- `summary` -- The BGP summary: router figures above a compact table of every configured peer
- `get` `<value>` -- Extract a nested branch and re-root it
- `depth` `<value>` -- Expand nested structures and lazy peer branches up to depth N
- `recursive` -- Expand all nested structures including lazy peer history and session facts

**Subcommands:** `decode`, `encode`, `healthcheck`, `irr`, `peer`, `reject-asn`, `rpki`, `rs`, `update-delay`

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

Shows each configured probe with its watchdog group, its FSM state, its
command and its timing and metric parameters, wrapped in a probes array. One word typed after the command is the
probe it narrows to, run as \| limit name \<name\>, or one of its views, \| status or
\| summary; any other word is refused.

Mode: read-only | Wire: `ze-bgp:show-healthcheck`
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

Shows which AS-SET filters each BGP session. Sessions with the same AS
number, filter, AS-SET and way of choosing it share one row, which names them
under peers. A member of a listen range is listed once the filter follows it. Each
row says how the AS-SET was chosen (selected-by), whether its prefix list is
loaded, how many prefixes it holds, and which stored copy it is (server,
generation, checked-at, refreshed-at). Use \| prefixes or \| get prefixes with
\| limit peer or \| limit asn to show the prefixes. The irr plugin fetches and
stores the lists; show irr answers when each is due.

Mode: read-only | Wire: `ze-bgp:show-irr-status`
Usage: `show bgp irr`
Answer shape: `tab`
Column orders: `asn`, `filter`, `as-set`, `selected-by`, `status`, `reason`, `error`, `ipv4-count`, `ipv6-count`, `server`, `generation`, `checked-at`, `refreshed-at`, `peers`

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
- `show bgp irr` -- Show which AS-SET filters each BGP session
- `show bgp irr | status` -- Show IRR filter health rollups and entries
- `show bgp irr | summary` -- Show concise IRR filter counts
- `show bgp irr | prefixes | limit peer 192.0.2.1` -- Show resolved IRR prefixes for one peer
- `show bgp irr | limit asn 65001` -- Show IRR filter status for one ASN

**Subcommands:** `check`

### `show bgp irr check`

Answers whether the IRR filters of one peer accept
a prefix, with the filter and AS-SET that decided, the entry that matches, and
the reason for a refusal. When several IRR filters apply to the peer, all of them
must accept the prefix. Type the peer, then the prefix.

Mode: read-only | Wire: `ze-bgp:show-irr-check`
Usage: `show bgp irr check <peer> <prefix>`
Answer shape: `doc`
Column orders: `prefix`, `asn`, `filter`, `as-set`, `selected-by`, `accepted`, `reason`, `matched-entry`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `peer` | `string` | yes |  | Peer name or address. | The name or address of one peer: a configured peer, or a member of a listen range the filter follows. The prefix is judged by that session's own IRR filters, never by those of another session with the same AS number. A peer with no IRR filter and no AS-SET is refused. |
| `prefix` | `string` | yes |  | Prefix to check (CIDR). | An IPv4 or IPv6 prefix in CIDR form, which Ze parses before the check. The answer echoes it and reports accepted true or false, with the entry that matched when one did. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Examples:**
- `show bgp irr check 192.0.2.1 198.51.100.0/24` -- Check whether a peer's IRR filter accepts a prefix

### `show bgp peer`

Lists one row for each configured BGP peer in a JSON array. Each row shows
the address, configured name if present, session state, counters, timers,
messages, capabilities, statistics and last notification. A peer without a
running session shows idle and the reason.
'show bgp peer edge1' runs as 'show bgp peer \| limit name edge1'.
Use '\| limit name as65001' for a peer named as65001 and '\| limit asn 65001'
for peers whose remote AS is 65001. The asn key accepts decimal and asdot.
Use '\| limit ip 127.0.0.2' for a remote IPv4 or IPv6 address. The short form
'show bgp peer 127.0.0.2' selects the same address. The ip key also accepts
comma-separated addresses, IPv4 patterns such as 192.0.2.\* and \* for all peers.
Prefix a name, address or pattern with ! to exclude it.
Use '\| limit family \<afi/safi\>' for an address family. Each row must match every limit.
The server selects the rows before '\| select' or '\| where'.
'\| capabilities' is short for '\| select name address state capabilities' and
'\| statistics' for '\| select name address remote-as state up-down statistics'.
'\| history' and '\| session-facts' show FSM transitions and session facts for
the selected peers. Use '\| depth \<n\>' or '\| recursive' to expand these branches.

Mode: read-only | Wire: `ze-bgp:peers`
Usage: `show bgp peer`
Answer shape: `tab`
Address fields: `address`, `local-ip`
Column orders: `address`, `name`, `remote-as`, `peer-type`, `state`, `peer-state`, `state-reason`, `reason-detail`, `next-retry`, `administrative-down`, `family-negotiated`, `up-down`, `established-at`, `bgp-version`, `local-as`, `router-id`, `uptime`, `hostname`, `domain`, `description`, `group`, `state-changed`, `last-error`, `messages-received`, `messages-sent`, `session-messages-received`, `session-messages-sent`, `incoming-queue-updates`, `outgoing-queue-work-items`, `outgoing-buffer-bytes`, `accepted-prefixes`, `sent-prefixes`, `routes-received`, `routes-accepted`, `routes-sent`, `updates-received`, `updates-sent`, `keepalives-received`, `keepalives-sent`, `eor-received`, `eor-sent`, `connections-established`, `connections-dropped`, `flap-count`, `connect-retry-counter`, `connect`, `accept`, `timers`, `messages`, `capabilities`, `statistics`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Named chains:
- `capabilities` -- Each peer's negotiated capabilities: select name address state capabilities (`select name address state capabilities`)
- `statistics` -- Each peer's message statistics and rates: select name address remote-as state up-down statistics (`select name address remote-as state up-down statistics`)

Command-specific:
- `get` `<value>` -- Extract a nested branch or lazy peer view and re-root it
- `depth` `<value>` -- Expand nested structures and lazy peer branches up to depth N
- `recursive` -- Expand all nested structures including lazy peer history and session facts
- `history` -- Show FSM state transitions across matched peers
- `limit` `<name|ip|asn|family>` `<value>` -- Narrow peers by name, remote IP address, remote AS or address family
- `session-facts` -- Project per-session peer inspection facts in deterministic order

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

### `show bgp rpki`

Shows the RPKI validation counters, the effective origin and ASPA actions,
the RTR cache server sessions and the ROA and ASPA counts. One word typed after the
command is the prefix it narrows to, run as \| limit prefix \<prefix\>, or one of its views
such as \| status, \| summary, \| cache, \| roas or \| aspas; any other word is refused.

Mode: read-only | Wire: `ze-bgp:show-rpki`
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

Shows the route server's running state, its lifecycle diagnostics and each
tracked peer, with the peer's configured name and address. One word typed after the command
is the peer it narrows to, run as \| limit peer \<peer\>, or one of its views, \| status or
\| summary; any other word is refused.

Mode: read-only | Wire: `ze-bgp:show-rs`
Usage: `show bgp rs`
Answer shape: `tab`
Address fields: `address`
Column orders: `name`, `address`, `remote`, `up`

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

The command takes no argument, because the hold belongs to a network instance and
not to a peer. This is the hold of the default instance, and show network instance NAME bgp update-delay answers the
one of NAME. configured says an operator set bgp update-delay max-delay. max-delay-default says the hold runs with the
default bound of 120 seconds, because BGP restarted, a peer has graceful restart and no max-delay is set. holding says
this instance is withholding its first advertisement right now, and released says the hold has ended. reason names the condition that ended it:
converged, establish-wait, max-delay, or selection-not-reported when no plugin said in time that the routes are
selected. While every expected peer has converged and holding is still true, Ze waits for that selection. establish-wait-seconds is 0 when establish-wait cannot end the hold, as after a
restart with graceful restart. expected-peers, peers-held and peers-converged say what the hold is
still waiting for, so you can name the neighbor that has not finished. Read this command when a speaker has come
up and advertised nothing: it separates a hold that is working from a daemon that is wedged.

Mode: read-only | Wire: `ze-bgp:update-delay`
Usage: `show bgp update-delay`
Answer shape: `doc`
Column orders: `configured`, `holding`, `released`, `reason`, `expected-peers`, `peers-held`, `peers-converged`, `max-delay-seconds`, `max-delay-default`, `establish-wait-seconds`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show bmp`

BMP is an outbound feed to a collector, so a session here is Ze reporting to a
station and never a routing peer. Without a pipe, lists the receiver sessions, the peers
they report and the collectors this router feeds, beside their totals. Select one branch
with '\| sessions', '\| peers', '\| collectors' or '\| rib' (the BMP-monitored routes, also
queried with 'show rib bmp'), or a view with '\| status' (whether every collector is
connected) or '\| summary'.

Mode: read-only | Wire: `ze-bgp:show-bmp`
Usage: `show bmp`
Answer shape: `tab`
Address fields: `remote`, `router`, `address`
Column orders: `remote`, `router`, `name`, `rib-peer`, `address`, `sys-name`, `peer-as`, `port`, `peer-bgp-id`, `up`, `connected`, `sys-descr`, `ipv6`, `since`, `initiation-strings`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Named chains:
- `collectors` -- Show BMP collector connections (`get collectors`)
- `peers` -- Show the peers BMP sessions report (`get peers`)
- `rib` -- Show the routes BMP sessions report (`get rib`)
- `sessions` -- Show BMP receiver sessions (`get sessions`)

Command-specific:
- `status` -- Show BMP totals and whether every collector is connected
- `summary` -- Show compact BMP totals without rows
- `get` `<value>` -- Select one branch: sessions, peers, collectors or rib

**Examples:**
- `show bmp` -- Show BMP sessions, monitored peers and collectors
- `show bmp | status` -- Show whether every BMP collector is connected
- `show bmp | peers` -- Show the peers BMP sessions report
- `show bmp | rib` -- Show the routes BMP sessions report (same answer as show rib bmp)

### `show cache`

The answer carries two keys, 'ids' and 'count'. An ID is listed while its entry
is retained, or while that entry has not expired. The IDs come alone, with no
retain flag and no consumer state beside them.

Mode: read-only | Wire: `ze-bgp:cache-list`
Usage: `show cache`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show capture`

Returns protocol messages you previously enabled capture for. Without a
protocol keyword, shows all protocols. Narrow with '\| limit peer \<addr\>' and
'\| first \<N\>'. Use this to debug session establishment issues.

Mode: read-only | Wire: `ze-diag:show-capture`
Usage: `show capture [protocol <l2tp|bgp>] [tunnel-id <tunnel-id>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `protocol` | `enum` |  | `l2tp`, `bgp` | Protocol filter. | Restricts the answer to one protocol key. Absent, the answer carries an l2tp key and a bgp key, each holding its messages or 'capture not enabled'. |
| `tunnel-id` | `string` |  |  | L2TP tunnel ID filter. | Keeps only the L2TP messages of the tunnel with this local tunnel ID. The BGP messages are not affected. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `first`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `first` `<value>` -- Limit the captured messages to the first N
- `limit` `peer` `<value>` -- Keep only the messages exchanged with one peer address

**Subcommands:** `interface`, `raw`

### `show capture interface`

Uses AF\_PACKET for zero-copy capture. A pcap filter such as tcp port 179,
typed last, selects the packets. Limit them with '\| first \<1..10000\>' or duration. Output as pcap (for Wireshark) or
text. Snap-len controls how many bytes per packet are captured.

Mode: read-only | Wire: `ze-diag:show-capture-interface`
Usage: `show capture interface <iface> [duration <duration>] [snap-len <snap-len>] [format <pcap|text>] [filter <filter>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `iface` | `string` | yes |  | Interface name. | The interface name as the configuration spells it, which show interface lists. Ze resolves it to the kernel device before it opens the socket. One capture at a time runs per interface, and a second call on the same name is refused. |
| `duration` | `string` |  |  | Capture duration. | The time the socket stays open, from 1s to 60s. The default is 10s. The capture ends earlier when the packet count is reached. |
| `snap-len` | `uint` |  |  | Snap length in bytes. | The number of bytes kept from the start of each packet. The default is 65535, which keeps whole packets. The value is written into the pcap file header. |
| `format` | `enum` |  | `pcap`, `text` | Output format. | The default is pcap. Both forms carry a packets count with the data. |
| `filter` | `string` |  |  | Pcap filter expression, last on the line. | A pcap filter expression, such as tcp port 179. It takes every word left on the line, so duration, snap-len and format go before it. Ze compiles it to a BPF program on the socket. Absent, every packet is captured. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `first`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `first` `<value>` -- Limit the captured messages to the first N

### `show capture raw`

Actions: start (begin capturing), stop (halt), dump (retrieve).
Protocols: l2tp, bgp, bfd. Output formats: pcap (for Wireshark), json. Limit dump
entries with '\| first \<N\>'.

Mode: read-only | Wire: `ze-diag:show-capture-raw`
Usage: `show capture raw <start|stop|dump> [protocol <l2tp|bgp|bfd>] [format <pcap|json>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `action` | `enum` | yes | `start`, `stop`, `dump` | Capture action. | The verb the command performs: start, stop or dump a capture of protocol messages. |
| `protocol` | `enum` |  | `l2tp`, `bgp`, `bfd` | Protocol to capture. | Narrows the action to one protocol. Absent, the action applies to every protocol with a raw capture, and the answer carries one key for each. |
| `format` | `enum` |  | `pcap`, `json` | Output format. | Read by dump alone. The default is json. With pcap the answer carries a \<protocol\>-pcap key holding the base64 file and a \<protocol\>-packets count. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `first`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `first` `<value>` -- Limit the captured messages to the first N

### `show class-of-service`

Lists each class-of-service profile with its ingress and egress marking maps.
The command takes no argument: a word typed after it is refused.

Mode: read-only | Wire: `ze-cos:show-class-of-service`
Usage: `show class-of-service`
Answer shape: `tab`
Column orders: `name`, `ingress`, `egress`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show command catalog`

Walks the YANG command tree and the local command registry, and prints one row
per command with its summary.

Mode: read-only | Wire: `ze-help:show-command-catalog`
Usage: `show command catalog [filter <filter>]`
Answer shape: `map`
Column orders: `path`, `short-help`, `mode`, `usage`, `description`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `filter` | `string` |  |  | Text a command's path or description must hold. | Keep only the commands whose path or description holds this text. A bare first word is the filter too. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show command complete`

Returns possible completions for the given input. Used internally by the CLI
editor, but also callable for scripting.

Mode: read-only | Wire: `ze-meta:bgp-command-complete`
Usage: `show command complete <partial>`
Answer shape: `tab`
Column orders: `value`, `short-help`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `partial` | `string` | yes |  | Partial command text | The text typed so far: every word after complete, or after the keyword partial, joined by one space. No word in it is read as a keyword. Write args first to complete an argument or a path value of the command named after it; the command name can hold path values written in the invocation grammar or stop at a keyword that awaits a path value. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show command help`

Gives you the full description, expected arguments, and usage pattern for one
command.

Mode: read-only | Wire: `ze-meta:bgp-command-help`
Usage: `show command help <path>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `path` | `string` | yes |  | Command path | The command path, as system command list prints it: every word after help, or after the keyword path, joined by one space. No word in it is read as a keyword. A path that is a strict prefix of visible commands answers every visible command below it. Any other path in neither the builtin table nor the plugin registry fails with unknown command. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show command reference`

The reference is generated from the registries of this binary, so it always
matches the running version. With no section it prints a summary with counts.

Mode: read-only | Wire: `ze-help:show-command-reference`
Usage: `show command reference [cli] [api] [mcp] [dispatch] [all]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `cli` | `flag` |  |  | CLI subcommands. | Print the cli section: CLI subcommands. Sections combine. |
| `api` | `flag` |  |  | Daemon API commands with parameters, update syntax, families and plugins. | Print the api section: Daemon API commands with parameters, update syntax, families and plugins. Sections combine. |
| `mcp` | `flag` |  |  | MCP tools with parameters and examples. | Print the mcp section: MCP tools with parameters and examples. Sections combine. |
| `dispatch` | `flag` |  |  | Dispatch keys for daemon commands. | Print the dispatch section: Dispatch keys for daemon commands. Sections combine. |
| `all` | `flag` |  |  | Every section combined. | Print the all section: Every section combined. Sections combine. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config activate`

Read a confined source file and apply one base64-encoded activate command.
The transformed text is returned without changing the source or live candidate.
The local route also reads stdin when file is -.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-activate`
Usage: `show config activate <file> <content> [dry-run]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. Daemon routes confine the path to configured directories. |
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `dry-run` | `flag` |  |  | Return only the masked change preview. | Return the masked difference without serializing a changed configuration. Every form remains detached and never publishes into a file or live candidate. |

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
Column orders: `source`, `path`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config artifact diff`

Compare resolved configurations or one history revision, with the native secret masking and ordered-list semantics. Select exactly one of other or revision.

Mode: read-only | Wire: `ze-config:artifact-diff`
Usage: `show config artifact <artifact> diff name <name> [other <other>] [revision <revision>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `other` | `string` |  |  | Other artifact configuration. | Another configuration in the same artifact. Select this or revision, never both. |
| `revision` | `uint` |  |  | History revision to compare. | One-based native history revision of name. Select this or other, never both. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config artifact history`

List native indexed configuration history and retained draft state in one artifact.

Mode: read-only | Wire: `ze-config:artifact-history`
Usage: `show config artifact <artifact> history name <name>`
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
Column orders: `key`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `prefix` | `string` |  |  | Literal raw-key prefix. | Optional literal raw-key prefix. Omission lists the entire selected artifact. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config artifact list`

List private uploaded artifacts. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: read-only | Wire: `ze-config:artifact-list`
Usage: `show config artifact list`
Answer shape: `tab`
Column orders: `artifact`, `label`, `bytes`, `names`, `digest`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config artifact source`

Inspect masked committed configuration source. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: read-only | Wire: `ze-config:artifact-source`
Usage: `show config artifact <artifact> source name <name> [path <path>]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `artifact` | `string` | yes |  | Artifact. | Artifact for this private operation; ownership comes only from authentication. |
| `name` | `string` | yes |  | Name. | Name for this private operation; ownership comes only from authentication. |
| `path` | `string` |  |  | Path. | Path for this private operation; ownership comes only from authentication. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config artifact transfer read`

Read one bounded immutable snapshot chunk. The private owner checks the authenticated account, cancellation and resource allowance.

Mode: read-only | Wire: `ze-config:artifact-transfer-read`
Usage: `show config artifact transfer <transfer> read offset <offset>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `transfer` | `string` | yes |  | Transfer. | Transfer for this private operation; ownership comes only from authentication. |
| `offset` | `uint` | yes |  | Offset. | Offset for this private operation; ownership comes only from authentication. |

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
The local route also reads stdin when file is -.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-deactivate`
Usage: `show config deactivate <file> <content> [dry-run]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. Daemon routes confine the path to configured directories. |
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `dry-run` | `flag` |  |  | Return only the masked change preview. | Return the masked difference without serializing a changed configuration. Every form remains detached and never publishes into a file or live candidate. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config diff`

Shows what was added, removed, or changed. Commonly used with rollback
revisions to review what changed before you roll back.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-diff`
Usage: `show config diff <from> <to>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `from` | `string` | yes |  | Configuration file or revision number to compare from. | The older side of the comparison: a configuration file, or the number of a stored revision of the file named by to (see show config history). |
| `to` | `string` | yes |  | Configuration file to compare to. | The newer side of the comparison: a configuration file. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config dump`

Parses the config and outputs it after includes, defaults, and group
inheritance have been applied. It reads the file you name, so it shows what the
daemon would load from it.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-dump`
Usage: `show config dump <file> [strip-private]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Configuration filename on the answering host. | The configuration file to resolve, on the answering host. Daemon routes confine the path to configured directories, and the local route reads stdin when it is -. To see what a running daemon applied, use show config running. |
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
The local route also reads stdin when file is -.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-fix-plan`
Usage: `show config fix-plan <file>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. Daemon routes confine the path to configured directories. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config fmt`

Normalizes indentation and ordering. Output goes to stdout (read-only). To
rewrite the file in place, use 'ze config fmt -w' from the CLI. The local route
also reads stdin when file is -.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-fmt`
Usage: `show config fmt <file> [check] [diff]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. Daemon routes confine the path to configured directories. |
| `check` | `flag` |  |  | Report whether formatting is needed | Answers whether the file needs formatting instead of the formatted text: exit 0 when it is formatted, 1 with the file named when it is not. |
| `diff` | `flag` |  |  | Show what formatting would change | Answers the unified diff formatting would apply instead of the formatted text. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config graph`

Prints the dependency graph of a config file as JSON. Inactive blocks
are left out, so the graph is the one the daemon would build. The local route also
reads stdin when file is -.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-graph`
Usage: `show config graph <file>`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. Daemon routes confine the path to configured directories. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config history`

Shows revisions with timestamps and commit metadata. Pair with 'show config
diff' to review changes before rolling back. Standard input has no revision history.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-history`
Usage: `show config history <file>`
Answer shape: `tab`
Column orders: `revision`, `timestamp`, `path`, `state`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. Daemon routes confine the path to configured directories. |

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
The local route also reads stdin when file is -.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-migrate`
Usage: `show config migrate <file> [format <set|hierarchical>]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. Daemon routes confine the path to configured directories. |
| `format` | `enum` |  | `set`, `hierarchical` | Output form: set or hierarchical. | The output form. Both forms preserve values and hash plaintext passwords through the same producer used by ze config migrate. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config replace`

Read a confined source file and validate base64-encoded replacement bytes
against it. Return shared-editor serialization without publishing the replacement.
The local route also reads stdin when file is -.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-replace`
Usage: `show config replace <file> <content> [dry-run]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. Daemon routes confine the path to configured directories. |
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `dry-run` | `flag` |  |  | Return only the masked change preview. | Return the masked difference without serializing a changed configuration. Every form remains detached and never publishes into a file or live candidate. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config running`

The running daemon answers with the configuration it applied, from
memory, not from a file. A reload the daemon refused leaves this answer
unchanged, while the config file already holds the refused text. Secret values
are replaced with a placeholder.

Mode: read-only | Wire: `ze-config:show-config-running`
Usage: `show config running`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `implied` -- Include registered defaults and implied configuration beside written config

### `show config set`

Read a confined source file and apply one base64-encoded set command.
The transformed text is returned without changing the source or live candidate.
The local route also reads stdin when file is -.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-set`
Usage: `show config set <file> <content> [dry-run]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. Daemon routes confine the path to configured directories. |
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `dry-run` | `flag` |  |  | Return only the masked change preview. | Return the masked difference without serializing a changed configuration. Every form remains detached and never publishes into a file or live candidate. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show config source`

Read a confined configuration file and display its unexpanded
source tree with parsed secret leaves masked, optionally at a selected path.
The local route also reads stdin when file is -.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-source`
Usage: `show config source <file> [path <path>]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. Daemon routes confine the path to configured directories. |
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
Usage: `show config supplied dump <content> [name <name>] [strip-private]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `name` | `string` |  |  | Filename label for diagnostics; no file is opened. | An optional filename label for diagnostics, without a directory or control characters. The default is supplied.conf. No file is opened or written. |
| `strip-private` | `flag` |  |  | Replace sensitive values with a marker. | Replace every sensitive value in the answer with a marker, so the tree can be shared without its secrets. |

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
Usage: `show config supplied fmt <content> [name <name>] [check] [diff]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `name` | `string` |  |  | Filename label for diagnostics; no file is opened. | An optional filename label for diagnostics, without a directory or control characters. The default is supplied.conf. No file is opened or written. |
| `check` | `flag` |  |  | Report whether formatting is needed. | Report whether formatting would change the supplied bytes, with the same verdict as show config fmt check. |
| `diff` | `flag` |  |  | Show what formatting would change. | Show the formatting changes as the same diagnostic hunks as show config fmt diff, using the supplied name as a label. |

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
Usage: `show config supplied migrate <content> [name <name>] [format <set|hierarchical>]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | Input bytes in padded base64, at most 195,840 bytes. | Caller-held bytes encoded as padded base64. The whole input is bounded to 195,840 decoded bytes and never recorded in command history or accounting. |
| `name` | `string` |  |  | Filename label for diagnostics; no file is opened. | An optional filename label for diagnostics, without a directory or control characters. The default is supplied.conf. No file is opened or written. |
| `format` | `enum` |  | `set`, `hierarchical` | Output form: set or hierarchical. | The output form. Both forms preserve values and hash plaintext passwords through the same producer used by ze config migrate. |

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
applied. The local route also reads stdin when file is -.

Mode: read-only, offline | Wire: `ze-config-cli:show-config-validation`
Usage: `show config validation <file> [pending]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `file` | `string` | yes |  | Configuration filename on the answering host. | A configuration filename on the answering host. Daemon routes confine the path to configured directories. |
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

### `show container interface list`

One row for each configured container network attachment: the
instance, the network, the host-end interface name while running, the assigned
addresses, the hardware address, and the link state (up or stopped).

Mode: read-only | Wire: `ze-container:show-interface-list`
Usage: `show container interface list`
Answer shape: `tab`
Address fields: `address`
Column orders: `instance`, `network`, `interface`, `address`, `mac-address`, `state`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show container list`

One row for each configured container: its name, its state (running,
waiting-image, restarting, stopped, disabled or failed), a reason sentence, the
whole reference its image leaf completes to, restart-count, last-exit-status,
and, while it runs, the digest of the image it runs and when its entrypoint was
released. A container waiting for its image names the reference and why the
store does not hold it: never fetched, a fetch running, a fetch that failed, or
an image the store lost. A failed container names the step that failed. Use
\| limit name \<name\> to select one container and \| extensive for full detail
including process-id, previous-digest, resource limits, storage-used,
attachments, published ports, volumes and environment variable names.

Mode: read-only | Wire: `ze-container:show-list`
Usage: `show container list`
Answer shape: `tab`
Address fields: `address`
Column orders: `name`, `state`, `health`, `reason`, `image`, `digest`, `restart-count`, `last-exit-status`, `since`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `extensive` -- Include process id, previous digest, limits, storage, capabilities, environment names, attachments, ports, and volumes
- `limit` `name` `<value>` -- Show one configured container by name

### `show container log`

Recent output rows from containers' bounded in-memory log buffers:
name, sequence, time, stream (stdout or stderr), and sanitized line, newest last.
Use \| limit name \<name\> (or the container name as the default key) to select
one container; omit it to merge the newest rows across all containers that
retain output. The after cursor requires \| limit name \<name\>. Refused when a
selected container's log setting is none.

Mode: read-only | Wire: `ze-container:show-log`
Usage: `show container log [lines <lines>] [after <after>]`
Answer shape: `tab`
Column orders: `name`, `sequence`, `time`, `stream`, `line`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `lines` | `uint` |  |  | Maximum number of newest log rows to return. | Maximum number of newest rows returned from the container's log buffer, from 1 to 10000. |
| `after` | `uint` |  |  | Return only log rows after this sequence number. | Return only rows whose sequence number is strictly greater than this cursor value. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Show log rows for one configured container

### `show container network list`

One row for each configured container network: its name, its
prefixes, its gateways, the bridge interface name, its MTU, whether outbound
traffic is masqueraded, and how many container instances attach to it.

Mode: read-only | Wire: `ze-container:show-network-list`
Usage: `show container network list`
Answer shape: `tab`
Column orders: `name`, `prefix`, `gateway`, `interface`, `mtu`, `masquerade`, `attached`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show container session list`

One row for each open container shell session: id, container,
user, surface, remote-address, started-at, and idle-seconds.

Mode: read-only | Wire: `ze-container:show-session-list`
Usage: `show container session list`
Answer shape: `tab`
Column orders: `id`, `container`, `user`, `surface`, `remote-address`, `started-at`, `idle-seconds`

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

Lists every stored report with its kind: 'panic' for a Go panic this daemon
caught, 'kernel' for a kernel fault recovered from the reserved region on the
following boot. The listing also carries a readiness block, which reports
configured and armed separately because the reservation is a kernel boot
argument and a commit alone does not arm it. Pipe through '\| latest' to read
the newest report or '\| limit name \<filename\>' to print one. Send the output
to support when reporting a crash.

Mode: read-only | Wire: `ze-crashes:show-crashes`
Usage: `show crashes`
Answer shape: `doc`
Column orders: `crashes`, `count`, `dir`, `readiness`, `message`, `content`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `latest` -- Read the newest stored crash report
- `limit` `name` `<value>` -- Read one stored crash report by its file name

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

### `show ddos`

Reports DDoS observation status (enabled, active-attacks, incidents-count)
and the recent incident ring newest-first. Detection and mitigation are
separate: a detected attack is reported even when no mitigation is armed. Use
'\| status' or '\| summary' for compact status counts, or '\| incidents'
('\| get incidents') for the incident ring alone.

Mode: read-only | Wire: `ze-ddos:show-ddos`
Usage: `show ddos`
Answer shape: `doc`
Column orders: `enabled`, `active-attacks`, `incidents-count`, `incidents`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Named chains:
- `incidents` -- Show the recent DDoS incident ring (newest first) (`get incidents`)

Command-specific:
- `status` -- Show DDoS observation health and active attack counts
- `summary` -- Show compact DDoS observation summary
- `get` `<value>` -- Extract a field or the recent incident ring from the DDoS overview

**Subcommands:** `flowspec`, `local`

### `show ddos flowspec`

The status names whether a rule is announced now, the
target vector that rule covers, and whether the leak-probe is running.

Mode: read-only | Wire: `ze-ddos:show-flowspec`
Usage: `show ddos flowspec`
Answer shape: `doc`
Column orders: `enabled`, `active`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ddos local`

The answer states whether an nftables drop rule is installed
now, and the target vector it covers: prefix, protocol, or port.

Mode: read-only | Wire: `ze-ddos:show-local`
Usage: `show ddos local`
Answer shape: `doc`
Column orders: `enabled`, `active`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show debug`

Lists every registered subsystem with its current log level and any active
flag or scope filters. Unlike 'debug show' (which reads the stored profile),
this reflects actual runtime state.

Mode: read-only | Wire: `ze-debug:debug-state`
Usage: `show debug`
Answer shape: `tab`
Column orders: `name`, `level`, `flags`, `scopes`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `profile`

### `show debug profile`

Reads debug.zefs and asks no daemon. With no pipe it lists the
profile names. \| limit name \<name\> prints that profile as a table of module, level, flags and
scopes, and \| limit module \<prefix\> then keeps the rows under one subsystem subtree. Any
positional word is refused rather than ignored.

Mode: read-only, offline | Wire: `ze-debug:show-profile`
Usage: `show debug profile`
Answer shape: `tab`
Column orders: `module`, `level`, `flags`, `scopes`; `debug-profiles`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `<name|module>` `<value>` -- Select one stored debug profile by name or filter modules by subtree prefix

### `show diagnostic`

The answer gives the meaning of the code, its likely cause and the recommended
fix. It is read from the diagnostic catalog this binary carries and asks no daemon.

Mode: read-only, offline | Wire: `ze-explain:show-diagnostic`
Usage: `show diagnostic <code>`
Answer shape: `doc`
Column orders: `code`, `severity`, `summary`, `cause`, `fix`, `examples`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `code` | `string` | yes |  | Diagnostic code. | A diagnostic code as a log line or an error message printed it. An unknown code is refused. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show dns cache list`

An entry whose TTL has run out is left out rather than reported
as expired. The count beside the list is the number of entries reported. Use
'\| statistics' to read cache hit, miss, eviction, expiry, and hit-rate counters.

Mode: read-only | Wire: `ze-resolve:show-dns-cache-list`
Usage: `show dns cache list`
Answer shape: `tab`
Column orders: `name`, `type`, `ttl-seconds`, `records`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `statistics` -- Show DNS cache hit, miss, eviction, expiry, and hit-rate counters

### `show dns cache record`

Select one cache key with 'show dns cache record \| limit name \<name\>'.
The name must match the cache key exactly, and a reverse lookup is held under its in-addr.arpa
or ip6.arpa name. A name that is not cached answers an empty list and a count of zero.

Mode: read-only | Wire: `ze-resolve:show-dns-cache-record`
Usage: `show dns cache record`
Answer shape: `tab`
Column orders: `name`, `type`, `ttl-seconds`, `records`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one DNS cache record by exact cache key name

### `show dns lookup`

Resolves \<hostname\> using the daemon's DNS resolver (or the registered
network DNS client; refuses with a configuration fix when no DNS client is available).
Default type is A. Returns records, TTL, and query time. Supports A, AAAA, MX, NS,
TXT, CNAME, and PTR.

Mode: read-only | Wire: `ze-resolve:show-dns-lookup`
Usage: `show dns lookup <hostname> [type <A|AAAA|MX|NS|TXT|CNAME|PTR>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `hostname` | `string` | yes |  | Hostname to look up. | A DNS name of 1 to 253 characters, which the router's own resolver queries. The first word after the command is the name, and a call with no name is refused with a usage line. |
| `type` | `enum` |  | `A`, `AAAA`, `MX`, `NS`, `TXT`, `CNAME`, `PTR` | DNS record type. | The record type to query, written after the type keyword. The default is A. Ze upper-cases the value, and a type outside this list is refused with the list of accepted ones. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show dns resolver`

Enabled, mode, listeners, allow-from and deny-from counts, upstreams, limits, the
answer and negative cache entry counts, cache hits, misses and hit rate, the queries
refused (by reason), rate-limited and dropped, and the upstream exchanges by result.

Mode: read-only | Wire: `ze-dnsresolver:show-dns-resolver`
Usage: `show dns resolver`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show doctor`

Verifies runtime dependencies: required files, sockets, ports, and kernel
modules, and the checks the daemon's plugins declare. Each check reports pass
or fail with a reason. ze doctor runs the same checks with no daemon, before
first start or after changing the platform setup.

Mode: read-only | Wire: `ze-doctor:show-doctor`
Usage: `show doctor [config <config>] [kernel-capabilities] [subsystem <name> ...]`
Answer shape: `doc`
Column orders: `ready`, `schema-version`, `diagnostics`; `severity`, `code`, `message`, `fix`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `config` | `string` |  |  | Config file to check instead of the active config. | Check this config file instead of the active config in the store. On the daemon the file must lie in a config directory of the daemon's host. |
| `kernel-capabilities` | `flag` |  |  | Probe every kernel feature Ze enrolls. | Probe every kernel feature Ze enrolls, whatever the configuration uses. The answer is ready only when every feature is present. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `subsystem`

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

This is the first place to look when something goes wrong. Narrow
with '\| limit source \<name\>' or '\| limit operation \<id\>', and bound output with
'\| first \<N\>'.

Mode: read-only | Wire: `ze-cmd:show-errors`
Usage: `show errors`
Answer shape: `tab`
Column orders: `raised`, `severity`, `source`, `code`, `subject`, `message`, `fix`, `operation-id`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `first` `<value>` -- Limit returned errors to the newest N entries
- `limit` `<source|operation>` `<value>` -- Filter errors by source subsystem or operation ID

### `show event delivery`

One block per peer, one row per \`bus\` delivery participant on it: the
event types that participant is fed, and the message types it may send
toward that peer. A token the event registry does not know is listed
as unresolved and carries no edge. Answer to 'why does my program
see nothing from this peer'.

Mode: read-only | Wire: `ze-cmd:show-event-delivery`
Usage: `show event delivery`
Answer shape: `doc`
Column orders: `edges`, `peers`, `count`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show event list`

Shows event name, category, and payload structure. Use this to discover what
events are available before subscribing.

Mode: read-only | Wire: `ze-meta:bgp-event-list`
Usage: `show event list`
Answer shape: `doc`
Column orders: `events`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show event namespaces`

Counts the events the ring of recent events holds now, by namespace.
A full ring drops its oldest event for each new one, so a count is not a total since the
daemon started, and a namespace with no event left in the ring is absent.

Mode: read-only | Wire: `ze-cmd:show-event-namespaces`
Usage: `show event namespaces`
Answer shape: `tab`
Column orders: `namespace`, `count`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show event recent`

Each event includes timestamp, namespace, and event-type, plus source,
subject, and direction when present. Narrow with '\| limit namespace \<name\>' or
'\| limit operation \<id\>', and bound output with '\| first \<N\>'. Useful for
reconstructing what happened before an incident.

Mode: read-only | Wire: `ze-cmd:show-event-recent`
Usage: `show event recent`
Answer shape: `tab`
Column orders: `timestamp`, `namespace`, `event-type`, `source`, `subject`, `direction`, `operation-id`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `first` `<value>` -- Limit returned events to the newest N records
- `limit` `<namespace|operation>` `<value>` -- Filter recent events by namespace or operation ID

### `show exabgp migration config`

Convert an ExaBGP configuration with the existing ExaBGP parser,
migration and serializer. The default diagnostic name is supplied.conf.

Mode: read-only, offline | Wire: `ze-exabgp:show-exabgp-migration-config`
Usage: `show exabgp migration config <content> [name <name>] [dry-run]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | ExaBGP input bytes in padded base64, at most 195,840 bytes. | ExaBGP source bytes in padded base64, bounded to 195,840 decoded bytes. Content is withheld from command history and accounting. No file is opened or written. |
| `name` | `string` |  |  | Filename label for diagnostics; no file is opened. | Optional filename label without a directory or control characters. Used only in diagnostics; it never selects a daemon file. |
| `dry-run` | `flag` |  |  | Preview conversion diagnostics without returning converted bytes. | Run the conversion and retain its warnings and process information, but answer no converted bytes, matching a standalone configuration conversion preview. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show exabgp migration environment`

Parse, validate and map an ExaBGP INI environment file to Ze
configuration. Values are returned, never installed in the daemon environment.
The default diagnostic name is supplied.env.

Mode: read-only, offline | Wire: `ze-exabgp:show-exabgp-migration-environment`
Usage: `show exabgp migration environment <content> [name <name>] [dry-run]`
Answer shape: `blob`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `content` | `string` | yes |  | ExaBGP input bytes in padded base64, at most 195,840 bytes. | ExaBGP source bytes in padded base64, bounded to 195,840 decoded bytes. Content is withheld from command history and accounting. No file is opened or written. |
| `name` | `string` |  |  | Filename label for diagnostics; no file is opened. | Optional filename label without a directory or control characters. Used only in diagnostics; it never selects a daemon file. |
| `dry-run` | `flag` |  |  | Report the unsupported dry-run choice and return the conversion. | Retain the standalone environment conversion behavior: report that dry-run is not supported for environment conversion and still return the converted bytes. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show fib dummy`

Lists every best route the system RIB selected and handed to fib-dummy. Each
row is held in memory only and written to no forwarding table, so every row carries
programmed=no. The counters view (\| counters) reads the held-route and label-refusal
counters. Named-table static routes, policy routing, the IPsec tunnel-source guard and
interface addresses are outside the system RIB, and fib-dummy leaves them untouched. The
command takes no argument: a word typed after it is refused, except counters, which runs
that view.

Mode: read-only | Wire: `ze-fib:show-fib-dummy`
Usage: `show fib dummy`
Answer shape: `tab`
Address fields: `prefix`, `next-hop`
Column orders: `table`, `prefix`, `protocol`, `route-type`, `next-hop`, `interface`, `paths`, `programmed`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `counters` -- Show the route and label counters fib-dummy holds and programs nowhere

### `show fib kernel`

Lists the routes fib-kernel programmed into the Linux forwarding table, each
with its prefix, table and next hop. A prefix that is in two tables has two rows. The
command takes no argument: a word typed after it is refused.

Mode: read-only | Wire: `ze-fib:show-fib-kernel`
Usage: `show fib kernel`
Answer shape: `tab`
Address fields: `prefix`, `next-hop`
Column orders: `prefix`, `table-id`, `next-hop`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show fib p4`

Lists the routes fib-p4 installed, each with its prefix and next hop. The
command takes no argument: a word typed after it is refused.

Mode: read-only | Wire: `ze-fib:show-fib-p4`
Usage: `show fib p4`
Answer shape: `tab`
Address fields: `prefix`, `next-hop`
Column orders: `prefix`, `next-hop`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show fib vpp`

Lists the routes fib-vpp programmed into the VPP forwarding table, each with
its prefix, its next hop, its VPP table, and mpls when it carries MPLS labels. A route VPP
did not take is listed too, with skipped, and skip-reason says why. The command takes no
argument: a word typed after it is refused.

Mode: read-only | Wire: `ze-fib:show-fib-vpp`
Usage: `show fib vpp`
Answer shape: `tab`
Address fields: `prefix`, `next-hop`
Column orders: `prefix`, `next-hop`, `table-id`, `mpls`, `skipped`, `skip-reason`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show firewall group`

Bare output lists all known groups. Pipe through
'\| limit name \<group\>' to show the set elements of one group. Reads from the
last applied config, not the kernel.

Mode: read-only | Wire: `ze-firewall:show-group`
Usage: `show firewall group`
Answer shape: `tab`
Column orders: `name`, `tables`, `members`

**Requires backend:** `kernel`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Show the set elements of one firewall group

### `show firewall irr`

Lists each configured reference with the stored
copy the firewall enforces for it: its status, prefix counts, server,
generation, check and refresh times. Use this to confirm that IRR prefix-lists
are stored and current before committing firewall config.

Mode: read-only | Wire: `ze-firewall:show-irr-status`
Usage: `show firewall irr`
Answer shape: `tab`
Column orders: `name`, `type`, `status`, `ipv4-count`, `ipv6-count`, `as-set`, `server`, `generation`, `refreshed-at`, `data-age-seconds`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `prefix`

### `show firewall irr prefix`

Without a pipe filter, lists all IPv4 and IPv6 prefixes the
firewall enforces for every configured reference. Narrow to one ASN or AS-SET with
'show firewall irr prefix \| limit name \<asn-or-as-set\>'.

Mode: read-only | Wire: `ze-firewall:show-irr-prefix`
Usage: `show firewall irr prefix`
Answer shape: `tab`
Address fields: `ipv4`, `ipv6`
Column orders: `name`, `as-set`, `ipv4`, `ipv6`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Narrow enforced prefixes by ASN or AS-SET name

### `show firewall ruleset`

Joins applied desired state with kernel counters from
the kernel backend. Without a pipe filter, returns every applied table. Narrow
to one table with 'show firewall ruleset \| limit name \<name\>' (the bare table
name without the ze\_ backend prefix).

Mode: read-only | Wire: `ze-firewall:show-ruleset`
Usage: `show firewall ruleset`
Answer shape: `tab`
Column orders: `table`, `family`, `chains`, `sets`

**Requires backend:** `kernel`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Narrow firewall rulesets by table name

### `show firewall trace`

Evaluates a synthetic packet against the last applied
firewall tables without sending traffic or mutating dataplane state. Works across
all firewall backends and returns per-term match steps, actions, and final verdict.

Mode: read-only | Wire: `ze-firewall:show-trace`
Usage: `show firewall trace <table> [chain <chain>] [protocol <tcp|udp|icmp|icmpv6>] [source-address <source-address>] [destination-address <destination-address>] [source-port <source-port>] [destination-port <destination-port>] [input-interface <input-interface>] [output-interface <output-interface>] [connection-state <new|established|related|invalid>]`
Answer shape: `doc`
Column orders: `table`, `family`, `chain`, `verdict`, `matched-chain`, `matched-term`, `default-policy`, `incomplete`, `steps`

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

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show fleet`

Reports whether this device is managed and frozen, the hub its
configuration declares, the hash of the last configuration the hub
gave it (the baseline), the hash of the configuration it runs, and
whether the two differ. It reads the store and changes nothing, so
ze show fleet answers with no daemon too, and the answer says
whether a running daemon gave it. Use \| status for the full status
document or \| summary for a compact overview.

Mode: read-only, offline | Wire: `ze-managed:show-fleet`
Usage: `show fleet`
Answer shape: `doc`
Column orders: `managed`, `frozen`, `hub-declared`, `hub-name`, `hub-address`, `baseline-recorded`, `baseline-hash`, `active-recorded`, `active-hash`, `diverged`, `daemon-answered`, `client`, `connection`, `holding`, `held-by-hub`, `revert-offered`, `chain-hash`, `chain-state`, `last-resync`, `relay-grant`, `relay-profile`, `relay-held`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show full local fleet status document
- `summary` -- Show compact local fleet status overview

**Subcommands:** `alarm`, `audit`, `device`, `devices`, `divergence`, `health`, `sample`, `task`

### `show fleet alarm`

Show open hub-derived fleet alarms across authorized managed devices, including occurrence identity, severity, subject, opening time, authorized totals, and continuation paging. Narrow or page with \| limit severity/kind/device/hidden/cursor and \| first \<N\>.

Mode: read-only | Wire: `ze-managed:show-fleet-alarm`
Usage: `show fleet alarm`
Answer shape: `tab`
Column orders: `total`, `counts`, `has-more`, `cursor`, `snapshot-id`, `degraded`, `degraded-reason`, `alarms`; `id`, `kind`, `severity`, `scope`, `device`, `subject`, `summary`, `detail`, `since`, `hidden-behind`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `first` `<value>` -- Limit open alarms returned per page (1 to 1024)
- `limit` `<cursor|device|hidden|kind|severity>` `<value>` -- Narrow open alarms by cursor, device, hidden, kind, or severity

**Subcommands:** `history`

### `show fleet alarm history`

Show one managed device's retained alarm openings and clearings over the hub retention period, with earliest retained time, truncation status, and continuation paging. Select the device with \| limit name \<name\> and page with \| first \<N\> and \| limit cursor \<token\>.

Mode: read-only | Wire: `ze-managed:show-fleet-alarm-history`
Usage: `show fleet alarm history`
Answer shape: `tab`
Column orders: `device`, `total`, `has-more`, `cursor`, `snapshot-id`, `retained-since`, `truncated`, `degraded`, `degraded-reason`, `events`; `id`, `kind`, `severity`, `scope`, `device`, `subject`, `summary`, `detail`, `opened`, `cleared`, `cleared-at`, `hidden`, `hidden-behind`, `hidden-unknown`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `first` `<value>` -- Limit history events returned per page (1 to 512)
- `limit` `<name|cursor>` `<value>` -- Select one managed device by name or continue from a page cursor

### `show fleet audit`

Show centralized hub-side fleet audit entries newest first across authorized managed devices. Narrow entries with \| limit actor/device/outcome/since/task/type/until, page with \| first \<N\> and \| limit cursor \<cursor\>, and count every match with \| count.

Mode: read-only | Wire: `ze-managed:show-fleet-audit`
Usage: `show fleet audit`
Answer shape: `tab`
Column orders: `has-more`, `cursor`, `entries`; `seq`, `event-time`, `receipt-time`, `type`, `device`, `actor`, `surface`, `outcome`, `version`, `previous-version`, `diagnostic-code`, `summary`, `metadata`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `count` -- Count every matching fleet audit entry, not one page of them
- `first` `<value>` -- Limit fleet audit entries returned per page (1 to 1000)
- `limit` `<actor|cursor|device|outcome|since|task|type|until>` `<value>` -- Narrow fleet audit entries by actor, cursor, device, outcome, since, type, or until

### `show fleet device`

Show one managed device's connection and configuration history on this hub. Narrow to a device with \| limit name \<name\>.

Mode: read-only | Wire: `ze-managed:fleet-device`
Usage: `show fleet device`
Answer shape: `doc`
Address fields: `source-address`
Column orders: `name`, `connected`, `config-state`, `labels`, `hub-version`, `device-version`, `running-version`, `last-fetch`, `last-fetch-result`, `connected-since`, `last-seen`, `source-address`, `ever-connected`, `diverged`, `removed`, `unreadable`, `relay-grant`, `relay-profile`, `first-connected`, `last-ack`, `ack-version`, `ack-result`, `ack-error`, `last-fetch-error`, `persisted`, `removed-at`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one managed device by name

**Subcommands:** `health`, `inventory`

### `show fleet device health`

List the latest component health that each managed device reported, one row for each device you may read, with its overall status and per-component results, and status not-reported when the hub received none. A device the hub only remembers is marked removed. Narrow to one device with \| limit name \<name\>.

Mode: read-only | Wire: `ze-managed:fleet-device-health`
Usage: `show fleet device health`
Answer shape: `tab`
Column orders: `name`, `connected`, `reported`, `status`, `received-at`, `checked-at`, `components`, `removed`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one managed device by name

### `show fleet device inventory`

List the latest hardware and software inventory that each managed device reported, one row for each device you may read, with status not-reported when the hub received none. A device the hub only remembers is marked removed. Narrow to one device with \| limit name \<name\>.

Mode: read-only | Wire: `ze-managed:fleet-device-inventory`
Usage: `show fleet device inventory`
Answer shape: `tab`
Column orders: `name`, `connected`, `reported`, `status`, `received-at`, `collected-at`, `software-version`, `model`, `serial`, `cpu`, `nic`, `memory`, `storage`, `dmi`, `removed`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one managed device by name

### `show fleet devices`

List the devices this hub declares or remembers.

Mode: read-only | Wire: `ze-managed:fleet-devices`
Usage: `show fleet devices`
Answer shape: `tab`
Address fields: `source-address`
Column orders: `name`, `connected`, `config-state`, `labels`, `hub-version`, `device-version`, `running-version`, `last-fetch`, `last-fetch-result`, `connected-since`, `last-seen`, `source-address`, `ever-connected`, `diverged`, `removed`, `unreadable`, `relay-grant`, `relay-profile`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `label` `<value>` -- Select devices with a key=value label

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

Show the latest metric observations reported by authorized managed devices, with hub receipt time, age, availability status, and registered figures. Narrow, rank, or fold observations with \| limit device/label/figure/rank and \| reduce.

Mode: read-only | Wire: `ze-managed:show-fleet-sample-latest`
Usage: `show fleet sample latest`
Answer shape: `tab`
Column orders: `device`, `status`, `connected`, `declared`, `has-report`, `received-at`, `age-seconds`, `device-time`, `labels`, `figures`, `unsupported`; `figure`, `unit`, `aggregation`, `value`, `ratio`, `contributors`, `missing`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `<device|figure|label|rank>` `<value>` -- Narrow or rank latest observations by device, figure, label, or rank
- `reduce` -- Fold selected observations across matching devices

### `show fleet sample series`

Show dual-resolution metric history series across authorized managed devices over a half-open UTC time range, preserving offline gaps, bucket coverage, weighted set sums, whole-period/part-period counts, and exact aligned peaks. Narrow or fold observations with \| limit declared/device/figure/from/label/label-absent/until/version, \| reduce, and \| points \<N\>. On \| reduce, periods are widened to whole UTC sampling slots (using the longest interval in range across the 1-day seam) and points is a ceiling; sums and ratios forgive one missed slot of K active slots and weight fewer by k/K, max is omitted whenever any active minute lacks a contributor, and whole-period counts devices present in at least S-1 of S slots including empty ones. What stays inexact: partial or missing devices can lower totals, one forgiven slot can raise a total, and jitter near slot edges can leave two missed slots. Known limits L-1..L-6: L-1 a device whose config fetch fails after interval shrink keeps sending at its old rate and reads low with partial marks until updated; L-2 turning sampling off after hourly samples can cut the first/last period inside an hourly slot; L-3 single-slot periods cannot forgive a missed slot; L-4 long-offline, silent, or newly added declared devices keep the partial mark active; L-5 a range spanning a lowered hourly interval uses hourly slots and can mask outages under three hours; L-6 samples from before upgrading lack saved earlier intervals and can read low with partial marks until they expire.

Mode: read-only | Wire: `ze-managed:show-fleet-sample-series`
Usage: `show fleet sample series`
Answer shape: `tab`
Column orders: `device`, `figure`, `unit`, `resolution`, `start`, `end`, `value`, `sum`, `max`, `ratio`, `count`, `observed-minutes`, `total-minutes`, `coverage`, `gap`, `contributors`, `missing`, `whole-period`, `part-period`, `labels`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `<declared|device|figure|from|label|label-absent|until|version>` `<value>` -- Narrow series observations by declared, device, figure, from, label, label-absent, until, or version
- `points` `<value>` -- Ceiling on output points (1 to 2112): set periods widen to whole UTC sampling slots using the longest interval in range across the 1-day seam, and single-device native slots group by equal time windows across the seam
- `reduce` -- Fold matching devices per figure across whole UTC sampling slots: sums and ratios weight contributors by k/K when missing more than one of K active slots, max is omitted if any active minute lacks a contributor, whole-period/part-period count contributors against all S period slots (including empty ones), and partial or missing devices mean totals can read low

### `show fleet sample storage`

Show metric history storage usage, configured and effective retention, budget caps, capacity pressure, checkpoint health, and per-device byte usage. The whole-hub field says whether the totals are of the whole hub or only of the devices the caller may read; the hub budget, capacity pressure and checkpoint health are given only for the whole hub.

Mode: read-only | Wire: `ze-managed:show-fleet-sample-storage`
Usage: `show fleet sample storage`
Answer shape: `doc`
Column orders: `whole-hub`, `interval-seconds`, `configured-retention-days`, `effective-retention-seconds`, `used-bytes`, `hub-budget-bytes`, `device-budget-bytes`, `capacity-pressure`, `oldest-sample`, `device-count`, `last-checkpoint-at`, `last-checkpoint-age-seconds`, `checkpoint-failed`, `last-checkpoint-error`, `corrupt-shards`, `rejected-reports`, `rate-limited-reports`, `devices`; `device`, `used-bytes`, `latest-bytes`, `shard-bytes`, `oldest-sample`, `newest-sample`, `capacity-pressure`, `effective-retention-seconds`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show fleet task`

Show hub fleet tasks newest first across authorized managed devices, with per-state counts and progress, or select one task to inspect per-device targets, bounded answers, writers, and audit links. Narrow tasks with \| limit actor/device/id/kind/state and page a task's targets with \| limit cursor \<token\>.

Mode: read-only | Wire: `ze-managed:show-fleet-task`
Usage: `show fleet task`
Answer shape: `tab`
Column orders: `total`, `running`, `counts`, `truncated`, `degraded`, `degraded-reason`, `tasks`; `id`, `kind`, `kind-label`, `state`, `actor`, `node`, `summary`, `reason`, `tool-id`, `command`, `command-note`, `label-masked`, `label-truncated`, `can-cancel`, `can-retry`, `devices`, `retry-of`, `partial`, `queued`, `counts`, `started-at`, `updated-at`, `ended-at`, `not-saved`; `id`, `kind`, `kind-label`, `state`, `actor`, `node`, `summary`, `reason`, `tool-id`, `command`, `command-note`, `label-masked`, `label-truncated`, `can-cancel`, `can-retry`, `devices`, `retry-of`, `partial`, `queued`, `counts`, `started-at`, `updated-at`, `ended-at`, `not-saved`, `truncated`, `degraded`, `degraded-reason`, `results-total`, `has-more`, `cursor`, `results`; `device`, `state`, `reason`, `answer`, `answer-note`, `answer-truncated`, `answer-dropped`, `wanted-version`, `ack-version`, `writer`, `replaced-by-task`, `duration-ms`, `started-at`, `updated-at`, `ended-at`, `not-saved`, `audit-ids`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `<actor|cursor|device|id|kind|state>` `<value>` -- Narrow fleet tasks by actor, cursor, device, id, kind, or state

### `show flow export`

Lists configured collectors wrapped in a collectors array. Narrow to one
collector with '\| limit name \<name\>'. Returns not-configured when no exporter is active.

Mode: read-only | Wire: `ze-flowexport:show-flow-export`
Usage: `show flow export`
Answer shape: `tab`
Address fields: `address`
Column orders: `name`, `protocol`, `address`, `port`, `datagrams-sent`, `bytes-sent`, `errors`, `sequence`, `last-export-time`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Narrow flow-export collectors by collector name

### `show flow recent`

Returns recent conntrack flow records from the bounded recent-flow ring
wrapped in a flows array (oldest to newest, up to the configured recent-flow-ring
capacity). Narrow by destination prefix or address with '\| limit dst \<prefix\>'.
The ring is fed only while conntrack export is enabled; the filter is by
destination prefix (conntrack is host-global and carries no ingress interface).

Mode: read-only | Wire: `ze-flowexport:show-flow-recent`
Usage: `show flow recent`
Answer shape: `tab`
Address fields: `src-addr`, `dst-addr`
Column orders: `src-addr`, `dst-addr`, `protocol`, `src-port`, `dst-port`, `packets`, `bytes`, `tcp-state`, `src-as`, `dst-as`, `first-ms`, `last-ms`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `dst` `<value>` -- Narrow recent flows by destination prefix or address

### `show geodns`

Returns whether the server is enabled, the bind addresses and
port, and the client-IP source mode. It also returns the zones, the nameserver,
host-set and source counts, and the current SOA serial.

Mode: read-only | Wire: `ze-geodns:show-geodns`
Usage: `show geodns`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show gnmi`

Returns listen address, TLS details, authentication mode, and the number of
active streaming subscribers.

Mode: read-only | Wire: `ze-gnmi:show-gnmi`
Usage: `show gnmi`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show health`

Returns per-component health (bgp, fib, iface, plugins, l2tp, etc.)
plus an overall status. Each component reports healthy, degraded, or
unhealthy with a reason. Start here when troubleshooting.
This runs a probe NOW and reports what the daemon is doing at this
moment. 'show plugin list' answers the other question, by replaying the setup
outcome each plugin recorded once, before main(), when it set itself up.

Mode: read-only | Wire: `ze-cmd:show-health`
Usage: `show health`
Answer shape: `tab`
Column orders: `name`, `status`, `reason`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show host`

Returns the host hardware inventory as one structured tree. Bare 'show host' returns the fast overview (host, platform, kernel, cpu, memory); use '\| recursive' or '\| depth 2' to expand every section, '\| status' or '\| summary' for compact views, or a branch pipe ('\| cpu', '\| nics', '\| memory', '\| storage', '\| thermal', '\| dmi', '\| kernel', '\| platform', '\| get \<section\>') to collect one section lazily. 'show host trend' lists the host resources the daemon watches for growth that ends in exhaustion.

Mode: read-only | Wire: `ze-host:show-all`
Usage: `show host`
Answer shape: `doc`
Column orders: `host`, `platform`, `kernel`, `cpu`, `memory`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Named chains:
- `cpu` -- Show CPU topology, frequencies, and flags (`get cpu`)
- `dmi` -- Show SMBIOS/DMI system, board, and BIOS identity (`get dmi`)
- `kernel` -- Show running kernel release, cmdline, and flags (`get kernel`)
- `memory` -- Show installed memory, hugepages, and ECC health (`get memory`)
- `nics` -- Show physical NICs, drivers, and link speed (`get nics`)
- `platform` -- Show runtime platform type and capabilities (`get platform`)
- `storage` -- Show block devices, transport, and SMART status (`get storage`)
- `thermal` -- Show temperature sensors and throttle counters (`get thermal`)

Command-specific:
- `status` -- Show host health, platform, and memory status
- `summary` -- Show compact host overview
- `get` `<value>` -- Extract a single hardware section or nested field lazily
- `depth` `<value>` -- Expand hardware inventory sections up to depth N
- `recursive` -- Collect and expand every hardware inventory section

**Subcommands:** `trend`

### `show host trend`

Lists every host resource rule the daemon's trend monitor runs, such as
kernel-memory. Each entry gives the rule's state (not-present, warming-up,
quiet, confirming, active or unreadable), its level and limit with their unit,
how long it has been observed, the growth over the window it judged, and the
projected time to exhaustion when one exists. An active rule also carries the
warning it raised. The trend monitor runs only inside the daemon, so this
command needs a running daemon. It is not part of 'show host'.

Mode: read-only | Wire: `ze-host:show-trend`
Usage: `show host trend`
Answer shape: `tab`
Column orders: `name`, `state`, `level`, `limit`, `unit`, `growth`, `exhaustion-seconds`, `observed-seconds`, `growth-window-seconds`, `warning`, `failure-source`, `failure-cause`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show interface`

Without pipes, returns all interfaces in a named envelope.
Narrow with '\| limit name \<name\>' or '\| limit type \<type\>', project compact
views with '\| summary', '\| status', '\| errors', or '\| counters', and expand
full detail with '\| extensive' or '\| recursive'. Subcommands: rate, scan,
pppoe-client, delegated-prefix.

Mode: read-only, offline | Wire: `ze-iface:show-interface`
Usage: `show interface`
Answer shape: `tab`
Address fields: `address`
Column orders: `name`, `state`, `type`, `mtu`, `mac-address`, `addresses`, `alias`, `index`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show interface operational status summary
- `summary` -- Show compact one-line summary per interface
- `recursive` -- Expand all nested interface fields without depth limit
- `counters` -- Show interface Rx and Tx counters
- `errors` -- Show interfaces with non-zero error or drop counters
- `extensive` -- Show full detail including stats and QoS maps
- `limit` `<name|type>` `<value>` -- Narrow interfaces by name or type

**Subcommands:** `delegated-prefix`, `pppoe-client`, `rate`, `scan`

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
Answer shape: `tab`
Address fields: `address`, `prefix`, `delegated`
Column orders: `interface`, `unit`, `source`, `subnet-id`, `state`, `device`, `address`, `prefix`, `delegated`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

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
Answer shape: `tab`
Address fields: `local-ip`, `peer-ip`
Column orders: `name`, `state`, `source-interface`, `ppp-interface`, `session-id`, `local-ip`, `peer-ip`, `uptime`, `dns-servers`, `delegated-prefixes`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show interface rate`

Returns rx/tx bytes and packets per second. Narrow to
one interface with '\| limit name \<name\>'. Requires the rate tracker. For
continuous monitoring, use 'monitor interface rate' instead.

Mode: read-only | Wire: `ze-iface:show-interface-rate`
Usage: `show interface rate`
Answer shape: `tab`
Column orders: `name`, `rx-bps`, `tx-bps`, `rx-pps`, `tx-pps`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Narrow interface rates by interface name

### `show interface scan`

Returns name, Ze type (ethernet, bridge, vxlan, etc.),
and MAC for each interface found. Pipe to table, yaml, or json for different
views. Use it during initial setup to see what the box has.

Mode: read-only | Wire: `ze-iface:show-interface-scan`
Usage: `show interface scan`
Answer shape: `tab`
Column orders: `name`, `type`, `mac-address`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show irr`

One row per stored AS-SET: the server it came from, the prefix
counts, when the server last answered, when the next refresh is due, and the
consumers that enforce it. With refresh-interval 0 the schedule reads manual.

Mode: read-only | Wire: `ze-irr:show-irr`
Usage: `show irr`
Answer shape: `tab`
Column orders: `as-set`, `server`, `status`, `ipv4-count`, `ipv6-count`, `refreshed-at`, `checked-at`, `stale-since`, `next-refresh`, `generation`, `consumers`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show isis`

Returns an IS-IS speaker overview (System ID, level, NETs, metric style,
overload state, and counts of circuits, adjacencies, LSPs, routes, and SPF runs). Use \| status
or \| summary for focused views, or the subcommands for neighbors, database,
interfaces, hostnames, and SPF history.

Mode: read-only | Wire: `ze-isis:show-isis`
Usage: `show isis`
Answer shape: `doc`
Column orders: `configured`, `system-id`, `hostname`, `level`, `metric-style`, `overload`, `draining`, `interfaces-total`, `interfaces-active`, `adjacencies-total`, `adjacencies-up`, `lsps-l1`, `lsps-l2`, `routes-ipv4`, `routes-ipv6`, `spf-runs`, `nets`, `lsp-lifetime`, `lsp-refresh-interval`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show IS-IS health and operational status
- `summary` -- Show compact IS-IS overview and totals

**Examples:**
- `show isis` -- Show IS-IS speaker overview
- `show isis | status` -- Show IS-IS operational health
- `show isis | summary` -- Show compact IS-IS totals

**Subcommands:** `database`, `hostname`, `interface`, `neighbor`, `spf-log`

### `show isis database`

Lists each LSP with its LSP ID, sequence number, remaining lifetime, checksum,
and overload bit, across Level-1 and Level-2, wrapped in an lsps array. The own field is true on the
LSPs this node originated and false on the LSPs it learned from a neighbor.
Use \| depth 2 or \| recursive to expand decoded TLVs.

Mode: read-only | Wire: `ze-isis:show-database`
Usage: `show isis database`
Answer shape: `tab`
Column orders: `lsp-id`, `level`, `sequence`, `lifetime`, `checksum`, `overload`, `own`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show LSDB health rollups and LSP rows
- `summary` -- Show compact LSDB counts by level and state
- `depth` `<value>` -- Expand LSP decoded TLVs at depth 2 or greater
- `recursive` -- Expand all LSPs with decoded TLVs
- `limit` `lsp-id` `<value>` -- Show one LSP ID across both IS-IS levels

**Examples:**
- `show isis database` -- Show IS-IS link-state database headers
- `show isis database | depth 2` -- Show IS-IS LSPs with decoded TLVs
- `show isis database | recursive` -- Show full IS-IS LSPs and decoded TLVs
- `show isis database | summary` -- Show LSDB counts by level and state

### `show isis hostname`

Maps each System ID to the hostname it advertises in TLV 137, wrapped in a
hostnames array.

Mode: read-only | Wire: `ze-isis:show-hostname`
Usage: `show isis hostname`
Answer shape: `tab`
Column orders: `system-id`, `hostname`, `level`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show dynamic hostname counts and rows
- `summary` -- Show compact dynamic hostname counts

**Examples:**
- `show isis hostname` -- Show System ID to hostname mappings
- `show isis hostname | summary` -- Show dynamic hostname counts

### `show isis interface`

Returns level, circuit type, metric, hello interval, hold multiplier, passive
flag, DIS state, and the count of Up adjacencies per configured circuit, wrapped in an
interfaces array.

Mode: read-only | Wire: `ze-isis:show-interface`
Usage: `show isis interface`
Answer shape: `tab`
Column orders: `name`, `level`, `circuit-type`, `metric`, `adjacencies-up`, `passive`, `hello-interval`, `hold-multiplier`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show IS-IS circuit health rollups and rows
- `summary` -- Show compact IS-IS circuit counts
- `limit` `name` `<value>` -- Show one IS-IS interface by name

**Examples:**
- `show isis interface` -- Show all IS-IS-enabled circuits
- `show isis interface | summary` -- Show IS-IS circuit totals

### `show isis neighbor`

Returns the neighbor System ID, interface, level, adjacency state, and hold
time for each IS-IS neighbor across every live circuit, wrapped in a neighbors array. Use
\| status or \| summary for adjacency rollups.

Mode: read-only | Wire: `ze-isis:show-neighbor`
Usage: `show isis neighbor`
Answer shape: `tab`
Address fields: `ipv4`, `ipv6`
Column orders: `system-id`, `interface`, `level`, `state`, `ipv4`, `ipv6`, `hold-time`, `hold-expiry-unix`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show IS-IS neighbor health rollups and rows
- `summary` -- Show IS-IS neighbor counts by level and state
- `limit` `system-id` `<value>` -- Show adjacencies with one IS-IS system ID

**Examples:**
- `show isis neighbor` -- Show all IS-IS neighbor adjacencies
- `show isis neighbor | status` -- Show neighbor health rollups and rows
- `show isis neighbor | summary` -- Show neighbor counts

### `show isis spf-log`

Returns the most recent SPF runs with their timestamp, level, trigger,
duration, and node count, newest first, from a bounded history, wrapped in an entries
array.

Mode: read-only | Wire: `ze-isis:show-spf-log`
Usage: `show isis spf-log`
Answer shape: `tab`
Column orders: `time-unix`, `level`, `trigger`, `nodes`, `duration-seconds`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show SPF run totals and log entries
- `summary` -- Show compact SPF run counts by level

**Examples:**
- `show isis spf-log` -- Show recent IS-IS SPF runs
- `show isis spf-log | summary` -- Show SPF run totals by level

### `show l2tp`

Without a subcommand, shows a summary of tunnels and
sessions. Pipe to '\| statistics' for aggregate L2TP protocol counters.

Mode: read-only | Wire: `ze-l2tp:summary`
Usage: `show l2tp`
Answer shape: `doc`
Column orders: `tunnel-count`, `session-count`, `listener-count`, `captured-at`, `tunnels-active`, `sessions-active`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `statistics` -- Show aggregate L2TP protocol counters

**Subcommands:** `config`, `cqm`, `echo`, `health`, `listeners`, `observer`, `pool`, `reliable`, `session`, `shaper`, `tunnel`

### `show l2tp config`

Returns the effective config after defaults and
overrides. Confirms what the daemon uses.

Mode: read-only | Wire: `ze-l2tp:config`
Usage: `show l2tp config`
Answer shape: `doc`
Address fields: `listeners`
Column orders: `enabled`, `max-tunnels`, `max-sessions`, `auth-method`, `mru`, `authentication-allow`, `allow-no-auth`, `hello-interval`, `hello-retries`, `shared-secret`, `listeners`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp cqm`

Without a pipe, summarizes every tracked login. Narrow with
'\| limit login \<login\>' for the latency buckets of one subscriber. Use it to
diagnose a poor subscriber experience.

Mode: read-only | Wire: `ze-l2tp:cqm`
Usage: `show l2tp cqm`
Answer shape: `tab`
Column orders: `login`, `last-state`, `echo-count`, `avg-rtt-ms`, `bucket-count`, `start`, `state`, `min-rtt-ms`, `max-rtt-ms`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `login` `<value>` -- Narrow L2TP line-quality output by subscriber login

### `show l2tp echo`

Returns echo request and reply counters and round-trip
times for the subscriber selected with '\| limit login \<login\>'. Rising loss or
high RTT indicates a degraded line.

Mode: read-only | Wire: `ze-l2tp:echo`
Usage: `show l2tp echo`
Answer shape: `doc`
Column orders: `login`, `bucket-state`, `last-rtt-ms`, `echo-interval`, `loss-ratio`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `login` `<value>` -- Narrow L2TP line-quality output by subscriber login

### `show l2tp health`

Sorts sessions by echo loss ratio (worst first). Shows
subscriber login, session state, loss ratio, echo count, average RTT, and CQM
bucket count. The loss counts the echoes due so far in the current 100-second
bucket, or since the login reconnected when that bucket had already ended. A
login with none due yet, or whose peer rejects Echo-Request, has no loss ratio
and comes last. Reports how many sessions are degraded.

Mode: read-only | Wire: `ze-l2tp:show-health`
Usage: `show l2tp health`
Answer shape: `tab`
Column orders: `login`, `last-state`, `loss-ratio`, `echo-count`, `avg-rtt-ms`, `bucket-count`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp listeners`

Lists each bound address, port, and the number of
tunnels on it.

Mode: read-only | Wire: `ze-l2tp:listeners`
Usage: `show l2tp listeners`
Answer shape: `tab`
Address fields: `address`
Column orders: `name`, `address`, `port`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp observer`

Returns the summary of all current event rings when run bare, or
the bounded event ring of one captured original when narrowed with '\| limit id \<id\>'
and optional tunnel-id/listener qualifiers.

Mode: read-only | Wire: `ze-l2tp:observer`
Usage: `show l2tp observer [tunnel-id <tunnel-id>] [listener <listener>] [expected-id <expected-id>]`
Answer shape: `tab`
Column orders: `session-id`, `tunnel-id`, `subscriber-id`, `event-count`, `last-event-type`, `last-event-time`, `timestamp`, `type`, `rtt-ms`, `actor`, `reason`, `cause`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `tunnel-id` | `string` |  |  | Original local tunnel ID. | Restrict selection to the local tunnel carrying the original session. A session ID shared by several tunnels requires this qualifier. |
| `listener` | `string` |  |  | Configured listener name or bound IP:port. | Configured listener name or bound IP:port from the listener inventory. Equal session and tunnel IDs on different listeners require this qualifier. |
| `expected-id` | `string` |  |  | Require the displayed immutable session reference. | Require the displayed immutable original reference. An ended original refuses instead of selecting a replacement with the same numeric IDs. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `id` `<value>` -- Narrow L2TP display output by local tunnel or session ID

### `show l2tp pool`

Shows the IPv4 and IPv6 subscriber address pools and what each has allocated.
The command takes no argument: a word typed after it is refused.

Mode: read-only | Wire: `ze-l2tp:pool-show`
Usage: `show l2tp pool`
Answer shape: `doc`
Address fields: `gateway`, `range-start`, `range-end`, `dns-primary`, `dns-secondary`, `address`, `block`
Column orders: `gateway`, `range-start`, `range-end`, `total`, `allocated`, `available`, `dns-primary`, `dns-secondary`, `sessions`, `ipv6-pd`, `named-pools`, `named-ipv6-pools`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp reliable`

Returns send and receive sequence numbers, window size,
and retransmit queue depth for the tunnel selected with '\| limit id \<id\>'.
Check here when tunnel control messages stop moving.

Mode: read-only | Wire: `ze-l2tp:reliable`
Usage: `show l2tp reliable`
Answer shape: `doc`
Column orders: `tunnel-id`, `ns`, `nr`, `peer-nr`, `outstanding`, `retransmit-count`, `cwnd`, `ssthresh`, `peer-rws`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `id` `<value>` -- Narrow L2TP display output by local tunnel or session ID

### `show l2tp session`

Without a pipe, one row per session, flattened across tunnels:
local/remote ID, parent tunnel, subscriber login, and uptime. Capture one
original by session ID with '\| limit id \<id\>', adding tunnel-id, listener, or
expected-id qualifiers when the ID is shared, for its PPP state and assigned
addresses.

Mode: read-only | Wire: `ze-l2tp:session`
Usage: `show l2tp session [tunnel-id <tunnel-id>] [listener <listener>] [expected-id <expected-id>]`
Answer shape: `tab`
Address fields: `assigned-addr`, `listener`
Column orders: `local-sid`, `remote-sid`, `tunnel-local-tid`, `state`, `username`, `assigned-addr`, `family`, `mru`, `mtu`, `auth-method`, `proxy-lcp`, `listener`, `subscriber-id`, `created-at`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `tunnel-id` | `string` |  |  | Original local tunnel ID. | Restrict selection to the local tunnel carrying the original session. A session ID shared by several tunnels requires this qualifier. |
| `listener` | `string` |  |  | Configured listener name or bound IP:port. | Configured listener name or bound IP:port from the listener inventory. Equal session and tunnel IDs on different listeners require this qualifier. |
| `expected-id` | `string` |  |  | Require the displayed immutable session reference. | Require the displayed immutable original reference. An ended original refuses instead of selecting a replacement with the same numeric IDs. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `id` `<value>` -- Narrow L2TP display output by local tunnel or session ID

**Subcommands:** `history`, `traffic`

### `show l2tp session history`

Read the timestamped FSM transition history of one captured
original selected with '\| limit id \<id\>'. Qualify an ambiguous session ID with
tunnel-id and listener.

Mode: read-only | Wire: `ze-l2tp:session-history`
Usage: `show l2tp session history [tunnel-id <tunnel-id>] [listener <listener>] [expected-id <expected-id>]`
Answer shape: `tab`
Address fields: `assigned-addr`, `listener`
Column orders: `timestamp`, `from`, `to`, `trigger`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `tunnel-id` | `string` |  |  | Original local tunnel ID. | Restrict selection to the local tunnel carrying the original session. A session ID shared by several tunnels requires this qualifier. |
| `listener` | `string` |  |  | Configured listener name or bound IP:port. | Configured listener name or bound IP:port from the listener inventory. Equal session and tunnel IDs on different listeners require this qualifier. |
| `expected-id` | `string` |  |  | Require the displayed immutable session reference. | Require the displayed immutable original reference. An ended original refuses instead of selecting a replacement with the same numeric IDs. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `id` `<value>` -- Narrow L2TP display output by local tunnel or session ID

### `show l2tp session traffic`

Returns byte and packet counts, error counters, and current
rates for all current sessions, or for one captured original PPP control when
narrowed with '\| limit id \<id\>' and optional tunnel-id/listener qualifiers.

Mode: read-only | Wire: `ze-l2tp:session-traffic`
Usage: `show l2tp session traffic [tunnel-id <tunnel-id>] [listener <listener>] [expected-id <expected-id>]`
Answer shape: `tab`
Address fields: `listener`
Column orders: `session-id`, `tunnel-id`, `ppp-interface`, `rx-bytes`, `tx-bytes`, `rx-packets`, `tx-packets`, `rx-errors`, `tx-errors`, `rx-dropped`, `tx-dropped`, `subscriber-id`, `listener`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `tunnel-id` | `string` |  |  | Original local tunnel ID. | Restrict selection to the local tunnel carrying the original session. A session ID shared by several tunnels requires this qualifier. |
| `listener` | `string` |  |  | Configured listener name or bound IP:port. | Configured listener name or bound IP:port from the listener inventory. Equal session and tunnel IDs on different listeners require this qualifier. |
| `expected-id` | `string` |  |  | Require the displayed immutable session reference. | Require the displayed immutable original reference. An ended original refuses instead of selecting a replacement with the same numeric IDs. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `id` `<value>` -- Narrow L2TP display output by local tunnel or session ID

### `show l2tp shaper`

Lists each shaped subscriber session with its download and upload rate. The
command takes no argument: a word typed after it is refused.

Mode: read-only | Wire: `ze-l2tp:shaper-show`
Usage: `show l2tp shaper`
Answer shape: `tab`
Column orders: `subscriber-id`, `access-type`, `interface`, `download-rate-bps`, `upload-rate-bps`, `tunnel-id`, `session-id`, `applied-at`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show l2tp tunnel`

Without a pipe, one row per tunnel: local/remote ID, peer address,
session count, and uptime. Narrow by local tunnel ID with '\| limit id \<id\>' for
its control channel state, peer endpoint, hello interval, and all assigned
sessions. Zero is refused because RFC 2661 reserves it, and an unknown ID is
refused with 'no tunnel with local-tid'.

Mode: read-only | Wire: `ze-l2tp:tunnel`
Usage: `show l2tp tunnel`
Answer shape: `tab`
Address fields: `peer`
Column orders: `local-tid`, `remote-tid`, `peer`, `peer-hostname`, `state`, `session-count`, `max-sessions`, `peer-framing`, `peer-bearer`, `peer-recv-window`, `created-at`, `last-activity`, `sessions`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `id` `<value>` -- Narrow L2TP display output by local tunnel or session ID

**Subcommands:** `history`

### `show l2tp tunnel history`

Timestamped FSM entries showing how the tunnel
selected with '\| limit id \<id\>' reached its current state. Use this to diagnose
a tunnel establishment failure.

Mode: read-only | Wire: `ze-l2tp:tunnel-history`
Usage: `show l2tp tunnel history`
Answer shape: `tab`
Column orders: `timestamp`, `from`, `to`, `trigger`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `id` `<value>` -- Narrow L2TP display output by local tunnel or session ID

### `show ldp binding`

Lists local and remote label bindings for each FEC (prefix). Use this to
verify label distribution is working.

Mode: read-only | Wire: `ze-ldp:show-binding`
Usage: `show ldp binding`
Answer shape: `tab`
Address fields: `fec`, `peer-address`
Column orders: `fec`, `label`, `direction`, `peer-address`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ldp neighbor`

Returns peer address, transport address, session state, and hold time for each
LDP neighbor.

Mode: read-only | Wire: `ze-ldp:show-neighbor`
Usage: `show ldp neighbor`
Answer shape: `tab`
Address fields: `transport-address`
Column orders: `lsr-id`, `transport-address`, `state`, `hold-time`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show log levels`

Lists every registered logger with its current level. Use 'request log level'
to change a level at runtime without restarting.

Mode: read-only | Wire: `ze-log:bgp-log-levels`
Usage: `show log levels`
Answer shape: `doc`
Column orders: `levels`, `descriptions`, `count`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show log recent`

Returns newest log entries first from the in-memory ring. Narrow with
'\| limit level \<lvl\>', '\| limit component \<name\>', '\| limit plugin \<name\>',
'\| limit operation \<id\>', '\| limit state pending', '\| limit host \<addr\>',
and '\| first \<N\>'. Includes pending-count and dropped-count when syslog
targets are configured or pending state is requested.

Mode: read-only | Wire: `ze-log:bgp-log-recent`
Usage: `show log recent`
Answer shape: `tab`
Column orders: `timestamp`, `level`, `component`, `message`, `operation-id`, `attributes`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `first` `<value>` -- Limit returned log entries to the newest N
- `limit` `<level|component|plugin|operation|state|host>` `<value>` -- Narrow recent log entries by level, component, plugin endpoint, operation ID, pending syslog state, or syslog target host

### `show metrics`

Returns matching Prometheus time series from the internal registry. Narrow to
one metric by name with \| limit name \<name\> and filter by labels with repeatable
label \<key\> \<value\> clauses (multiple label filters are ANDed).

Mode: read-only | Wire: `ze-cmd:show-metrics-query`
Usage: `show metrics [label <key> <value> ...]`
Answer shape: `tab`
Column orders: `line`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Filter Prometheus metrics to one metric by name

**Subcommands:** `label`, `list`, `pool`, `values`

### `show metrics list`

Useful for discovering what metrics exist before querying them.

Mode: read-only | Wire: `ze-cmd:bgp-metrics-list`
Usage: `show metrics list`
Answer shape: `doc`
Column orders: `names`, `count`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show metrics pool`

Shows how much memory each table of BGP route attributes uses. Ze
stores each value once, and routes share it. Live values are in use.
Waiting values are released and not freed yet, because a read can
still see them. Some always wait. A number that grows and does not
come down means that one read lasts too long: see show doctor. Free
is room that the next values take, and needs no action. The dedup
rate is the share of the stored values that were there already.

Mode: read-only | Wire: `ze-bgp:pool-stats`
Usage: `show metrics pool`
Answer shape: `tab`
Column orders: `name`, `live-slots`, `waiting-slots`, `free-slots`, `live-bytes`, `waiting-bytes`, `free-bytes`, `intern`, `hits`, `dedup-rate`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show metrics values`

Outputs every registered metric with labels and values. Suitable
for feeding into Prometheus, Grafana, or curl-based monitoring.

Mode: read-only | Wire: `ze-cmd:bgp-metrics-values`
Usage: `show metrics values`
Answer shape: `doc`
Column orders: `metrics`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show mpls forwarding`

Each entry shows the incoming label, swap/push/pop operation, and outgoing
next-hop. Ze reads the data plane that 'interface backend' selects: the kernel MPLS
table, or VPP MPLS table 0. Use '\| first \<n\>' to cap large tables.

Mode: read-only | Wire: `ze-mpls:show-forwarding`
Usage: `show mpls forwarding`
Answer shape: `tab`
Address fields: `fec`, `next-hop`
Column orders: `in-label`, `fec`, `table-id`, `operation`, `out-labels`, `next-hop`, `device`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `first` `<value>` -- Cap the number of MPLS forwarding entries read

### `show mtu`

Measures the path MTU to every IPsec, GRE, VXLAN, WireGuard, and IP-in-IP
tunnel endpoint and to the reference address. It derives each tunnel ceiling
from live encapsulation state. It reports each tunnel interface as oversized,
tight, under-utilized, or correct, with the commands that fix it. The run
changes nothing on the router. With host \<address\>, Ze measures one address
instead of the tunnels. Use '\| recursive' to include every probe sent and
every reply received per target.

Mode: read-only | Wire: `ze-mtu:show-mtu`
Usage: `show mtu [host <host>] [search <exhaustive>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `host` | `union` |  |  | Measure one address instead of the tunnel endpoints. | The value follows the host keyword and names one IPv4 or IPv6 address. Ze measures the path MTU to that address alone and skips all tunnels and the reference address. Ze refuses a hostname because probes go to the typed address. |
| `search` | `enum` |  | `exhaustive` | exhaustive: a slower run that probes every size and discards the cached and reported path MTU. | The bare word exhaustive makes the run slower and its figure comes from probing every size on the wire: the path MTU the kernel remembered and the value a router reported are both discarded, so a stale or poisoned cache value cannot reach the answer. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `recursive` -- Report every probe size tried and every reply received per target

### `show neighbor`

Lists IPv4 ARP and IPv6 ND entries with MAC addresses and
states. Narrow by address family with '\| limit family \<ipv4\|ipv6\|any\|all\>'.
Without a pipe, shows both families. For the IPv4-only view, 'show arp' is a
shortcut.

Mode: read-only | Wire: `ze-iface:show-neighbor`
Usage: `show neighbor`
Answer shape: `tab`
Address fields: `address`
Column orders: `address`, `mac-address`, `device`, `family`, `state`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `family` `<value>` -- Narrow neighbors by address family (ipv4, ipv6, any, all)

### `show network instance`

Each row gives the name of an instance, its routing table, its
state and its interfaces. The default instance is always present, in
the main table, and it lists every configured interface that no
other instance has. The loopback is not listed. Narrow the answer with
'\| limit name \<name\>' or '\| limit table \<id\>'.

Mode: read-only | Wire: `ze-networkinstance:show-instance`
Usage: `show network instance`
Answer shape: `tab`
Column orders: `name`, `table-id`, `state`, `interfaces`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `<name|table>` `<value>` -- Narrow network instances by name or kernel table ID

**Examples:**
- `show network instance` -- Show every network instance
- `show network instance | limit name default` -- Show one network instance by name
- `show network instance | limit table 254` -- Show the network instance of a kernel table

### `show ospf`

Returns the router-id, the areas, the ABR and ASBR status, and the
stub-router (max-metric) state.

Mode: read-only | Wire: `ze-ospf:show-ospf`
Usage: `show ospf`
Answer shape: `tab`
Column orders: `area-id`, `type`, `interface-count`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show OSPFv2 health, role, and neighbor rollups
- `summary` -- Show compact OSPFv2 process summary counts

**Subcommands:** `border-routers`, `database`, `graceful-restart`, `instance`, `interface`, `ipv6`, `ldp-sync`, `neighbor`, `segment-routing`, `spf`, `te-database`, `virtual-links`

### `show ospf border-routers`

Lists each reachable ABR/ASBR with its router-id, cost, next-hops, and area.

Mode: read-only | Wire: `ze-ospf:show-border-routers`
Usage: `show ospf border-routers`
Answer shape: `tab`
Address fields: `next-hop`
Column orders: `router-id`, `kind`, `area`, `metric`, `next-hops`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf database`

Lists each LSA with its LS Type, Link State ID, Advertising Router, sequence
number, age, and checksum. Narrow by LSA type with \| limit type \<type\>
(router, network, summary, asbr-summary, external, nssa-external, opaque-link,
opaque-area, opaque-as) and decode opaque LSA bodies with \| depth 2 or \| recursive.

Mode: read-only | Wire: `ze-ospf:show-database`
Usage: `show ospf database`
Answer shape: `doc`
Address fields: `router-address`, `prefix`, `local-addresses`, `remote-addresses`, `remote-asbr-ipv4`, `remote-asbr-ipv6`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `depth` `<value>` -- Expand nested OSPF details up to depth N
- `recursive` -- Expand full OSPF details recursively
- `limit` `type` `<value>` -- Narrow OSPFv2 LSAs by LSA type

**Subcommands:** `router-information`

### `show ospf database router-information`

OSPFv2 opaque type 4 and OSPFv3 function code 12, decoded into the
advertised informational capability bits and the TLV list. Narrow the OSPFv3
part to one address family with \| limit address-family \<af\>.

Mode: read-only | Wire: `ze-ospf:show-database-router-information`
Usage: `show ospf database router-information`
Answer shape: `tab`
Column orders: `af`, `scope`, `advertising-router`, `effective-instance`, `informational-capabilities`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `address-family` `<value>` -- Narrow output to one running OSPFv3 address family

### `show ospf graceful-restart`

The restarter state (in-restart or not, grace end, reason) and the
per-neighbor helper sessions (which neighbors are being helped and their
remaining grace).

Mode: read-only | Wire: `ze-ospf:show-graceful-restart`
Usage: `show ospf graceful-restart`
Answer shape: `tab`
Column orders: `interface`, `router`, `remaining-seconds`, `was-dr`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf instance`

Lists each Instance ID with its router-id and the size of its isolated area,
interface, neighbor, and link-state database state.

Mode: read-only | Wire: `ze-ospf:show-instance`
Usage: `show ospf instance`
Answer shape: `tab`
Column orders: `instance-id`, `router-id`, `area-count`, `interface-count`, `neighbor-count`, `lsa-count`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf interface`

Returns area, network-type, cost, ISM state, DR/BDR, hello/dead intervals,
priority, and passive flag per interface. Expand full ISM state, all three
timers, and opaque-capable neighbor count with \| depth 2 or \| recursive.

Mode: read-only | Wire: `ze-ospf:show-interface`
Usage: `show ospf interface`
Answer shape: `tab`
Column orders: `name`, `area`, `state`, `network-type`, `cost`, `neighbor-count`, `dr`, `bdr`, `priority`, `passive`, `hello-interval`, `dead-interval`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `depth` `<value>` -- Expand nested OSPF details up to depth N
- `recursive` -- Expand full OSPF details recursively
- `limit` `name` `<value>` -- Narrow interfaces by name

### `show ospf ipv6`

Lists each configured address family (ipv6-unicast, ipv6-multicast,
ipv4-unicast, ipv4-multicast) with its Instance ID, router-id, and
neighbor/interface counts, so multiple AF instances on a link are
distinguishable.

Mode: read-only | Wire: `ze-ospf:show-ipv6`
Usage: `show ospf ipv6`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`, `router-id`, `interfaces`, `neighbors`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show OSPFv3 running address families and neighbor totals
- `summary` -- Show compact OSPFv3 instance and neighbor counts

**Subcommands:** `database`, `graceful-restart`, `instance`, `interface`, `neighbor`, `segment-routing`, `spf`

### `show ospf ipv6 database`

Lists every native OSPFv3 LSA with its scope-aware header. Expand with
\| depth 2 or \| recursive to decode each body (base types, RFC 8362 extended LSAs,
and unknown function codes as body-hex). Narrow with \| limit address-family \<af\>,
\| limit type \<type\> (including router and extended), or \| limit scope \<link\|area\|as\>.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-database`
Usage: `show ospf ipv6 database`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`, `lsas`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `depth` `<value>` -- Expand nested OSPF details up to depth N
- `recursive` -- Expand full OSPF details recursively
- `limit` `<address-family|type|scope>` `<value>` -- Narrow OSPFv3 LSAs by address-family, type, or scope

**Subcommands:** `router-information`

### `show ospf ipv6 database router-information`

The LSA carries function code 12. Each one decodes into its
capability bits and its TLVs. Narrow with \| limit address-family \<af\>.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-database-router-information`
Usage: `show ospf ipv6 database router-information`
Answer shape: `tab`
Column orders: `af`, `address-family`, `instance-id`, `scope`, `advertising-router`, `effective-instance`, `informational-capabilities`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `address-family` `<value>` -- Narrow output to one running OSPFv3 address family

### `show ospf ipv6 graceful-restart`

The restarter state (in-restart or not, grace end, reason) and the
per-neighbor helper sessions (which neighbors are being helped and their
remaining grace). Narrow with \| limit address-family \<af\>.

Mode: read-only | Wire: `ze-ospf:show-ipv6-graceful-restart`
Usage: `show ospf ipv6 graceful-restart`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`, `restarter-enabled`, `helper-enabled`, `restarting`, `restart-interval`, `helpers`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `address-family` `<value>` -- Narrow output to one running OSPFv3 address family

### `show ospf ipv6 instance`

Each instance carries its address family, its Instance ID, its area
count, and its neighbor count.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-instance`
Usage: `show ospf ipv6 instance`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`, `router-id`, `areas`, `neighbors`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf ipv6 interface`

Returns per-interface OSPFv3 RFC 4552 IPsec status (protocol, SPI, installed;
never the key). Narrow by address family with \| limit address-family \<af\> and
expand full ISM state, DR/BDR, timers, Interface ID, and Instance ID with
\| depth 2 or \| recursive.

Mode: read-only | Wire: `ze-ospf:show-ipv6-interface`
Usage: `show ospf ipv6 interface`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`, `interface`, `ipsec`, `installed`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `depth` `<value>` -- Expand nested OSPF details up to depth N
- `recursive` -- Expand full OSPF details recursively
- `limit` `<address-family|name>` `<value>` -- Narrow interfaces by name or address family

### `show ospf ipv6 neighbor`

Each neighbor carries the link-local address as its identity, the
adjacency state, the DR and BDR by Router ID, and the dead time. Narrow with
\| limit address-family \<af\> and expand full DD sequence, decoded Options
(R/V6/E/N/AF), list sizes, and last NSM event with \| depth 2 or \| recursive.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-neighbor`
Usage: `show ospf ipv6 neighbor`
Answer shape: `tab`
Address fields: `address`
Column orders: `address-family`, `instance-id`, `router-id`, `interface`, `state`, `area`, `priority`, `dead-time`, `dr`, `bdr`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `depth` `<value>` -- Expand nested OSPF details up to depth N
- `recursive` -- Expand full OSPF details recursively
- `limit` `<address-family|router-id|interface>` `<value>` -- Narrow neighbors by router ID or interface or address family

### `show ospf ipv6 segment-routing`

The configured SRGB/SRLB label ranges, the advertised SR-Algorithm,
this node's node Prefix-SIDs, and the Adjacency-SIDs allocated per adjacency.
Narrow with \| limit address-family \<af\>.

Mode: read-only | Wire: `ze-ospf:show-ipv6-segment-routing`
Usage: `show ospf ipv6 segment-routing`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`, `family`, `enabled`, `srgb`, `srlb`, `prefix-sids`, `adj-sids`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `address-family` `<value>` -- Narrow output to one running OSPFv3 address family

### `show ospf ipv6 spf`

The history is read from every running OSPFv3 address family, and
each run names its address-family and instance-id. Narrow with
\| limit address-family \<af\> and expand per-prefix SPF tie-break explanations
with \| depth 2 or \| recursive.

Mode: read-only | Wire: `ze-ospf:show-ospfv3-spf`
Usage: `show ospf ipv6 spf`
Answer shape: `tab`
Column orders: `address-family`, `instance-id`, `area`, `node-count`, `duration-seconds`, `pending`, `current-delay-ms`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `depth` `<value>` -- Expand nested OSPF details up to depth N
- `recursive` -- Expand full OSPF details recursively
- `limit` `address-family` `<value>` -- Narrow output to one running OSPFv3 address family

### `show ospf ldp-sync`

Lists each ldp-sync interface with its state (not-synchronized / hold-down /
synchronized), remaining hold-down, effective metric, and whether it is stuck
not-synchronized after having been synchronized.

Mode: read-only | Wire: `ze-ospf:show-ldp-sync`
Usage: `show ospf ldp-sync`
Answer shape: `tab`
Column orders: `interface`, `state`, `effective-metric`, `holddown-seconds`, `remaining-holddown-seconds`, `stuck`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf neighbor`

Returns each neighbor's router-id, interface, adjacency state, DR/BDR,
priority, dead time, and address. Expand full DD sequence, decoded Options
including the RFC 5250 O-bit, request/summary list sizes, and last NSM event
with \| depth 2 or \| recursive.

Mode: read-only | Wire: `ze-ospf:show-neighbor`
Usage: `show ospf neighbor`
Answer shape: `tab`
Address fields: `address`
Column orders: `router-id`, `interface`, `state`, `area`, `priority`, `dead-time`, `dr`, `bdr`, `opaque-capable`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `depth` `<value>` -- Expand nested OSPF details up to depth N
- `recursive` -- Expand full OSPF details recursively
- `limit` `<router-id|interface>` `<value>` -- Narrow neighbors by router ID or interface

### `show ospf segment-routing`

The configured SRGB/SRLB label ranges, the advertised SR-Algorithm,
this node's node Prefix-SIDs, and the Adjacency-SIDs allocated per adjacency.

Mode: read-only | Wire: `ze-ospf:show-segment-routing`
Usage: `show ospf segment-routing`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf spf`

Returns the most recent per-area SPF runs with their timestamp, duration, node
count, and pending state. Expand per-prefix candidate paths, winning cost, and
RFC 2328 section 16.4 tie-break explanations with \| depth 2 or \| recursive.

Mode: read-only | Wire: `ze-ospf:show-spf`
Usage: `show ospf spf`
Answer shape: `tab`
Column orders: `area`, `node-count`, `duration-seconds`, `pending`, `current-delay-ms`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `depth` `<value>` -- Expand nested OSPF details up to depth N
- `recursive` -- Expand full OSPF details recursively

### `show ospf te-database`

Router addresses plus TE links with their Link ID, local/remote address,
link type, TE metric, bandwidths, admin group, and (for inter-AS links) remote
AS and remote ASBR.

Mode: read-only | Wire: `ze-ospf:show-te-database`
Usage: `show ospf te-database`
Answer shape: `doc`
Address fields: `address`, `local-addresses`, `remote-addresses`, `remote-asbr-ipv4`, `remote-asbr-ipv6`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ospf virtual-links`

Lists each configured virtual link with its transit area, remote router-id,
adjacency state, computed cost, and transit next hop.

Mode: read-only | Wire: `ze-ospf:show-virtual-links`
Usage: `show ospf virtual-links`
Answer shape: `tab`
Address fields: `next-hop`, `neighbor-address`
Column orders: `remote-router-id`, `transit-area`, `state`, `cost`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show ping`

Send ICMP echo requests from this router. The default count is 5. Give a timeout from 1s to 30s, for example 1500ms.

Mode: read-only, offline | Wire: `ze-ping:show-ping`
Usage: `show ping <destination> [count <count>] [size <size>] [timeout <timeout>] [do-not-fragment <honor-cache|bypass-cache>]`
Answer shape: `doc`
Address fields: `destination`
Column orders: `destination`, `sent`, `received`, `loss-percent`, `min-rtt-ms`, `avg-rtt-ms`, `max-rtt-ms`, `path-mtu`, `next-hop-mtu`, `next-hop-mtu-reported`, `replies`; `seq`, `status`, `rtt-ms`, `next-hop-mtu`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `destination` | `string` | yes |  | Host or IP address to probe. | The value is the first bare word of the command, or follows the destination keyword. Give a hostname or IP address. |
| `count` | `uint` |  |  | Number of ping packets. | The value is the number of echo requests Ze sends, 1 to 100, paced 10 milliseconds apart. Absent, the value is 5. |
| `size` | `uint` |  |  | ICMP echo payload size in bytes. | Set the number of bytes in each echo payload. The default is the engine's standard payload size. |
| `timeout` | `string` |  |  | Timeout duration. | The value is the time Ze waits for each reply, in Go duration syntax, 1s to 30s. Absent, the value is 5s. |
| `do-not-fragment` | `enum` |  | `honor-cache`, `bypass-cache` | Set the Don't Fragment bit; honor-cache obeys the cached path MTU, bypass-cache ignores it. | The keyword takes one of two values. honor-cache sets the Don't Fragment bit and honors the kernel's cached path MTU: a probe larger than the cached value is refused at send time, and a router's Fragmentation Needed answer updates the cache. bypass-cache sets the bit and ignores the cached value, so the probe is put on the wire at its full size. Absent, the kernel fragments a probe larger than the path, which is the behavior of before the keyword existed. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show pki certificate`

The detail view decodes one certificate narrowed with '\| limit name \<name\>'.
An export form writes it in a shape another program consumes, and each export form
is a command of its own.

Mode: read-only | Wire: `ze-pki:show-certificate`
Usage: `show pki certificate`
Answer shape: `doc`
Column orders: `name`, `type`, `subject`, `issuer`, `not-before`, `not-after`, `key-algorithm`, `key-size`, `serial`, `has-private-key`, `chain-valid`, `sans`, `key-usage`, `chain-error`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one certificate by configured store name

**Subcommands:** `bundle`, `fingerprint`, `pem`

### `show pki certificate bundle pem`

Device certificates only, selected with '\| limit name \<name\>': a CA certificate in the store holds no private key.

Mode: read-only | Wire: `ze-pki:show-certificate-bundle-pem`
Usage: `show pki certificate bundle pem confirm`
Answer shape: `doc`
Column orders: `pem`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `confirm` | `flag` | yes |  | Confirm cleartext private-key export. | Confirm exporting the private key in cleartext; also requires an explicit RBAC grant. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one certificate by configured store name

### `show pki certificate fingerprint`

Select one certificate with '\| limit name \<name\>'. Without an algorithm, SHA-256.

Mode: read-only | Wire: `ze-pki:show-certificate-fingerprint`
Usage: `show pki certificate fingerprint [sha256|sha384|sha512]`
Answer shape: `doc`
Column orders: `name`, `algorithm`, `fingerprint`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one certificate by configured store name

### `show pki certificate pem`

Use this form with '\| limit name \<name\>' to give the certificate to another system.

Mode: read-only | Wire: `ze-pki:show-certificate-pem`
Usage: `show pki certificate pem`
Answer shape: `doc`
Column orders: `pem`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Select one certificate by configured store name

### `show pki certificates`

Shows name, type (CA or device), subject, issuer, expiry, and validity status.
Check here to find certificates approaching expiration.

Mode: read-only | Wire: `ze-pki:show-certificates`
Usage: `show pki certificates`
Answer shape: `tab`
Column orders: `name`, `type`, `subject-cn`, `issuer-cn`, `not-after`, `key-algorithm`, `valid`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show pki local-ca pem`

Give this text to each client that must trust this node, in its
\`pki ca \<name\> certificate\` block. The output holds the certificate only:
the root private key never leaves the daemon.

Mode: read-only | Wire: `ze-pki:show-local-ca-pem`
Usage: `show pki local-ca pem`
Answer shape: `doc`
Column orders: `subject`, `not-after`, `pem`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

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
To learn what an external plugin declares, ze runs the program its 'run'
command names in declare mode, as the user ze runs as, and stops a program that
does not answer in time. With no daemon running that user is you, so name only a
file whose programs you trust. A program that is missing, fails or does not
answer keeps its row, and the reason says what happened.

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

### `show policy address-group`

Lists each configured URL- or DNS-sourced policy
address group with its source, IPv4 and IPv6 member
counts, fetch and validation times, last outcome,
next scheduled attempt, stale timestamp, skipped line
diagnostics, members, and bounded change history.
Narrow to one group with a group name or '\| limit name \<group\>'.

Mode: read-only | Wire: `ze-addressgroup:show`
Usage: `show policy address-group`
Answer shape: `tab`
Address fields: `ipv4`, `ipv6`, `addresses`
Column orders: `name`, `source`, `members-ipv4`, `members-ipv6`, `fetched-at`, `validated-at`, `last-outcome`, `next-attempt`, `stale-since`, `unparsed-lines`, `first-bad-line`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Narrow sourced policy address groups by group name

### `show policy chain`

Shows the effective import and export filter chains after group inheritance
is resolved. Without a direction keyword, shows both import and export.
Narrow to specific peers with '\| limit peer \<selector\>' (IP, peer name,
AS pattern such as as65001, or \*).

Mode: read-only | Wire: `ze-bgp:show-policy-chain`
Usage: `show policy chain [import|export]`
Answer shape: `tab`
Address fields: `peer`
Column orders: `peer`, `name`, `import`, `export`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `peer` `<value>` -- Narrow policy inspection by peer selector

### `show policy list`

Shows each filter type and its implementing plugin. Check here
when building a new policy chain to see what filters you can use.

Mode: read-only | Wire: `ze-cmd:show-policy-list`
Usage: `show policy list`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show policy routes`

Lists PBR rules with match criteria and routing actions.

Mode: read-only | Wire: `ze-policyroute:show-policy-routes`
Usage: `show policy routes`
Answer shape: `tab`
Column orders: `name`, `interfaces`, `rules`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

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
Answer shape: `doc`
Address fields: `peer`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `direction` | `enum` | yes | `import`, `export` | Which half of the chain to test | The word is required, and a call without it is refused. It picks which of the peer's two chains the UPDATE is fed through. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `peer` `<value>` -- Narrow policy inspection by peer selector

**Subcommands:** `filter`, `route-kind`, `source-asn4`, `update`

### `show pppoe`

Without a subcommand, shows a summary of active
sessions. Pipe to '\| statistics' for PPPoE protocol counters.

Mode: read-only | Wire: `ze-l2tp:pppoe-summary`
Usage: `show pppoe`
Answer shape: `doc`
Column orders: `session-count`, `interface-count`, `captured-at`, `sessions-active`, `interfaces`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `statistics` -- Show PPPoE protocol message counters

**Subcommands:** `interfaces`, `session`

### `show pppoe interfaces`

Lists each PPPoE-enabled interface with its service
name, session limit, and how many sessions are active now.

Mode: read-only | Wire: `ze-l2tp:pppoe-interfaces`
Usage: `show pppoe interfaces`
Answer shape: `tab`
Column orders: `name`, `ifindex`, `sessions`, `max-sessions`, `service-names`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show pppoe session`

Without a pipe, lists every live PPPoE session, one row each:
session ID, state, client MAC, access interface, service name, PPP interface and
unit, and creation time. Narrow to one session with '\| limit id \<id\>'. Zero is
refused because RFC 2516 reserves it, and an unknown id is refused with 'no
session with sid'.

Mode: read-only | Wire: `ze-l2tp:pppoe-session`
Usage: `show pppoe session`
Answer shape: `tab`
Column orders: `sid`, `state`, `mac`, `interface`, `service-name`, `ppp-interface`, `unit`, `interface-index`, `created-at`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `id` `<value>` -- Narrow the PPPoE session list to one session by local session ID

### `show probe-round`

Sends the probes of every time-to-live at the same time, so it answers
sooner than the sequential traceroute. Returns per-hop RTT and IP as soon as every hop up
to the target has answered all its probes, or when the timeout ends.

Mode: read-only | Wire: `ze-traceroute:show-probe-round`
Usage: `show probe-round <destination> [probes <probes>] [max-hops <max-hops>] [timeout <timeout>]`
Answer shape: `tab`
Address fields: `addr`
Column orders: `ttl`, `addr`, `rtt-ms`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `destination` | `string` | yes |  | Host or IP address to probe. | The value is the first bare word of the command, or follows the destination keyword. Give a hostname or IP address. |
| `probes` | `uint` |  |  | Number of probes per hop. | The value is the number of probes Ze sends at each time-to-live. A hop reports the round-trip time of the last probe it answered. A lost probe makes the round last the whole timeout. Absent, the round sends 1. |
| `max-hops` | `uint` |  |  | Maximum number of hops. | The value is the largest time-to-live Ze probes. Absent, the round probes 16 hops. |
| `timeout` | `string` |  |  | Longest wait for the answers, 1s to 30s. | The value is the longest time the round waits for its answers, in Go duration syntax, 1s to 30s. A hop that has not answered by then reads \*. Absent, the value is 1s. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show resolve rir`

Reads the RIR delegation table that ships with the binary, or the newer
copy an earlier 'update resolve rir' stored. Reaches no network. Reports the
registry, its whois server, and the delegated range that holds the AS number.
An AS number in no delegated range and a table that cannot be read are two
different answers.

Mode: read-only | Wire: `ze-resolve:show-rir`
Usage: `show resolve rir <asn>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `asn` | `union` | yes |  | AS number. | Ze reads the AS number in plain decimal or dotted notation and converts it to a 32-bit value before the lookup. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show rib`

Lists every path a protocol offered the Loc-RIB, one row per path and per
equal-cost next hop: the selected paths and their equal-cost members, the paths standing by
and the paths an import chain hid, each marked selected or hidden, a hidden path with the
chain that hid it. \| best keeps the selected rows, \| hidden the hidden ones and \| ecmp the
selected rows of equal-cost groups. One word typed after the command is an address (the
longest match), a prefix, the start of a prefix or a registered protocol, run as the
\| limit key that takes it; any other word is refused. The words rpf and nexthop are the
child commands below.

Mode: read-only | Wire: `ze-sysrib:show-rib`
Usage: `show rib`
Answer shape: `tab`
Address fields: `prefix`, `next-hop`
Column orders: `prefix`, `family`, `protocol`, `selected`, `next-hop`, `interface`, `distance`, `metric`, `age`, `table`, `route-type`, `hidden`, `hidden-reason`, `ecmp-paths`
**Task support:** required

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `best` -- Show the selected rows: the path the RIB selected for each prefix and its equal-cost members
- `ecmp` -- Show the selected rows of the prefixes that forward over equal-cost paths
- `hidden` -- Show the paths an import chain hid, with the chain that hid each
- `histogram` -- Count the prefixes by prefix length for each family
- `limit` `<protocol|family|longest-match|covering|next-hop|exact|longer|prefix|table|table-id>` `<value>` -- Narrow the routes by protocol, family, longest match, covering address, next hop, exact prefix, longer prefixes, prefix text, routing table, or routing table number
- `totals` -- Count the rows, prefixes and selected rows by protocol and family

Protocol-specific:
- `limit` `<peer|asn|path|regexp|community|community-list|as-path-list|origin|rpki|stale>` `<value>` (protocol `bgp`) -- Keys the protocol bgp adds to \| limit
- `received` (protocol `bgp`) -- Select received routes, the default
- `advertised` (protocol `bgp`) -- Select advertised routes
- `sent-received` (protocol `bgp`) -- Select received and advertised routes
- `candidates` (protocol `bgp`) -- Select accepted and locally originated route candidates
- `reason` (protocol `bgp`) -- Explain best-path selection (RFC 4271 Section 9.1.2)
- `adj-rib-in` (protocol `bgp`) -- Show raw Adj-RIB-In routes from bgp-adj-rib-in
- `pre-policy` (protocol `bgp`) -- Show pre-import routes retained by bgp-adj-rib-in
- `status` (protocol `bgp`) -- Show RIB or Adj-RIB-In status, peer counts, and graceful restart state
- `summary` (protocol `bgp`) -- Show compact RIB totals without dumping routes
- `count` (protocol `bgp`) -- Count matching routes without serializing rows
- `first` `<value>` (protocol `bgp`) -- Take first N routes
- `last` `<value>` (protocol `bgp`) -- Take last N routes
- `match` `<value>` (protocol `bgp`) -- Cross-field structured match
- `depth` `<value>` (protocol `bgp`) -- Expand nested structures and route provenance up to depth N
- `recursive` (protocol `bgp`) -- Expand all nested structures including route provenance
- `cidr-only` (protocol `bgp`) -- Select IPv4 unicast routes with non-classful masks
- `graph` (protocol `bgp`) -- Render AS-path topology graph
- `limit` `<peer|asn|path|regexp|community>` `<value>` (protocol `bmp`) -- Keys the protocol bmp adds to \| limit
- `status` (protocol `bmp`) -- Show BMP RIB status and route counts
- `summary` (protocol `bmp`) -- Show compact BMP RIB totals without dumping routes
- `count` (protocol `bmp`) -- Count matching BMP routes without serializing rows
- `graph` (protocol `bmp`) -- Render AS-path topology graph
- `fast-reroute` (protocol `ospf`) -- Show each OSPF primary next hop with the LFA or TI-LFA backup SPF computed for it (RFC 5286)
- `skipped` (protocol `static`) -- Show the static routes the plugin could not program, each with the reason

**Subcommands:** `nexthop`, `rpf`

### `show rib nexthop`

Lists each next hop the resolver tracks, under next-hops: whether it
resolves, the directly connected next hop it resolves to, the IGP metric of the way there
and the prefixes that depend on it. The command takes no argument and none of the \| limit
keys or views of show rib: a word typed after it is refused.

Mode: read-only | Wire: `ze-sysrib:show-rib-nexthop`
Usage: `show rib nexthop`
Answer shape: `tab`
Address fields: `next-hop`, `direct-next-hop`
Column orders: `next-hop`, `table-id`, `resolved`, `direct-next-hop`, `igp-metric`, `dependents`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show rib rpf`

Finds the selected Loc-RIB route a reverse-path forwarding check of the
address uses: the most specific prefix of the family with a selectable path covering the
address, with its next hop, distance and metric, or found false when no route covers it.
The family is an IPv4 or IPv6 unicast or multicast family. The system RIB answers from its
own view of the Loc-RIB, internal or forked. The command takes none of the \| limit keys or
views of show rib.

Mode: read-only | Wire: `ze-sysrib:show-rib-rpf`
Usage: `show rib rpf family <family> address <address>`
Answer shape: `doc`
Address fields: `source`, `matched-prefix`, `next-hop`
Column orders: `source`, `family`, `found`, `matched-prefix`, `next-hop`, `distance`, `metric`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `family` | `string` | yes |  | Address family, such as ipv4/unicast | Address family to look up, such as ipv4/unicast or ipv6/unicast. |
| `address` | `union` | yes |  | Source IP address | Source IP address to check against the Loc-RIB. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Examples:**
- `show rib rpf family ipv4/unicast address 192.0.2.1` -- Find the selected Loc-RIB route a reverse-path forwarding check of the address uses

### `show route`

Lists installed routes with next-hop, interface, protocol,
and metric. Narrow to a CIDR prefix or 'default' with '\| limit prefix \<cidr\>'
and cap the number of routes with '\| first \<n\>'.

Mode: read-only | Wire: `ze-iface:show-route`
Usage: `show route`
Answer shape: `tab`
Address fields: `prefix`, `next-hop`
Column orders: `prefix`, `next-hop`, `interface`, `protocol`, `metric`, `family`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `first` `<value>` -- Cap the number of kernel routes read
- `limit` `prefix` `<value>` -- Filter kernel routes by CIDR prefix or default

**Subcommands:** `lookup`

### `show route lookup`

Performs a longest-prefix-match and returns the
matching route with gateway, interface, protocol, and metric.

Mode: read-only | Wire: `ze-iface:show-route-lookup`
Usage: `show route lookup <ip>`
Answer shape: `doc`
Address fields: `destination`, `next-hop`
Column orders: `destination`, `prefix`, `next-hop`, `interface`, `protocol`, `metric`, `table`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `ip` | `string` | yes |  | Destination IP address to look up | One IPv4 or IPv6 address without a prefix length. The kernel answers with the route it selects for a packet to that address. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show routing rule`

Lists active standalone fwmark policy routing rules managed by Ze
(show routing rule), sorted by address family, priority, and rule
name. Each row shows the rule name, priority, family, hexadecimal
mark and mark-mask, optional input-interface, target routing table
name, and kernel table-id. Narrow results with '\| limit name \<name\>',
'\| limit family \<ipv4\|ipv6\>', or '\| limit table \<table-name\>'.

Mode: read-only | Wire: `ze-routingtable:show-routing-rule`
Usage: `show routing rule`
Answer shape: `tab`
Column orders: `name`, `priority`, `family`, `mark`, `mark-mask`, `input-interface`, `table`, `table-id`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `<name|family|table>` `<value>` -- Narrow routing rules by name, family, or target routing table

**Examples:**
- `show routing rule` -- Show all active standalone routing rules
- `show routing rule | limit name tproxy-v4` -- Show a single routing rule by name
- `show routing rule | limit family ipv4` -- Show IPv4 routing rules only
- `show routing rule | limit table tproxy` -- Show routing rules targeting table tproxy

### `show rr`

A client is a peer this router reflects for, which is a configured relationship
rather than something negotiated with the peer. Returns running state and peer counts;
narrow with \| status or \| summary.

Mode: read-only | Wire: `ze-bgp:show-rr`
Usage: `show rr`
Answer shape: `doc`
Column orders: `running`, `peers`, `peers-up`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show route reflector operational state
- `summary` -- Show compact route reflector peer counts

**Examples:**
- `show rr` -- Show route reflector running state and peer counts
- `show rr | status` -- Show route reflector operational state
- `show rr | summary` -- Show compact route reflector peer counts

**Subcommands:** `peers`

### `show rr peers`

Lists each RR client with session state and reflected route counts.

Mode: read-only | Wire: `ze-bgp:show-rr-peers`
Usage: `show rr peers`
Answer shape: `tab`
Address fields: `address`
Column orders: `address`, `remote`, `up`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Examples:**
- `show rr peers` -- Show tracked route reflector client peers

### `show rsvp-te fast-reroute`

Returns each configured facility-backup bypass LSP and each protected LSP with
its armed bypass, mode, and whether local protection is available and in use.

Mode: read-only | Wire: `ze-rsvpte:show-rsvp-te-fast-reroute`
Usage: `show rsvp-te fast-reroute`
Answer shape: `tab`
Address fields: `tunnel-endpoint`
Column orders: `tunnel-endpoint`, `tunnel-id`, `lsp-id`, `kind`, `state`, `mode`, `node-protection`, `protection-available`, `protection-in-use`, `bypass`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show rsvp-te interface`

Returns reserved, available, and maximum bandwidth for each TE-enabled
interface.

Mode: read-only | Wire: `ze-rsvpte:show-rsvp-te-interface`
Usage: `show rsvp-te interface`
Answer shape: `tab`
Column orders: `name`, `available-bandwidth`, `reserved-bandwidth`, `max-reservable`, `max-bandwidth`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show rsvp-te lsp`

Returns state, role (ingress/transit/egress, or unspecified while the message or
configuration that created the LSP is still being handled), reserved bandwidth, and in/out labels for each LSP.

Mode: read-only | Wire: `ze-rsvpte:show-rsvp-te-lsp`
Usage: `show rsvp-te lsp`
Answer shape: `tab`
Address fields: `tunnel-endpoint`, `sender-address`
Column orders: `tunnel-endpoint`, `tunnel-id`, `lsp-id`, `sender-address`, `state`, `role`, `bandwidth`, `in-label`, `out-label`, `ero`, `rro`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show rsvp-te tunnel`

Returns, for each LSP this router signals as ingress, the tunnel endpoint,
the tunnel ID, the signaling state, the bandwidth and the explicit route hop count.

Mode: read-only | Wire: `ze-rsvpte:show-rsvp-te-tunnel`
Usage: `show rsvp-te tunnel`
Answer shape: `tab`
Address fields: `tunnel-endpoint`
Column orders: `tunnel-endpoint`, `tunnel-id`, `state`, `bandwidth`, `ero-hops`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show runtime memory`

Returns allocated bytes, heap in-use, total allocations, GC cycles, and
last GC pause duration. Compare over time to spot leaks. For the OS-level
process memory (RSS/VSZ) use 'show system memory'.

Mode: read-only | Wire: `ze-cmd:show-system-memory`
Usage: `show runtime memory`
Answer shape: `doc`
Column orders: `alloc`, `heap-in-use`, `heap-alloc`, `sys`, `total-alloc`, `heap-objects`, `stack-in-use`, `num-gc`, `gc-cpu-pct`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `plugin` `<value>` -- Inspect a running plugin process by endpoint name instead of the daemon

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
by show skills using \| limit name \<name\>, and add \| recursive for the expanded
document with examples and patterns where the skill carries one. An unknown name is refused.

Mode: read-only, offline | Wire: `ze-skills:show-skill`
Usage: `show skill`
Answer shape: `doc`
Column orders: `name`, `description`, `content`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `recursive` -- Return expanded skill content with examples and patterns
- `limit` `name` `<value>` -- Select one bundled agent skill by name

### `show skills`

Each skill is a Markdown document bundled with the binary, so it always
matches the running version. Prints each bundled skill with its one-line description.

Mode: read-only, offline | Wire: `ze-skills:show-skills`
Usage: `show skills`
Answer shape: `tab`
Column orders: `name`, `description`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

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
Answer shape: `tab`
Column orders: `name`, `transport`, `healthy`, `temp-celsius`, `error-count`, `percent-used`, `available-spare`, `power-on-hours`, `smart-enabled`, `unavailable`, `last-checked`, `last-short-test`, `last-long-test`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show subscriber`

Counts by access type (PPPoE, L2TP, IPoE) with lightweight session rows.
Narrow to one session with '\| limit id \<id\>' and request full per-session detail
(assigned addresses, DNS, authentication state, rates, and accounting session ID)
with '\| extensive'.

Mode: read-only | Wire: `ze-l2tp:subscriber-summary`
Usage: `show subscriber`
Answer shape: `tab`
Address fields: `ipv4`, `ipv6-prefix`, `peer-addr`, `dns-primary`, `dns-secondary`
Column orders: `id`, `username`, `access-type`, `state`, `interface`, `ipv4`, `duration`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `extensive` -- Show full detail for subscriber sessions
- `limit` `id` `<value>` -- Narrow subscriber sessions by subscriber ID

### `show sysctl`

Lists every active sysctl key with its value, the source that set it and
whether it persists. The command takes no argument: a word typed after it that names
neither of its keys and profiles commands is refused as a word the command does not take.

Mode: read-only | Wire: `ze-sysctl:show-sysctl`
Usage: `show sysctl`
Answer shape: `tab`
Column orders: `key`, `value`, `source`, `persistent`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `keys`, `profiles`

### `show sysctl keys`

Lists every sysctl key Ze knows, with its type and description. One word
typed after the command is the key it narrows to, run as \| limit key \<key\>; any other
word is refused.

Mode: read-only | Wire: `ze-sysctl:show-sysctl-keys`
Usage: `show sysctl keys`
Answer shape: `tab`
Column orders: `key`, `type`, `description`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `key` `<value>` -- Show the detail of one sysctl key

### `show sysctl profiles`

Lists every registered sysctl profile with its keys, whether it is built in
and its description. One word typed after the command is the profile it narrows to, run as
\| limit profile \<name\>; any other word is refused.

Mode: read-only | Wire: `ze-sysctl:show-sysctl-profiles`
Usage: `show sysctl profiles`
Answer shape: `tab`
Column orders: `name`, `keys`, `builtin`, `description`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `profile` `<value>` -- Show the detail of one sysctl profile

### `show system bad-packets`

Returns the bounded in-memory ring of recent offending wire frames captured
on malformed-message, RFC 7606, and task-panic recovery paths (newest first,
up to 16 records, each payload capped at 4096 bytes). Pipe through
'\| limit protocol \<name\>' to filter to one protocol and '\| first \<1..16\>' to limit count.

Mode: read-only | Wire: `ze-cmd:show-system-bad-packets`
Usage: `show system bad-packets`
Answer shape: `tab`
Address fields: `peer`
Column orders: `id`, `captured-at`, `protocol`, `peer`, `message-type`, `action`, `reason`, `length`, `truncated`, `hex`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `first` `<value>` -- Limit returned bad packet records to the newest N entries (1-16)
- `limit` `protocol` `<value>` -- Narrow captured bad packets to one protocol

### `show system conntrack`

Returns conntrack entry count, table size, timeouts,
and loaded modules. Requires the kernel backend. Check this when you suspect
conntrack table exhaustion is dropping traffic.

Mode: read-only | Wire: `ze-firewall:show-system-conntrack`
Usage: `show system conntrack`
Answer shape: `doc`

**Requires backend:** `kernel`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system cpu`

Returns goroutine count, logical CPU count, and GOMAXPROCS setting.
Useful when the box feels sluggish and you want to see if Ze is
hogging threads.

Mode: read-only | Wire: `ze-cmd:show-system-cpu`
Usage: `show system cpu`
Answer shape: `doc`
Column orders: `num-cpu`, `num-goroutines`, `max-procs`, `go-version`, `hardware`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system date`

Useful for correlating log timestamps when the box is in a
different timezone than you are.

Mode: read-only | Wire: `ze-cmd:show-system-date`
Usage: `show system date`
Answer shape: `doc`
Column orders: `time`, `timezone`, `utc-offset-secs`, `unix`, `unix-nano`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system diagnostics`

Returns a single bounded JSON snapshot combining build identity, component
health, daemon doctor findings, recent errors, active warnings, crash records,
unhealthy plugins, reload status, recent warning/error logs, and runtime vitals.
Start here when investigating a runtime bug.

Mode: read-only | Wire: `ze-cmd:show-system-diagnostics`
Usage: `show system diagnostics`
Answer shape: `doc`
Column orders: `version`, `health`, `doctor`, `errors`, `warnings`, `crashes`, `plugins`, `reload`, `recent-logs`, `runtime`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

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
Answer shape: `doc`
Address fields: `addresses`, `servers`
Column orders: `records`, `consumers`; `origin`, `interface`, `unit`, `addresses`, `received-at`, `expires-at`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system drift`

Runs read-only dataplane drift checks comparing Ze's intended state against
live programmed kernel or VPP state across every registered subsystem. Pipe
through '\| limit subsystem \<name\>' to inspect one registered subsystem.

Mode: read-only | Wire: `ze-cmd:show-system-drift`
Usage: `show system drift`
Answer shape: `tab`
Column orders: `subsystem`, `status`, `checked`, `drifted`, `truncated`, `findings`, `error`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `subsystem` `<value>` -- Narrow the drift check to one registered subsystem

### `show system file-descriptors`

Returns totals by type (socket, pipe, file) and soft/hard limits by default
(same as '\| summary'). Pipe through '\| recursive' to append one row per open descriptor
with its number, target, and type. Linux only (reads /proc/self/fd). Check this when
you suspect fd exhaustion.

Mode: read-only | Wire: `ze-cmd:show-system-file-descriptors`
Usage: `show system file-descriptors`
Answer shape: `doc`
Column orders: `total`, `by-type`, `soft-limit`, `hard-limit`, `fds`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `summary` -- Show file descriptor totals by type and soft/hard limits
- `recursive` -- Include one row per open file descriptor beside the totals

### `show system goroutines`

Returns the goroutine total and a count per state by default (same as
'\| summary'). Pipe through '\| limit mode blocked' to list waiting goroutines,
'\| recursive' to dump every goroutine stack (up to 16 MB), or '\| limit plugin \<name\>'
to inspect a running plugin process. Share the output with support when the daemon
stops responding.

Mode: read-only | Wire: `ze-cmd:show-system-goroutines`
Usage: `show system goroutines`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `summary` -- Show the goroutine total and the count per state (the default)
- `recursive` -- Dump every goroutine stack, up to 16 MB (same as \| limit mode full)
- `limit` `<plugin|mode>` `<value>` -- Select the goroutine view by mode (summary, blocked, full), or inspect a running plugin process by endpoint name

### `show system kernel`

Returns running Linux kernel identity, vulnerability mitigations, redacted command line, appliance build provenance from /etc/ze/kernel-manifest.json, running-versus-installed verification checks, and explicit unavailable items. Use '\| status' or '\| summary' for compact views, '\| depth \<n\>' or '\| recursive' to expand nested branches, or a branch pipe ('\| runtime', '\| provenance', '\| mitigations', '\| patches', '\| verification', '\| get \<branch\>') to project one section.

Mode: read-only | Wire: `ze-host:show-system-kernel`
Usage: `show system kernel`
Answer shape: `doc`
Column orders: `installation-mode`, `runtime`, `provenance`, `verification`, `unavailable`; `installation-mode`, `release`, `architecture`, `machine`, `provenance`, `build-id`, `upstream-version`, `source-revision`, `status`, `checks`, `discrepancies`, `unavailable`; `release`, `architecture`, `machine`, `build-id`, `build-date`, `compiler`, `config-sha256`, `tainted`, `microcode-revision`, `command-line`, `command-line-redacted`, `version`, `security-flags`, `mitigations`; `status`, `manifest-path`, `reason`, `schema-version`, `kernel-release`, `architecture`, `upstream-version`, `source-revision`, `build-id`, `build-date`, `compiler`, `config-sha256`, `vmlinuz-sha256`, `source-url`, `source-sha256`, `builder`, `profile`, `patches`, `security-backports`; `name`, `status`, `detail`; `name`, `sha256`, `subject`, `security-backports`; `id`, `patch`, `upstream-commit`, `description`; `status`, `checks`, `discrepancies`; `name`, `status`, `runtime`, `expected`, `detail`; `field`, `runtime`, `expected`, `detail`; `item`, `reason`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Named chains:
- `mitigations` -- Show CPU vulnerability mitigations reported by sysfs (`get runtime.mitigations`)
- `patches` -- Show ordered kernel patches from build provenance (`get provenance.patches`)
- `provenance` -- Show appliance kernel build provenance manifest (`get provenance`)
- `runtime` -- Show live running kernel metadata and mitigations (`get runtime`)
- `verification` -- Show running-versus-installed kernel verification checks (`get verification`)

Command-specific:
- `status` -- Show kernel installation mode, provenance, and verification status
- `summary` -- Show compact running kernel and provenance summary
- `get` `<value>` -- Extract a single kernel audit branch or nested field
- `depth` `<value>` -- Expand kernel audit branches up to depth N
- `recursive` -- Expand every nested kernel audit branch

**Examples:**
- `show system kernel` -- Show running kernel metadata, mitigations, provenance, and verification
- `show system kernel | status` -- Show kernel installation mode, provenance, and verification status
- `show system kernel | mitigations` -- Show CPU vulnerability mitigations reported by sysfs
- `show system kernel | provenance` -- Show appliance kernel build provenance manifest
- `show system kernel | json` -- Show the full kernel audit document as JSON

**Subcommands:** `log`

### `show system kernel log`

Reads from /dev/kmsg. Filter by syslog level with '\| limit level \<emerg\|alert\|crit\|err\|warning\|notice\|info\|debug\|0..7\>' and bound message count with '\| first \<n\>' (1 to 10000, default 50). Linux only. Useful for spotting NIC errors or OOM events.

Mode: read-only | Wire: `ze-host:show-system-kernel-log`
Usage: `show system kernel log`
Answer shape: `tab`
Column orders: `level`, `sequence`, `timestamp-us`, `message`, `level-num`; `count`, `entries`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `first` `<value>` -- Return at most N newest kernel log messages (1-10000, default 50)
- `limit` `level` `<value>` -- Filter kernel log messages by maximum syslog level

### `show system memory`

Returns VmRSS, VmSize, VmSwap, and thread count from /proc/self/status
(Linux only). This is what the operating system reports the process is
using. For the Go runtime allocator view (heap, GC), use
'show runtime memory'.

Mode: read-only | Wire: `ze-cmd:show-system-memory-map`
Usage: `show system memory`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `plugin` `<value>` -- Inspect a running plugin process by endpoint name instead of the daemon

### `show system ntp`

The answer carries enabled false alone when NTP is off. Until an enabled
client has recorded its first state, the command returns an error,
because a state not known yet is not NTP off. An enabled client
answers whether it is synced, its source, the offset, the stratum
and the poll interval. The last-sync time is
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

### `show system profile`

Types: cpu (requires duration, e.g. 30s), heap, goroutine, allocs, mutex,
and block (instant snapshots). Bare output is pprof format you can open with
'go tool pprof'; pipe through '\| summary' for top functions in JSON.

Mode: read-only | Wire: `ze-cmd:show-system-profile`
Usage: `show system profile [type <cpu|heap|goroutine|allocs|mutex|block>] [duration <duration>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `type` | `enum` |  | `cpu`, `heap`, `goroutine`, `allocs`, `mutex`, `block` | Profile type. | The word is optional and the default is heap. Only cpu runs for a time and reads duration. The five others return at once. Bare output carries pprof bytes as base64 in data with format pprof-base64; pipe through '\| summary' for top functions in JSON. |
| `duration` | `string` |  |  | Profile duration. | The value is a Go duration with a unit, from 1s to 60s, and the default is 10s. Only a cpu profile reads it. A second cpu profile is refused while one runs. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `summary` -- Summarize top functions from the captured pprof profile
- `limit` `plugin` `<value>` -- Inspect a running plugin process by endpoint name instead of the daemon

### `show system reload`

Returns reload generation status alongside the bounded circular history of
recent configuration reload transactions (newest first, up to 32 entries). Pipe through
'\| status' for generation, last outcome, timestamp, and last operation ID alone; pipe
through '\| history' for transaction history with per-plugin verify/apply/rollback
timings; narrow history with '\| limit operation \<id\>' and '\| first \<1..32\>'.

Mode: read-only | Wire: `ze-cmd:show-system-reload`
Usage: `show system reload`
Answer shape: `doc`
Column orders: `status`, `history`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `first`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show the reload generation, last outcome, its time, and last operation ID alone
- `first` `<value>` -- Limit the reload history to the newest N transactions (1-32)
- `history` -- Show the reload transaction history alone, newest first
- `limit` `operation` `<value>` -- Narrow the reload history to one transaction by operation ID

### `show system sockets`

Every filter is optional and they combine. States use
kernel names (ESTABLISHED, LISTEN, TIME\_WAIT).
Linux only. Good for confirming listeners or spotting stuck connections.

Mode: read-only | Wire: `ze-cmd:show-system-sockets`
Usage: `show system sockets [protocol <tcp|udp>] [state <state>] [port <port>]`
Answer shape: `tab`
Address fields: `local-addr`, `remote-addr`
Column orders: `protocol`, `state`, `local-addr`, `local-port`, `remote-addr`, `remote-port`, `tx-queue`, `rx-queue`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `protocol` | `enum` |  | `tcp`, `udp` | Filter by protocol. | The word is optional. Absent, the list carries both protocols. Either protocol lists its IPv4 and its IPv6 sockets. Ze reads /proc/net/tcp and /proc/net/tcp6 for tcp, and the udp pair for udp. |
| `state` | `string` |  |  | Filter by socket state. | The value is a kernel state name such as established, listen or time\_wait, in any letter case. Only sockets in that state are listed. A UDP socket has no state to match. |
| `port` | `uint` |  |  | Filter by port number. | The value is a port number from 1 to 65535. A socket is listed when its local port or its remote port equals it. A value outside that range is ignored and the list is not filtered. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system subsystem list`

Shows you which components (bgp, dns, web, l2tp, etc.) are active,
stopped, or failed. Each row carries name, stage, running, command-count,
and process-mode ('internal' for in-daemon plugins or 'external' for forked
processes), plus pid for forked processes with a live OS PID (omitted for
in-daemon rows).

Mode: read-only | Wire: `ze-cmd:show-system-subsystem-list`
Usage: `show system subsystem list`
Answer shape: `tab`
Column orders: `name`, `stage`, `running`, `command-count`, `process-mode`, `pid`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system trace`

Inspect the always-on Go execution flight recorder and its in-memory
snapshot ring. Bare output returns recorder status and snapshot metadata
without raw trace bytes. Pipe through '\| limit id \<id\>' to fetch one snapshot
with base64 Go execution trace bytes for 'go tool trace'.

Mode: read-only | Wire: `ze-cmd:show-system-trace`
Usage: `show system trace`
Answer shape: `doc`
Column orders: `enabled`, `min-age`, `max-bytes`, `snapshot-count`, `max-snapshots`, `auto-capture-errors`, `snapshots`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `id` `<value>` -- Fetch one flight-recorder trace snapshot by ID

### `show system update`

Shows the active update backend, running version, latest available version, and
last check time. Package-managed DEB, RPM, and Homebrew installs report
package-manager ownership, refuse in-place binary mutations, and return the
host package-manager upgrade command.

Mode: read-only | Wire: `ze-update:show-system-update`
Usage: `show system update`
Answer shape: `doc`
Column orders: `status`, `backend`, `running-version`, `remote-version`, `update-available`, `last-check`, `download-status`, `staged-version`, `restart`, `server-paused`, `last-error`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Subcommands:** `history`

### `show system update history`

Lists the last 20 update events (checks, downloads, installs, and rollbacks)
with timestamps and outcomes. Package-managed DEB, RPM, and Homebrew installs
keep package upgrade history in the host package manager.

Mode: read-only | Wire: `ze-update:show-system-update-history`
Usage: `show system update history`
Answer shape: `tab`
Column orders: `timestamp`, `from`, `to`, `result`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show system watchdog`

Reports the always-on daemon liveness watchdog state, tick interval,
stall threshold, registered health probes, active hung command handlers, and
recent automatically captured stall records with bounded goroutine stacks.

Mode: read-only | Wire: `ze-cmd:show-system-watchdog`
Usage: `show system watchdog`
Answer shape: `doc`
Column orders: `running`, `ticks`, `stall-count`, `interval-ms`, `stall-threshold-ms`, `last-tick-at`, `probes`, `hung-handlers`, `recent-stalls`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show tcp-check`

Tries to open a TCP connection and reports success or failure with the
connection time. Use 'source \<IP\>' to bind a specific local address. Quick way
to verify a peer's BGP port is reachable.

Mode: read-only | Wire: `ze-diag:show-tcp-check`
Usage: `show tcp-check <host> <port> [source <source>] [timeout <timeout>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `host` | `string` | yes |  | Target host. | An IP address or a DNS name of at most 253 characters, which the dialer resolves. The answer echoes it in the host key. |
| `port` | `uint` | yes |  | Target port. | The TCP port to connect to, from 1 to 65535. Ze joins it to the host and dials that one endpoint. |
| `source` | `string` |  |  | Source IP address. | A local IP address the connection binds to before it dials. An address the host does not hold makes the dial fail. Absent, the kernel picks the source. |
| `timeout` | `string` |  |  | Connection timeout. | How long the dial waits before it reports timeout, from 1s to 30s. The default is 5s. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show thanks licence`

Prints one document: for each distinct licence text, the works it covers with
their copyright lines and source location, then the text as the works ship it.
The limit name pipe operation narrows it to one work (quote names containing spaces).

Mode: read-only | Wire: `ze-thanks:show-licence`
Usage: `show thanks licence`
Answer shape: `blob`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Print the licence of the one work with this exact name (quote names with spaces).

### `show thanks list`

Prints one row per third-party work this binary carries, with its version, licence, copyright
holder, the reason Ze uses it, its category and its source. Rows are ordered by category.

Mode: read-only | Wire: `ze-thanks:show-list`
Usage: `show thanks list`
Answer shape: `tab`
Column orders: `name`, `version`, `licence`, `copyright`, `why`, `category`, `source`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show traceroute`

Shows each hop with its IP and round-trip time. Dest can be an IP or hostname.
Defaults: 30 max hops, 3 probes per hop. Increase probes for more reliable RTT
measurements.

Mode: read-only, offline | Wire: `ze-traceroute:show-traceroute`
Usage: `show traceroute <destination> [max-hops <max-hops>] [timeout <timeout>] [probes <probes>] [do-not-fragment <honor-cache|bypass-cache>]`
Answer shape: `tab`
Address fields: `addr`
Column orders: `ttl`, `addr`, `rtt-ms`, `status`, `next-hop-mtu`, `next-hop-mtu-reported`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `destination` | `string` | yes |  | Host or IP address to probe. | The value is the first bare word of the command, or follows the destination keyword. Give a hostname or IP address. |
| `max-hops` | `uint` |  |  | Maximum number of hops. | The value is the largest time-to-live Ze probes, 1 to 64. The trace stops early when the target answers. Absent, the value is 30. |
| `timeout` | `string` |  |  | Timeout duration. | The value is the time Ze waits for one probe, in Go duration syntax, 1s to 30s. Absent, the value is 3s. |
| `probes` | `uint` |  |  | Number of probes per hop. | The value is the number of probes Ze sends at each time-to-live, 1 to 10. A hop reports the round-trip time of the last probe it answered. Absent, the value is 3. |
| `do-not-fragment` | `enum` |  | `honor-cache`, `bypass-cache` | Set the Don't Fragment bit; honor-cache obeys the cached path MTU, bypass-cache ignores it. | The keyword takes one of two values. honor-cache sets the Don't Fragment bit and honors the kernel's cached path MTU: a probe larger than the cached value is refused at send time, and a router's Fragmentation Needed answer updates the cache. bypass-cache sets the bit and ignores the cached value, so the probe is put on the wire at its full size. Absent, the kernel fragments a probe larger than the path, which is the behavior of before the keyword existed. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show traffic control`

Bare output lists every interface with its qdisc type and class/filter
counts. Pipe through '\| limit name \<interface\>' to show the full qdisc and
class breakdown of one interface. Use this to verify your shaping is applied.

Mode: read-only | Wire: `ze-traffic:show-traffic`
Usage: `show traffic control`
Answer shape: `tab`
Column orders: `interface`, `qdisc`, `handle`, `rate-bps`, `class-count`, `filter-count`, `bytes`, `packets`, `drops`, `overlimits`, `qlen`, `backlog`, `requeues`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Show the full qdisc and class breakdown of one interface

### `show traffic feature`

The signals are fan-out (distinct destinations), out/in
byte ratio (exfiltration), destination-port entropy, new-peer, rare-port/proto,
and coarse beaconing.
Shows the top source entities. Narrow to one source address with
'\| limit name \<address\>'.

Mode: read-only | Wire: `ze-trafficfeature:show-traffic-feature`
Usage: `show traffic feature`
Answer shape: `tab`
Address fields: `address`
Column orders: `address`, `fan-out`, `out-in-ratio`, `port-entropy`, `new-peer`, `rare-port`, `beaconing`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Narrow traffic feature signals to one source address

### `show traffic stat`

Shows all interfaces in the aggregated traffic snapshot. Narrow to
one interface with '\| limit name \<interface\>'.

Mode: read-only | Wire: `ze-trafficstat:show-traffic-stat`
Usage: `show traffic stat`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Narrow traffic statistics to one interface

### `show traffic usage`

Per destination/source port and protocol counters are always present; per-IP
top-talker counters appear when track-ip is enabled. Lists all monitored
interfaces wrapped in an interfaces array. Narrow to one interface with
'\| limit name \<interface\>'.

Mode: read-only | Wire: `ze-trafficusage:show-traffic-usage`
Usage: `show traffic usage`
Answer shape: `tab`
Column orders: `interface`, `ingress-ports`, `egress-ports`, `ingress-ips`, `egress-ips`, `map-entries`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `name` `<value>` -- Narrow traffic usage to one monitored interface

### `show uptime`

Returns the start time and elapsed uptime. Handy after a maintenance
window to confirm the process restarted.

Mode: read-only | Wire: `ze-cmd:show-uptime`
Usage: `show uptime`
Answer shape: `doc`
Column orders: `uptime`, `start-time`, `hardware`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show version`

You can verify which release is deployed on this box.

Mode: read-only, offline | Wire: `ze-cmd:show-version`
Usage: `show version`
Answer shape: `doc`
Column orders: `version`, `build`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `extensive` -- Also show the build details: commit, Go toolchain, platform and image

**Subcommands:** `list`

### `show version list`

Returns one row per installed Ze release with whether it is the latest, whether this command would run it, whether a daemon runs it, its owner, and its path. On a package install or appliance it returns one row.

Mode: read-only, offline | Wire: `ze-cmd:show-version-list`
Usage: `show version list`
Answer shape: `tab`
Column orders: `release`, `latest`, `selected`, `daemon-running`, `owner`, `path`, `vpp-bundle`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show vpn ipsec`

Lists every active IKE and Child Security Association with peer, negotiated
algorithms, byte counts, rekey timers, SPIs, NAT detection, traffic selectors,
and uptime. Narrow to one peer with '\| limit peer \<name\>', or inspect engine
health and compact totals with '\| status' or '\| summary'.

Mode: read-only | Wire: `ze-ike:show-vpn-ipsec`
Usage: `show vpn ipsec`
Answer shape: `tab`
Address fields: `virtual-ip`, `original-tsi`, `original-tsr`
Column orders: `peer-name`, `state`, `is-initiator`, `initiator-spi`, `responder-spi`, `encryption`, `integrity`, `dh-group`, `uptime-seconds`, `rekey-count`, `nat-detected`, `behind-nat`, `peer-behind-nat`, `original-tsi`, `original-tsr`, `peer-window-size`, `virtual-ip`, `created-at`, `established-at`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show IKE engine operational health and SA counts
- `summary` -- Show compact IPsec peer and SA totals
- `limit` `peer` `<value>` -- Narrow IPsec display to one peer by name

**Failures:**

| Error | Why | Fix |
|-------|-----|-----|
| ipsec engine not running | the IKEv2 engine is not running, so IPsec security associations cannot be read or cleared; this is not an empty SA table. Configure vpn ipsec and commit to start it, or run show doctor if vpn ipsec is already configured | `show vpn ipsec \| status` |

**Subcommands:** `dataplane`

### `show vpn ipsec dataplane drift`

Reports each Child SA the engine counts as
installed whose expected identity the kernel SAD does not hold. The command exits non-zero
when it finds drift, so a script CAN test it. A rekey window holds two SPIs and
is not drift.

Mode: read-only | Wire: `ze-ike:show-vpn-ipsec-dataplane-drift`
Usage: `show vpn ipsec dataplane drift`
Answer shape: `tab`
Column orders: `peer`, `direction`, `spi`, `if-id`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show vpn ipsec dataplane policy`

Lists each policy with its selector prefixes
and ports, direction, priority, upper-layer protocol, if\_id, interface index,
tunnel endpoints, and the peer that installed it. Each policy also names the SPD
that holds it (spd: node for if\_id 0, the bound XFRM interface, or if-id and the
number) and the job Ze installed it for (role), which reads unknown for a policy
Ze did not install. A per-socket policy, which overrides every SPD entry for its one
socket, reads spd socket, its direction in, out or fwd, and role esp-form-socket for
Ze's own ESP form reader, ike-bypass for its IKE sockets, ospf for an OSPFv3 socket
that requires IPsec, or socket-override for any other process's. A policy with no matching SA is the failure
this command exists to show. RFC 4301 Section 4.4 keeps the SPD and the SAD
separate, and so does this tree.

Mode: read-only | Wire: `ze-ike:show-vpn-ipsec-dataplane-policy`
Usage: `show vpn ipsec dataplane policy`
Answer shape: `tab`
Address fields: `src`, `dst`, `tunnel-src`, `tunnel-dst`
Column orders: `direction`, `action`, `src`, `dst`, `src-port`, `dst-port`, `upper-proto`, `priority`, `spd`, `role`, `mode`, `if-id`, `if-index`, `reqid`, `tunnel-src`, `tunnel-dst`, `owner`, `owner-known`, `icmp-error-return`, `icmp-error-yield`, `icmp-error-payload`, `displaced-final-entry`, `displaced-final-action`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show vpn ipsec dataplane sa`

Lists each installed ESP SA with its SPI,
addresses, mode, algorithms, replay window, byte and packet counters, and
timestamps. Narrow to one decimal SPI with '\| limit spi \<spi\>' (RFC 4303
Section 2.1 reserves SPI 0, so 0 is refused). Without a selector the command
dumps every SA, which on a device with many tunnels is one row per SA.

Mode: read-only | Wire: `ze-ike:show-vpn-ipsec-dataplane-sa`
Usage: `show vpn ipsec dataplane sa`
Answer shape: `tab`
Address fields: `src`, `dst`
Column orders: `spi`, `direction`, `src`, `dst`, `proto`, `mode`, `if-id`, `reqid`, `encryption`, `encryption-keybits`, `integrity`, `integrity-keybits`, `replay-window`, `esn`, `bytes`, `packets`, `bytes-hard`, `packets-hard`, `options-known`, `df-bit`, `dscp-map`, `icmp-error-check`, `added-at`, `used-at`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `spi` `<value>` -- Narrow installed SAs to one decimal SPI (1..4294967295)

### `show vpp`

Show VPP lifecycle state, API socket connectivity, and stats-segment
telemetry status including per-group health. Use \`show vpp \| telemetry\`
(or \`show vpp telemetry\`) to inspect the telemetry subtree alone.

Mode: read-only | Wire: `ze-vpp:show-vpp`
Usage: `show vpp`
Answer shape: `doc`
Column orders: `enabled`, `start-method`, `connected`, `api-socket`, `telemetry`; `name`, `enabled`, `state`, `last-poll`, `last-error`

**Requires backend:** `vpp`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Named chains:
- `telemetry` -- Show VPP stats-segment telemetry status and groups (`get telemetry`)

**Examples:**
- `show vpp` -- Show VPP lifecycle state and stats-segment telemetry health.
- `show vpp | telemetry` -- Show VPP stats-segment telemetry connectivity and per-group status.
- `show vpp | json` -- Show VPP lifecycle and telemetry status as JSON.

**Subcommands:** `runtime`, `trace`

### `show vpp runtime`

Returns per-node packet counts, vectors, clocks, and suspends. Helps you find
which node is the bottleneck. Requires the VPP backend.

Mode: read-only | Wire: `ze-iface:show-vpp-runtime`
Usage: `show vpp runtime`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show vpp trace clear`

Clears all packets so you can start a fresh trace. Requires the VPP backend.

Mode: read-only | Wire: `ze-iface:show-vpp-trace-clear`
Usage: `show vpp trace clear`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show vpp trace show`

Shows per-packet VPP graph node traversal. Requires the VPP backend.

Mode: read-only | Wire: `ze-iface:show-vpp-trace-show`
Usage: `show vpp trace show`
Answer shape: `doc`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show vpp trace start`

Default input node is dpdk-input, default capture is 100 packets (max 10000).
After starting, use 'show vpp trace show' to retrieve the captured packets.
Requires the VPP backend.

Mode: read-only | Wire: `ze-iface:show-vpp-trace-start`
Usage: `show vpp trace start [node <node>] [packets <packets>]`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `node` | `string` |  |  | VPP graph node to trace. | The VPP graph node whose incoming packets are captured, such as dpdk-input or ip4-input. Absent, the node is dpdk-input. |
| `packets` | `uint` |  |  | Number of packets to capture. | The capture stops after this many packets. Absent, it stops after 100. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `show vrrp`

Per virtual router: its group name, VRID, address family, state (initialize,
backup, master), configured and effective priority, virtual addresses, and the
macvlan device that carries the virtual MAC. The answer wraps the virtual routers in an
instances array. Narrow by parent interface with
'\| limit name \<interface\>', or view counters, health, or compact totals with
'\| statistics', '\| status', or '\| summary'.

Mode: read-only | Wire: `ze-vrrp:show-vrrp`
Usage: `show vrrp`
Answer shape: `tab`
Address fields: `virtual-addresses`
Column orders: `interface`, `unit`, `group`, `vrid`, `family`, `state`, `priority`, `effective-priority`, `virtual-addresses`, `device`, `version`, `is-owner`, `preempt`, `accept-mode`, `configured-interval-milliseconds`, `active-interval-milliseconds`, `since`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `status` -- Show VRRP operational health and instance counts
- `summary` -- Show compact VRRP virtual-router totals
- `limit` `name` `<value>` -- Select virtual routers hosted on one parent interface
- `statistics` -- Show per-virtual-router advertisement and packet-error counters

**Examples:**
- `show vrrp` -- Show all VRRP virtual routers
- `show vrrp | limit name eth0` -- Show virtual routers on parent interface eth0
- `show vrrp | statistics` -- Show per-virtual-router counters
- `show vrrp | status` -- Show VRRP operational health and virtual routers
- `show vrrp | summary` -- Show compact VRRP virtual-router totals

### `show warnings`

Displays any conditions that need your attention (degraded peers,
resource limits approaching, etc.). Pipe through '\| limit source \<name\>' to
narrow to a single subsystem.

Mode: read-only | Wire: `ze-cmd:show-warnings`
Usage: `show warnings`
Answer shape: `tab`
Column orders: `raised`, `updated`, `severity`, `source`, `code`, `subject`, `message`, `fix`, `operation-id`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

Command-specific:
- `limit` `source` `<value>` -- Filter active warnings by source subsystem

### `show yang completion`

Lists every valid completion point in the command tree.

Mode: read-only, offline | Wire: `ze-config-yang:show-yang-completion`
Usage: `show yang completion [min-prefix <min-prefix>]`
Answer shape: `tab`
Column orders: `prefix`, `path`, `min-chars`, `max-chars`, `siblings`; `name`, `source`, `type`, `description`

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
| `system command complete <partial>` | read-only | List the completion candidates for a partial command. |
| `system command help <name>` | read-only | Show the detailed help for one command. |
| `system command list` | read-only | List every command the daemon knows. |
| `system dispatch` | read-only | Dispatch a text command through the command dispatcher. |
| `system help` | read-only | List the subcommands the system verb accepts. |
| `system version api` | read-only | Show the IPC protocol version. |
| `system version software` | read-only | Show the ze software version. |

### `system command complete`

Ze completes a command NAME from the partial text. Write 'args' before the
command name to complete an ARGUMENT or a path value of that command instead, in
the form 'system command complete args \<cmd\> \[\<completed\>...\] \[\<partial\>\]'. The
command name can hold values typed inside the command path, written as the
invocation grammar writes them, or stop at a keyword that awaits a path value.
With no partial it lists every candidate. A builtin answers from the daemon's own
state, a plugin command from the plugin that registered it.

Mode: read-only | Wire: `ze-plugin:system-command-complete`
Usage: `system command complete <partial>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `partial` | `string` | yes |  | Partial command text | The text typed so far: every word after complete, or after the keyword partial, joined by one space. No word in it is read as a keyword. The candidates match it on a case-insensitive prefix, and a prefix that matches nothing answers an empty list. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `system command help`

The answer carries command, short-help, description, usage and source.
A plugin command also carries its timeout. An unknown name fails
with 'unknown command: \<name\>'.

Mode: read-only | Wire: `ze-plugin:system-command-help`
Usage: `system command help <name>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Command name | The full command name, as command list prints it: every word after help, or after the keyword name, joined by one space. No word in it is read as a keyword. A name that is a strict prefix of visible commands answers every visible command below it. Any other name in neither registry fails with unknown command. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

**Examples:**
- `system command help name "system command list"` -- Show detailed help, arguments, and pipe operations for system command list.
- `system command help name "system command list" | json` -- Show detailed help for system command list as JSON.

### `system command list`

The rows carry the built-in commands first, then the commands the plugins
registered. Each row carries the command name, its summary and its long
explanation. Add the word verbose to put the source of each row beside it.

Mode: read-only | Wire: `ze-plugin:system-command-list`
Usage: `system command list [verbose]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `verbose` | `flag` |  |  | Include each command's source. | The source names the plugin instance registered on the command path. If no plugin is registered there, the source is builtin. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `system dispatch`

Ze runs the command line typed after the keyword through the text
dispatcher the CLI uses. A plugin command is reachable this way. With no dispatcher, the
command fails with 'dispatcher not available'.

Mode: read-only | Wire: `ze-plugin:system-dispatch`
Usage: `system dispatch [command <command>]`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `command` | `string` |  |  | Command line to dispatch | The command line to run, as its words are typed. No word in it is read as a keyword of this command, so the line can hold the word command. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `system help`

The list carries the built-in commands first, then the commands the plugins
registered, each written as 'name - description'. A plugin command marked
hidden is left out. With no dispatcher, Ze answers a short fixed list
instead.

Mode: read-only | Wire: `ze-plugin:system-help`
Usage: `system help`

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

The document holds each licence text as its work ships it, after the works it covers and their copyright lines. The limit name pipe operation narrows it to one work; quote names with spaces.

Mode: offline

**Pipes:** not available

This command runs offline.

## update

| Command | Mode | Description |
|---------|------|-------------|
| `update bgp config` | daemon | Write the running peer set to the configuration file. |
| `update bgp peer <selector> prefix` | daemon | Refresh max-prefix limits from PeeringDB. |
| `update container image name <name>` | daemon | Fetch the named container's image again and move it to a new digest. |
| `update container image rollback name <name>` | daemon | Return the named container to its previous image and its writes. |
| `update data config <name> content <content>` | daemon | Import one config into the daemon's store as a new version. |
| `update data key <key> content <content>` | daemon | Write one runtime-state key into the daemon's store. |
| `update fleet divergence name <name> adopt <version>` | daemon, offline | Make the configuration a client holds the hub's configuration for it. |
| `update irr all` | daemon | Fetch every referenced IRR dataset now. |
| `update irr as-set <as-set>` | daemon | Fetch the IRR dataset of an AS-SET now. |
| `update irr asn <asn>` | daemon | Fetch the IRR dataset of an AS number now. |
| `update policy address-group <name>` | daemon | Fetch or resolve a sourced policy address group now. |
| `update resolve rir` | daemon | Refresh the RIR delegation table from the five registry delegation files. |
| `update serve` | daemon, offline | Show the update server's status, or start, stop and pause it. |
| `update serve pause` | daemon | Toggle the update server's pause. |
| `update serve start` | daemon | Start the update server and answer its listen address. |
| `update serve stop` | daemon | Stop the update server. |
| `update system firmware apply` | daemon | Run full upgrade or report package-manager upgrade ownership. |
| `update system firmware check` | daemon | Check for a new firmware version right now. |
| `update system firmware download` | daemon | Download the latest firmware image right now. |
| `update system firmware restart` | daemon | Reboot into the already-staged firmware. |
| `update system firmware rollback` | daemon | Print how to return to the previous firmware without changing it. |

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

### `update container image name`

The reference the container's configuration names is fetched again. When it
resolves to another digest, the container restarts on it with an empty
writable layer, and the image it ran stays as its previous generation. When
the digest is the same, nothing changes.

Mode: daemon | Wire: `ze-container:update-image`
Usage: `update container image name <name>`
Answer shape: `doc`
**Task support:** required

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Name of the container. | The name of a configured container, as its instance entry spells it. It is typed after the name keyword, which the leaf repeats. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update container image rollback name`

The container's current and previous generations swap, and the container
restarts on the image it ran before, with the writes it had. Ze never rolls
back on its own. A container with no previous generation is refused.

Mode: daemon | Wire: `ze-container:update-image-rollback`
Usage: `update container image rollback name <name>`
Answer shape: `doc`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Name of the container. | The name of a configured container, as its instance entry spells it. It is typed after the name keyword, which the leaf repeats. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `status`, `summary`, `get`, `depth`, `recursive`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update data config`

Imports one config through the store the daemon owns, so it works while ze
runs. For the daemon's own config, the content is staged as the candidate and
the same reload a SIGHUP runs promotes it: the config becomes active only when
the reload accepts it, and a refused config leaves the active config, its
pointers and the daemon unchanged, with the reload's reason in the refusal.
The import is refused while a confirmed or a monitored commit is open, with the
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
| `key` | `string` | yes |  | Store key, as show data list prints it | The key, as show data list prints it. |
| `content` | `string` | yes |  | Key bytes in base64, at most 195,840 bytes | The bytes to write, base64-encoded (RFC 4648 Section 4, with padding): 1 to 195,840 bytes, at most 261,120 characters. The value is never recorded. |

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
| `as-set` | `string` | yes |  | IRR AS-SET name. | Use an AS-SET name such as AS-EXAMPLE or a qualified name such as AS64500:AS-EXAMPLE. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update irr asn`

Asks PeeringDB for the AS-SET of the AS number, stores that
binding, then fetches and stores the AS-SET's prefixes.

Mode: daemon | Wire: `ze-irr:update-irr-asn`
Usage: `update irr asn <asn>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `asn` | `union` | yes |  | AS number. | Ze reads the AS number in plain decimal or dotted notation and converts it to a 32-bit value before the lookup. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update policy address-group`

Fetches a URL-sourced policy address group or resolves
every name in a DNS-sourced group immediately, stores
the updated dataset, notifies consumers, and resumes
scheduled polling if the group was previously cleared.

Mode: daemon | Wire: `ze-addressgroup:update`
Usage: `update policy address-group <name>`

**Arguments:**

| Name | Type | Required | Values | Summary | Description |
|------|------|----------|--------|---------|-------------|
| `name` | `string` | yes |  | Sourced policy address-group name. | Name of a configured URL- or DNS-sourced policy address group. Static cidr-only groups and unknown names are refused. |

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
| `listen` | `string` |  |  | Listen on this address:port (:8080, 192.0.2.1:8080, or localhost:8080; never a hostname). | The TCP address the server listens on: an empty host (such as :8080) to listen on every address, an IPv4 or bracketed IPv6 address (such as 192.0.2.1:8080 or \[::1\]:8080), or localhost:port. Never a hostname: Ze resolves no DNS name for a listener. Without it, the server listens on :8080. |
| `archive` | `string` |  |  | Serve this signed release archive path. | Path to a signed release archive (.tar.gz) to serve together with its \<archive\>.statement and \<archive\>.statement.sig sidecars. When omitted, update serve looks for \<executable\>.tar.gz and falls back to the running executable. |

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update serve stop`

Requests in flight get five seconds to finish before their connections are
closed. The command answers once the server has ended.

Mode: daemon | Wire: `ze-update:update-serve-stop`
Usage: `update serve stop`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update system firmware apply`

Runs the complete update cycle in one command where Ze owns the update
lifecycle (direct Linux installs). A gokrazy appliance refuses the command,
because gokrazy manages its image updates. On DEB, RPM, and Homebrew
installs, package-manager ownership applies: in-place binary mutations
are refused and the host package-manager upgrade command is returned.

Mode: daemon | Wire: `ze-update:system-firmware-apply`
Usage: `update system firmware apply`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update system firmware check`

Bypasses the scheduled interval timer and contacts the update server
immediately on direct installs. A gokrazy appliance refuses the check, because
gokrazy manages its image updates. Package-managed DEB, RPM, and Homebrew
installs keep package-manager ownership, refuse the check, and return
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

Activates an already-staged version on direct installs without
downloading. A gokrazy appliance refuses the command, because gokrazy manages
its image updates. Package-managed DEB, RPM, and Homebrew installs keep
package-manager ownership, refuse in-place restart mutations, and return the
host package-manager upgrade command.

Mode: daemon | Wire: `ze-update:system-firmware-restart`
Usage: `update system firmware restart`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

### `update system firmware rollback`

Changes nothing: the running daemon cannot roll back its own firmware, so Ze refuses.
On a direct install the refusal prints the three shell commands that return to the
previous release. DEB, RPM and Homebrew installs get the package manager's upgrade
command, and an appliance answers that it does not support this command.

Mode: daemon | Wire: `ze-update:system-firmware-rollback`
Usage: `update system firmware rollback`

**Pipes:** always: `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `transpose`, `vertical`, `wide`, `no-more`, `save`; with-rows: `status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`; when-streaming: `log`; local-only: `save` ([Pipe operators](#pipe-operators))

---

*566 commands total.*

## Hidden commands

### `request bgp adj-rib-in replay routes`

Answer one page of stored routes for a replay owner.

Owner: `bgp-adj-rib-in`

**Failures:**

| Error | Why | Fix |
|-------|-----|-----|
| request bgp adj-rib-in replay routes requires \<target\> \<from-index\> \[\<max-msg-id\>\] | Supply a target peer IP address and cursor, with optional max-msg-id or trailing family \<afi/safi\>. | `ze request bgp adj-rib-in replay routes <peer> <cursor> [<max-msg-id>] [family <afi/safi>]` |
| request bgp adj-rib-in replay routes: invalid target peer address \<target\> (expected an IP address) | The target peer argument must parse as an IPv4 or IPv6 address. | `ze request bgp adj-rib-in replay routes <peer> <cursor> [<max-msg-id>] [family <afi/safi>]` |
| request bgp adj-rib-in replay routes: source-progress requires exact form \<target\> 0 source-progress \<json\> | The source-progress projection takes exactly four arguments and cannot be combined with a family suffix. | `ze request bgp adj-rib-in replay routes <peer> 0 source-progress <json>` |
| request bgp adj-rib-in replay routes: invalid from-index \<from-index\> (expected a non-negative integer) | The sequence cursor must parse as an unsigned 64-bit integer. | `ze request bgp adj-rib-in replay routes <peer> <from-index> [<max-msg-id>]` |
| request bgp adj-rib-in replay routes: family requires \<afi/safi\> | The trailing family selector must name a registered address family. | `ze request bgp adj-rib-in replay routes <peer> 0\|<msg-id>:<store-sequence> [<max-msg-id>] family <afi/safi>` |
| request bgp adj-rib-in replay routes: invalid max-msg-id \<max-msg-id\> (expected a non-negative integer) | The upper message ID cut must parse as an unsigned 64-bit integer. | `ze request bgp adj-rib-in replay routes <peer> <cursor> <max-msg-id> [family <afi/safi>]` |
| request bgp adj-rib-in replay routes: invalid family replay cursor \<cursor\> (expected 0 or \<msg-id\>:\<store-sequence\>) | A family-scoped replay cursor must be 0 or two nonzero unsigned integers separated by a colon. | `ze request bgp adj-rib-in replay routes <peer> 0\|<msg-id>:<store-sequence> [<max-msg-id>] family <afi/safi>` |
| request bgp adj-rib-in replay routes: unknown family \<afi/safi\> | The requested address family is not registered. | `ze request bgp adj-rib-in replay routes <peer> 0\|<msg-id>:<store-sequence> [<max-msg-id>] family <afi/safi>` |
| request bgp adj-rib-in replay routes: eligible \<afi/safi\> route from source \<source\> has no receive message ID | Family-scoped replay orders routes by ascending receive message ID and cannot order a route without one. | `ze show rib bgp \| adj-rib-in \| status` |
| adj-rib-in replay source progress requires cursor zero | The source-progress projection reads committed source progress rather than resuming a route cursor. | `ze request bgp adj-rib-in replay routes <peer> 0 source-progress <json>` |
| decode adj-rib-in replay sources: invalid JSON payload | The source-progress payload must be a JSON array of ReplaySource objects. | `ze request bgp adj-rib-in replay routes <peer> 0 source-progress <json>` |
| adj-rib-in replay source progress batch exceeds its limit | One source-progress request may inspect at most ReplaySourceBatchMax sources at once. | `ze request bgp adj-rib-in replay routes <peer> 0 source-progress <json>` |
| adj-rib-in replay source progress requires a source address | Each source-progress entry must carry a valid IP address. | `ze request bgp adj-rib-in replay routes <peer> 0 source-progress <json>` |
| adj-rib-in replay source progress requires an original peer owner | Each source-progress entry must carry a nonzero original peer owner. | `ze request bgp adj-rib-in replay routes <peer> 0 source-progress <json>` |
| adj-rib-in replay source progress requires an original physical connection | Each source-progress entry must carry a nonzero connection ID. | `ze request bgp adj-rib-in replay routes <peer> 0 source-progress <json>` |
| adj-rib-in replay source progress requires a received UPDATE ID | Each source-progress entry must carry a nonzero received message ID. | `ze request bgp adj-rib-in replay routes <peer> 0 source-progress <json>` |
| adj-rib-in replay source progress: receive store was removed | The Adj-RIB-In store was removed and can no longer report committed source progress. | `ze show doctor` |
| adj-rib-in replay source progress: receive store entered terminal state | The Adj-RIB-In store stopped or failed terminally and can no longer report committed source progress. | `ze request restart` |
| adj-rib-in replay source progress names a different original address | The source-progress request named a different IP address than the live session recorded for that original peer owner. | `ze show rib bgp \| adj-rib-in \| status` |

### `request bgp rib refeed-local`

Rebuild direct local Adj-RIB-Out rows for one session and family.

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
| the captured destination session is no longer current | Direct-row refeed must preserve the destination's live captured owner and session. | `ze show rib bgp \| status` |
| direct-row refeed has no bound update-route sender | The RIB process cannot issue bound rebuild requests without an engine RPC sender. | `ze request plugin restart <configured-name>` |
| direct-row refeed did not complete before the deadline: \<cause\> | The command deadline expired before every direct row was rebuilt. | `ze show rib bgp \| status` |
| the captured destination session has ended | The destination session ended before direct-row refeed completed; its replacement session advertises current routes from scratch. | `ze show bgp peer \| limit ip <peer>` |
| direct row \<prefix\> has no stored sent receipt | A bound Expected rebuild requires the row's stored sent message receipt. | `ze show rib bgp \| status` |
| the captured destination session has ended: \<cause\> | The destination session retired before direct-row refeed completed; its replacement session advertises current routes from scratch. | `ze show bgp peer \| limit ip <peer>` |
| direct-row refeed request failed: \<cause\> | The bound rebuild request for \<prefix\> failed on the engine or transport. | `ze show rib bgp \| status` |
| direct-row refeed received no bound update-route output | The bound rebuild for \<prefix\> returned no writer output. | `ze show rib bgp \| status` |
| direct-row refeed failed for \<prefix\>: \<failure\> | The engine refused the bound rebuild for this direct row. | `ze show rib bgp \| status` |
| direct row \<prefix\> was not rebuilt: \<warnings\> | The final writer left the bound rebuild off the wire because its sent receipt was overtaken or its path is no longer current. | `ze show rib bgp \| status` |

### `request bgp rib refresh-selected`

Refresh the selected output of one session and family.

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
| the captured ordinary destination session is no longer current | Selected refresh must preserve the destination's live captured owner and session. | `ze show rib bgp \| status` |
| selected family refresh was refused: selected refresh dispatcher has stopped; reconnect the deciding process | The deciding dispatcher could not queue a refresh for the captured destination and family. | `ze show rib bgp \| status` |
| selected family refresh was refused: selected refresh names no admitted destination Session; use its current ordinary UP receipt | The deciding dispatcher could not queue a refresh for the captured destination and family. | `ze show rib bgp \| status` |
| selected family refresh was refused: selected refresh owner differs from its captured destination; preserve the original Peer owner | The deciding dispatcher could not queue a refresh for the captured destination and family. | `ze show rib bgp \| status` |
| selected family refresh was refused: selected output to \<peer\> Session \<destination-session\> was refused because the engine retired that Session (\<cause\>); its routes leave with the Session's DOWN and its successor Session sends its own initial sync, so repeat the operation once the peer is established again | The deciding dispatcher could not queue a refresh for the captured destination and family. | `ze show rib bgp \| status` |
| selected family refresh was refused: selected refresh family was not registered for this captured Session; use a family from its OPEN | The deciding dispatcher could not queue a refresh for the captured destination and family. | `ze show rib bgp \| status` |
| selected family refresh was refused: selected refresh marker writer is unavailable; bind the SDK refresh operation before admitting destinations | The deciding dispatcher could not queue a refresh for the captured destination and family. | `ze show rib bgp \| status` |
| selected family refresh was refused: selected refresh owner differs from the active captured Session; preserve the original peer owner | The deciding dispatcher could not queue a refresh for the captured destination and family. | `ze show rib bgp \| status` |
| selected family refresh was refused: selected refresh owner differs from the queued captured Session; preserve the original peer owner | The deciding dispatcher could not queue a refresh for the captured destination and family. | `ze show rib bgp \| status` |
| the selected refresh dispatcher failed fatally: \<cause\> | The dispatcher stopped deciding output for every destination, so no refresh can settle. | `ze request plugin restart <configured-name>` |
| selected family refresh did not settle: \<cause\> | The destination refresh did not finish before the command deadline or its captured session ended. | `ze show rib bgp \| status` |
