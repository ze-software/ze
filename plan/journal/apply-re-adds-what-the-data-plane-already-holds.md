# Apply Re-Adds What The Data Plane Already Holds

An apply that runs on every commit adds state unconditionally instead of
reconciling against what the data plane holds. A second apply of the same
config then fails on "already exists", and state the config no longer names is
never removed.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-11-08 | vpp-nat44-pool-ownership | VPP NAT44 pool (`nat_read_linux.go`, `nat_linux.go`) | `applySNAT` re-added pooled addresses (`VALUE_EXIST`) on recommit; `cleanupNATOrphans` swept mappings only so removed pool addresses stayed pooled. | fixed: `readNATState` reads pool, bindings, mappings, and `ze-nat/*` records; `writeNAT` diffs before writing and `removeDepartedNAT` removes departed Ze objects (`TestApplyNATUnchangedWritesNothing`, `firewall-nat44`). |
