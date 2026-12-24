---
kind: note
level:
stage:
---
Four realities explain the prescriptive Go rules that follow — knowing them tells you how to handle a case the list does not name:

1. **Ze is a long-running network daemon on a minimal appliance image.** There are no shell utilities, debug logging stays off in production, and a malformed peer packet must never crash the router. That is why shipped code never forks external binaries, logs through `slogutil` (at WARN or above when an error is caught and swallowed), reserves `panic("BUG:")` strictly for internal Ze defects, and carries typed numeric identities instead of strings on hot paths.
2. **Invalid states are prevented at compile time instead of rediscovered at runtime.** Validating constructors, private invariant fields, lifecycle state types, non-zero enums, and positive one-fact early-return guards make wrong usage fail to compile or stand out immediately on inspection.
3. **Visible failure beats a silent guess.** Silent defaults, `Unknown` probes treated as absent, caches keyed only on size or timestamp, unregistered environment keys, and discarded errors all turn real faults into quiet misbehavior.
4. **Ze is unreleased and architecture-driven.** Compatibility shims outside the external plugin SDK contract carry dead weight for users that do not exist yet, and leading `// Design:` headers tie every file back to the contract it implements.
