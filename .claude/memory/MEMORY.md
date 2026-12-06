# Ze Project Memory -- Pointer

All project memory lives in `.claude/rules/memory.md` inside the repo.
Do NOT duplicate entries here. Read the repo copy.

Repo memory includes: project knowledge, mistake log (feature not wired, wrong production path,
count-only assertions, wrapper struct pattern, plugin placement anchor bias).

## User Profile

- [user_trust_and_delegation.md](user_trust_and_delegation.md) - User trusts Claude with hard, long work and delegates the difficult parts. Honor that trust with thoroughness.
- [user_profile_expertise.md](user_profile_expertise.md) - 20+yr director/engineer, real-time high-perf (asm/C, Python), ExaBGP author. Requests are expert judgment, not "instinct": no praise, no second-guessing.

## Public: what never goes here

This folder is tracked and pushed, so it is public. Never record private work
here (anything Thomas says is not public). Its notes stay under `private/` at
the root of the checkout, which git ignores. Facts other agents need about the development machines
belong here or in `ai/owner/machines.md`.

Owner rules for agent behaviour live in `ai/META-DECISIONS.md` as plain rules,
never here, and are never cited by a label.

## Project knowledge

- [ls-wc-counts-are-inflated.md](ls-wc-counts-are-inflated.md) - `ls <dir> | wc -l` is off by one here; use `find` before stating a file count
- [lsp-diagnostics-not-tree-state.md](lsp-diagnostics-not-tree-state.md) - pushed compile errors include tmp/ worktrees; confirm with go vet + git status
- [ze-agent-spawn-gate-wording.md](ze-agent-spawn-gate-wording.md) - keyword gate on agent briefs is gone since 2026-09-26; write briefs plainly

## Reference

- [reference_discord_bot.md](reference_discord_bot.md) - Discord bot in ~/Unix/bin/discord.sh; weekly style and archives under `website/changes/discord/`; publish with `./le weekly`
- [feedback_discord_voice.md](feedback_discord_voice.md) - Discord posts as Zeledon; use third person for Thomas, not "I"
- [reference_claude_build_server.md](reference_claude_build_server.md) - `ssh claude`: idle x86_64 32-core Linux box for amd64 kernel builds; export the Go PATH, use the qemu builder, sync unpushed commits by git bundle

## Feedback (testing)

- [feedback_sleep_hides_races.md](feedback_sleep_hides_races.md) - Replacing time.Sleep with proper sync exposes real data races; treat as bug-finding technique
- [feedback_periodic_test_sweep.md](feedback_periodic_test_sweep.md) - Untested code falls into 3 predictable categories: pure functions with only integration coverage, platform code assumed untestable, missing test infra support

## Moved to ai/rules/ or .claude/rules/

- feedback_autonomous_work -> ai/rules/completion.md. No hook enforces it: the Stop hook stopped matching phrases on 2026-09-26.
- feedback_memory_is_in_repo -> derivable from project structure
- feedback_no_em_dashes -> ~/.claude/CLAUDE.md global rule
- feedback_no_taskoutput_polling -> ai/rules/git-safety.md (verify section)
- feedback_scope_verify_to_changed -> ai/rules/git-safety.md (Known-Red Full Verify: Scope to Changed)
- feedback_parallel_sessions_no_stash -> CLAUDE.md + ai/rules/git-safety.md
- feedback_read_before_overwrite -> ai/rules/never-destroy-work.md
- feedback_workflow_cycle -> /ze-implement and /ze-review skill definitions
- feedback_never_strip_context_param -> ai/rules/go-standards.md (Context)
- feedback_no_cross_boundary_pointers -> ai/rules/plugins.md (Cross-Boundary Value Types)
- feedback_verify_specs_against_code -> ai/rules/planning.md (Verify Specs Against Code)
- feedback_aliased_imports -> rules/go-standards.md (Aliased Imports)
- feedback_python_not_shell -> superseded by the native Go tooling cutover under `internal/le`, `internal/test`, and `internal/appliance`
- feedback_rebase_not_merge -> rules/git-safety.md (Branch Integration)
- feedback_gpg_signing_recovery -> rules/git-safety.md (GPG Signing Recovery)
- feedback_verify_before_deferring -> rules/deferral-tracking.md (Verify Before Deferring)
- feedback_understand_before_coding -> rules/before-writing-code.md (Memory Lifecycle Tracing)
- feedback_no_edit_without_approval -> rules/planning.md (design discussion wait)
- feedback_trust_learned_summaries -> rules/quality.md (Learned Summary Verification)
- feedback_confirm_before_switching -> rules/session-start.md (Session Focus)
- feedback_no_deferral -> /ze-implement skill (core rule + design-doc "Deferred" carve-out)
- feedback_no_git_add -> rules/git-safety.md
- feedback_no_git_reset -> rules/git-safety.md
- feedback_multiple_commits -> rules/git-safety.md
- feedback_test_failures_always_report -> rules/anti-rationalization.md
- feedback_never_disable_gpg -> CLAUDE.md
- feedback_consistency_predictability -> implicit in all BLOCKING rules
- project_cli_dispatch_discovery -> ai/rules/repo-maintenance.md (CLI dispatch discoverability gaps)
- project_no_filtered_routes -> ai/rules/repo-maintenance.md (No filtered/noexport route tracking)
- project_gokrazy_appliance -> ai/rules/repo-maintenance.md (Gokrazy appliance owns process lifecycle)
- project_stress_injector -> ai/rules/repo-maintenance.md (Stress injector is in-memory Go)
