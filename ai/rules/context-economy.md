# Context Economy

**When:** spawning an agent, looking up a Go symbol, or deciding how much of a file to read
**Severity:** blocking

## Directives

**Orient hierarchically and use symbol servers before reading whole files.** Start at `ai/doors/system.md`, then the nearest `<subsystem>/README.md` and primary `docs/architecture/` page (plus `docs/README.md`, `ai/INDEX.md`, or `ai/digests/<subsystem>.md`). Grep untracked `ai/PACKAGE-MAP.md`, `ai/CODE-TO-DOCS.md`, and `ai/DOCS-TO-CODE.md` from Bash — never read them whole.

For Go symbol lookups, locate the symbol with `./le go symbols list path <file>` first, then query LSP (`ToolSearch query="select:LSP"`) or `gopls` from Bash (never `gopls mcp`, which opens one fd per workspace file, and never use `gopls` as a post-edit check; run `./le go style check path <file>` and scoped tests instead). Details: `docs/contributing/navigating-the-code.md`.

**Use Ze's own agents and verify their `tools:` list.** Generic agents like `Explore` receive none of Ze's rules (`evidence.md`, `rfc-compliance.md`), so route repo work to `ai/agents/` (`ze-read` to read, `ze-work` to edit). Unknown names in an agent's `tools:` field are silently dropped and an empty field inherits every schema; probe new definitions by asking the spawned agent to list its registry, and run `./le ai sync update` after editing `ai/agents/` (changes apply in the next session).

- **A work package MUST be cut at decomposition to about 60 tool calls, and an editing agent that reaches 100 tool calls MUST stop, append its handoff to the per-spec state file, and report that the package needs a continuation.** Every API call re-feeds the whole context, a subagent starts at a 45k floor and grows by about 1.9k tokens a call, and past 250k each call reads more for one tool result than a successor's whole start costs. The continuation carries the same package into a fresh context: it is never a reduced scope, a stub, or a parked item (`ai/rules/completion.md`), and the handoff's four parts are in `/ze-implement`, "Phase handoff". The pretool hook counts a `ze-work` agent's Bash and Write/Edit calls and refuses the 101st, counting no call another check refused and letting the calls that write the state file through (`bashCallBudget`, `internal/le/hookruntime/budget.go`).
- **The main thread MUST spawn the continuation from that handoff, and the successor MUST NOT re-derive what the handoff digests.** A digest says where to look, never what the tree holds now: the successor judges the current tree, using the digest to make that cheap.

**Every API turn re-feeds the whole context.** Batch independent shell commands in one call and independent tool calls in one turn; do not spend a turn re-checking what a prior result already answered (`wc -l` before reading, duplicate `ls`, re-reading digested files). Read files once at the needed line range (located via `./le go symbols list`), and filter `<persisted-output>` files (>33KB) with `grep` or `sed -n` instead of reading them whole.
