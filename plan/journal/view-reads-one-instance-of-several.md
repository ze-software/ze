# A view reads one instance of several

A protocol runs several instances of one engine (an address family, an
Instance ID, a VRF), each with its own neighbors, database and routes. The
listing command counts them all, but every other view asks for one instance by
a fixed key and answers only that one. The other instances run with no view of
their state, and the empty answer for a busy instance reads as "nothing here".

The tell is a fixed instance key at the lookup in a command handler, beside a
listing that iterates the set.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-11-02 | - (found fixing ospf-multiaf-v4-frr) | OSPFv3 views (`internal/plugins/ospf/register.go`, `v6DatabaseDetail`, `riDatabaseSnapshot`) | Every `show ospf ipv6` view but the AF listings calls `v6set.engineFor(afIPv6Unicast)`, and no `show ospf ipv6 route` exists: an ipv4-unicast instance (Instance ID 64) shows no neighbor, LSDB or route, so the interop checker fell back to the peer's kernel route | fixed: every OSPFv3 view answers each running AF (`selectInstances`), rows tagged, `address-family` narrows; `show ospf ipv6 route` added |
| 2026-12-28 | spec-bgp-graceful-restart-rfc-defects-2-llgr-egress | Plugin calls from a named network instance (`internal/component/plugin/server/dispatch_cached.go`, `dispatch_cached_bound.go`, `internal/component/plugin/dispatch/command.go`) | The engine decoded the instance a plugin named, then forwarded, relayed and ran plugin commands in the default instance. bgp-rr, bgp-rs and bgp-gr in a VRF replayed and marked the default instance's routes | fixed: the instance reaches all three, and a reactor that cannot serve one refuses |
| 2026-12-28 | spec-bgp-graceful-restart-rfc-defects-2-llgr-egress | ADD-PATH identifier release (`validationRetainsPath`, `internal/component/bgp/reactor/forward_validation.go`) | The query to the validation store names no instance. For a source in a VRF, with ADD-PATH and route validation on, the store answers for the default instance, so an identifier can be freed while its route is still held | fixed: the origin of a path identifier (`fwdPathOrigin`) carries the instance of its source, and the query names it |
| 2026-12-28 | spec-bgp-graceful-restart-rfc-defects-2-llgr-egress | Replacement election for a `bgp-rr` or `bgp-rs` client (`recoveryWorker.ownerReceives`, `internal/component/bgp/reactor/recovery_owed.go`) | Read, not run: the check that `bgp-rib` receives the source asks the default instance, and the election request names none. In a VRF a withdrawal is sent with no election, so a client can lose a prefix another source still offers | open: name the peer's instance in both, together, with a VRF test |
| 2026-11-02 | - (found fixing ospf-multiaf-v4-frr) | OSPFv2 views (`internal/plugins/ospf/register.go`) | Every OSPFv2 view but `show ospf instance` reads `eng`, the base engine, so an RFC 6549 instance with a non-zero Instance ID has no neighbor, LSDB or route view | open: the same per-instance answer for the OSPFv2 views |
