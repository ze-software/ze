# Git Safety

**When:** before any git operation, and when writing or running a commit script
**Severity:** blocking

## Directives

**Never edit behind upstream: before a top-level session's first edit in each checkout, it MUST run `git fetch` and `git rev-list --count HEAD..@{u}`.** Zero proceeds even with a dirty tree; if behind, run `git pull --rebase --no-autostash` only on a clean tree, and stop and report if fetch fails, upstream is missing, or the tree is dirty/conflicted (never stash or switch branches). Subagents rely on their parent's check.

**Every commit MUST go through `./le commit create`**, which uses a private index seeded from HEAD so shared-checkout edits from other sessions cannot leak into your commit; direct `git commit`, `git add`, `git rm`, `git restore --staged`, and `git stash` MUST NOT be run. Copy the exact printed `script=` path, read the message file, run it with `bash`, and report the SHA (`docs/contributing/committing.md`).

**A push MUST be ordered by the owner and run through `./le commit push "<owner authorisation>"`.** Bare `git push`, `--force`, and `-f` MUST NOT be run; worktree agents never push.

**Commit each coherent chunk as soon as it stands on its own**, rather than waiting for session end or a spec's review gate. One commit carries one logical change that compiles and works.

**Concurrent edits never block committing a compiling file.** Commit whole changed files (plus any dependency needed so HEAD plus selected files compiles) and acknowledge concurrent edits in the commit body; reserve `hunks <path> <patch-file>` strictly for genuinely separate changes that cannot land together (`docs/contributing/committing.md`).

**Branches MUST NOT be switched, created, deleted, renamed, or merged from a tool call** (except same-branch `git pull --rebase` when behind upstream). Keep history linear: ask the user to move branches or integrate worktree branches by rebase plus `--ff-only` (or cherry-pick), never a merge commit.

**`--no-gpg-sign`, `-c commit.gpgsign=false` and `--no-verify` MUST NOT be used, and a hook MUST NOT be disabled to make a commit pass.** What to do when signing fails is `docs/contributing/committing.md`.

**Secrets, private keys, credential files, and local home-directory paths MUST NOT be committed.** `commit secrets check` refuses them at commit time; mark deliberate synthetic test fixtures with `secret-scan: allow`.

**Pull requests and issues MUST go through `gh`:** `gh pr list`, `gh pr create`, `gh issue list`, `gh issue create`. The repository is only at github.com/ze-software/ze, so `tea`, the Gitea client, does not reach it.

## Before Destructive Actions

**Destructive git verbs MUST NOT be run** (see `AGENTS.md`, "Destructive git commands are FORBIDDEN"). Before anything destructive, save `git diff > backups/work-$(date +%Y%m%d-%H%M%S).patch`, write the commands to `tmp/delete-SESSION.sh`, tell the user, and stop.
