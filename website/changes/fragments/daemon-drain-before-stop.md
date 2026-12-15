---
spec: daemon-drain-before-stop
topic: Graceful Restart
feature: daemon-drain-before-stop
---

## Before

Stopping `ze` (`SIGTERM`, `SIGINT`, `request shutdown`, `request halt`, or `ze signal stop`) tore every routing protocol down immediately: BGP sent Administrative Shutdown Cease within a 1-second budget, OSPF and IS-IS adjacencies dropped as plugin connections closed, and neighbouring routers lost Ze's routes without warning while transit traffic was black-holed during reconvergence. `ospf max-metric router-lsa on-shutdown` was accepted in configuration but never armed, BGP and IS-IS had no stop-drain wait, systemd's default `KillMode=control-group` killed external plugins before `ze` could drain them, and active SSH terminal sessions exited immediately when `SIGTERM` arrived. On `restart` and `reboot`, OSPF did not initiate planned Graceful Restart unless run manually beforehand, and IS-IS broadcast LAN Hellos carried a zero LAN ID after DIS election, preventing third-party peers such as FRR `isisd` from linking to Ze's pseudonode.

## After

`ze` now runs a daemon-wide routing drain phase between fencing configuration reloads and tearing down listeners and plugins, bounded by a 60-second ceiling counted from stop start. Operators opt in per protocol with one uniform leaf — `bgp drain-on-shutdown <seconds>`, `ospf drain-on-shutdown <seconds>` (replacing the removed `ospf max-metric router-lsa on-shutdown`), and `isis drain-on-shutdown <seconds>` — all defaulting to `0` so unconfigured stops stay fast, with commit verification refusing values above 60 seconds.

- **BGP (RFC 8326):** Re-advertises covered eBGP, originated, and eBGP-to-iBGP routes with `GRACEFUL_SHUTDOWN` (`65535:0`, plus `LOCAL_PREF 0` toward iBGP peers) while keeping route-reflected paths and learned routes to route-server clients untagged and honouring per-peer `send-community` suppression, waits the configured seconds while `show bgp peer` and SSH sessions stay responsive, and then sends Cease 6/2. On `request restart`, `request reboot`, or `ze signal restart`/`reboot`, BGP answers immediately without tagging or Cease so RFC 4724 Graceful Restart proceeds undisturbed.
- **OSPF and OSPFv3 (RFC 6987 and RFC 3623/5187):** Advertises `MaxLinkMetric` (`0xffff`) on Router-LSAs and steers injected prefixes by raising OSPFv2 stub links and OSPFv3 Router-referencing prefixes to `0xffff` and Ze-injected externals to `0xfffffe` (type 2) or `0x7fffff` (type 1) so neighbours shift traffic onto alternates without losing reachability when Ze is the only path. On `restart` or `reboot` with the restarter role enabled, OSPF initiates planned Graceful Restart (reason 1 for in-place restart, reason 2 for reboot) and waits for Grace-LSA acknowledgements before closing sockets.
- **IS-IS (RFC 3787):** Sets the overload bit in LSP 0 and raises advertised IP reachability metrics to `0x7f000000` (wide) and `63` (narrow) on both `stop` and `restart`, while broadcast LAN Hellos now advertise the elected DIS LAN ID per level.
- **Signals, SSH, and systemd:** A second `SIGINT`/`SIGTERM` skips the drain during the config fence or aborts it cleanly into teardown during the drain, and a subsequent signal forces exit. Active SSH PTY sessions remain responsive throughout the drain, external plugins run in their own process group, `ze install systemd` writes `TimeoutStopSec=90` and `KillMode=mixed`, and `ze doctor` flags misconfigured units under `doctor-service-stop`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
