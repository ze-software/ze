# Resolution (internal/component/resolve)

Owns Ze's external data resolution services: the shared `Resolvers` container, generic TTL cache, DNS stub resolver, Team Cymru ASN/origin client, PeeringDB HTTP client, IRR RPSL whois client and RIR delegation table, in-memory IRR prefix store, offline `ze resolve` CLI, and daemon resolver commands. Does not own durable IRR dataset scheduling or storage lifecycle (`internal/plugins/irr`) or BGP peer prefix-limit editing (`internal/component/bgp/plugins/cmd/peer`).

## Primary design document (read first)

- `docs/architecture/resolve.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `docs/architecture/irr-owner.md` | Ownership split between `resolve/irr/store` and the `irr` plugin for durable datasets, bindings, and consumers |
| `docs/features/dns-resolver.md` | Router DNS server selection (`system.ProcessResolvers`) and local CLI server fallback |
| `docs/architecture/dns/secure-transports.md` | DNS transport and DNSSEC validation behavior |
| `docs/architecture/bgp/peeringdb-prefix-update.md` | How `update bgp peer <selector> prefix` consumes `resolve/peeringdb` through the config editor |
| `docs/architecture/firewall/firewall-irr.md` | Firewall IRR prefix-list consumption of stored IRR datasets |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check registration and codes for RIR delegation health |
| `docs/architecture/api/commands.md` | Command registry, YANG RPC contracts, and answer shapes for daemon commands |
| `standards/rfc/short/rfc4035.md` | DNSSEC stub-resolver requirements implemented in `resolve/dns` |
| `ai/doors/hub-engine.md` | Covering coarse door for daemon startup wiring and host support components |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | `Resolvers` container holding shared DNS, Cymru, PeeringDB, and IRR client instances |
| `cache` | Generic concurrency-safe TTL cache shared by Cymru, PeeringDB, and IRR clients |
| `cli` | Offline `ze resolve` subcommand exposing DNS, Cymru, PeeringDB, IRR, and RIR lookups |
| `cmd` | Daemon dispatcher RPC handlers for resolve queries, RIR refresh/lookup, DNS inspection, cache clearing, and doctor checks |
| `cymru` | Team Cymru ASN name and IP-origin lookup client over DNS TXT queries |
| `dns` | DNS wire-protocol stub resolver (`miekg/dns`), DNSSEC handling, and response-TTL LRU cache |
| `irr` | RPSL whois client (AS-SET expansion and prefix lookup) and embedded/stored RIR ASN delegation table |
| `irr/store` | In-memory `PrefixStore` cache, consumer dataset reader, and resolver cache clearing bridge for the `irr` plugin |
| `peeringdb` | PeeringDB HTTP API client for per-ASN prefix counts and registered IRR AS-SETs |
| `yang` | Embeds and registers the resolver API YANG module |
