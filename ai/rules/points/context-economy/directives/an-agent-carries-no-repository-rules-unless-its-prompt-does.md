---
kind: note
level:
stage:
---
**Use Ze's own agents and verify their `tools:` list.** Generic agents like `Explore` receive none of Ze's rules (`evidence.md`, `rfc-compliance.md`), so route repo work to `ai/agents/` (`ze-read` to read, `ze-work` to edit). Unknown names in an agent's `tools:` field are silently dropped and an empty field inherits every schema; probe new definitions by asking the spawned agent to list its registry, and run `./le ai sync update` after editing `ai/agents/` (changes apply in the next session).
