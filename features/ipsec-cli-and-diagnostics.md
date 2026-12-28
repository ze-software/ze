# IPsec CLI and Diagnostics

## Meta

| Field | Value |
|-------|-------|
| Name | IPsec CLI and Diagnostics |
| Kind | daemon |
| Subsystem | ipsec |
| Scope | partial |
| Scope gaps | monitor vpn ipsec, the web page and the Prometheus gauges have no real-path test |
| Level | experimental |
| Components | internal/component/ike/cmd, internal/component/web/page_vpn_ipsec.go |
| Real-path tests | test/ipsec/ipsec-sa-show.ci, test/ipsec/ipsec-status-show.ci, test/ipsec/ipsec-peer-show.ci, test/ipsec/ipsec-clear-sa.ci, test/ipsec/ipsec-dataplane-show.ci, test/ipsec/ipsec-show-dataplane-kernel.ci, test/ipsec/ipsec-show-sa-counters.ci, test/ipsec/ipsec-engine-down-refused.ci, test/ipsec/ipsec-engine-stopped-refused.ci |
| Docs | docs/guide/ipsec.md |
| Doc review | 2026-12-28: Verified `docs/guide/ipsec.md` `show vpn ipsec dataplane policy` `role` table (`ospf-catch-all`) against `internal/component/ike/dataplane/policy_role.go` and `internal/component/ike/cmd/show_dataplane.go`. Earlier, 2026-12-27: Verified `docs/guide/ipsec.md` against `internal/component/ike/cmd/show_ipsec.go`, `internal/component/ike/cmd/ipsec.go`, `internal/component/ike/engine/register.go`, and `internal/le/site/terminaldemo/validate_topic_ipsec.go` for the shared `ipsec engine not running` refusal, `command.RegisterFailures`, and `show vpn ipsec \| status` engine-down reporting. Also verified `internal/component/ike/cmd/show_dataplane.go` and `internal/component/ike/engine/reconcile.go` for `child-sa.esn` and `esn`. |
| Defect review | 2026-10-07: audit found no open immediate spec against the IPsec command surface; journal rows naming a Component, not each re-verified here: comment-describes-superseded-behaviour.md:20 |
| Extra criteria | supported: each journal row naming a Component re-verified as fixed or not a defect = none yet |

## Description

`show vpn ipsec` (with `\| status`, `\| summary` and `\| limit peer <name>`), `clear vpn ipsec sa all`, `clear vpn ipsec sa peer <name>` (the bare form is refused), `monitor vpn ipsec` (live SA event stream). When no IKEv2 engine runs, `show vpn ipsec` and `clear vpn ipsec sa` refuse with `ipsec engine not running` and `fix: show vpn ipsec \| status`. That refusal registers via `command.RegisterFailures`. `show vpn ipsec \| status` and `show vpn ipsec \| summary` report `engine-running: false` with zero counts. <!-- source: internal/component/ike/cmd/show_ipsec.go -- ipsecEngineNotRunningFailure, ipsecEngineNotRunningResponse, showVPNIPsecAllSAs, showVPNIPsecStatus, showVPNIPsecSummary --> <!-- source: internal/component/ike/cmd/ipsec.go -- init, handleClearIPsecSAAll, handleClearIPsecSAPeer -->

`show vpn ipsec dataplane sa/policy/drift` reads Linux XFRM state and compares expected Child SAs with the SAD. VPP and noop report unsupported enumeration. SA displays carry kernel byte and packet counters, with null for unavailable measurements, and `show vpn ipsec` lists a peer's leased inner address under `virtual-ip`. `show vpn ipsec` reports negotiated ESN under `child-sa.esn`. `show vpn ipsec dataplane sa` reports the installed dataplane ESN state in its `esn` column and JSON key. <!-- source: internal/component/ike/cmd/show_ipsec.go -- saToMap --> <!-- source: internal/component/ike/cmd/show_dataplane.go -- cmdShowVPNIPsecDataplaneSA, saInfoRow -->

Web page at `/show/vpn/ipsec/` with SA table. Health reports degraded for drift or an unknown dataplane observation. Prometheus retains the belief gauges `ze_ipsec_sa_count`, `ze_ipsec_tunnel_up`, and `ze_ipsec_tunnel_degraded`. Kernel gauges `ze_ipsec_dataplane_sa_count{if_id}` and `ze_ipsec_dataplane_drift{peer}` remove their series when observation fails.

Show commands reach the shared pipe layer; `ze help command '\|' json` publishes each command's operators. Address operators require declared address fields. `ze_ipsec_virtual_ip_leases{pool}` counts the virtual IP addresses live IKE SAs hold in each `remote-access pool`, and `ze doctor` warns under `ipsec-virtual-ip-pool` when one family of a pool is at least 90% held, and under `ipsec-unauthenticated-input` for a peer whose handshake in progress dropped messages that failed their integrity check, and under `ipsec-peer-malformed-message` for a peer whose live IKE SA received authenticated messages that do not parse. <!-- source: internal/component/ike/engine/doctor_unauthenticated_input.go -- checkIPsecUnauthenticatedInput --> <!-- source: internal/component/ike/engine/doctor_peer_malformed.go -- checkIPsecPeerMalformedMessage --> <!-- source: internal/component/ike/cmd/show_ipsec.go -- readSADCounters, addChildCounters --> <!-- source: internal/component/ike/cmd/show_dataplane.go -- init, handleShowVPNIPsecDataplaneDrift, dataplaneReadError --> <!-- source: internal/component/ike/cmd/monitor_ipsec.go -- monitor vpn ipsec --> <!-- source: internal/component/ike/cmd/ipsec.go -- clear vpn ipsec --> <!-- source: internal/component/ike/engine/health.go -- checkIPsecHealth --> <!-- source: internal/component/ike/engine/metrics.go -- Update, publishDataplaneGauges, clearDataplaneGauges, publishVirtualIPGauges --> <!-- source: internal/component/ike/engine/doctor_virtual_ip.go -- checkIPsecVirtualIPPool --> <!-- source: internal/component/ike/cmd/show_ipsec.go -- virtualIPText -->
