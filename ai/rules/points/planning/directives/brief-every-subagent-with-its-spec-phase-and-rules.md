---
kind: directive
level: MUST
stage:
---
**Every subagent brief MUST name the spec path, owned phase, governing `ai/rules/` files, parent session ID, exact scratch path, and expected report** (plus `docs/contributing/ze-go-style.md` up front when writing Go, and never ask for a HEAD export per `ai/rules/precommit-verify.md`). Non-reader Bash commands in a subagent MUST carry `export ZE_AGENT_ID=<agent>; export CLAUDE_CODE_SESSION_ID=<parent>; ` so it shares the parent's scratch directory while keeping its own claim and commit namespace (`docs/contributing/running-commands.md`).
