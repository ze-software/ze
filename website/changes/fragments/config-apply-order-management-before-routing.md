---
spec: config-apply-order-management-before-routing
topic: Config
---

## Before

Hub boot branched on whether a `bgp` block existed in the configuration. When
BGP was configured, the BGP reactor's infrastructure hook started AAA and SSH
instead of the hub owning management startup uniformly. Neither boot nor live
configuration commits ordered routing protocols by configured `rib distance`
or spaced routing activations apart.

## After

Ze now applies interfaces, hub management, and routing protocols in a single
deterministic order on boot, recovery, and live commits:

- **Three-stage boot order:** The plugin server partitions boot into three
  stages. Stage 1 configures interface plugins (`interface`, `iface-dhcp`)
  and their prerequisites. Stage 2 runs the hub-owned `OnManagementReady`
  callback to start AAA and bind the SSH listener. Management startup does
  not wait for VPP firewall programming or routing protocols, whether or not
  BGP is configured. Stage 3 completes remaining plugin handshakes and
  activates routing protocols through `OnRoutingActivate`.
- **Distance-ordered routing with one-second stagger:** Boot, reload auto-load,
  and live commit Phase 5b order routing protocols by ascending configured
  `rib distance`. This covers BGP, OSPF, IS-IS, static, RSVP-TE, and external
  plugins declaring `routing-distance-key`. BGP uses `ebgp` when any eBGP peer
  is configured, and `ibgp` otherwise. Distinct routing protocols begin one
  second apart measured start-to-start. Live apply and reload outer timeouts
  add the stagger allowance automatically. Rollback runs with zero stagger.
- **Zone 2 to Zone 3 live management hook:** On live commits that change AAA,
  SSH, or local users, the transaction executor applies management changes
  between Zone 2 addresses and Zone 3 binders. It reverts those changes
  atomically on rollback or candidate publication failure.
- **External plugin support:** Stage 1 `ze-plugin-engine:declare-registration`
  now accepts optional `routing-distance-key` and `defer-routing-activate`.
  The Go SDK exposes `Plugin.OnRoutingActivate` for
  `ze-plugin-callback:routing-activate`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
