---
kind: note
level:
stage:
---
**Lifecycle changes cover every reachable row below.** Changes to plugin start-up, supervision, failure handling, config reload, or daemon stop verify each reachable scenario by asserting the outcome its linked page declares (plugin state, operator warning/refusal, whether the daemon stays up — not merely "still running"). Prove each through a `.ci` test (or a named Go seam when a `.ci` cannot reliably reproduce the interleaving), in both internal and external modes where a plugin supports both, and list unreachable rows in the spec with reasons so nothing reads as forgotten.
