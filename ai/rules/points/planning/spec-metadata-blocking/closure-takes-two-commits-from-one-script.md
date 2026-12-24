---
kind: note
level:
stage:
---
**Close a spec in two commits from one script, and never leave a stopped spec `in-progress`.** Commit A lands code, tests, docs, journal rows, RFC discrimination records (authored during implementation, only verified at closure via `./le rfc check`), repointed citations (including live `Work Not Done` rows), and the edited spec so its notes enter git history; commit B removes the spec (`docs/contributing/spec-workflow.md`). A closure that cannot finish sets `| Status | blocked |` with the blocker and producing symbol, commits, and runs `./le spec release`.
