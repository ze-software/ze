# Flow Export Plugin (`internal/plugins/flowexport`)

Owns Ze's flow and interface-counter export plugin (`flowexport`): collector configuration and UDP sending, Linux conntrack delta reading, `tc`/`psample` packet sampling, BGP prefix enrichment, the bounded recent-flow ring for DDoS characterization, wire encoders for IPFIX, NetFlow v9, and sFlow v5, `show flow` handlers, health/metrics/doctor checks, and config YANG. Does not own the `show flow` command YANG schema (`internal/plugins/flowexport-cmd/`) or the shared observation feed (`internal/core/observation/`).

## Primary design document (read first)

- `docs/architecture/flowexport/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/system-plugins.md` | System-plugin tier rules, feature gates, and process-boundary checks |
| `docs/architecture/flowexport/flow-export-0-umbrella.md` | Shared flow-export architecture, collector sender, and encoder registry |
| `docs/architecture/flowexport/flow-export-1-counter-export.md` | Interface counter snapshots and IPFIX/NetFlow v9/sFlow v5 counter records |
| `docs/architecture/flowexport/flow-export-2-flow-records.md` | Packet sampling (`psample`), conntrack delta collection, BGP enrichment, and flow templates |
| `docs/architecture/observation-feed.md` | Shared observation feed consumed for counter and flow reporting |
| `docs/architecture/ddos/cp-survival-5-detect-5-characterization.md` | Recent-flow ring contract (`recent.go`) used for DDoS characterization |
| `docs/architecture/doctor-and-health-checks.md` | Kernel capability (`psample`, conntrack) and doctor diagnostic codes |
| `docs/guide/flow-export.md` | Operator configuration and `show flow` commands |
| `ai/digests/flow-ddos.md` | Traced flow-export and DDoS characterization pipeline |
| `standards/rfc/short/rfc7011.md` | IPFIX message and template encoding requirements |
| `standards/rfc/short/rfc7012.md` | IPFIX Information Element definitions |
| `ai/rules/platform-linux.md` | Linux netlink/conntrack/psample code and `!linux` stubs |

## Packages here

- `.` -- Flow exporter lifecycle, config parsing, collector UDP sender, encoder registry, conntrack and sampling workers, BGP enrichment wiring, recent-flow ring, `show flow` handlers, metrics, health, and doctor/kernelcap checks.
- `conntrack` -- Linux netlink conntrack reader, destroy watcher, and per-flow byte/packet delta tracker.
- `enrich` -- Radix-tree longest-prefix-match BGP enricher annotating flows with AS, next-hop, and local-pref metadata.
- `ipfix` -- IPFIX (RFC 7011/7012) template, counter, and flow-record wire encoder and adapter registration.
- `netflow9` -- NetFlow v9 template, counter, and flow-record wire encoder and adapter registration.
- `sampling` -- Linux `tc` sample action and `psample` generic netlink packet sampler with kernelcap/doctor checks.
- `sflow` -- sFlow v5 agent address resolution, interface counter and flow-sample wire encoder, and adapter registration.
- `yang` -- Embedded compiled YANG configuration schema (`ze-flowexport-conf.yang`).
