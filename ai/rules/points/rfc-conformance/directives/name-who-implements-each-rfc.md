---
kind: note
level:
stage:
rationale: ai/rationale/rfc-compliance.md
---
**Declare who implements each summarized document.** Every summary states exactly one kind so the ledger counts only Ze's Go code:

| Kind | What it says | Counted |
|------|--------------|---------|
| `ze` | Ze implements the document's obligations in Go | yes |
| `mixed` | Ze implements part in Go and another layer performs the rest | Ze's part only |
| `third-party` | a layer under or beside Ze performs it and Ze holds no Go code for it | no |
| `foundation` | the document defines, registers or describes, and obliges no implementer | no |

For `mixed` and `third-party`, name the exact component and mechanism (e.g., Linux XFRM for ESP/AH, Linux TCP stack, Go standard library), never just "the kernel". Even for requirements outside the count, test every observable boundary Ze installs (selectors, SAs, socket options, counters). Where a document-level `third-party` ruling meets a requirement Ze actively configures, the requirement-level whole-stack rule wins (`mixed`).
