# BFD Liveness Detection

## Meta

| Field | Value |
|-------|-------|
| Name | BFD Liveness Detection |
| Kind | protocol |
| Subsystem | bfd-vrrp |
| Scope | partial |
| Scope gaps | RFC 5880 and RFC 5881 obligations the ledger marks Partial |
| Level | experimental |
| Components | internal/component/bfd, internal/core/bgp/capability |
| Real-path tests | test/bfd/bfd-detection-interval.ci, test/bfd/bfd-first-packet-pktinfo.ci, test/bfd/bfd-first-packet-pktinfo-v6.ci, test/plugin/bfd-auth-silent-peer.ci, test/plugin/bfd-default-interface-remade.ci, test/plugin/ni-bfd-session.ci, test/reload/bgp-bfd-added-live.ci, test/reload/bgp-bfd-removed-live.ci, test/reload/bgp-bfd-profile-edit-live.ci, test/reload/bgp-bfd-dynamic-toggle-live.ci, test/reload/bgp-bfd-shared-session-widens.ci |
| Interop | bgp/bfd-frr, bgp/bfd-simple-password-bird, bgp/bfd-simple-password-hex-bird, bgp/bgp-bfd-strict-frr, bgp/bgp-bfd-profile-edit-live-frr, bgp/bgp-bfd-enable-live-frr, bgp/bgp-bfd-dynamic-enable-live-frr, bgp/bfd-link-local-frr, bgp/bfd-link-local-two-links-frr, bgp/bfd-network-instance-auth-bird, bgp/bfd-shared-two-addresses-frr |
| RFCs | rfc5880, rfc5881, rfc5883, rfc5882, rfc9384 |
| Docs | docs/guide/bfd.md |
| Doc review | 2026-11-28: `loopFor` opens the single-hop echo transport and engine/echo.go sends and reflects packets. `parseAuthConfig` accepts Simple Password and keyed authentication. The BFD guide describes both strict OPEN paths. |
| Defect review | 2026-10-12: spec-rfc-verdict-fix-bfd (ledger verdict repair) closed clean; RFC5882-4.4-1 was fixed under AC-24 of spec-bgp-live-receive-binding-and-bfd-keep-session (closed 2026-10-13; `TestSharedSessionWidensOnRelease`, `test/reload/bgp-bfd-shared-session-widens.ci`) |

## Description

RFC 5880 Bidirectional Forwarding Detection plugin: pinned single-hop (UDP 3784) and multi-hop (UDP 4784) sessions, profile-driven timer bundles, GTSM enforcement (IP_TTL=255 outbound / IP_RECVTTL ingress gate), multi-hop min-TTL floor, RFC 5880 §6.8.7 TX jitter (0-25%, clamped to [10%, 25%) when detect-multiplier=1), SO_BINDTODEVICE for single-hop interface and multi-VRF binding, BGP peer opt-in with RFC 9384 Cease subcode 10 teardown, BFD strict mode (draft-ietf-idr-bgp-bfd-strict-mode: capability 74 negotiated in OPEN, the BFD session opened before the BGP FSM starts, the BGP session held in OpenSent or, with DelayOpen, Connect/Active until BFD is Up, or AdminDown on either side, the BfdHoldTimer for a negotiated hold time of zero, and FSM events 30 to 35), <!-- source: internal/core/bgp/capability/capability.go -- BFDStrictMode --> <!-- source: internal/component/bgp/reactor/session_bfd_strict.go -- advanceAfterOpen, handleBFDEvent --> `show bfd` (narrowed by `\| limit address <peer>`, viewed through `\| status` or `\| summary`) and `show bfd profile` commands, `ze_bfd_*` Prometheus metrics, RFC 5880 §6.7 Simple Password and keyed SHA1/MD5 authentication (including meticulous variants and persisted keyed sequence numbers), and single-hop RFC 5880 §6.4 Echo send, reflection and RTT measurement. <!-- source: internal/component/bfd/engine/loop.go -- passesTTLGate, applyJitter --> <!-- source: internal/component/bfd/transport/udp_linux.go -- applySocketOptions, parseReceivedTTL --> <!-- source: internal/component/bfd/bfd.go -- runtimeState, resolveLoopDevices, newUDPTransport --> <!-- source: internal/component/bfd/engine/snapshot.go -- Loop.Snapshot, SessionDetail --> <!-- source: internal/component/bfd/metrics.go -- bindMetricsRegistry, metricsHook --> Compile-out-able with the `ze_bfd` build tag (default-on in `ZE_FEATURES`): a stripped build drops the engine, session, transport, auth, and command surface and rejects a `bfd {}` block, while the nil-able client seam (`bfd/api`, with the `bfd/packet` State/Diag types) stays always-on so BGP, OSPF, and static route monitors run without BFD by their existing warn-and-degrade path. <!-- source: feature-gates.txt -- ze_bfd --> <!-- source: internal/component/bfd/api/registry.go -- nil-able GetService seam -->
