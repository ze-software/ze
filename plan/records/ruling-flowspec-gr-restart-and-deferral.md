# FlowSpec Graceful Restart Firewall Preservation and Deferral Coupling

On 31 December 2026 Thomas reviewed the open design choices for `plan/release/fixes/spec-bgp-graceful-restart-flowspec-rules.md` (`RFC4724-4.1-1`). Choices C-2, C-3, and C-5 already followed RFC 4724 Section 4.1, `ai/doors/system.md`, and the first-release VPP ruling (`3c5ba4d6da`), leaving two product/protocol decisions (`C-1` and `C-4`).

## Decisions

### C-1: Planned restart (`ze request restart`) preserves all firewall tables

Asked between:
- (a) skipping `flush-on-shutdown` on `ze request restart` for `ze_flowspec` alone, vs
- (c) skipping `flush-on-shutdown` on `ze request restart` for **all** firewall owners (`firewall`, `copp`, `policy-routes`, and `ze_flowspec`), while `SIGTERM` / `request shutdown` (`stopShutdown`) still honors `firewall { flush-on-shutdown }`,

Thomas ruled: **"C-1 for security reason we must do option C"**.

So on a planned restart (`stopRestart` / `stopRestore`), `firewall` keeps every table enforced across the daemon restart regardless of `flush-on-shutdown` (default `true`), preventing any security or CoPP gap while Ze reloads. Unexpected shutdowns (`SIGTERM`, `ze request shutdown`) still flush all tables when `flush-on-shutdown` is `true` and keep them when `false`, and crash/reboot/tamper starts still run Rule 4 stale sweeps (`clearStaleRules()`). `ze-firewall-conf.yang` and `docs/guide/firewall.md` are updated to state this behavior. Stale BGP route tracking, F-bit verification, and `DeferralBound` expiry still govern `ze_flowspec` specifically.

### C-4: Defer FlowSpec selection in `bgp-rib` until same-AFI unicast finishes

RFC 4724 Section 4.1 defers BGP route selection per `<AFI, SAFI>`, whereas RFC 8955 Section 6 and RFC 9117 Section 4.1/4.2 require FlowSpec (`SAFI=133`/`134`) routes to validate against the best-match unicast route (`SAFI=1`/`128` of the same AFI), and neither RFC 4724, RFC 8955, RFC 9117, nor `draft-ietf-idr-bgp4-rfc4271bis` specifies what happens when FlowSpec End-of-RIB finishes before unicast End-of-RIB during restart recovery.

Shown:
- (a) firewall-only stale wait in `flowspec-firewall` (leaves downstream FlowSpec peers receiving premature FlowSpec EoR without rules whose unicast routes have not converged yet), vs
- (b) RIB-side deferral coupling in `internal/component/bgp/plugins/rib/selection_deferral.go` (defer FlowSpec selection release and FlowSpec EoR until both the FlowSpec family and its same-AFI authorizing unicast family finish EoR deferral or expire `Selection_Deferral_Timer`),

Thomas asked that the cross-RFC gap be noted clearly for raising at IETF IDR later, and ruled for the cleaner security option **(b)**.
