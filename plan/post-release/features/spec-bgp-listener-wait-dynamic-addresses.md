# Spec: bgp-listener-wait-dynamic-addresses

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | Post-release follow-up split from `spec-bgp-local-address-lifecycle` (Choice C-5(a)): extending `listen_wait.go` for DHCP, PPP, VRRP, and config returns changes what daemon startup and reload refuse, which was outside the 2026-12-24 rulings. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-25 |

## Task

Today, when a BGP peer listens on an explicit `connection local ip` (`accept true`, the default) and no interface holds that address at daemon start or on a reload, `listenerWaitFor` (`internal/component/bgp/reactor/listen_wait.go`) waits only when the interface component still owes the address (`network.AddressOwed`) or when IPv6 duplicate address detection is running (`network.AddressInDetection`). Otherwise, startup or reload refuses the listener.

Three legitimate cases hit that refusal today:

1. **Dynamic leases on boot:** A daemon starts before DHCP or PPP has brought the peer's local address onto an interface.
2. **VRRP backup router:** A listening peer names a VRRP `virtual-address` while this router is Backup, so the kernel does not hold the VIP until promotion to Master.
3. **Configuration returns:** A confirmed-commit abort/timeout or rejected-reload undo removes an address that the trial added, leaving a listening peer whose earlier config ran on a lease that is now gone (`spec-bgp-local-address-lifecycle`, "What the listener rule does with a return").

This spec will design and implement listener-wait awareness so that DHCP/PPP interfaces, VRRP virtual addresses (through registration, without BGP naming VRRP), and configuration returns wait for the address to arrive rather than failing startup or blocking a return.

## Required Reading

- `docs/architecture/bgp/interface-event-reactions.md` — `listenerWaitFor`, `network.RegisterAddressOwed`, and the 2026-12-24 rulings
- `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` — VRRP `AddressSource` registration and mastership VIP ownership
- `internal/component/bgp/reactor/listen_wait.go` — current listener wait rule
- `internal/core/network/address_owed.go` — owed-address registry
- `internal/core/networkinstance/address_source.go` — registered feature address sources

## Checklist

- [ ] Design how dynamic-address providers (DHCP, PPP, VRRP) register awaited addresses without coupling BGP or core to specific features
- [ ] Decide listener behavior on configuration returns (`ReloadOrigin.Cause != ReloadApplies`)
- [ ] Write acceptance criteria, unit tests, and Linux `.ci` functional tests
