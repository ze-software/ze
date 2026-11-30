# Handover: hook false refusals of read commands (uncommitted)

Written 2026-11-30 by the session that made the change. Thomas ordered it handed to a fresh session for rework.

## What it is

A change to the Bash hooks so that reads stop being refused as writes. It covers four false refusals:

- a derived-artifact name matched as a substring;
- a mention of `tmp/spec-design` in a read command taken as a write;
- function definitions and literal array indexes in the identity walk;
- the post-tool gofmt check running `git status` after a read.

Files, all uncommitted in the main checkout: `internal/le/hookruntime/derivednames.go` and its test (new), `bash.go`, `ownerrecord.go`, `ownerrecord_test.go`, `afterline.go`, `postbash.go`, `postbash_test.go`, `readerline_test.go`. Its doc edits to three `docs/contributing` pages and `plan/learned/HOOK-FRICTION.md` may already have been committed by other sessions; check with `git diff`.

## State, and what it owes

Unit run at 12:04: RED, two tests: TestCommandIsParsedOncePerHookCall ("one hook call parsed its command 2 times, want 1": the new word-based artifact match parses the line a second time) and TestReaderLiftableChecksAreTheReaderGuards ("preMaterializeDerived does not ask the reader set and is in the liftable set"). Both are the new code breaking existing contracts: fix the code, not the tests. SECURITY REVIEW at 12:10: NOT SAFE, five BLOCKERS, so never commit this change as it stands. ./le runs a build of HEAD, so the uncommitted hooks are not live. Each command below passes the new owner-record guard and writes under tmp/spec-design/: (1) $_ carries the path, `ls -d tmp/spec-design; rm -rf "$_"`; (2) read carries it, `read -r d <<< tmp/spec-design; rm -rf "$d"`; (3) the reader name is redefined on the line, `cat() { rm -f "$@"; }; cat tmp/spec-design/away.md`, likewise hash -p and a PATH= shim; (4) the output reaches a writer with no pipe: `> >(xargs rm)`, exec redirection, a temp file, a generated script. The cause is that ownerRecordWalk admits a statement because its command name is a reader, without asking what the rest of the line does; the reviewer recommends admitting a line that names the directory only when every other statement is a reader, an identity export or a plain ./le call. (5) afterline.go paramExpansionAssigns returns at a literal index without checking Slice/Exp, so `p=ZE_; echo "${x[0]:${p}AGENT_ID=7}"` assigns the identity. ISSUES: derivednames.go misses an unslashed holding directory (grep -rn X plan/release), a shorter glob, and a heredoc or -c word handed to a shell (the old text match caught them); spec-workflow.md and the bashOwnerRecord comment claim a reader passes "whatever else the line runs", which is false; an old gap in both versions: ownerRecordWord matches raw text, so tmp//spec-design, tmp/./spec-design and escaped or bracketed spellings pass. The postbash change itself was approved by ze-test-judge (row in tmp/commit-weakening-approved-e58bef54.md), and the .claude/hooks/README.md postBashGofmt row is stale for it. Also owes: an independent security review (started: can an agent now write tmp/spec-design or drop its identity?), a ze-test-judge verdict on TestPostBashGofmtNamesAFileOnlyThroughAWholeWord (started), ./le ai hooks unit (expect red only on a stale hookSourcesDigest, re-seal after review), lint. Do not commit before the review

## The order of work

1. Fix the five security blockers. The reviewer's direction: admit a line that names the guarded directory only when every other statement on it is a reader, an identity export or a plain `./le` call, and check the slice and expression of a literal-index parameter expansion.
2. Fix the two red unit tests in the code, not in the tests.
3. Fix the listed issues, and correct the false comment and the `spec-workflow.md` sentence.
4. An independent security review, then a fresh ze-test-judge verdict for each test change (the approval row recorded in `tmp/commit-weakening-approved-e58bef54.md` predates the rework and is stale once the code changes).
5. `./le ai hooks unit`, re-seal the hook sources digest, lint `./internal/le/hookruntime/`, then commit through `./le commit create` and remove this file in that commit.
