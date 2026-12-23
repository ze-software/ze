# Resolution Component

<!-- source: internal/component/resolve/resolvers.go -- Resolvers container -->

The resolution component (`internal/component/resolve/`) consolidates all external
data resolution services under a unified tree. Each resolver keeps its own typed API
and is constructed explicitly at hub startup.

## Structure

| Package | Purpose | Cache |
|---------|---------|-------|
| `resolve/` | `Resolvers` container struct | N/A |
| `resolve/cache/` | Generic TTL cache (map + mutex + expiry) | Shared by Cymru, PeeringDB, IRR |
| `resolve/dns/` | DNS resolver (miekg/dns wire protocol) | Own TTL-from-response LRU cache |
| `resolve/cymru/` | Team Cymru ASN name resolution via TXT DNS | 1h via shared cache |
| `resolve/peeringdb/` | PeeringDB HTTP client for prefix counts and AS-SETs | 1h via shared cache |
| `resolve/irr/` | IRR whois client for AS-SET expansion and RIR delegation table | 1h via shared cache |
| `resolve/irr/store/` | IRR prefix resolution (`PrefixStore`), and the stored dataset, pointer, binding and interest values with their reader | In-memory map; the `irr` plugin's keys under `meta/irr-*` |
| `resolve/cli/` | Offline `ze resolve` subcommand | Per-invocation |
| `resolve/cmd/` | Daemon dispatcher RPC handlers, cache clearing, and RIR doctor checks | Uses hub resolvers |
| `resolve/yang/` | Resolver API YANG module | N/A |

<!-- source: internal/component/resolve/dns/resolver.go -- DNS resolver -->
<!-- source: internal/component/resolve/cymru/cymru.go -- Cymru resolver -->
<!-- source: internal/component/resolve/peeringdb/client.go -- PeeringDB client -->
<!-- source: internal/component/resolve/irr/client.go -- IRR whois client -->
<!-- source: internal/component/resolve/irr/store/store.go -- IRR prefix store -->

## Construction

Hub startup creates a single `Resolvers` struct with one shared DNS instance.
The DNS instance asks the router's resolver selection, every server in order,
and `newResolvers` keeps it equal to that selection on each lease change and
reload by watching `system.ProcessResolvers` (`docs/features/dns-resolver.md`,
"Where the router's servers come from").
Cymru receives a TXT resolver function wired to the DNS resolver. PeeringDB
takes the URL `system/peeringdb/url` declares. The IRR client takes an empty server and falls back to `whois.radb.net`: no
config leaf reaches the hub's IRR resolver, and `system/irr` configures the
`irr` plugin's own client rather than this one.

<!-- source: cmd/ze/hub/main_system.go -- newResolvers -->
<!-- source: internal/component/resolve/irr/client.go -- NewIRR -->

## Consumers

| Consumer | Resolver | Entry Point |
|----------|----------|-------------|
| Web UI ASN decoration | Cymru | `internal/component/web/decorator_asn.go` via `NewASNNameDecoratorFromCymru` |
| Looking glass AS names (peer tables, peer detail, graphs) | Cymru | the `resolve cymru asn-name` command through the dispatcher (`internal/component/lg/as_names.go`); the looking glass holds no resolver |
| Prefix update command | PeeringDB | `internal/component/bgp/plugins/cmd/peer/prefix_update.go` imports `resolve/peeringdb` |

`CymruResolver.LookupASNName` has three answers, and each caller branches on
all three: a name; `""` with no error when Team Cymru publishes no record for
the AS (NXDOMAIN, which every private and documentation AS number answers);
and an error when the name could not be learned (the TXT query failed, every
name server answered a server failure, or the record is not Team Cymru's
format). Only a name is cached. The hub's Cymru asks through
`dns.Resolver.ResolveTXTWithin`, which ends the exchange at the caller's
deadline and shares the time between the name servers, so the looking glass's page budget and the origin pipe's timeout
bound the query. `resolve cymru asn-name` answers `{"name": "(unknown)"}` for
the second answer and an error for the third.
<!-- source: internal/component/resolve/cymru/cymru.go -- LookupASNName -->
<!-- source: internal/component/resolve/dns/resolver.go -- ResolveTXTWithin -->

## Dependencies

```
cymru --> resolve/dns (sibling import, TXT queries)
peeringdb --> resolve/irr (AS-SET name validation)
irr/store --> resolve/irr (PrefixList, LookupPrefixes)
irr/store --> resolve/peeringdb (the client `clear peeringdb cache` reaches)
```

These are genuine data dependencies, not architectural coupling. `irr/store` is
a subpackage of `irr` precisely so it can import `peeringdb` without a cycle:
`peeringdb --> irr` and `irr` never imports the store, so
`store --> peeringdb --> irr` stays acyclic.

## PeeringDB Prefix Data

<!-- source: internal/component/resolve/peeringdb/client.go -- PeeringDB HTTP client -->

`update bgp peer <selector> prefix` fills each peer's prefix maximum from
PeeringDB and applies a margin, default 10% (with a 1s inter-request rate limit
in `internal/component/bgp/plugins/cmd/peer/prefix_update.go`).

- **Query PeeringDB at runtime.** The first design built a data pipeline:
  embedded routing data, a ZeFS store, build scripts and a source-url config
  leaf. Querying the service directly removes all four.
- **The settings live in `system { peeringdb { } }`, not under `bgp`.**
  PeeringDB is an external service, not a BGP concept, and another subsystem
  can use it later.
- **One hidden `updated` leaf per family under `prefix`.** Each family keeps its
  own refresh date (`PeerSettings.PrefixUpdated`, keyed by family), and
  peer-level reporting uses the oldest date (`Peer.oldestPrefixUpdated`).
- **Staleness is fixed at 180 days.** Six months is a defensible interval for
  every operator, and a configurable threshold is one more knob to explain.

`show bgp peer | limit name <name>` reports `prefix-updated` when the peer
has a refresh date. If that date is more than 180 days old, the row also
shows `prefix-stale`. The `ze_bgp_prefix_ratio` and `ze_bgp_prefix_stale`
gauges use the same data. Startup logs a warning per peer with stale data.
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- addPeerDetailFields, registerBgpPeerPipes -->

`PeerInfo.PrefixUpdated` is populated from `Peer.oldestPrefixUpdated()` (reading
`PeerSettings.PrefixUpdated`) in `internal/component/bgp/reactor/reactor_api.go`.
The peer detail handler computes staleness inline, because it cannot import the
reactor package.

## IRR Prefix Store

<!-- source: internal/component/resolve/irr/store/store.go -- PrefixStore -->

`resolve/irr/store` is a cache of IRR-resolved prefix lists keyed by the AS-SET
each was queried for (`Refresh(ctx, asSet)`): the IRR prefix lookup and the
in-memory copy of the answers. It writes nothing durable, and it discovers no
AS-SET. The `irr` plugin asks PeeringDB for the set of a bare AS number itself
and stores the answer as a binding (`docs/architecture/irr-owner.md`): the
first AS-SET PeeringDB names, the literal `AS<asn>` when it names none or holds
no network of that number (`peeringdb.ErrASNNotRegistered`), and on
a PeeringDB failure the set already bound, or the literal, marked unconfirmed,
when nothing is bound, so an outage never changes the queried set. The store holds a PeeringDB
client only for `clear peeringdb cache`. The PeeringDB client caches each
answer for an hour, and once PeeringDB has answered for an AS number the `irr`
plugin asks again only when its set is due, so an
upstream AS-SET change is followed at the first refresh after the cached
answer expires: up to about two hours at the `irr`
plugin's default `system irr refresh-interval` of 3600 seconds, and up to a day
at 86400. A commit that changes `system irr` or `system peeringdb url` resets
the cache, because the `irr` plugin then builds new clients (`installConfig`,
`useClients`); a commit that leaves both unchanged keeps it.

The `irr` plugin is the only user of a `PrefixStore`, one per configured
server. It stores each answer itself as a dataset
(`docs/architecture/irr-owner.md`), and `Seed` installs each stored dataset as
the copy the next answer merges into, so the per-family rule below holds
across a restart. `bgp-filter-irr` and `firewall-irr` keep no `PrefixStore`:
they read the `irr` plugin's datasets through the reader in `consumer.go`
(`irr-owner.md`, "What a consumer reads").
<!-- source: internal/component/resolve/irr/store/store.go -- New, Seed, Refresh -->

The firewall's old per-entry keys `meta/irr/{name}` are converted to datasets
by the `irr` plugin at its first start (`irr-owner.md`, "Converting the
firewall's stored lists"). The older single-blob key `meta/bgp/irr-cache` is no
longer registered: nothing reads or converts it.

### An empty answer never replaces cached prefixes

An IRR server is a third party, so an unhelpful answer is an expected state
rather than an exception. `Refresh` writes new prefixes only when the lookup
returned some. A lookup that errored, and a lookup that succeeded and returned
nothing, both keep the cached prefixes and set `StaleSince` on the entry; the
second returns `ErrNoPrefixes`. Every consumer therefore keeps enforcing the
last data it had rather than an empty list, which for a firewall interface
binding means a drop-everything ruleset and for the BGP filter means rejecting
every UPDATE from the peer.

The decision is made per FAMILY, because each family is enforced separately.
IPv4 and IPv6 are two queries, and a server that holds no IPv6 route objects
answers the second one exactly as a server having a bad minute does: `D`, which
`lookupFamilyPrefixes` reads as an empty family and not as an error. `commit`
therefore keeps the cached prefixes of any family the answer carried nothing
for, dates the entry by the oldest data it now holds, and sets `StaleSince`. The
lookup still counts as a success, because it did learn prefixes. Without this,
an AS-SET that answered for IPv4 and not for IPv6 replaced the entry wholesale,
and the interface binding that lost its IPv6 accept term dropped every IPv6
packet arriving on the port: `buildIfaceTables` emits one accept term per family
that has prefixes and one drop term that names no family.

The merge applies only to an entry resolved for the same AS-SET as the answer.
A cached family of another AS-SET says nothing about the set now queried, so an
answer for a new set replaces the entry whole, and the family it carried nothing
for is empty.
A refresh for another AS-SET that learns nothing leaves the stored entry
labeled with the set its prefixes were resolved for (`markStale`), so the next
answer for the new set is not merged either. The entry `Refresh` returns on that
path names the queried set and carries the prefixes still enforced.
A lookup whose context is cancelled before the install commits nothing: the
check runs under the store lock, `Refresh` returns the context's error and the
entry still enforced. The `irr` plugin runs every lookup under the plugin's
own context, which ends when the plugin stops, so a lookup still in flight at
stop installs nothing in the cache the stored datasets are merged from.
<!-- source: internal/component/resolve/irr/store/store.go -- commit -->

`CachedEntry.Stale` reports the condition, and `Purge` is the deliberate way to
remove prefixes for a name that is gone upstream.

The cache validates lookup names. The `irr` owner validates stored entries.

- `validateName` rejects `.` and names containing `..` before constructing a
  key. These names cannot identify a cache entry safely.
  <!-- source: internal/component/resolve/irr/store/store.go -- validateName -->
- During conversion of legacy JSON entries, `convertLegacyKey` compares each
  key's name segment with the JSON `Name`. A value under `meta/irr/AS13335`
  that claims `"name":"AS99999"` stays stored and is reported as unreadable.
  <!-- source: internal/plugins/irr/legacy.go -- convertLegacy, convertLegacyKey -->
- The cache stays in memory. The `irr` owner persists datasets through the
  supplied state interface; neither opens a separate writer.
  <!-- source: internal/component/resolve/irr/store/store.go -- New -->
  <!-- source: internal/plugins/irr/datasets.go -- writeDataset -->

## RIR Delegation Table

The delegation table maps an AS number to the Regional Internet Registry that
holds it, and to that registry's whois host. Two sources carry it, one format
reads both, and the newer of the two answers.

### The shipped seed

`internal/component/resolve/irr/rir-delegation.txt` is the table the binary
ships. `seed.go` embeds it and parses it once, so a lookup needs no network, no
daemon and no file on disk. Each line is `<start> <end> <registry-token>`. The
registry display name and its whois host are Go constants, so the file carries
the token alone and neither is repeated on 11,000 lines.
<!-- source: internal/component/resolve/irr/seed.go -- seedDelegation, seedTable -->

A comment header opens the file with `Generated:`, the date the registries'
data was collected, and one `Source:` line for each of the five delegation
files it was built from.
<!-- source: internal/component/resolve/irr/rir.go -- delegationTableHeader, RenderDelegationTable -->

`./le data asn-delegation update` rewrites that file. It reads the five registry delegation
files, parses each one, sorts, collapses adjacent ranges of one registry, and
writes the whole table in one call. It is the one generator whose input is the
network rather than the tree, so it has no check twin: a checkout cannot be
compared against it without asking five registries what they publish today.
<!-- source: internal/le/data/asndelegation/ianaasn.go -- Write -->

### The stored copy

`update resolve rir` refreshes the table into the managed store under the
`meta/rir/delegation` key. The refresh is all or nothing: a registry that does
not answer, or answers something the parser refuses, stops the run and names
its URL, so the previous table stays whole. A run that reached all five and
took no ASN record from them stops as well, because an empty table is not a
smaller answer, it is every AS number becoming unanswerable. The write goes
through `statestore.Put`, which is the config system's own zefs handle: a
second handle in that process would make the next config flush re-encode from a
stale tree and drop every state key.
<!-- source: internal/component/resolve/cmd/rir.go -- handleRIRRefresh -->
<!-- source: internal/component/resolve/irr/rir.go -- FetchDelegationTable -->

`./le data asn-delegation update` and `update resolve rir` run the same recipe. The parse,
the collapse, the date and the render all belong to the `irr` package, and both
callers reach them through `irr.FetchDelegationTable`. Two copies of that
recipe existed until 2026-09-02, and each held a guard the other lacked.
<!-- source: internal/component/resolve/irr/rir.go -- FetchDelegationTable, RenderDelegationTable -->

### Where the files are read from

Each registry publishes its own delegation file, and `system/rir` names a URL
to read instead, per registry:

```
system {
    rir {
        delegation-source ripencc { url "https://mirror.example.com/delegated-ripencc-extended-latest"; }
    }
}
```

A registry with no block is read from the file it publishes, so mirroring the
one registry a network blocks takes one block rather than five. The key is the
token the delegation files themselves write: `ripencc`, `arin`, `apnic`,
`afrinic`, `lacnic`. A source keyed by anything else is an error rather than a
source nobody reads.
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- system/rir/delegation-source -->
<!-- source: internal/component/resolve/irr/rir.go -- delegationSourceURLs -->

A source is HTTPS, or plain HTTP from the host itself. What the rule protects is
the ANSWER: this table decides which registry Ze reports as holding an AS
number, so a transport nobody authenticates must not carry it off the box. The
host is compared after parsing rather than by prefix, so
`http://127.0.0.1.example.com` is not loopback. The same rule guards the
self-update URLs, and it carried that prefix test until 2026-09-03.

A URL that carries `user:password@host` is admitted, because a fetch may need
credentials, and it is never written out whole: every site that names one logs
and wraps it through `redact.URL`, which keeps the scheme, host and path and
replaces the userinfo. The refusal above is about the TRANSPORT; this is about
the log, and a URL an operator typed once reaches a log file that is read by
more people than the config is.
<!-- source: internal/component/config/validators.go -- ValidateFetchURL, DelegationSourceValidator -->
<!-- source: internal/core/redact/redact.go -- URL, URLError -->
<!-- source: internal/component/config/system/update.go -- ValidateUpdateCheckURL -->

The sources are read from the config tree when the command RUNS, not at
startup. `SystemConfig` is built once and never re-applied to the resolvers, so
a source read at startup would serve a stale mirror until a restart. A config
file that will not open stops the refresh rather than falling back to the
published files, because an operator who named a mirror did not ask for them.
<!-- source: internal/component/resolve/cmd/rir.go -- configuredDelegationSources -->

The URLs a run read travel with the table it built, and the file it stores names
them in its `Source:` lines. A stored table therefore says where its ranges came
from, rather than where they usually come from.
<!-- source: internal/component/resolve/irr/rir.go -- DelegationTable, RenderDelegationTable -->

### Which source answers

The stored copy answers when its `Generated:` date is strictly after the
seed's, and the seed answers otherwise. An upgrade that ships fresher data than
the last refresh stored therefore takes over on its own, with nothing to
configure. A stored copy that cannot be parsed is passed over, the seed
answers, and the reason is logged: a half-read table is never used.
<!-- source: internal/component/resolve/irr/stored.go -- preferStoredDelegation -->

Nothing is cached between lookups. The seed is parsed once, because embedded
bytes never change, and the stored copy is read and parsed on every lookup. The
answer after a refresh therefore comes from what that refresh stored, with no
restart to remember and no invalidation to get wrong. The cost is one store
read for each lookup, which an operator command can afford and a wire path
could not.
<!-- source: internal/component/resolve/irr/stored.go -- delegationTable -->

### The two read paths

| Process | How it reads the stored copy |
|---------|------------------------------|
| The daemon, where a state store is registered | `statestore.Get` on the config system's own handle |
| Every other process: the host CLI, a plugin process | `storage.OpenReadOnly` on the resolved config directory; reads `database/` without acquiring writer ownership |

<!-- source: internal/component/resolve/irr/stored.go -- storedDelegation, storedDelegationFile -->

Neither path writes. Tree values are installed by atomic rename, so a host can
read them while the daemon owns the store. A store that exists and cannot be
read answers "nothing stored" and logs the reason; the shipped seed remains
available without treating damaged bytes as a delegation table.
<!-- source: internal/component/resolve/irr/stored.go -- storedDelegationFile -->

### Three answers, never two

A lookup has three outcomes and every caller branches on all three: the
registry that holds the AS number, `ErrASNUnallocated` for a table that was
read and holds no range covering it, and any other error for a table that could
not be read. "Nobody holds this AS number" and "I could not find out" are
different answers, and neither is ever reported as the other.
<!-- source: internal/component/resolve/irr/rir.go -- RegistryForASN, ErrASNUnallocated -->

## CLI

<!-- source: internal/component/resolve/cli/main.go -- resolve CLI dispatch -->

The `ze resolve` offline command exposes all resolvers as standalone tools.
Each subcommand creates a fresh resolver instance, queries, prints, and exits.
No running daemon required.

| Command | Flags | Output |
|---------|-------|--------|
| `ze resolve dns --server <host> <a\|aaaa\|txt\|ptr> <name>` | `--server` (required) | One record per line |
| `ze resolve cymru --dns-server <host> asn-name <asn>` | `--dns-server` (required) | Org name |
| `ze resolve peeringdb [--url <url>] max-prefix <asn>` | `--url` | `ipv4: N` / `ipv6: N` |
| `ze resolve peeringdb [--url <url>] as-set <asn>` | `--url` | One AS-SET per line |
| `ze resolve irr [--server <host>] as-set <name>` | `--server` | One `AS<N>` per line |
| `ze resolve irr [--server <host>] prefix <name>` | `--server` | One prefix per line |
| `ze resolve rir <asn>` | none | Registry name and its whois server |

`ze resolve rir` is the one subcommand that reaches no network. It reads the RIR
delegation table, so it answers with the cable unplugged. An AS number in no
delegated range and a table that cannot be read are two different answers: the
first names the range, the second names the table, and both exit 1. The table it
reads is the copy `update resolve rir` stored, when that copy was generated after
the seed the binary ships, and the shipped seed in every other case. On the host
the stored copy is read from the `database/` store in the config folder, opened
read-only, and only when that store exists.
<!-- source: internal/component/resolve/irr/rir.go -- RegistryForASN -->
<!-- source: internal/component/resolve/irr/stored.go -- preferStoredDelegation -->

### The two daemon commands

Inside the daemon the same table answers two commands. Both are declared in
`internal/plugins/resolve-cmd/yang/ze-resolve-cmd.yang`, as a `container`
carrying a `ze:command` extension, which is how every `ze-resolve:` method of
this component is declared, `ze-resolve:show-rir` and `ze-resolve:update-rir`
alike: the prefix names the component, and the verb is part of the name.

| Command | Wire method | Answers |
|---------|-------------|---------|
| `show resolve rir <asn>` | `ze-resolve:show-rir` | `asn`, `registry`, `whois`, `range-start`, `range-end` |
| `update resolve rir` | `ze-resolve:update-rir` | `key`, `ranges`, `generated` |

<!-- source: internal/component/resolve/cmd/register_rir.go -- the two RPC registrations -->
<!-- source: internal/component/resolve/cmd/rir.go -- handleRIRASN, handleRIRRefresh -->

Both answer structured data, so `| json`, `| yaml` and `| table` each render
it. A refresh that stored nothing reports an error and never reports success:
`statestore.Put` answers `(false, nil)` when no store is registered, and that
is a failure to store rather than a successful one.
<!-- source: internal/component/resolve/cmd/rir.go -- handleRIRRefresh -->

## Clearing a resolver cache

The PeeringDB, IRR and Team Cymru clients each keep a one-hour TTL cache
(`internal/component/resolve/cache`). Three operator commands empty them, all
of a cache or one key:

| Command | Clears | Key form |
|---------|--------|----------|
| `clear peeringdb cache all` / `asn <as-number>` | prefix counts and AS-SET names, keyed by AS number | decimal or asdot, through `asn.Parse` |
| `clear irr cache all` / `as-set <name>` | AS-SET members and prefix lists, keyed by AS-SET name | the name as it was looked up, exact match |
| `clear cymru cache all` / `address <ip-address>` | address origins (and, for `all`, AS names) | IPv4 or IPv6, any spelling: the origin is keyed by the canonical address |

The bare `clear <name> cache` has no `ze:command`, so the dispatcher refuses it
and lists the two forms: a prefix typed short never clears everything.

More than one client of each kind is alive at once, and each has an owner that
answers the clear for it. The hub builds one Cymru, one PeeringDB and one IRR
client at startup (`cmd/ze/hub/main_system.go`), and the handler clears those
itself. A plugin that holds clients declares the caches at Stage 1
(`rpc.DeclareRegistrationInput.ResolverCaches`, set by the SDK's
`OnResolverCacheClear`), and the handler asks each plugin that declared the
cache through the `ze-plugin-callback:resolver-cache-clear` callback
(`pluginserver.Server.ResolverCacheOwners`, `CallResolverCacheClear`). The
callback runs over the plugin connection, so an external-process plugin is
reached the same way as an internal one; no list of owners exists anywhere.
`irr` declares `irr` and `peeringdb`, and answers from its prefix store
(`store.PrefixStore.ClearResolverCache`), which holds the clients
the last configure installed through `UseClients`. A client a reload replaced is
not the store's any more, so it is neither cleared nor counted, and
the counts are exact. The client `bgp peer prefix update` builds lives for one
command and is never consulted again, so it has no owner and no clear reaches
it. Stage 1 refuses a cache name ze does not have, or one named twice.

Answers: `{"action":"clear-all","removed":N,"owners":[...]}` for `all`, and
`{"action":"delete-entry","<leaf>":<key>,"found":bool,"removed":N,"owners":[...]}`
for one key, where the leaf is `as-number`, `name` or `ip-address`, `found` is
true when any owner removed an entry, and each `owners` row is
`{"owner":<"hub" or the plugin name>,"removed":N}`. A plugin that does not
answer within five seconds makes the whole command an error naming it, rather
than counting it as an owner that held nothing. The other owners were already
cleared by then: the error gives the count they removed, and its data carries
the same `removed` total and `owners` rows as a success, listing only the owners
that answered.

Two things a clear does not reach. The IRR prefix store
(`internal/component/resolve/irr/store`) is the filters' durable copy and not a
cache, so `clear irr cache` leaves it. The Cymru lookups go through the hub DNS
resolver, which keeps its own TTL cache of the TXT answers, so the lookup after
`clear cymru cache` can be answered from the DNS cache rather than by the
network, until that entry expires or the DNS cache is cleared too.

<!-- source: internal/component/resolve/cmd/clear_caches.go -- handleClearPeeringDBCacheAll, handleClearIRRCacheASSet, handleClearCymruCacheAddress -->
<!-- source: internal/component/resolve/cmd/clear_caches.go -- clearEveryOwner, clearAnswer -->
<!-- source: internal/component/plugin/server/resolver_cache.go -- ResolverCacheOwners, CallResolverCacheClear, validateResolverCacheDecls -->
<!-- source: internal/component/resolve/irr/store/clear.go -- ClearResolverCache -->
<!-- source: pkg/plugin/rpc/resolver_cache.go -- ResolverCacheClearInput, ResolverCacheClearOutput -->

## DNS Config

DNS resolver configuration comes from YANG (`ze-system-conf.yang`):
`system/name-server` (leaf-list of IP addresses), `system/dns-source` (resolver
source precedence), and `system/dns` with leaves: `resolv-conf-path`,
`timeout`, `cache-size`, `cache-ttl`, and `dnssec-validation`.

Ze itself never reads or uses `/etc/resolv.conf` on any platform. The router's
in-memory resolver registry (`system.Resolvers`) derives servers exclusively
from configured `system/name-server` entries and dynamically learned sources
(DHCPv4, DHCPv6, PPPoE IPCP, RA RDNSS), and offline `ze resolve dns` / `ze
resolve cymru` require an explicit `--server` / `--dns-server` flag. With no
server configured or learned, queries fail closed (`no DNS server configured`).

`system/dns/resolv-conf-path` defaults to `""` (writing disabled everywhere)
and exists solely as an opt-in output writer for other programs on
non-appliance Linux hosts (`linux && !ze_appliance`). Writing is compiled out
on the appliance build (`ze_appliance`). Before plugins start, `Prepare`
publishes configured and learned servers to in-memory watchers without touching
`resolv.conf`; `Configure` runs after engine startup and PID creation succeed.
`ze doctor` accepts an unset or empty `resolv-conf-path` on `gokrazy`, warns
with `doctor-config-platform-mismatch` on any non-empty value on `gokrazy`, and
skips `resolv-conf-path` writability probing on `gokrazy`.

<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- system DNS config -->
<!-- source: internal/component/config/system/system.go -- ExtractSystemConfig, default ResolvConfPath -->
<!-- source: internal/component/config/system/resolv.go -- Resolvers, Prepare, Configure, flush -->
<!-- source: internal/component/config/system/resolv_linux.go -- resolvConfSupported, writeResolvFile -->
<!-- source: internal/component/config/system/resolv_other.go -- resolvConfSupported, non-Linux and appliance stub -->
<!-- source: internal/component/config/system/doctor.go -- checkResolvConfPath, effectiveResolvConfPath -->
<!-- source: internal/component/doctor/checks_storage.go -- checkWritableDestinations -->
<!-- source: internal/component/resolve/cli/local_servers.go -- localServers -->
<!-- source: internal/core/dnssource/record.go -- Record, ReceivedAddresses, liveAddresses -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig, startup Prepare and Configure -->
<!-- source: cmd/ze/hub/main_system.go -- newResolvers, applyResolvConf -->
<!-- source: cmd/ze/hub/service_web.go -- runWebOnly -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Ze itself never reads or uses `resolv.conf` on any platform: it obtains DNS servers exclusively from configured `name-server` entries and dynamically learned sources (DHCPv4, DHCPv6, PPPoE IPCP, RA RDNSS) through the in-memory registry (or explicit `--server` / `--dns-server` for offline `ze resolve`). `system dns resolv-conf-path` exists solely as an opt-in output writer for other programs on non-appliance Linux hosts, defaults to empty (disabled), is compiled out on the appliance (`ze_appliance`), and startup preparation performs no file read or write. | Reading `/etc/resolv.conf` anywhere in Ze, registering a `host` `resolv.conf` fallback origin, writing any `resolv.conf` file on the appliance build (`ze_appliance`), defaulting `resolv-conf-path` to `/tmp/resolv.conf`, or reading or writing `resolv.conf` during `Resolvers.Prepare`. | plan/records/ruling-appliance-no-resolv-conf.md | 2026-12-14 |
