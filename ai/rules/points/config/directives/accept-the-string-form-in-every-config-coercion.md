---
kind: note
level:
stage:
---
**Handle JSON string values in every config coercion** — never bare `v.(bool)` or `v.(float64)` assertions (`./le config coercion check`). Read `leaf-list` via `configvalue.LeafList`, `list` via `configvalue.ListEntries`, `ordered-by user` via `configorder.Entries`, and lower plugin config via `Tree.ToPluginMap` (not `Tree.ToMap` or slice assertions). See `docs/architecture/config/yang-config-design.md`.
