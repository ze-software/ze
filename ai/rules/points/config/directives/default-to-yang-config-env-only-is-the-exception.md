---
kind: note
level:
stage:
---
**Default tunable settings to a YANG leaf in their owning block.** Reserve env-only settings for emergency overrides, debug flags, pre-config bootstrap values, or internal safety caps. **Add nothing to `environment { ... }`: that block is legacy and is to be removed** (a service of the router goes under `system`). Every leaf outside it accepts `ze.<path>` overrides (dot and underscore separators, dot wins). Precedence: CLI option > env var > config file > YANG default, naming the env var in the leaf `description`. Keep YANG leaf, env var, Go field, and auto-derived CLI option names derivable and spelled out in full. Scan `ze.*` at startup (warn on invalid/unknown/overlapping keys; log normal overrides at `Info`). Template: `ai/patterns/config-option.md`, `docs/architecture/config/yang-config-design.md`.
