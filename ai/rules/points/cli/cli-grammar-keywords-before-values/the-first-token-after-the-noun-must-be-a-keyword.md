---
kind: directive
level: MUST
stage:
---
**Display commands (`show`, `monitor`) MUST stop at the subject with no item selector before the pipe, and MUST narrow with `| limit <key> <val>` over their registered YANG key(s) (`PipeFilter.Keys`) and request full detail with `| extensive`; action commands (`request`, `create`, `delete`, `update`, `clear`, `send`, `set`, `debug`) MUST keep their mandatory positional or typed selector before the pipe.** Bare `show <noun>` enumerates all items in lightweight form, and static grammar rule `R10` forbids mandatory display-selector leaves on visible `show` and `monitor` commands (exempting Class A computation inputs and `ze:modifier` groups). On every command path, keyword before value governs tokens left before the pipe, `selector` MUST NOT be exposed as an operator keyword, and action peer commands (`request peer <sel> ...`, `delete bgp peer <sel>`, `update bgp peer <sel> ...`, `send bgp <sel> ...`) address a peer positionally. The two token orders this produces are on `docs/architecture/cli/root-namespace-grammar.md`.
