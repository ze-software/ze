# Handover: the Bash hook's false refusals (2026-12-05)

Thomas ordered the false hook refusals found on 2026-12-04/05 fixed
("ok resolve them all", voice-transcribed). No spec owns this work. The code
is uncommitted in the working tree.

## The two refusals

1. `bashGovernedWrite`: `cd plan/journal && awk 'NR>2{print $2}' f` was refused
   as a shell write to plan/ (the `>` inside the single-quoted awk program read
   as a redirect).
2. `bashOwnerRecord`: an unclosed `{` in a word (a quoted here-document body
   such as a python3 `'NR>2{print'` string, or a sed program
   `"${ln}s/... {\$/&\n\tif y {\n\t}/"`, or a commit message holding
   `peer edge {`) is read as naming tmp/spec-design/ and refused. Hit again
   while writing this handover. A probable further case on 2026-12-22, cause
   not traced: a python3 here-document (`<<'E'`) that rewrote
   `website/data/comparisons/bgp.json`, held `s.index('{',...)` and never named
   tmp/spec-design/, was refused with "names it and holds `python3`". Another
   session met the same refusal twice that day, on python3 here-documents that
   listed test names and edited YANG text; its cause is not traced either.

Met on 2026-12-22, not investigated: the check that forbids `/tmp` access.

3. It refuses a command that only mentions the text `/tmp/` as data: a `grep`
   pattern that holds it, and a string inside a Python program. Neither opens
   anything there.
4. It refuses a path under the user's own `~/tmp`, which is not `/tmp`.

## State

- Refusals 3 and 4: open, nothing written.
- Refusal 1 (awk): done and proven. `awkComparisonsMasked` blanks a `>` before
  the program's first `{` in a bare `awk` call's single-quoted program, from the
  parse tree only (never the reader set), unless `awkMaskDefeated` finds a node
  that may rebind awk or PATH or read the line back as text (`$_`,
  `BASH_EXECUTION_STRING`, `${!x}`, refuse by default on every node kind it
  does not list). Red-before proven: `judged := command` reddens exactly the 3
  passing rows; `awkMaskDefeated` returning false reddens every refused row.
  An independent review (ISSUEs 1, 2, NOTEs 5, 6) is answered.
- Refusal 2 (brace): REFUSED twice by the ze-test-judge. Latest bypass, admitted
  by the current code and refused by HEAD:
  `bash -c 'rm -rf tmp/spec-{design,x'{,"{"}'}'` (the outer shell's own brace
  expansion drops a quoted `{` and hands the inner bash a closed group). The
  oracle in heredoc_body_data_test.go encodes the same rule, so it masks it.
  Fix direction from the judge: a `{` stays literal only when no expansion of
  any kind follows it in the word, brace groups included (count a later
  unquoted brace group like a `$` mark), or it closes in no alternative the
  outer expansion produces. Add that line to `ownerRefused`. Then re-run the
  judge; record its approval with
  `./le test weakened approve unit hookruntime.TestHereDocumentBodyIsData reason "<verdict>"`.
  If the brace rule cannot be made sound simply, drop the refusal-2 change
  (keep HEAD's behaviour) and commit the awk fix alone.

## Files

internal/le/hookruntime: bash_governed_redirect.go, bash.go, afterline.go
(exportBuiltin), bash_governed_taint_test.go (refusal 1); ownerrecord.go,
ownerrecordtext.go, shellparse.go, heredoc_body_data_test.go (refusal 2).
Docs: .claude/hooks/README.md (bashGovernedWrite and bashOwnerRecord rows),
docs/contributing/running-commands.md, docs/contributing/spec-workflow.md,
plan/learned/HOOK-FRICTION.md (two rows). The doc files carry both refusals'
text; commit them by hunk if the awk fix lands alone.

## Owed before commit

1. Whole package: `./le test unit pkg path ./internal/le/hookruntime/` (green
   on the current code).
2. Re-pin `hookSourcesDigest` (internal/le/ai/hooks/fixtures.go) per
   .claude/hooks/README.md "A source seal is not a behavioral proof": take the
   candidate `TestEveryStoredDigestMatchesTheTreeItRatchets` prints over HEAD
   plus these hook files only. Other sessions have dirty watched files
   (internal/le/doc/consistency/decisionschange.go, factschange.go,
   register.go; internal/le/doc/ste/actions.go; internal/le/rfc/check_compile.go)
   that must not be sealed unreviewed. Then `./le ai hooks unit` (33/33).
3. `./le go lint run scope "./internal/le/hookruntime/"`: the three findings
   left (ownerrecord.go ClbOut, ineffassign and unparam in braceReading and
   braceLiteral) are already on HEAD.
4. `./le doc check all`.

## Also owed from the same session (each belongs to its spec)

- ExaBGP AC-12 to AC-14 landed in 354b578409
  (spec-exabgp-bridge-refuses-untranslated). The entry
  point test `test/draft/parse/cli-exabgp-migrate-repeated-blocks.ci` passes as
  a draft; owed: show it red with a fix removed (unit-level red is proven),
  stress it, move it to test/parse/, and record it in the spec.
- Hint placement landed in ed2cdceb82
  (plan/post-release/features/spec-finish-web-cli-ux.md). Owed: run, stress and
  promote test/draft/editor/validation/hint-in-edit-context.et, then the editor
  suite. Thomas's option A row in docs/architecture/config/syntax.md Design
  decisions is uncommitted and waits for his `decision-change` commit.
- plan/release/fixes/spec-editor-refusal-names-the-active-entry.md: design
  refused by the design judge (3 blockers, 9 issues); revision committed as
  0e7221da36, and a second round of spec edits is on disk UNCOMMITTED (keep
  them). Handoff 5 of its state file
  (tmp/session/2026-12-04-220043/state/session-state-editor-refusal-names-the-active-entry-e1d366df-5b4f-44a1-a028-bb7e3e76440f.md)
  lists seven edits still to make, then the design check, the commit and a
  fresh design judge. Its "Choices for Thomas" (C-1 to C-3) go to Thomas with
  the approval command.
