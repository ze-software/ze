# Core Shared Libraries (`internal/core`)

Foundational leaf libraries, registries, wire primitives, and shared value types with no configuration-driven lifecycle and no imports from `internal/component/` or `internal/plugins/`. Always-on consumers across components, plugins, `cmd/ze`, and `pkg/` depend on these packages; major core subsystems (`bgp`, `rib`, `statestore`, `dnsserver`, `smart`) carry their own `README.md` files.

## Primary design document (read first)

`docs/architecture/module-tiers.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide contracts: `pkg/` public API, process boundary, compile tags, and registration |
| `docs/architecture/core-design.md` | Section 19 component import rules and core-leaf registry seams |
| `docs/architecture/config/environment.md` | Env var registration, precedence, and unregistered-key aborts |
| `docs/architecture/plugin/plugin-system.md` | Address family registration and cross-boundary value types |
| `docs/architecture/api/process-protocol.md` | State RPCs and event subscription namespaces |
| `docs/architecture/buffer-architecture.md` | Caller-owned pooled buffers, `SourceID`, and deliberate-copy triggers |
| `docs/architecture/textbuf-string-building.md` | Allocation-free string building and counted wire-line parsing |
| `docs/architecture/decisions/001-pull-model-metrics.md` | Push-model `metrics.Registry` interface and exporter separation |
| `docs/architecture/diagnostics/production-diagnostics.md` | Crash capture, bad-packet rings, flight recorder, audit, and report bus |
| `docs/architecture/doctor-and-health-checks.md` | Diagnostic codes, health probes, and readiness checks |
| `ai/digests/plugin-transport.md` | How typed `events.Event[T]` delivery crosses in-process and forked plugins |
| `ai/patterns/registration.md` | Registration shape every core registry follows |
| `ai/rules/architecture.md` | Placement obligations and runtime-state persistence rules |
| `ai/rules/go-standards.md` | Env access, logging, constructors, and Ze Go standards |

## Packages here

Major core subsystems under `internal/core/` have their own local indexes: `bgp` (`internal/core/bgp/README.md`), `rib` (`internal/core/rib/README.md`), `statestore` (`internal/core/statestore/README.md`), `dnsserver` (`internal/core/dnsserver/README.md`), and `smart` (`internal/core/smart/README.md`). All other leaf packages under `internal/core/`:

- `anomalyevent` — Source-oriented behavioral anomaly detection event contract.
- `audit` — Local append-only structured audit log, query engine, and action vocabulary.
- `authlimit` — Refused-login rate limiter: a fixed window per client (one IPv4 address, also when a NAT64 translator carries it, or one IPv6 /64), counting attempts still being checked. `authlimit/authlimittest` starts overlapping logins for the tests of a login surface.
- `authorizedkeys` — OpenSSH public-key parser and validator for bootstrap login credentials.
- `badpacket` — Fixed-size circular ring recording offending wire frames on malformed-message and panic paths.
- `blockpool` — Typed, bounded pool of equal runs of records that takes memory by block, for state many owners hold for a long time. "Choosing a pool" in `docs/architecture/buffer-architecture.md` compares it with the other pools.
- `bufpool` — Fixed-size `sync.Pool` byte-slice pool seeded for multi-goroutine protocol paths.
- `callsink` — Neutral registration seam relaying PPPoE subscriber sessions into the L2TP LAC engine.
- `callsite` — Caller-package inspection so registries stamp entries with the actual registering package.
- `capture` — On-disk JSONL stream format for Ze protocol event captures.
- `ccm` — Counter with CBC-MAC (RFC 3610 / NIST SP 800-38C) AEAD cipher mode.
- `certpath` — RFC 5280 certification path rules that `crypto/x509` leaves out, applied to the chains it verified and to outgoing TLS connections (`Enforce`, `EnforceDefaultTransport`). `certpath/certpathtest` serves chains for the tests of a TLS client.
- `cliio` — Resolves the `-` CLI filename token to stdin or stdout through one shared helper.
- `clock` — Injectable time abstractions for production and deterministic tests.
- `configorder` — Reads YANG `ordered-by user` lists in operator-written order.
- `configtext` — Shared configuration and command-line word-boundary scanning and quoting helpers.
- `configupload` — Bounded Ze-to-Ze configuration upload frame codec.
- `configvalue` — Reads YANG leaf-lists and lists from the config map produced by `Tree.ToMap`.
- `cos` — Shared registry and resolver for named class-of-service QoS profiles.
- `cpulist` — Parses and renders Linux CPU list syntax (`isolcpus`, sysfs, VPP worker lists).
- `crashlog` — Captures stderr and panic traces and forwards them to syslog and on-disk crash logs.
- `credits` — Third-party attribution registry backing `ze thanks` and `ze thanks licence`.
- `daemonevents` — EventBus events published by the daemon itself.
- `ddosevent` — Destination-oriented DDoS attack detection event contract.
- `diagnostic` — Stable diagnostic records, codes, and doctor-check registrations.
- `diskspace` — Filesystem free-space reporting helper.
- `dnssource` — Shared resolver-address selection rule for the router and DNS consumers.
- `drift` — Value-type report model and registration seam for read-only dataplane drift checks, and the background monitor that runs them on an interval.
- `dscp` — DSCP class name parser and numeric code helpers.
- `duration` — Parses CLI duration strings with explicit unit suffixes.
- `eap` — EAP authentication framework (MD5-Challenge, MSCHAPv2, TLS) for IKEv2.
- `earlyrole` — Process roles a `ze` invocation assumes before command-line dispatch.
- `ed448` — Sole importer of `github.com/cloudflare/circl` for Ed448 signatures in IKEv2.
- `env` — Centralized environment-variable registry (`MustRegister`, `Get`) and precedence rules.
- `envcatalog` — Assembles the catalog of visible environment keys including per-subsystem log levels.
- `errorfragment` — Renders htmx error markup fragments for refused web requests.
- `events` — EventBus namespace/event constants, runtime registry, and typed `Event[T]` handles.
- `ext4fs` — Reads ext4 superblock properties and grows mounted ext4 filesystems.
- `family` — BGP address family types (`AFI`, `SAFI`, `Family`) and runtime family registry.
- `fetch` — Bounded HTTP/HTTPS/TFTP downloader with retry, stall timeout, redirect policy, and SHA-256 verification.
- `flightrec` — Bounded snapshot ring and cooldown-throttled capture around Go's `runtime/trace.FlightRecorder`.
- `gokrazyutil` — Helpers for authenticating to gokrazy's HTTP management interface.
- `gptdisk` — Reads, validates, and extends GPT partition tables on appliance disks and images.
- `health` — Registers named component health checks and aggregates JSON health reports.
- `helpfmt` — Structured, color-aware CLI help rendering and write-error capturing `RenderWriter`.
- `hostload` — Samples host CPU load to classify test-run contention.
- `identity` — Resolves a stable machine identity and persists it in the managed store.
- `iface/events` — Event constants published by the interface component.
- `iface/ifacekind` — What each interface kind says about the device names of its entries, for readers that cannot import the interface component.
- `ikeprobe` — Core-leaf IKE path-MTU probe registry (`Register`, `Probe`, `ErrNotRegistered`).
- `installlayout` — Single declaration of Ze's versioned CalVer installation directory layout.
- `ipc` — Routes and serializes plugin RPC method calls on the IPC wire protocol.
- `ipc/yang` — Embeds and registers the core plugin and system YANG modules.
- `ipregistry` — Classifies IP addresses against the canonical IANA special-purpose XML registries.
- `iprule` — Linux FIB rules (`ip rule`): their encoders and a listing that sees the l3mdev rule, the one table of their priorities, and the ranges of table IDs and packet marks Ze reserves.
- `ipsecinventory` — Core-leaf IPsec tunnel inventory snapshot registry (`Register`, `Tunnels`, `ErrNotRegistered`).
- `kernelrelease` — Classifies Linux kernel release strings (Ze runtime kernel vs distribution kernel).
- `linkstateevents` — Native routing-database snapshot events shared with consumers.
- `locatororigin` — Leaf EventBus contract and index mapping SRv6 locator prefixes to originating IGP routers.
- `memguard` — Build-tagged buffer poisoning primitive shared by buffer-lifetime contracts.
- `metrics` — Push-model metric collection interfaces, Prometheus/no-op backends, and gated exporter seam. Every metric follows `docs/plugin-development/metrics.md` ("Design decisions").
- `mplsfib` — Event channel carrying MPLS forwarding entries from label sources to the active data plane.
- `naming` — Validates configuration node names against the shared node-name pattern.
- `ndp` — IPv6 Neighbor Discovery (RFC 4861) and RDNSS option (RFC 8106) encoders.
- `network` — Injectable dialer/listener abstractions (resolving names through Ze's lookup and refusing listener hostnames), TCP-MD5, TTL/GTSM and network-instance socket options, the addresses of the default network instance, exposure checks, the shared name lookup and DNS client registration, and the shared HTTP transport and `/etc/resolv.conf` guard.
- `network/source` — `vrfnet`-free leaf package holding `SourceAddress`, `ParseSourceAddress`, `CheckSourceFamily`, `ListenUDP`, `DialUDP`, `DialUDPContext`, `FilterAddrsForSource`, and the shared name lookup, `/etc/hosts` reader, DNS client registration, and no-server refusal errors shared by `slogutil`, `crashlog`, and `network` without creating an import cycle.
- `networkinstance` — Names, kernel table IDs, listener/endpoint `Scope` (default vs named VRF), and interfaces of the configured network instances (VRFs), the checks that refuse a bad one, and the registry of features that cannot use an interface of a named instance.
- `nldump` — Repeats a netlink dump that changed while it was read.
- `observation` — In-process multi-subscriber feed for traffic observations.
- `opererr` — Structured operator-facing errors carrying what failed, why, and the exact fix.
- `opid` — Monotonic operation correlation IDs attached to `context.Context`.
- `pacer` — Exponential backoff retry pacer for socket receive goroutines.
- `parse` — Shared value parsers for BGP attributes and network literals.
- `passhash` — Verifies bcrypt and migrated SHA-crypt (`$5$`, `$6$`) password hashes.
- `paths` — Resolves the Ze configuration directory relative to the running binary.
- `pcap` — Stdlib-only classic libpcap file reader and writer.
- `policygroup` — Validates address literals and resolves policy-group references.
- `portname` — Resolves transport port numbers to IANA service names and amplification labels.
- `privilege` — Daemon privilege dropping, Linux capability inventory, and restart remedies.
- `probe` — Low-level ICMP echo and target-resolution helpers shared by active-probe commands.
- `procfs` — Helpers for reading and decoding Linux `/proc` network state.
- `programbundle` — Manifest, checks and start command of a program that Ze carries. It loads the program into sealed memory files and becomes it (`LoadMemory`, `MemoryProgram.Become`), as VPP starts on Linux, or starts it from a folder: `docs/architecture/vpp-direct-start.md`. `UnpackFile` serves the tool that pins a published bundle.
- `programbundle/memlib` — The C library, ready built, that answers the file calls of a program started from memory (`./le build memory-library`). Every build that imports it embeds it.
- `projquota` — Linux ext4 project quota enforcement for bounded directory size caps.
- `reboot` — Platform-specific system reboot (`reboot(2)` on Linux, unsupported error elsewhere).
- `redact` — Scrubs credential-bearing tokens from strings before logging.
- `redistevents` — Shared value-typed route payloads and registry for protocol redistribution.
- `replay` — Shared late-join replay request vocabulary and correlation tokens.
- `report` — Operational report bus where subsystems publish operator-visible warnings and errors.
- `rescueauth` — Encodes and verifies installer rescue-shell credentials.
- `resolve` — Selects the active storage backend and default configuration filename.
- `routewatch` — Linux netlink route-change subscriber and handler fanout (`Watcher`), and a socket that follows one table, the main one or that of a network instance, with its route events, link changes and filtered reads in one order (`MainTable`).
- `routingtable` — Maps routing-table names to kernel routing-table IDs.
- `rtproto` — Linux `rtm_protocol` IDs marking Ze-owned kernel routes by producer.
- `seedinit` — Admits the two session-seeding child invocations during init.
- `selector` — Typed peer selection patterns used by commands and the plugin SDK.
- `selfcert` — Generates and persists self-signed HTTPS certificates for local Ze services.
- `seqmap` — Sequence-indexed key-value map supporting monotonic range queries.
- `sessiondir` — Names, locates, and creates per-session directories under `tmp/session/`.
- `shacrypt` — Verifies passwords against `$5$` (SHA-256) and `$6$` (SHA-512) SHA-crypt hashes.
- `show` — Enricher registry augmenting `show` command output with plugin-provided fields.
- `skillstub` — Writes, recognizes, and removes agent-harness skill stubs.
- `slogutil` — Per-subsystem `slog` logger configuration and formatting helpers.
- `source` — Compact self-describing `SourceID` registry for config, peer, and API sources.
- `sourceaccess` — Evaluates a service's configured source-address allow/deny lists.
- `stats` — Domain-neutral statistical primitives shared by traffic analysis and anomaly detection.
- `stringsx` — String-splitting helpers returning substrings and count in one pass.
- `subdispatch` — Routes action-first CLI subcommands to registered handlers.
- `subscriberid` — Packed immutable logical L2TP session birth identifiers (`L2TPBirth`).
- `suggest` — Edit-distance "did you mean?" suggestions for CLI commands and config keys.
- `supportreg` — Stdlib-only registry for support-bundle collector modules.
- `syncutil` — Concurrency helpers (`WaitGroupWait`, coalescer).
- `sysctl` — Core-leaf registry of known kernel tunables, profiles, conflicts, managed keys, write guards, and the call that sets a default and returns the error.
- `systemdunit` — Fresh systemd unit property queries, timespan parsing, unit control helpers, and pidfd-anchored cgroup unit membership checks.
- `taskguard` — Panic containment boundary for network-input tasks and request handlers.
- `textbuf` — Allocation-free string builder and counted wire-line parser.
- `tftp` — Shared TFTP wire constants, opcodes, error codes, and option bounds.
- `tmplink` — Checkout `tmp/` path layout and 9p share mapping for QEMU guests.
- `version` — Build and VCS version metadata for Ze binaries.
- `vpp/events` — Event constants published by the VPP component.
- `vrfnet` — Opens sockets inside a named network instance (a Linux VRF device), tells which links belong to one, and holds whether this router has one, and whether a watcher of the links would know. `Endpoint` is the instance and the address of a listening socket. It imports no package that logs, because the logger opens its sockets through it.
- `vrffollow` — Calls the users of a device when it is deleted or made again: the VRF device of a named network instance, or an interface that a socket is bound to. `Listener` is a `net.Listener` in a named instance that waits while the device is absent and opens again on the new one.
- `watchdog` — Bounded background goroutine monitoring scheduler drift and registered liveness probes.
