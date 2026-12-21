---
spec: ssh-ai-2-interactive-tui-and-providers
topic: CLI
feature: ai-first-design
pages: docs/features/ai-first.md, docs/guide/command-reference.md
compare: none: SSH-forwarded AI assistant is an opt-in ze_ai build capability; docs/comparison.md and website/compare/ track shipped default-build features and existing MCP/AI rows remain accurate
---

## Before

Operators using the opt-in SSH-forwarded AI assistant could send only single-turn prompts with no conversation memory, configure only `openai-compatible` endpoints in laptop `ai.conf`, and had no AI-specific audit action constants or pre-channel RBAC refusal naming the denying profile.

## After

Interactive `ze cli` SSH sessions against opt-in `ze_ai` builds now support multi-turn `request ai chat` overlays with bounded ephemeral in-memory history (`2..200` messages default `40`, `4096..524288` bytes default `65536`, oldest user/assistant pair evicted with a visible notice, discarded on close), live streaming tokens and tool status, `Ctrl+C` turn cancellation without quitting the overlay or editor, and `Esc` or empty `Ctrl+D` exit displaying pending `show config diff`. Laptop `ai.conf` now accepts native `anthropic` (default `https://api.anthropic.com`, injecting `X-Api-Key`) and native `openai` (default `https://api.openai.com/v1`, injecting `Authorization: Bearer`) profiles alongside `openai-compatible`, stripping router-supplied auth headers, preserving vendor headers (`anthropic-version`, `anthropic-beta`), deduplicating a single overlapping `/v1` segment, and keeping credentials strictly on the laptop. `request ai prompt` and `request ai chat` are evaluated under `authz` `edit` rules (denied by built-in `read-only`), refuse denied turns before opening any reverse SSH channel while naming the denying profile, guard `candidate_set` and `candidate_delete` against the same profile (failing closed when session or authorizer is absent), and record structured `ai-turn` and `ai-tool-call` audit entries (`Surface: ssh`, `via=ai ...` redacted `Detail`) alongside the shared command dispatcher accounting hook.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
