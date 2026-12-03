# User-Encountered Release Defects — Ranked by Impact

Snapshot of open release specs on `main` (2026-12-03) representing software defects a user would encounter when configuring, running, monitoring, or installing Ze. Ranked **#1 to #99** by real-world operator blast radius.

Excludes non-runtime release work: 4 parent umbrellas (`spec-bgp-one-off-defects`, `spec-daemon-runtime-one-off-defects`, `spec-single-owner-lifecycle`, `spec-single-owner-reload-reconcile`), 4 internal/test/SDK specs in `plan/release/fixes/`, 7 packaging/signing/notice specs in `plan/release/delivery/`, and 74 proof/audit/doctor-coverage/RFC-gate specs in `plan/release/validation/`.

## Impact Tiers

| Tier | Ranks | Count | Focus |
| --- | --- | ---: | --- |
| **Tier 1 — Critical** | #1–#12 | 12 | Security, PKI identity, startup/install breakage, BGP session wedges, and 5x route-server slowdown |
| **Tier 2 — High** | #13–#36 | 24 | Wrong routing, traffic blackholes, route leaks, MPLS/FIB corruption, and broken BMP monitoring |
| **Tier 3 — Medium-High** | #37–#66 | 30 | Broken interfaces, network services, ExaBGP bridge gaps, and configuration that silently does nothing or skips validation |
| **Tier 4 — Medium** | #67–#85 | 19 | Missing crash/hang diagnostics, daemon/plugin stability, and web/apply UX |
| **Tier 5 — Lower** | #86–#99 | 14 | BGP state/counter visibility, gNMI/MCP/shell gaps, and CLI display polish |

---
## Tier 1 — Critical (#1–#12)

| # | Spec | Priority | Status | User impact |
| ---: | --- | --- | --- | --- |
| 1 | [spec-fixit-ca-root-location](../release/fixes/spec-fixit-ca-root-location.md) | P0 | in-progress | Private CA key and cert follow the process working directory, breaking router identity and client trust across restarts. |
| 2 | [spec-plugin-runner-inertness](../release/fixes/spec-plugin-runner-inertness.md) | P0 | in-progress | Failed plugin startup mutates host state, leaks kernel handles or goroutines, or clobbers live process globals. |
| 3 | [spec-privilege-drop-keeps-capabilities](../release/fixes/spec-privilege-drop-keeps-capabilities.md) | P1 | skeleton | Starting Ze as root with `ze.user` drops every Linux capability, breaking all privileged routing and interface features. |
| 4 | [spec-pki-certificate-issuance-rfc5280](../release/fixes/spec-pki-certificate-issuance-rfc5280.md) | P1 | skeleton | Self-signed web and local CA certificates violate RFC 5280 requirements and can be rejected by strict TLS clients. |
| 5 | [spec-daemon-runtime-one-off-defects-6-provision-ipxe](../release/fixes/spec-daemon-runtime-one-off-defects-6-provision-ipxe.md) | P1 | design | `ze install remote` stages 28-byte placeholder iPXE files into TFTP so remote PXE boot fails. |
| 6 | [spec-ze-loads-kernel-modules-on-vendor-kernels](../release/delivery/spec-ze-loads-kernel-modules-on-vendor-kernels.md) | P2 | ready | On Debian, Ubuntu, Rocky, and Fedora kernels, features whose kernel module is not preloaded fail instead of auto-loading. |
| 7 | [spec-config-restore-filter-inputs](../release/fixes/spec-config-restore-filter-inputs.md) | P1 | blocked | Restoring a saved configuration can silently change which BGP routes are accepted and which firewall addresses match. |
| 8 | [spec-daemon-runtime-one-off-defects-2-config-plugin-map](../release/fixes/spec-daemon-runtime-one-off-defects-2-config-plugin-map.md) | P1 | design | Multi-entry keyed config lists without an explicit order key silently load zero peers. |
| 9 | [spec-single-owner-lifecycle-1-plugin-process](../release/fixes/spec-single-owner-lifecycle-1-plugin-process.md) | P1 | ready | A crashed plugin keeps answering as live while dead, can accept BGP peers without RFC 9234 OPEN checks, and races restarts. |
| 10 | [spec-bgp-session-write-wedge-fast-path-holds-source](../release/fixes/spec-bgp-session-write-wedge-fast-path-holds-source.md) | P2 | skeleton | One stalled route-server client blocks the read loop of the peer feeding routes to everyone else. |
| 11 | [spec-bgp-session-write-wedge-plugin-parked-writer](../release/fixes/spec-bgp-session-write-wedge-plugin-parked-writer.md) | P2 | skeleton | A stalled plugin blocks a BGP session write path and prevents the affected peer from reconnecting. |
| 12 | [spec-perf-rs-fast-path-regression-and-pass-labels](../release/validation/spec-perf-rs-fast-path-regression-and-pass-labels.md) | P2 | ready | Route-server fast path runs roughly 5x slower than baseline (plus mislabeled comparison output). |

---
## Tier 2 — High (#13–#36)

| # | Spec | Priority | Status | User impact |
| ---: | --- | --- | --- | --- |
| 13 | [spec-rpki-invalid-accepted-and-state-policy](../release/fixes/spec-rpki-invalid-accepted-and-state-policy.md) | P1 | design | RPKI origin validation does not enforce explicit policy or RFC-required invalid-route handling. |
| 14 | [spec-bgp-otc-internet-facing-edge](../release/fixes/spec-bgp-otc-internet-facing-edge.md) | P1 | skeleton | RFC 9234 Only-to-Customer (OTC) route-leak prevention is missing for Internet-facing edge and route-server roles. |
| 15 | [spec-fib-kernel-label-ownership](../release/fixes/spec-fib-kernel-label-ownership.md) | P1 | ready | Competing IP-table writers clobber better BGP-LU/IP routes on MPLS push, delete live routes on withdraw, and leak MPLS labels across restart/stop. |
| 16 | [spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding](../release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md) | P1 | design | During BGP Graceful Restart deferral, competing IGP routes overwrite retained BGP routes in the kernel, causing traffic blackholes. |
| 17 | [spec-bgp-graceful-restart-rfc-defects](../release/fixes/spec-bgp-graceful-restart-rfc-defects.md) | P1 | design | GR/LLGR drops RFC 9494 communities or depreferences non-LLGR communities wrongly. |
| 18 | [spec-single-owner-lifecycle-3-bgp-plugins](../release/fixes/spec-single-owner-lifecycle-3-bgp-plugins.md) | P1 | in-progress | Unversioned validation verdicts install later unvalidated routes, forked `bgp-rib` cannot stop while waiting on engine, and forked `bgp-gr` can drop retained routes. |
| 19 | [spec-bgp-rs-replay-reaches-the-cut](../release/fixes/spec-bgp-rs-replay-reaches-the-cut.md) | P1 | design | A route-server client coming up late can keep withdrawn routes or miss live routes until its next session. |
| 20 | [spec-bgp-validation-change-nlri-keyed-consumers](../release/fixes/spec-bgp-validation-change-nlri-keyed-consumers.md) | P1 | design | Validation/eligibility changes on VPN, LU, EVPN, MVPN, MUP, RTC, VPLS, or BGP-LS routes never re-run selection, keeping ineligible routes advertised. |
| 21 | [spec-tombstone-forwarding-policy](../release/fixes/spec-tombstone-forwarding-policy.md) | P1 | design | Default eBGP transitive attribute clearing is broken across ordinary and route-server forwarding rails. |
| 22 | [spec-bgp-one-off-defects-1-bgp-engine](../release/fixes/spec-bgp-one-off-defects-1-bgp-engine.md) | P1 | design | Shipped BGP engine bugs across wire framing, session lifecycle, forwarding/recovery packing, and validation. |
| 23 | [spec-bgp-one-off-defects-2-bgp-plugins](../release/fixes/spec-bgp-one-off-defects-2-bgp-plugins.md) | P1 | design | Shipped BGP plugin bugs across RIB, Adj-RIB-In, RS, RR, BMP, RPKI, filters, and NLRI codecs. |
| 24 | [spec-bgp-add-peer-listener-defects](../release/fixes/spec-bgp-add-peer-listener-defects.md) | P1 | design | Passive dynamic BGP groups miss their listener, failed `AddPeer` leaks partial reactor state, and pre-start rebuilds drop inbound peers. |
| 25 | [spec-one-owner-per-domain-fact](../release/fixes/spec-one-owner-per-domain-fact.md) | P1 | design | BGP, RPKI, IKE, firewall, and web paths disagree on core domain facts (RFC 7705 migration reads as eBGP, RPKI origin AS diverges). |
| 26 | [spec-rfc2545-readvertise-on-condition-flip](../release/fixes/spec-rfc2545-readvertise-on-condition-flip.md) | P1 | in-progress | An interface condition change leaves IPv6 BGP peers holding a next hop they cannot resolve. |
| 27 | [spec-bgp-link-local-only-next-hop](../release/fixes/spec-bgp-link-local-only-next-hop.md) | P1 | design | Advertised IPv6 link-local-only next-hop capability has incomplete origination and interface association. |
| 28 | [spec-redistribution-producer-exit-withdrawal](../release/fixes/spec-redistribution-producer-exit-withdrawal.md) | P1 | skeleton | When a route-producing plugin exits unexpectedly, its redistributed routes stay installed in consumers. |
| 29 | [spec-bgp-withdraw-only-exported-routes](../release/fixes/spec-bgp-withdraw-only-exported-routes.md) | P1 | skeleton | BGP egress withdrawal bookkeeping can withdraw routes that were never actually exported to a peer. |
| 30 | [spec-peer-deactivate-and-bulk-route-purge](../release/fixes/spec-peer-deactivate-and-bulk-route-purge.md) | P1 | skeleton | Deactivating a BGP peer does not cleanly preserve admin identity and purge routing state. |
| 31 | [spec-bgp-selected-path-replay-ordering](../release/fixes/spec-bgp-selected-path-replay-ordering.md) | P2 | design | Delayed Adj-RIB-In replay responses can overwrite, delete, or resurrect newer selected routes on RS/RR. |
| 32 | [spec-srv6-evpn-label-width](../release/fixes/spec-srv6-evpn-label-width.md) | P1 | skeleton | SRv6 EVPN path reconstructs peer-signaled Service SIDs with the wrong label width. |
| 33 | [spec-bgp-ls-receiver-accept-and-limit-controls](../release/fixes/spec-bgp-ls-receiver-accept-and-limit-controls.md) | P1 | design | Shipped BGP-LS receiver lacks required accept controls and bounded storage limits. |
| 34 | [spec-fib-lfa-backup-takeover](../release/fixes/spec-fib-lfa-backup-takeover.md) | P2 | skeleton | OSPF accepts `fast-reroute` and computes LFA/TI-LFA backups, but FIB never activates them on primary link failure. |
| 35 | [spec-bmp-late-attach-and-forked](../release/fixes/spec-bmp-late-attach-and-forked.md) | P1 | design | A BMP collector misses already-Established peers on late attach/restart, and forked `bgp-bmp` does not match in-process monitoring. |
| 36 | [spec-bmp-sflow-export-rfc-defects](../release/fixes/spec-bmp-sflow-export-rfc-defects.md) | P1 | design | BMP Peer Down and Route Monitoring misreport BGP session failures and send monitoring for unannounced peers. |

---
## Tier 3 — Medium-High (#37–#66)

| # | Spec | Priority | Status | User impact |
| ---: | --- | --- | --- | --- |
| 37 | [spec-iface-apply-on-device-appear](../release/fixes/spec-iface-apply-on-device-appear.md) | P1 | skeleton | A NIC appearing after commit (late probe, USB NIC, replaced card) stays unconfigured until the next commit. |
| 38 | [spec-iface-ethernet-speed-duplex](../release/fixes/spec-iface-ethernet-speed-duplex.md) | P1 | skeleton | Operators cannot force Ethernet speed, duplex, or autonegotiation (breaks fibre/SFP links with fixed far ends). |
| 39 | [spec-bridge-member-removal-never-detaches-port](../release/fixes/spec-bridge-member-removal-never-detaches-port.md) | P1 | skeleton | Removing a bridge member port in config never detaches it in the kernel, keeping stale L2 forwarding. |
| 40 | [spec-iface-delete-parent-before-vlan-rolls-back](../release/fixes/spec-iface-delete-parent-before-vlan-rolls-back.md) | P1 | skeleton | Deleting a parent interface and its VLANs fails and rolls back nondeterministically depending on map order. |
| 41 | [spec-every-binder-root-stops-and-starts-around-an-address-move](../release/fixes/spec-every-binder-root-stops-and-starts-around-an-address-move.md) | P1 | skeleton | Services bound to an IP address break when the address moves because stop-move-start ordering is not enforced. |
| 42 | [spec-single-owner-reload-reconcile-2-iface-reconcile](../release/fixes/spec-single-owner-reload-reconcile-2-iface-reconcile.md) | P1 | design | Interface reconciliation uses stale state and DHCPv6 DAD mistakes link flaps for duplicate addresses (false Decline). |
| 43 | [spec-network-services-1-iface-dataplane-defects](../release/fixes/spec-network-services-1-iface-dataplane-defects.md) | P1 | design | Shipped defects across interface route ownership, resolver link events, DHCPv4/v6 client lease teardown, netlink monitor, mirror retry, and MPLS pop. |
| 44 | [spec-network-services-one-off-defects](../release/fixes/spec-network-services-one-off-defects.md) | P1 | design | Shipped defects in DNS EDNS0/BADVERS/FORMERR, DHCP/TFTP late interface binding, DHCPv4 range checks, flow-export enrichment, and ping source selection. |
| 45 | [spec-rfc4861-ze-owned-must-gaps](../release/fixes/spec-rfc4861-ze-owned-must-gaps.md) | P1 | design | IPv6 Router Advertisement origination, RS answering, and VRRP unsolicited NAs violate 9 RFC 4861 MUSTs. |
| 46 | [spec-iface-resolution-across-the-plugin-boundary](../release/fixes/spec-iface-resolution-across-the-plugin-boundary.md) | P1 | skeleton | External plugins silently bind or query the wrong interface (or none) for `os-name` or `mac match` entries. |
| 47 | [spec-netlink-receive-buffer-ceiling](../release/fixes/spec-netlink-receive-buffer-ceiling.md) | P1 | skeleton | Stock Linux `rmem_max` silently clamps Ze netlink sockets from 1 MiB to 212 KiB, risking lost link/route events. |
| 48 | [spec-iface-route-arbitration](../release/fixes/spec-iface-route-arbitration.md) | P1 | skeleton | Interface-layer learned routes bypass administrative-distance arbitration. |
| 49 | [spec-single-owner-reload-reconcile-1-tx-conformance](../release/fixes/spec-single-owner-reload-reconcile-1-tx-conformance.md) | P1 | design | A reload adding a new config root bypasses its owner verifier before starting the plugin. |
| 50 | [spec-config-yang-one-definer-per-node](../release/fixes/spec-config-yang-one-definer-per-node.md) | P1 | blocked | With `ze_cos` built, CoS shadows `interface ethernet/veth/dummy/bridge` schema definitions so config reads diverge from YANG. |
| 51 | [spec-yang-single-source-of-truth](../release/fixes/spec-yang-single-source-of-truth.md) | P1 | design | Shipped config leaves, RPCs, and notifications validate, commit, and show while nothing actually reads or emits them. |
| 52 | [spec-validation-walks-every-schema-section](../release/fixes/spec-validation-walks-every-schema-section.md) | P1 | design | Validators (`ze:validate`) outside a hard-coded list silently never run, accepting invalid configuration. |
| 53 | [spec-yang-defaults-applied-once](../release/fixes/spec-yang-defaults-applied-once.md) | P1 | design | YANG defaults only take effect where consumers call `ApplyDefaults`, so `show` and docs claim values the router does not run. |
| 54 | [spec-review-typed-config-decode](../release/fixes/spec-review-typed-config-decode.md) | P1 | design | Every `uint64` config leaf (e.g. BGP AIGP link-metric, DDoS floors) is rejected above 32-bit max and loses precision in the web editor above 2^53. |
| 55 | [spec-typed-identity-keys](../release/fixes/spec-typed-identity-keys.md) | P1 | design | Non-canonical IPv6 peer spellings silently miss lookups in BGP role, FlowSpec/blackhole, and RPKI. |
| 56 | [spec-peer-leaves-the-peer-parser-never-reads](../release/fixes/spec-peer-leaves-the-peer-parser-never-reads.md) | P1 | skeleton | Accepted BGP peer configuration leaves disappear in the parser and never take effect. |
| 57 | [spec-reactor-tuning-leaves-reach-no-reader](../release/fixes/spec-reactor-tuning-leaves-reach-no-reader.md) | P1 | skeleton | Accepted BGP reactor tuning leaves have no reader and silently do nothing. |
| 58 | [spec-yang-feature-opt-in-missing-build-refusal](../release/fixes/spec-yang-feature-opt-in-missing-build-refusal.md) | P1 | skeleton | BFD and LDP opt-ins are accepted on builds without those features, silently losing liveness or synchronization. |
| 59 | [spec-software-version-mode-implements-two-of-four](../release/fixes/spec-software-version-mode-implements-two-of-four.md) | P1 | design | BGP `software-version/mode` `require` and `refuse` silently behave as `enable` and `disable`. |
| 60 | [spec-exabgp-bridge-refuses-untranslated](../release/fixes/spec-exabgp-bridge-refuses-untranslated.md) | P1 | design | ExaBGP migration and bridge silently drop untranslated families, flushes, End-of-RIB, or warnings instead of refusing. |
| 61 | [spec-exabgp-bridge-show-neighbor](../release/fixes/spec-exabgp-bridge-show-neighbor.md) | P1 | ready | Migrated ExaBGP scripts cannot inspect BGP neighbors (`show neighbor` / `peer show`) through the compatibility bridge. |
| 62 | [spec-config-verify-rejects-unknown-keys](../release/fixes/spec-config-verify-rejects-unknown-keys.md) | P1 | skeleton | Config verification fails to reject unknown/misspelled keys cleanly. |
| 63 | [spec-config-yang-when-unique-choice](../release/fixes/spec-config-yang-when-unique-choice.md) | P1 | skeleton | Config validator does not enforce YANG `when`, `unique`, and mandatory `choice` constraints. |
| 64 | [spec-config-yang-list-key-leaf-list](../release/fixes/spec-config-yang-list-key-leaf-list.md) | P1 | skeleton | Config lists and leaf-lists do not consistently enforce keys, uniqueness, and defaults. |
| 65 | [spec-config-yang-accepted-input-correctness](../release/fixes/spec-config-yang-accepted-input-correctness.md) | P1 | skeleton | Accepted YANG reference and action inputs can behave silently wrong. |
| 66 | [spec-config-yang-rpc-mandatory-defaults](../release/fixes/spec-config-yang-rpc-mandatory-defaults.md) | P1 | skeleton | RPC calls and replies do not honor YANG `mandatory` and `default` constraints. |

---
## Tier 4 — Medium (#67–#85)

| # | Spec | Priority | Status | User impact |
| ---: | --- | --- | --- | --- |
| 67 | [spec-fault-investigation-0-umbrella](../release/fixes/spec-fault-investigation-0-umbrella.md) | P1 | ready | Processes killed by SIGKILL/OOM or hung leave no fault record, making field crashes undiagnosable. |
| 68 | [spec-crash-capture](../release/fixes/spec-crash-capture.md) | P1 | blocked | Accepted kernel crash-dump config still lacks proven boot/harvest and OTA capture. |
| 69 | [spec-daemon-runtime-one-off-defects-4-hub-runtime](../release/fixes/spec-daemon-runtime-one-off-defects-4-hub-runtime.md) | P1 | design | SIGHUP reloads drop/race behind staged commits, `ze.mcp.enabled` overwrites dormant MCP listeners, and hub RPC publishes before ready. |
| 70 | [spec-plugin-event-bus-across-the-process-boundary](../release/fixes/spec-plugin-event-bus-across-the-process-boundary.md) | P1 | skeleton | Plugins using `ConfigureEventBus` (such as `ddos-detect`) lose their bus and refuse to run when forked. |
| 71 | [spec-plugin-startup-stall-covers-stage-work](../release/fixes/spec-plugin-startup-stall-covers-stage-work.md) | P1 | skeleton | Configured plugin startup stall timeout does not cover all handshake work, allowing startup hangs. |
| 72 | [spec-wire-or-delete-unreached-code](../release/fixes/spec-wire-or-delete-unreached-code.md) | P1 | design | Shipped features claimed to exist are unwired (builtin read-only profile, BGP flush, RADIUS helpers, remote-access pool, L2TP IPv6, dedup metrics). |
| 73 | [spec-startup-deferred-reapply-idempotency](../release/fixes/spec-startup-deferred-reapply-idempotency.md) | P1 | skeleton | Unrelated sibling config edits or restarts trigger disruptive teardown/re-apply (confirmed on NTP). |
| 74 | [spec-single-owner-reload-reconcile-4-web-form-atomic-save](../release/fixes/spec-single-owner-reload-reconcile-4-web-form-atomic-save.md) | P1 | design | Web config form saves fields one-by-one without rollback, leaving partial edits applied when a later field fails. |
| 75 | [spec-web-field-save-loses-typed-value](../release/fixes/spec-web-field-save-loses-typed-value.md) | P1 | skeleton | Editing a config field in the web UI can silently overwrite/lose the value the operator typed last. |
| 76 | [spec-config-bound-authority](../release/fixes/spec-config-bound-authority.md) | P1 | design | Hardware-invalid NIC ring sizes and out-of-range MTUs pass `ze config validate` and fail at apply with poor diagnostics. |
| 77 | [spec-iface-tunnel-identity-collision](../release/fixes/spec-iface-tunnel-identity-collision.md) | P1 | skeleton | Colliding tunnel definitions pass verify and fail at apply with `EEXIST`. |
| 78 | [spec-iface-offload-failure-surfaced](../release/fixes/spec-iface-offload-failure-surfaced.md) | P1 | skeleton | NIC offload settings that fail to apply still commit with only a log line, misleading the operator. |
| 79 | [spec-iface-restore-permanent-mac](../release/fixes/spec-iface-restore-permanent-mac.md) | P1 | skeleton | Removing `mac address` leaves the overridden MAC on the NIC until reboot. |
| 80 | [spec-iface-address-reorder-moves-primary](../release/fixes/spec-iface-address-reorder-moves-primary.md) | P2 | skeleton | Reordering configured IP addresses on a live interface fails to update the primary address. |
| 81 | [spec-interface-monitor-container-names-no-behavior](../release/fixes/spec-interface-monitor-container-names-no-behavior.md) | P1 | skeleton | Config accepts `interface monitor` blocks that implement no behavior. |
| 82 | [spec-appliance-console-log-level](../release/delivery/spec-appliance-console-log-level.md) | P1 | skeleton | Appliance images flood the 115200-baud serial console with debug kernel messages and Ze logs. |
| 83 | [spec-daemon-runtime-one-off-defects-1-core](../release/fixes/spec-daemon-runtime-one-off-defects-1-core.md) | P1 | design | Repeat logger calls detach runtime log levels, forked loggers ignore dotted `ze.log.<parent>`, Loc-RIB shard metrics are unwired, and `ze.config.dir` is ignored for bare config names. |
| 84 | [spec-daemon-runtime-one-off-defects-3-plugin-infra](../release/fixes/spec-daemon-runtime-one-off-defects-3-plugin-infra.md) | P1 | design | Plugin command responses are discarded on error, unguarded plugin goroutines can crash, and plugin `Completable` commands miss `ze cli` completion. |
| 85 | [spec-update-block-name-is-the-list-key](../release/fixes/spec-update-block-name-is-the-list-key.md) | P1 | design | Operator update-block names are not preserved consistently through parsing, formatting, and display. |

---
## Tier 5 — Lower (#86–#99)

| # | Spec | Priority | Status | User impact |
| ---: | --- | --- | --- | --- |
| 86 | [spec-bgp-peer-state-fsm-and-reason](../release/fixes/spec-bgp-peer-state-fsm-and-reason.md) | P1 | in-progress | BGP peer views show Ze lifecycle names instead of RFC 4271 FSM states (`active` means the opposite of RFC Active) and hide idle/connect-failure reasons. |
| 87 | [spec-bgp-received-update-counter-counts-wire-messages](../release/fixes/spec-bgp-received-update-counter-counts-wire-messages.md) | P1 | design | BGP received UPDATE counter under-counts when the read path coalesces messages, looking like packet/update loss. |
| 88 | [spec-bgp-per-peer-received-counter](../release/fixes/spec-bgp-per-peer-received-counter.md) | P1 | design | Per-peer `routes-received` fails to distinguish truthful pre-policy received counts from post-policy accepted counts under `count installed`. |
| 89 | [spec-improve-2-gnmi-state](../release/fixes/spec-improve-2-gnmi-state.md) | P1 | skeleton | gNMI `Get` does not honor `DataType` or the declared operational-state contract. |
| 90 | [spec-bgp-rib-state-subtree-has-no-producer](../release/fixes/spec-bgp-rib-state-subtree-has-no-producer.md) | P1 | design | gNMI operational-state reads under `bgp/rib/{adj-rib-in,adj-rib-out}` have no live producer. |
| 91 | [spec-daemon-runtime-one-off-defects-5-api-surfaces](../release/fixes/spec-daemon-runtime-one-off-defects-5-api-surfaces.md) | P1 | design | MCP `tools/list` has a startup readiness race and non-deterministic byte order, alongside LG/BMP/RIB test failures. |
| 92 | [spec-shell-reaches-every-daemon-command](../release/fixes/spec-shell-reaches-every-daemon-command.md) | P2 | skeleton | Interactive shell cannot tab-complete or run 33 daemon commands available on SSH/API/MCP. |
| 93 | [spec-yang-command-arguments-by-leaf-name](../release/fixes/spec-yang-command-arguments-by-leaf-name.md) | P1 | design | Command handlers parse positional tokens instead of named YANG leaves, causing CLI, web forms, and MCP to disagree. |
| 94 | [spec-declared-commands-without-leaves](../release/fixes/spec-declared-commands-without-leaves.md) | P1 | skeleton | Declared command arguments do not reach CLI completion, validation, or generated web forms. |
| 95 | [spec-fixit-selector-narrows-through-a-pipe](../release/fixes/spec-fixit-selector-narrows-through-a-pipe.md) | P1 | design | Ambiguous command-name vs selector grammar breaks expected pipe display behavior. |
| 96 | [spec-gnu-option-syntax-across-every-program](../release/fixes/spec-gnu-option-syntax-across-every-program.md) | P1 | skeleton | CLI flag parsers diverge from GNU option grammar and misparse dash-leading values. |
| 97 | [spec-show-bgp-rib-best-row-top-level-fields](../release/fixes/spec-show-bgp-rib-best-row-top-level-fields.md) | P1 | skeleton | `show bgp rib best` hides route attributes that `show bgp rib` exposes to pipe operators. |
| 98 | [spec-show-bgp-one-name-for-the-peer-address](../release/fixes/spec-show-bgp-one-name-for-the-peer-address.md) | P1 | skeleton | Peer-address field names differ across `show bgp` commands and pipes. |
| 99 | [spec-show-bgp-operators-over-identity-keyed-rows](../release/fixes/spec-show-bgp-operators-over-identity-keyed-rows.md) | P1 | skeleton | `resolve` and `origin` pipe operators fail over identity-keyed BGP rows. |
