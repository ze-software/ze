# Unchanged Route Advertised Again

Ze sends a neighbor an UPDATE for a route the neighbor already holds with the
same attributes. RFC 4271 Section 9.2: "A BGP speaker SHOULD NOT advertise a
given feasible BGP route from its Adj-RIB-Out if it would produce an UPDATE
message containing the same BGP route as was previously advertised." On a full
table, one event at one source becomes a full table sent to every neighbor.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-12-28 | spec-bgp-graceful-restart-rfc-defects-2-llgr-egress | Selected routes, start of an ordinary graceful restart (`matches`, `internal/component/bgp/plugins/rib/rib_advertise_capture.go`) | The stale mark of RFC 4724 (level 1) counted as a changed route, so every neighbor bgp-rib serves got an identical UPDATE for every route of the source that went down | fixed: a stale level counts from `storage.DepreferenceThreshold` up, where what is sent changes |
| 2026-12-28 | spec-bgp-graceful-restart-rfc-defects | Selected routes, start of the long-lived period (`readvertiseLLGR`, `internal/component/bgp/plugins/gr/gr_consecutive.go`) | The stale mark sends the changed routes, and then bgp-gr asks for the whole family again. A neighbor gets each stale route twice, and every route of the other sources once more. Seen on the wire by `llgr-stale-withheld-from-internal-peer` | fixed: 74d081b883. `readvertise` sends the routes of one connection to the neighbors that the mark does not reach (`llgr-start-sends-each-route-once.ci`) |
