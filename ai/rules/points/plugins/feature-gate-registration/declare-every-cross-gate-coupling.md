---
kind: note
level:
stage:
---
**Declare cross-gate plugin couplings with edges, never allowlists:** `OptionalDependencies` + `ConfigNeeds` when a setting pulls in the provider (refusing that setting with the missing build tag), `StartAfter` when ordering without loading, and `Dependencies` when the plugin cannot function at all without it. Verified by `./le plugin coupling check` (`docs/architecture/plugin/feature-gates.md`).
