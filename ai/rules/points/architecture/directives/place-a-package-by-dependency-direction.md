---
kind: note
level:
stage:
---
**Place packages by dependency direction, not size or age:** a config-driven engine something else depends on lives in `internal/component/`, an edge engine nothing depends on lives in `internal/plugins/` (subsystem sub-plugins under `internal/component/bgp/plugins/<x>`), and a library with no config lifecycle or registry side effect lives in `internal/core/`. Record non-engine packages outside `internal/core/` in `internal/le/arch/tier/testdata/tier_non_engine_categories.txt`, and declare compile-out features once as `<tag> <pkg>` in `feature-gates.txt` (always-on code reaches them through registries or seams, never direct imports). Enforced by `./le arch tier check` (`docs/architecture/module-tiers.md`).
