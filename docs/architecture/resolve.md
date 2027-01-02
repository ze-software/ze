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
None of IRR, PeeringDB, or Team Cymru has a built-in default server or zone:
`newResolvers` and `reloadResolvers` build and update the hub's IRR, PeeringDB,
and Cymru clients from `system/irr` (`server` and `source-address`),
`system/peeringdb` (`url` and `source-address`), and `system/asn-lookup`
(`zone`, 1..181-character DNS domain name; queries leave through the router's
DNS servers so it has no `source-address`) on startup and every accepted commit
or reload with no restart. When a service's server/URL/zone or usable
`source-address` is absent, its client stays nil: daemon `resolve irr`,
`resolve peeringdb`, `resolve cymru`, and `| origin` refuse with the exact
`set` fix lines before contacting any host, while web pages and the looking
glass display bare AS numbers without warning. `NewIRR("")`,
`NewPeeringDB("")`, and `cymru.New("", ...)` refuse empty addresses/zones, and
IRR and PeeringDB clients refuse to open a socket when `source-address` is
unset. In web-only mode (`runWebOnly`, which runs without a router
configuration), `newWebOnlyResolvers` constructs no IRR, PeeringDB, or Cymru
client at all.

<!-- source: cmd/ze/hub/main_system.go -- newResolvers, reloadResolvers, applyResolversFromTree -->
<!-- source: cmd/ze/hub/service_web.go -- newWebOnlyResolvers, runWebOnly -->
<!-- source: internal/component/resolve/irr/client.go -- NewIRR -->
<!-- source: internal/component/resolve/peeringdb/client.go -- NewPeeringDB -->
<!-- source: internal/component/resolve/cymru/cymru.go -- New, validateZone -->
<!-- source: internal/component/resolve/cymru/known_servers.go -- KnownZone -->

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

`./le data asn-delegation update` rewrites that file. It reads the five suggested
registry delegation URLs from `irr.KnownRIRDelegationSources()`, parses each
file, sorts, collapses adjacent ranges of one registry, and writes the whole
table in one call. It is the one generator whose input is the network rather
than the tree, so it has no check twin: a checkout cannot be compared against
it without asking five registries what they publish today.
<!-- source: internal/le/data/asndelegation/ianaasn.go -- Write -->
<!-- source: internal/component/resolve/irr/known_rir_sources.go -- KnownRIRDelegationSources -->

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
the collapse, the date and the render all belong to the `irr` package: the
generator calls `irr.FetchDelegationTable` with explicit URLs read from
`irr.KnownRIRDelegationSources()`, and `update resolve rir` calls
`irr.FetchDelegationTableForRegistries` binding each registry's outbound HTTP
request to its configured `source-address` through `irr.HTTPDelegationFetchForSource`.
Two copies of that recipe existed until 2026-09-02, and each held a guard the other lacked.
<!-- source: internal/component/resolve/irr/rir.go -- FetchDelegationTable, FetchDelegationTableForRegistries, HTTPDelegationFetchForSource, RenderDelegationTable -->

### Where the files are read from

Ze has no built-in RIR download addresses. Every registry (`ripencc`, `arin`,
`apnic`, `afrinic`, `lacnic`) must be configured explicitly under `system/rir`
with either `url` + `source-address` (for remote downloads) or `file` (for
local air-gapped country address groups):

```
system {
    rir {
        delegation-source ripencc {
            url "https://mirror.example.com/delegated-ripencc-extended-latest";
            source-address auto;
        }
    }
}
```

The key is the token the delegation files themselves write: `ripencc`, `arin`,
`apnic`, `afrinic`, `lacnic`. A source keyed by anything else is an error rather
than a source nobody reads. A `url` entry requires `source-address` (`<ip | auto>`,
registered via `config.RegisterSourceAddress`), and `source-address` without
`url` is refused (`validateRIRDelegationSourceURL`). A `file` entry contacts no
network and takes no `source-address`.

`update resolve rir` downloads all five files over HTTP/HTTPS, so it requires
every registry to have both `url` and a usable `source-address`:

- If any registry has no entry (or lacks `url` or `source-address`), the command
  refuses before contacting any host, naming only the missing registries and
  their suggested `set system rir delegation-source <registry> url <url>` and
  `source-address auto` lines, and leaves the stored table unchanged.
- If any registry entry configures `file`, the command refuses naming that
  registry and its filename (with no `set ... url` line for it), explaining
  that `update resolve rir` downloads and does not read a local file, and
  advising the operator to keep `file` (for country groups, leaving the stored
  table in use) or replace `file` by `url` in that entry.
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- system/rir/delegation-source -->
<!-- source: internal/component/config/system/rir_validate.go -- validateRIRDelegationSourceURL -->
<!-- source: internal/component/resolve/irr/known_rir_sources.go -- KnownRIRDelegationSources, SuggestedRIRDelegationURL -->
<!-- source: internal/component/resolve/irr/rir.go -- delegationSourceURLs, RegistryTokens -->
<!-- source: internal/component/resolve/cmd/rir.go -- configuredDelegationEntries, validateRIRRefreshEntries -->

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

The sources are read from the live config tree when the command RUNS, not at
startup. `SystemConfig` is built once and never re-applied to the resolvers, so
a source read at startup would serve a stale mirror until a restart. A config
file that will not open stops the refresh rather than contacting any registry,
and committing `system rir delegation-source` entries takes effect immediately
with no restart.
<!-- source: internal/component/resolve/cmd/rir.go -- configuredDelegationEntries -->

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
| `ze resolve dns [--server <ip>] <a\|aaaa\|txt\|ptr> <name>` | `--server` (optional IP; defaults to `--system-name-server` > `ze.system.name-server` / `ZE_SYSTEM_NAME_SERVER` > local `ze.conf`) | One record per line |
| `ze resolve cymru --zone <domain> [--dns-server <ip>] asn-name <asn>` | `--zone` (required), `--dns-server` (optional IP; defaults to `--system-name-server` > `ze.system.name-server` / `ZE_SYSTEM_NAME_SERVER` > local `ze.conf`) | Org name |
| `ze resolve peeringdb --url <url> max-prefix <asn>` | `--url` (required) | `ipv4: N` / `ipv6: N` |
| `ze resolve peeringdb --url <url> as-set <asn>` | `--url` (required) | One AS-SET per line |
| `ze resolve irr --server <host> as-set <name>` | `--server` (required) | One `AS<N>` per line |
| `ze resolve irr --server <host> prefix <name>` | `--server` (required) | One prefix per line |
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
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidateResolverCacheDecls -->
<!-- source: internal/component/plugin/server/resolver_cache.go -- ResolverCacheOwners, CallResolverCacheClear -->
<!-- source: internal/component/resolve/irr/store/clear.go -- ClearResolverCache -->
<!-- source: pkg/plugin/rpc/resolver_cache.go -- ResolverCacheClearInput, ResolverCacheClearOutput -->

## DNS Config

DNS resolver configuration comes from YANG (`ze-system-conf.yang`):
`system/name-server` (user-ordered list keyed by `address`, each entry
carrying `source-address`), `system/dns-source` (resolver
source precedence), and `system/dns` with leaves: `resolv-conf-path`,
`timeout`, `cache-size`, `cache-ttl`, and `dnssec-validation`.

Ze itself never reads or uses `/etc/resolv.conf` at runtime on any platform.
The router's in-memory resolver registry (`system.Resolvers`) derives servers
from configured `system/name-server` entries with a usable `source-address`
(entries without one are skipped while still holding the `configured` class
under `first-usable`) and dynamically learned sources (DHCPv4, DHCPv6, PPPoE
IPCP, RA RDNSS). Offline CLI commands read `system { name-server ...; }` from
standard local `ze.conf` under `--system-name-server` > `ze.system.name-server`
/ `ZE_SYSTEM_NAME_SERVER` > `ze.conf` (with `--server` / `--dns-server` still
accepted for offline `ze resolve`); `ze config import-host-dns` imports host
DNS into `ze.conf` only on explicit operator demand; and `ze init --managed`
(and the managed appliance builder) stores a first-start DNS server under
`meta/managed/hub/dns-server` used only until the first configuration is
fetched. With no server configured, supplied, or learned, queries fail closed
(`no DNS server configured`).
The search for the local `ze.conf` is `ReadLocalConfig`, which the SSH client also
uses for the operator's heartbeat settings. It looks at the file that
`ze.config.file` names, then at the store of the configuration folder, then at
`ze.conf` in that folder. It answers `ErrNoLocalConfig` when there is none, and a
`LocalConfigError` with the place and the cause when one could not be read. The
DNS lookup reads both as "no server configured here". `LocalConfig.Stored` and
`LocalConfigError.Stored` tell the store from a file, because a stored configuration
has no file at its path. `LocalConfigError.Named` says that the operator chose the
place with `ze.config.file` or `ze.config.dir`, and `OtherAccount` says that this
account has no right to read it. A store of this account with a wrong mode is not such
a case, because the account can repair it.
Ze's internal DNS resolver (`internal/component/resolve/dns`) dials each server
through `network.DialUDP` using that entry's `source-address` (`auto` for
learned servers); an unstated zero `network.SourceAddress` is refused without
opening a socket.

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
<!-- source: internal/core/network/source/lookup.go -- LookupHost, RegisterDNSClient -->
<!-- source: internal/core/network/guard.go -- EnforceNoResolvConf -->
<!-- source: internal/component/resolve/cli/offline_dns.go -- ResolveOfflineNameServers, InitOfflineDNS, ValidateServerIPFlag -->
<!-- source: internal/component/resolve/cli/local_config.go -- ReadLocalConfig, ErrNoLocalConfig, LocalConfigError -->
<!-- source: internal/component/config/cli/import_host_dns.go -- cmdImportHostDNS -->
<!-- source: internal/core/dnssource/record.go -- Record, ReceivedAddresses, liveAddresses -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig, startup Prepare and Configure -->
<!-- source: cmd/ze/hub/main_system.go -- newResolvers, applyResolvConf -->
<!-- source: cmd/ze/hub/service_web.go -- runWebOnly -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Ze itself never reads or uses `resolv.conf` at runtime on any platform: the daemon obtains DNS servers from configured `name-server` entries and dynamically learned sources (DHCPv4, DHCPv6, PPPoE IPCP, RA RDNSS) through the in-memory registry; offline CLI commands obtain DNS servers from standard local `ze.conf` under `--system-name-server` > `ze.system.name-server` / `ZE_SYSTEM_NAME_SERVER` > `ze.conf` (or explicit `--server` / `--dns-server` for offline `ze resolve`); `ze config import-host-dns` imports host DNS into `ze.conf` only on explicit operator demand; and `ze init --managed` stores a first-start DNS server (`meta/managed/hub/dns-server`) used only for initial config fetch. `system dns resolv-conf-path` exists solely as an opt-in output writer for other programs on non-appliance Linux hosts, defaults to empty (disabled), is compiled out on the appliance (`ze_appliance`), and startup preparation performs no file read or write. | Reading `/etc/resolv.conf` at runtime anywhere in Ze (outside explicit one-shot `ze config import-host-dns`), registering a `host` `resolv.conf` fallback origin, writing any `resolv.conf` file on the appliance build (`ze_appliance`), defaulting `resolv-conf-path` to `/tmp/resolv.conf`, or reading or writing `resolv.conf` during `Resolvers.Prepare`. | plan/records/ruling-appliance-no-resolv-conf.md | 2026-12-14 |
| Ze CLI commands obtain their DNS servers from the local Ze configuration rather than from the host's DNS (`/etc/resolv.conf` or the OS resolver). An explicit bootstrap tool may import DNS configuration from the host into that local Ze configuration when invoked by the operator, but while Ze (including the CLI) is running it never uses the host's DNS. In Thomas's words (voice-transcribed, 2026-12-24, "Z" for "Ze"): "Our CLI should rely on our local Z configuration which have the DNS setup and not rely on the host DNS. We could effectively have a tool to bootstrap that configuration from the host but it should not be using the host when Z is running." | Ze CLI commands reading or querying the host's DNS at runtime, or designing the CLI to ignore the local Ze configuration's DNS setup when resolving names. | plan/records/ruling-cli-dns-from-local-config.md | 2026-12-24 |
| Local CLI DNS configuration lives in the standard `ze.conf` (using `system { name-server ...; }`), not in a separate client-only file, with an explicit bootstrap tool available to populate it from the host's DNS on demand. In Thomas's words (voice-transcribed, 2026-12-24): "D1 is a standard ze.conf." | Creating a separate client-only DNS configuration file (such as `cli.conf`) for Ze CLI DNS settings instead of using standard `ze.conf`. | plan/records/ruling-cli-standard-ze-conf-and-config-file-env.md | 2026-12-24 |

## Facts

First, the addresses of the public DNS services, and what each one filters, as
its operator publishes them. No query was sent to any of them.

Then, what the other public services say of themselves. The whois servers are in
`docs/architecture/irr-owner.md`, `## Facts`. No service was asked anything but
its web page.

Last, how Go's own resolver, which is not Ze's DNS client, uses the host's
`/etc/resolv.conf`. Nothing was run. The rows of 2026-12-23 read these versions
of the packages under `vendor/`: `go-pcap` v0.0.0-20260731105150-c86974bbfbcd,
gokrazy's `tools` v0.0.0-20261026191944-942a8faaca93, the MCP SDK v1.8.0 and
`forbidigo` v2.3.1.

| Fact | Source | Status | Date |
|------|--------|--------|------|
| Google Public DNS answers at 8.8.8.8, 8.8.4.4, 2001:4860:4860::8888 and 2001:4860:4860::8844. | https://developers.google.com/speed/public-dns/docs/using 2026-12-22 addresses | verified: the page read on 2026-12-22 through an extract of the fetched text | 2026-12-22 |
| Google Public DNS "does not perform blocking or filtering of any kind", except for "certain domains in rare cases", a legal requirement among them. | https://developers.google.com/speed/public-dns/faq 2026-12-22 blocking | verified: the page read on 2026-12-22 through an extract of the fetched text | 2026-12-22 |
| Google Public DNS gives two reasons for those rare blocks: "to protect Google's users from security threats", and a legal requirement to block a domain. | https://developers.google.com/speed/public-dns/faq 2026-12-22 blocking | verified: the page read on 2026-12-22 through an extract of the fetched text | 2026-12-22 |
| Cloudflare answers without content filtering at 1.1.1.1, 1.0.0.1, 2606:4700:4700::1111 and 2606:4700:4700::1001, and blocks malware and phishing at 1.1.1.2, 1.0.0.2, 2606:4700:4700::1112 and 2606:4700:4700::1002. | https://developers.cloudflare.com/1.1.1.1/ip-addresses/ 2026-12-22 IP addresses | verified: the page read on 2026-12-22 through an extract of the fetched text | 2026-12-22 |
| Quad9 blocks malware at 9.9.9.9, 149.112.112.112, 2620:fe::fe and 2620:fe::9, and does not at 9.9.9.10, 149.112.112.10, 2620:fe::10 and 2620:fe::fe:10. It validates DNSSEC at all of them. | https://quad9.net/service/service-addresses-and-features/ 2026-12-22 service addresses | verified: the page read on 2026-12-22 through an extract of the fetched text | 2026-12-22 |
| Cisco OpenDNS (Umbrella) answers at 208.67.222.222, 208.67.220.220, 2620:119:35::35 and 2620:119:53::53, and "applies the selected security settings associated with the policies in your account". | https://umbrella.cisco.com/ipv6 2026-12-22 addresses | verified: the page read on 2026-12-22 through an extract of the fetched text | 2026-12-22 |
| What Cisco OpenDNS filters for a client with no account. | https://umbrella.cisco.com/ipv6 2026-12-22 addresses | unverified: the page has no sentence on it; Cisco's documentation of the service without an account settles it | 2026-12-22 |
| AdGuard DNS blocks advertising and trackers at 94.140.14.14, 94.140.15.15, 2a10:50c0::ad1:ff and 2a10:50c0::ad2:ff, and filters nothing at 94.140.14.140, 94.140.14.141, 2a10:50c0::1:ff and 2a10:50c0::2:ff. | https://adguard-dns.io/en/public-dns.html 2026-12-22 public DNS | verified: the page read on 2026-12-22 through an extract of the fetched text | 2026-12-22 |
| DNS4EU blocks malware and phishing at 86.54.11.1, 86.54.11.201, 2a13:1001::86:54:11:1 and 2a13:1001::86:54:11:201, and applies no content filtering at 86.54.11.100, 86.54.11.200, 2a13:1001::86:54:11:100 and 2a13:1001::86:54:11:200. Blocks ordered by a court apply to every variant. | https://www.joindns4.eu/for-public 2026-12-22 for the public | verified: the page read on 2026-12-22 through an extract of the fetched text | 2026-12-22 |
| Cloudflare blocks malware and adult content at 1.1.1.3, 1.0.0.3, 2606:4700:4700::1113 and 2606:4700:4700::1003. | https://developers.cloudflare.com/1.1.1.1/ip-addresses/ 2026-12-23 IP addresses | verified: the page read on 2026-12-23 through an extract of the fetched text | 2026-12-23 |
| AdGuard DNS has a family variant, which also blocks adult content, at 94.140.14.15, 94.140.15.16, 2a10:50c0::bad1:ff and 2a10:50c0::bad2:ff. | https://adguard-dns.io/en/public-dns.html 2026-12-23 public DNS | verified: the page read on 2026-12-23 through an extract of the fetched text | 2026-12-23 |
| DNS4EU has a variant with child protection at 86.54.11.12, 86.54.11.212, 2a13:1001::86:54:11:12 and 2a13:1001::86:54:11:212, and one that also blocks advertising at 86.54.11.11, 86.54.11.211, 2a13:1001::86:54:11:11 and 2a13:1001::86:54:11:211. | https://www.joindns4.eu/for-public 2026-12-23 for the public | verified: the page read on 2026-12-23 through an extract of the fetched text | 2026-12-23 |
| The NTP Pool, `pool.ntp.org`, "is a service run by volunteers in their spare time", and "many servers are provided by volunteers". | https://www.ntppool.org/en/use.html 2026-12-22 how to use the pool | verified: the page read on 2026-12-22 through an extract of the fetched text | 2026-12-22 |
| PeeringDB calls itself "a freely available and public tool". Volunteers run the database. | https://docs.peeringdb.com/ 2026-12-22 about PeeringDB | verified: the page read on 2026-12-22 through an extract of the fetched text | 2026-12-22 |
| Each of the five regional registries publishes its own statistics on its own server: `ftp.afrinic.net`, `ftp.apnic.net`, `ftp.arin.net`, `ftp.lacnic.net` and `ftp.ripe.net`. | https://www.nro.net/about/rirs/statistics/ 2026-12-22 statistics | verified: the page read on 2026-12-22 through an extract of the fetched text; it links a directory of each registry, and for LACNIC a file, but no delegated-extended file | 2026-12-22 |
| The base address of the Flowtriq REST API is `https://flowtriq.com/api/v1`. | https://flowtriq.com/docs?section=api 2026-12-22 REST API v1 | verified: the page read on 2026-12-22 through an extract of the fetched text | 2026-12-22 |
| `docker.io` is Docker Hub, the host that Docker uses when an image name has none. | https://docs.docker.com/reference/cli/docker/image/tag/ 2026-12-22 image reference | verified: the page read on 2026-12-22 through an extract of the fetched text | 2026-12-22 |
| Each of the five registries lists its extended delegation file on its own server, as `delegated-<registry>-extended-latest` in `/pub/stats/<registry>/`, where `<registry>` is `afrinic`, `apnic`, `arin`, `lacnic` or `ripencc`. | https://ftp.arin.net/pub/stats/arin/ 2026-12-23 directory listing, https://ftp.afrinic.net/pub/stats/afrinic/ 2026-12-23 directory listing, https://ftp.apnic.net/pub/stats/apnic/ 2026-12-23 directory listing, https://ftp.lacnic.net/pub/stats/lacnic/ 2026-12-23 directory listing, https://ftp.ripe.net/pub/stats/ripencc/ 2026-12-23 directory listing | verified: the five listings read on 2026-12-23 through an extract of the fetched text; no file was downloaded | 2026-12-23 |
| `index.docker.io` is the older name of Docker Hub, which was first called "the Docker Index". Docker's reference code rewrites it to `docker.io`, and says that the "actual domain of Docker Hub's registry is registry-1.docker.io". | https://raw.githubusercontent.com/distribution/reference/main/normalize.go 2026-12-23 legacyDefaultDomain defaultDomain splitDockerDomain | verified: the file read on 2026-12-23 through an extract of the fetched text | 2026-12-23 |
| Docker's list of addresses to allow names `auth.docker.io` for authentication, and `registry-1.docker.io` and `production.cloudfront.docker.com` for pull and push. | https://docs.docker.com/desktop/setup/allow-list/ 2026-12-23 allowlist | verified: the page read on 2026-12-23 through an extract of the fetched text | 2026-12-23 |
| A container registry that needs a token answers 401 with a `WWW-Authenticate` header, which names the token server. | https://distribution.github.io/distribution/spec/auth/token/ 2026-12-23 token authentication | verified: the page read on 2026-12-23 through an extract of the fetched text | 2026-12-23 |
| A container registry may answer the request for a layer with a 307 redirect "to another service", which serves it. | https://distribution.github.io/distribution/spec/api/ 2026-12-23 Pulling a Layer | verified: the page read on 2026-12-23 through an extract of the fetched text | 2026-12-23 |
| Swagger UI has the default validator address `https://validator.swagger.io/validator`, and only its validator badge uses it. In the copy Ze carries, the default layout is `BaseLayout`, and no layout in the file draws the badge. | internal/component/api/rest/assets/swagger-ui-bundle.js validatorUrl layout onlineValidatorBadge | verified: the text of the file searched on 2026-12-23: the badge is registered as a component and asked for nowhere; no browser was run | 2026-12-23 |
| Team Cymru answers "the AS description and registry detail for a given BGP ASN" under `asn.cymru.com`, and the origin AS of an address under `origin.asn.cymru.com` (IPv4) and `origin6.asn.cymru.com` (IPv6). | https://www.team-cymru.com/ip-asn-mapping 2026-12-22 DNS | verified: the page read on 2026-12-22 through an extract of the fetched text | 2026-12-22 |
| Go's resolver opens `/etc/resolv.conf` before it chooses how to look a name up, on Linux and the BSDs. A `Dial` function set on a `net.Resolver` does not prevent it: `Dial` is used only to connect to a server, after the file was read. | https://github.com/golang/go go1.27.5 src/net/conf.go conf.lookupOrder, https://github.com/golang/go go1.27.5 src/net/dnsclient_unix.go getSystemDNSConfig, https://github.com/golang/go go1.27.5 src/net/lookup.go Resolver.dial | verified: read in the source, not run | 2026-12-22 |
| A `net.Dialer` with no `Resolver` uses `net.DefaultResolver`. | https://github.com/golang/go go1.27.5 src/net/dial.go Dialer.resolver | verified: read in the source, not run | 2026-12-22 |
| The default HTTP transport, and a transport with no dial function, dial with a `net.Dialer` that has no `Resolver`. | https://github.com/golang/go go1.27.5 src/net/http/transport.go DefaultTransport Transport.dial | verified: read in the source, not run | 2026-12-22 |
| `net.DefaultResolver` is a variable, so a program can replace it. | https://github.com/golang/go go1.27.5 src/net/lookup.go DefaultResolver | verified: read in the source, not run | 2026-12-22 |
| On macOS Go asks the system's resolver, and never reaches the `Dial` function of a `net.Resolver`, unless `PreferGo` is set. | https://github.com/golang/go go1.27.5 src/net/conf.go goosPrefersCgo conf.mustUseGoResolver, https://github.com/golang/go go1.27.5 src/net/cgo_unix.go cgoAvailable, https://github.com/golang/go go1.27.5 src/net/lookup_unix.go Resolver.lookupHost | verified: read in the source, not run | 2026-12-22 |
| On macOS with `PreferGo` set, Go's own resolver runs: it opens `/etc/resolv.conf`, then calls `Dial`. | https://github.com/golang/go go1.27.5 src/net/conf.go conf.mustUseGoResolver conf.lookupOrder, https://github.com/golang/go go1.27.5 src/net/lookup_unix.go Resolver.lookupHost, https://github.com/golang/go go1.27.5 src/net/lookup.go Resolver.dial | verified: read in the source, not run | 2026-12-22 |
| `LookupPort` asks no DNS server on any Unix system. | https://github.com/golang/go go1.27.5 src/net/lookup_unix.go Resolver.lookupPort | verified: read in the source, not run | 2026-12-22 |
| Three vendored packages that Ze links build a `net.Resolver` of their own, which a replaced `net.DefaultResolver` does not cover. The packet filter compiler is reached, by `show capture interface` with a filter that names a host by its name. The gRPC resolver builds one only for a target that names its own DNS server, and otherwise uses `net.DefaultResolver`. The Google metadata client is reached only with Vertex AI credentials, which no caller in Ze configures. A fourth package, the MCP SDK, uses `net.DefaultResolver`. | vendor/github.com/packetcap/go-pcap/filter/primitive.go primitive.getAddrs, vendor/google.golang.org/grpc/internal/resolver/dns/dns_resolver.go newNetResolver, vendor/cloud.google.com/go/compute/metadata/metadata.go dnsRequestStrategy, vendor/github.com/modelcontextprotocol/go-sdk/oauthex/oauth2.go checkLoopbackRedirect | verified: read in the source with a search for the callers in `internal/component/ai`, `internal/component/cli` and `cmd/ze`, not run | 2026-12-22 |
| Four more vendored packages that Ze links use `net.DefaultResolver`. gokrazy's packer is reached: `ze appliance build` runs it, and it looks up the name of the build machine. The AWS configuration loader looks up the host of a credential endpoint, which runs only with Bedrock credentials, and no caller in Ze configures them. The NTP library resolves its server only when the caller gives no dialer, and Ze gives one. The WireGuard control library parses the endpoint that a userspace device answers, which is an address and never a name. | vendor/github.com/gokrazy/tools/internal/packer/packer.go Pack.logic, vendor/github.com/aws/aws-sdk-go-v2/config/local.go isLoopbackHost, vendor/github.com/aws/aws-sdk-go-v2/config/resolve_credentials.go isAllowedHost, vendor/github.com/beevik/ntp/ntp.go defaultDialer, vendor/golang.zx2c4.com/wireguard/wgctrl/internal/wguser/parse.go deviceParser.peerParse deviceParser.parseAddr | verified: read in the source, with the callers in `internal/appliance/gok_execute.go` `ExecuteGok` and `internal/plugins/ntp/query.go` `queryWithin`, not run | 2026-12-22 |
| A listener that is given a name asks `net.DefaultResolver` for its address. This holds for `net.Listen`, for a `net.ListenConfig`, and for `ListenAndServe` and `ListenAndServeTLS` of Go's HTTP server, which call `net.Listen` with the text they were given. | https://github.com/golang/go go1.27.5 src/net/dial.go ListenConfig.Listen ListenConfig.ListenPacket, https://github.com/golang/go go1.27.5 src/net/http/server.go Server.ListenAndServe Server.ListenAndServeTLS | verified: read in the source, not run | 2026-12-23 |
| Go's reader of `/etc/hosts` is not exported. Only the resolver calls it, so no program can use it without the resolver that opens `/etc/resolv.conf`. | https://github.com/golang/go go1.27.5 src/net/hosts.go lookupStaticHost, https://github.com/golang/go go1.27.5 src/net/dnsclient_unix.go Resolver.goLookupHostOrder goLookupIPFiles, https://github.com/golang/go go1.27.5 src/net/conf.go conf.lookupOrder | verified: read in the source with a search for the callers, not run | 2026-12-23 |
| Go's dial of a UDP address opens a socket and sends no packet. It answers no error when nothing at the address listens, so a caller learns nothing about the address from the dial. | https://github.com/golang/go go1.27.5 src/net/udpsock_posix.go sysDialer.dialUDP | verified: read in the source, not run | 2026-12-23 |
| When a name has addresses of both families, Go's TCP dial tries the family of the first address, and after a short delay the other one in parallel. The first connection that opens is used. | https://github.com/golang/go go1.27.5 src/net/dial.go Dialer.DialContext sysDialer.dialParallel | verified: read in the source, not run | 2026-12-23 |
| The packet filter compiler refuses a host name that does not resolve with the text "unknown host". It takes a port name from the machine's own list, and reads a hardware address as text. Neither asks the network. | vendor/github.com/packetcap/go-pcap/filter/primitive.go primitive.validate findPort, vendor/github.com/packetcap/go-pcap/filter/compile.go checkEtherAddresses | verified: read in the source, not run | 2026-12-23 |
| gokrazy's packer looks up the name of the build machine for a warning only. It keeps the error and drops the addresses. After the build it prints that DNS may be broken when the lookup failed, and builds nothing from the answer. | vendor/github.com/gokrazy/tools/internal/packer/packer.go Pack.logic, vendor/github.com/gokrazy/tools/internal/packer/packerwrite.go Pack.logicWrite | verified: read in the source, not run | 2026-12-23 |
| No shipped program links the MCP SDK, whose login code uses `net.DefaultResolver`. Outside the SDK itself, only `gopls` imports it, a development tool that `tools.go` keeps in `vendor`. | vendor/github.com/modelcontextprotocol/go-sdk/oauthex/oauth2.go checkLoopbackRedirect, vendor/golang.org/x/tools/gopls/internal/cmd/mcp.go, tools.go | verified: searched `vendor`, `cmd`, `internal`, `pkg` and `test` for the import path. No build was inspected | 2026-12-23 |
| The linter `forbidigo` compares its patterns with the text of names and of selectors such as `net.Dialer`. A struct value that leaves a field out has no such text, so it cannot refuse a dialer because it has no resolver. | vendor/github.com/ashanbrown/forbidigo/v2/forbidigo/forbidigo.go visitor.Visit | verified: read in the source, not run | 2026-12-23 |

<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- name-server -->
<!-- source: test/pppoe/dns-source-router-merge.ci -->
<!-- source: internal/component/resolve/cymru/cymru.go -- LookupASNName -->
<!-- source: internal/component/resolve/irr/known_rir_sources.go -- KnownRIRDelegationSources -->
