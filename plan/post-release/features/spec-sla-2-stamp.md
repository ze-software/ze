# Spec: sla-2 -- RFC 8762 STAMP Session-Sender and Session-Reflector

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Adds RFC 8762 STAMP active measurement protocol support absent from the first release; no shipped behavior depends on it. |
| RFC gaps | - |
| Depends | `plan/post-release/features/spec-sla-1-engine-and-probers.md` |
| Phase | 2 of 3 (`plan/post-release/features/spec-sla-0-umbrella.md`) |
| Handoff | - |
| Updated | 2026-12-17 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Why this spec is still a skeleton

`standards/rfc/full/rfc8762.txt`, `standards/rfc/full/rfc8972.txt`, and `standards/rfc/short/rfc8762.md` do not exist in the repository yet. Per `ai/rules/rfc-conformance.md` and `ai/META-DECISIONS-SITUATIONAL.md` ("Protocol and RFC scope"), a protocol spec does not promote from `skeleton` to `design` until the governing RFC text is fetched into `standards/rfc/full/` and summarized into `standards/rfc/short/rfc8762.md` via `/ze-rfc` so every wire-format claim and MUST/MUST NOT requirement can be verified against the tracked RFC text.

### Promotion prerequisites (skeleton -> design)

1. Fetch the full texts of RFC 8762 (and RFC 8972 to verify base-packet trailing-octet handling) into `standards/rfc/full/rfc8762.txt` and `standards/rfc/full/rfc8972.txt`.
2. Run `/ze-rfc` to author `standards/rfc/short/rfc8762.md` with requirement IDs, MUST/MUST NOT levels, and section citations.
3. Update `RFC gaps` in the metadata table to cite the enrolled RFC 8762 requirements, fill `## Design documents`, `## Changed-Wire Census`, `## Architectural Verification`, `## Design presentation`, and `## RFC Documentation (Scope: protocol)`, then run `./le spec design check` and `ze-design-judge`.

## Task

Implement the RFC 8762 Simple Two-Way Active Measurement Protocol (**STAMP**) **Session-Sender** and **Session-Reflector** inside `internal/plugins/sla/stamp/` (gated behind `ze_sla`), registering `type stamp` in Child 1's SLA prober registry so Ze-to-Ze tunnels and WAN links can measure RTT, one-way packet loss, and one-way jitter per DSCP class with zero-allocation buffer-first wire encoding.

This is Phase 2 of `plan/post-release/features/spec-sla-0-umbrella.md`.

### Planned Wire and Surface Scope (to be verified against `standards/rfc/short/rfc8762.md` at design promotion)

| Element | Planned Requirement |
|---------|---------------------|
| **Package location** | `internal/plugins/sla/stamp/` inside the `ze_sla` build-tagged edge plugin (no external Go imports; consumers use Child 1's EventBus and RPCs) |
| **Default UDP port** | Destination port 862 by default; reflector listener uses `zt:listener` (`ip` + `port` of type `zt:listener-port`, range `0..65535`, with reflector default `862`) and sender target uses `zt:ip-address` + `zt:port` (`1..65535`, default `862`) from `internal/component/config/yang/coreyang/ze-types.yang` |
| **Unauthenticated mode** | Base 44-octet Session-Sender and Session-Reflector packets (exact field offsets and MBZ rules verified against `standards/rfc/full/rfc8762.txt` at promotion) |
| **Authenticated mode** | Base 112-octet Session-Sender and Session-Reflector packets with HMAC-SHA-256 truncated to 16 octets covering the first 96 octets (6 blocks per RFC 8762 Section 4.4, verified at promotion), `$9$`-encoded shared secrets (`ze:sensitive`), constant-time verification (`crypto/subtle.ConstantTimeCompare`), and silent drop + counter increment on failed verification |
| **Timestamps and Error Estimate** | NTP 64-bit timestamp format (default) and PTPv2 timestamp format; accurate synchronization flag encoding; monotonic local delta fallback so wall-clock jumps cannot yield negative RTT |
| **Symmetrical packet size** | Reflector reflects packets matching the received Session-Sender length (capped at configured max size) to prevent UDP amplification |
| **Sender TTL capture** | Reflector reads inbound IPv4 TTL (`IP_RECVTTL`) or IPv6 Hop Limit (`IPV6_RECVHOPLIMIT`) from Linux socket control messages (following `internal/component/bfd/transport/udp_linux.go`) and copies it into `Sender TTL` |
| **Stateless vs Stateful Reflector** | Default stateless reflector; optional stateful mode with bounded LRU/idle-evicted session map so Session-Sender separates forward packet loss from reverse packet loss |
| **Reflector security controls** | `sla reflector { enabled; listen { ip; port; }; mode unauthenticated\|authenticated; key; max-packet-size; rate-limit; }` plus `uses policy:source-access;` (`allow-from` / `deny-from` via `internal/core/sourceaccess`) |
| **Directional metrics fed to Child 1 evaluator** | RTT `(T4 - T1) - (T3 - T2)` clamped at 0; clock-offset-independent forward/reverse jitter using the EWMA `J = J + (|D| - J) / 16` over `(T2_i - T1_i) - (T2_{i-1} - T1_{i-1})` and `(T4_i - T3_i) - (T4_{i-1} - T3_{i-1})`; forward/reverse loss in stateful mode |
| **Process-boundary parity** | Source-interface resolution uses Child 1's ConfigureSafe `rpc.MethodIfaceResolve` (`(*sdk.Plugin).ResolveInterface`) + `internal/core/iface/events` EventBus in both internal and forked placements, and runtime doctor checks (such as UDP port 862 bind privileges) register through Stage 1 `sdk.Registration.DoctorChecks` + `OnDoctorCheck` |
| **Observability** | Singular `show sla reflector` RPC (`ze-sla:show-reflector`), `ze_sla_stamp_*` and `ze_sla_reflector_*` Prometheus metrics, and `ze.sla.test-parallel` private env var (`SO_REUSEPORT` for parallel `.ci` tests) |

## Required Reading (for promotion to design)

- [ ] `ai/doors/system.md` - registration, `ze_sla` compile gate, buffer-first encoding, and forked-plugin parity
- [ ] `docs/architecture/module-tiers.md` - edge plugin tier placement (`internal/plugins/sla/stamp/`)
- [ ] `docs/architecture/buffer-architecture.md` - buffer pools and `WriteTo(buf, off) int`
- [ ] `docs/architecture/bfd.md` and `internal/component/bfd/transport/udp_linux.go` - Linux UDP `IP_RECVTTL`, `IPV6_RECVHOPLIMIT`, `IP_PKTINFO`, `SO_BINDTODEVICE`, `taskguard`, and test-parallel `SO_REUSEPORT`
- [ ] `docs/architecture/config/yang-config-design.md` and `internal/component/config/yang/coreyang/ze-types.yang` - `zt:listener` (`ip` + `port`), `zt:port`, `policy:source-access`, and `$9$` secrets
- [ ] `docs/architecture/doctor-and-health-checks.md` - Stage 1 plugin doctor checks (`DoctorChecks` + `OnDoctorCheck`)
- [ ] `docs/architecture/api/commands.md` - singular command paths, row arrays, and default pipe selectors
- [ ] `standards/rfc/short/rfc8762.md` (to be created before promoting this spec to `design`)

## Planned Deliverables (to be finalized at design promotion)

- `standards/rfc/short/rfc8762.md` and discrimination records under `standards/rfc/discrimination/rfc8762/`
- `internal/plugins/sla/stamp/` (buffer-first 44B/112B codec, Linux/other UDP transport, Session-Sender prober, Session-Reflector service, `show sla reflector` RPC, metrics, Stage 1 doctor checks)
- Unit tests (`testing.AllocsPerRun == 0` on encode/decode, synthetic 500 ms clock skew, Linux netns TTL/symmetry, `sourceaccess` + rate limit, constant-time HMAC rejection)
- Functional tests (`test/parse/sla-stamp-parse.ci`, `test/plugin/sla-stamp-loopback.ci`)
- Interop scenario (`test/interop/scenarios/stamp-twamp-interop/`) against an external RFC 8762 / TWAMP-Light speaker

## Subsystems changed

- `internal/plugins/sla` - add `stamp/` sub-package and extend `internal/plugins/sla/yang/` with `type stamp` and `container reflector`
- `standards/rfc` - add `standards/rfc/short/rfc8762.md` and discrimination records under `standards/rfc/discrimination/rfc8762/`

## Key Design Decisions (captured early)

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Include both STAMP Session-Sender and Session-Reflector | Sender only | Enables Ze-to-Ze hub-and-spoke tunnel monitoring with zero external reflector dependency while staying interoperable with third-party RFC 8762 speakers (confirmed 2026-12-17) |
| Keep `spec-sla-2-stamp.md` at `skeleton` until RFC 8762/8972 full texts are enrolled | Promote to `design` from memory | Prevents unverified wire-layout and MUST/MUST NOT claims in a `design` spec; Child 1 and Child 3 proceed independently without waiting on RFC 8762 extraction |
| RFC 8972 TLV extensions deferred to a follow-up spec | Include full RFC 8972 TLV set in Phase 2 | Keeps base 44B/112B STAMP small and auditable while verifying base parsing ignores or preserves trailing octets per RFC 8762 / RFC 8972 |
