# Hook Friction Catalog

Documentation of every pre-write hook under `.claude/hooks/` that has
generated a false positive in the learned corpus, with the exact
trigger regex, what the hook blocks, and the session-verified
workaround.

**Read this before writing any new plugin, subsystem, or test file.**
Most sessions that hit hook friction spend 10-20 minutes rediscovering
a workaround that another session already documented.

**This document is a stopgap.** The correct fix is tightening each
hook's regex so the false positive disappears. Until that happens,
the catalog saves rediscovery cost.

Companion: `RECURRING-PATTERNS.md` names `c_silent_ignore` as the <!-- doc-links: ignore (c_silent_ignore is the retired Python dispatcher's check name, kept as the historical record) -->
highest-frequency trap, with over 30 appearances in the corpus.

**Two renames separate this catalog from the tree.** Every per-check shell hook
was first consolidated into a Python dispatcher, which is why an older entry
names a `c_*` or `check_*` function rather than a `.sh` file. The Python
dispatchers were then retired on 2026-08-28 by commit `eae282592`, and every
hook now runs in the compiled `le` command under `internal/le/hookruntime/`.
So a name below is the name the check carried when the friction was filed. The
native owner of each hook family is listed in `.claude/hooks/README.md`.

---

## Table of hooks by frequency

| Hook | Appearances | Status | Entry |
|------|-------------|--------|-------|
| `auto_linter.sh` (goimports post-hook) | 25+ | Retired 2026-04-19 | [Retired](#retired) |
| `block-silent-ignore.sh` | 30+ | Retired 2026-04-19 | [Retired](#retired) |
| `check-existing-patterns.sh` | 15+ | Retired 2026-04-19 | [Retired](#retired) |
| `c_require_related_refs` | 7 | Retired 2026-08-28 | [c_require_related_refs](#retired-c_require_related_refs) |
| `c_test_weakening` | 8 | Retired 2026-08-28 | [c_test_weakening](#retired-c_test_weakening) |
| `block-legacy-log.sh` | 4 | Retired 2026-04-19 | [Retired](#retired) |
| `c_ignored_errors` | 4 | Retired 2026-08-28 | [c_ignored_errors](#retired-c_ignored_errors) |
| `c_temp_debug` | 3 | Retired 2026-08-28 | [c_temp_debug](#retired-c_temp_debug) |
| `check_root_build` | 3 | Retired 2026-08-28 | [check_root_build](#retired-check_root_build) |
| `check_pipe_tail` | 2 | Retired 2026-08-28 | [check_pipe_tail](#retired-check_pipe_tail) |
| `c_init_register` | 2 | Retired 2026-08-28 | [c_init_register](#retired-c_init_register) |
| `c_encoding_alloc` | 2 | Retired 2026-08-28 | [c_encoding_alloc](#retired-c_encoding_alloc) |
| `block-system-tmp.sh` | 1 | Retired earlier | [Retired](#retired) |
| `c_panic` | 1 | Retired 2026-08-28 | [c_panic](#retired-c_panic) |
| `block-layering.sh` | 1 | Retired 2026-04-19 | [Retired](#retired) |
| `pretool-writeedit.py` `c_design_without_lsp` | 1 (2026-07-16) | Fixed 2026-07-16 at the source | [c_design_without_lsp](#retired-pretool-writeeditpy--c_design_without_lsp) |
| `validate-spec.sh` argv false-green | 3 (2026-07-16) | Fixed 2026-07-16 at the source | [F1](#retired-f1-validate-specsh-false-greened-when-invoked-via-argv) |
| `validate-spec.sh` Current Behavior citation regex | 1 (2026-07-16) | Retired 2026-08-28 | [F2](#retired-f2-validate-specsh-rejects-the-citation-form-the-rules-mandate) |
| `validate-spec.sh` RFC-existence check dead (regex typo) | 1 (2026-07-22) | Retired 2026-08-28 | [F11](#retired-f11-validate-specsh-rfc-existence-check-is-dead-code-regex-typo) |
| `spec-closure-check.py` slice-scoped learned false-positive | 1 (2026-07-22) | Retired 2026-08-28 | [F12](#f12-spec-closure-checkpy-high-confidence-signal-misfires-on-slice-scoped-learned-summaries) |
| `spec-closure-check.py` cannot enforce umbrella closure at the last child | 1 (2026-08-02) | Retired 2026-08-28 | [F21](#f21-spec-closure-checkpy-cannot-enforce-umbrella-closure-at-the-last-child) |
| `pretool-writeedit.py` `_rfc_tagged_change_err` traps its own author | 1 (2026-07-31) | Retired 2026-08-28 | [F20](#retired-f20-_rfc_tagged_change_err-traps-its-own-author-on-a-draft-that-has-never-compiled) |
| `pretool-bash.py` `check_poll_loop` blocks a QUOTED wait loop | 1 (2026-08-02) | Retired 2026-08-28 | [F22](#retired-f22-check_poll_loop-blocks-a-command-that-quotes-a-wait-loop) |
| `commit_helper.py create` leaks a `ze` daemon and stalls | 6+ (2026-07-26) | Retired 2026-08-28 | [F15](#f15-commit_helperpy-create-leaks-a-ze-daemon-and-stalls-forever) |
| `GOCACHE` relocation is make-scoped (disk exhaustion) | 1 (2026-07-26) | Retired 2026-08-28 | [F16](#f16-gocache-relocation-is-make-scoped-so-the-recommended-workflow-bypasses-it) |
| `pretool-writeedit.py` `c_throwaway_tests` | 1 (2026-07-16) | Retired 2026-08-28 | [F5](#retired-f5-c_throwaway_tests-blocks-legitimate-test-filenames-under-the-retired-scriptsdev-current-internalle) |
| `session-end-summary.sh` clobbers hand-written digests | 1 (2026-07-22) | Retired 2026-08-28 | [F9](#retired-f9-session-end-summarysh-destroys-the-digests-post-compactionmd-asks-for) |
| `stress-repro.py` broken argv / crash-only detection | 1 (2026-07-22) | Fixed 2026-07-22 at the source | [F10](#f10-stress-repropy-was-broken-for-every-sub-suite-and-said-so-as-reproduced) |
| design-source gate locks a spec over `cache/go-cache`; daemon-proof refusal names no path | 1 (2026-11-14) | Fixed at the source 2026-11-14 | [entry](#a-cache-directory-locked-a-spec-and-the-proof-refusal-named-no-path-2026-11-14) |
| design-source gate judges a historical `### Current Behavior` and refuses a check name under the `ze` file; the daemon-proof gate refuses the same name | 1 (2026-11-15) | Fixed at the source 2026-11-15 | [entry](#the-design-gate-read-a-github-check-name-as-a-producer-path-2026-11-15) |
| `pretool-bash` identity rewrite (`updatedInput`) voided by auto mode | about 490 (three weeks to 2026-11-11) | Rewrite removed 2026-11-11; live probe passed the same day, retired | [entry](#the-bash-hook-rewrote-every-subagent-command-and-auto-mode-voided-the-call-2026-11-11) |
| `pretool-bash` `bashSystemTmp` and `bashSubagentHeavy` read a here-document body a reader writes to a file as commands | 2 (2026-11-14, 2026-11-16) | Fixed at the source 2026-11-22 | [entry](#the-bash-hook-read-a-report-saved-through-a-here-document-as-commands-2026-11-16) |
| spec gates of `pretool-writeedit`, `validate-spec` and the commit gate judge a moved spec, and a one-path citation repair, as a new design | 15 specs and about 20 citations (2026-11-28) | Fixed at the source 2026-11-28 | [entry](#the-spec-hooks-refused-a-spec-move-for-text-it-held-at-head-2026-11-28) |
| `pretool-bash` `preMaterializeDerived` took `plan/`, `ai/`, `docs/` or `standards/rfc/` inside any path for the directory of an index, so `wc -c plan/templates/TEMPLATE.md` rebuilt, or was refused behind, `plan/release/roadmap.md` | several a day, both machines (2026-11-29) | Fixed at the source 2026-11-30 (`commandNamesArtifact` reads whole words, and a script handed to a shell by its text, `internal/le/hookruntime/derivednames.go`) | `docs/contributing/navigating-the-code.md`, "Which searches rebuild" |
| `pretool-bash` `bashOwnerRecord` refused every line that named `tmp/spec-design/` and was not a reader line: a subagent's identity line, an `ls` beside `./le`, and a here-document note that mentioned the path | several (2026-11-29, and the Mac session's notes) | Fixed at the source 2026-11-30 (a line that names the directory passes when every command on it is a reader, `./le commit create` or a plain `./le` call, after the identity line, and its writes go elsewhere) | `docs/contributing/spec-workflow.md`, the `bashOwnerRecord` table |
| `pretool-bash` `bashAgentIdentity` refused a function definition after the identity line, and `${PIPESTATUS[0]}` after a `timeout` pipeline, as "takes another identity" | 2+ (Mac session's notes) | Fixed at the source 2026-11-30 (`takesAnotherIdentity` walks a function's body; a literal array index assigns nothing, its slice and operator still judged) | `internal/le/hookruntime/afterline.go` |
| `posttool-bash` `postBashGofmt` killed its `git status` at the 5 s budget after a plain grep ("could not be listed: signal: killed") | 2+ in one agent run (2026-11-29) | Fixed at the source 2026-11-30 (a read-only line runs no status) | `docs/contributing/testing.md`, "Post-tool hooks block only on the author's own files" |
| `pretool-bash` `bashOwnerRecord` read a here-document body as one word, so an unbalanced brace or a `*/*` in it named `tmp/spec-design/` and a `python3` or `mkdir` beside it was refused | 2 observed (2026-12-04, a python3 edit under `internal/component/bgp/plugins/rs/` and a mkdir in `tmp/ci-logs`) | Fixed at the source 2026-12-04 for notes only: the one-word reading stays the base, and the one exemption from it is a body `cat` writes to a file (or `tee` to a file argument) on a line whose other commands are readers, `cat`, `tee` or `mkdir`, read token by token as data instead. An interpreter's body is code and keeps the one-word reading, so the `python3` edit is still refused: use Write or Edit, or write the script with `cat` in one call and run it in another. A long token of many brace groups in a note can spend the line's work budget and be refused. Review found that `cat`, `tee` and `mkdir` counted by their typed name alone, so `$(echo sh /tmp/s)cat` (which runs `sh /tmp/scat`) and `x=1 cat` made a data line; since 2026-12-04 only a bare command word with no assignment in front does | `docs/contributing/spec-workflow.md`, the `bashOwnerRecord` table; `internal/le/hookruntime/heredoc_body_data_test.go` |
| `pretool-bash` guards read each line as bash while the Bash tool runs zsh (5.9.2 on the owner's Mac: `echo hi >! f` wrote `f` and no file named `!`). zsh's forced overwrite `>!`, `>>!`, `>&!`, `&>!` parsed as a write to a file named `!` with the real target an argument, so `echo x >! tmp/spec-design/away.md` passed `bashOwnerRecord`, and `>! plan/x`, `>\| plan/x` and `>& plan/x` passed `bashGovernedWrite`. A miss, not a false refusal: recorded so the next hook author knows the shell is zsh | 0 observed in use; found in review (2026-12-04) | Fixed at the source 2026-12-04: an output redirection whose target starts with an unquoted `!` is refused (`zshForcedOverwrite`, `internal/le/hookruntime/readerline.go`) by `bashGovernedWrite` on any line and by `bashOwnerRecord` on a line that names the directory; on a line that parses, `bashGovernedWrite` reads `>\|`, `>>\|`, `&>\|` and `>&` onto a file from the syntax tree, rewritten to `>` so the `>` routes judge the target, literal or through a `cd` or a variable, a descriptor (`2>&1`) and a close (`>&-`) left free (`governedPlainRedirects`, `bash_governed_redirect.go`); on a line that does not parse, or whose tree names fewer commands than bash runs (`treeMisreadsLine`), `governedClobber` and `governedDuplicate` read them from the text, and every route also reads the line with each unescaped backslash-newline removed (`governedTextWrite`). The tree, not a widened text pattern, reads them on a parsed line because a text pattern matches a quoted pattern (`grep -rnE '=>\|plan/' docs`, `cd plan && grep -E 'a>\|b' .`), and the governed-write guard never lifts on a reader line to clear such a match. Residue: a line that does not parse and holds such a pattern is refused, and `ZE_ADMIT_GOVERNED_WRITE` lands it; a clobber inside a string another shell runs (`bash -c 'echo x >\| plan/x'`) passes, as before the fix. `scratchWrite` and `systemTmp` read the same operators (`>\| tmp/out.log`, `>\|/tmp/x`). `bashOwnerRecord` reads a `>!path` target with its `!` dropped (`>!tmp//spec-design/x`). The reader-line rule refuses zsh's lower-case parameters (`path=/x` is `PATH=/x`). Write `\|` where the `!` is (`>\|`, `>>\|`, `&>\|`), and quote a name that starts with `!` (`> '!x'`). Open: a line only zsh parses loses its tree (`plan/journal/bash-guard-misses-a-command-shape.md`, 2026-12-04) | `docs/contributing/spec-workflow.md`, the `bashOwnerRecord` table; `.claude/hooks/README.md`, `bashGovernedWrite`; `internal/le/hookruntime/heredoc_body_data_test.go` |
| `pretool-bash` `bashGovernedWrite` read the `>` of an awk comparison inside a single-quoted program as a redirect: `cd <root>/plan/journal; head ... ; awk -F'\|' 'NR>2{print $2...}' f \| tail -20; ...`, a read-only line, was refused as a shell write to `plan/`. The cd route (`governedCdWrite`, a `>` then a relative target after a cd into a governed tree, read from the text) took `>2{print` for a write of `2{print` there | 1 (2026-12-04, a subagent of the session that met the 2026-12-05 refusal below) | Fixed at the source 2026-12-05: every route reads the line with awk's comparisons blanked (`awkComparisonsMasked`, `bash_governed_redirect.go`). In a call whose command word is the literal `awk`, each `>` before the first `{` of its single-quoted program argument (after `-F`, `-v` and `--` only), with no `"`, no `@` (GNU awk's strongly-typed regexp constants `@/.../`), and neither `system` nor `getline` before that `{`, is a comparison: awk redirects only from a print inside an action. It is read from the syntax tree alone (never on a line holding `\r` or `\x00`, or one `treeMisreadsLine` names): the guard never asks the reader set, so it stays outside the set a reader line lifts (`TestReaderLiftableChecksAreTheReaderGuards`), and only a line whose every node is of a plain kind is masked (`awkMaskDefeated`, refuse by default: a statement, a pipe or list, a group, a subshell, a command substitution, a word, a literal, a quoted string, a comment, a redirection with a digit descriptor, a plain parameter, and a call whose literal command word is no builtin or precommand modifier of `awkNameBinders` such as `eval`, `alias`, `hash`, `source`, `export`, `wait`, `noglob`, `nocorrect`, `repeat`, `zformat`, `zregexparse`, `test`, or `[`). An independent review found the first, list-based version passed `awk 'echo hi>plan/a.md' </dev/null; sh -c "$_"` (HEAD refused it) and missed loop variables, `[[ PATH=0 -eq 0 ]]`, `${x:PATH=0}`, `${a[PATH=0]}`, `{PATH}>`, coproc and `wait -p`, so the check was inverted: a loop variable, arithmetic, `[[`, a coprocess, a function, a declaration, any assignment, an expansion with an operator, slice or index, an indirect `${!x}` and a named descriptor each leave the line read as before, and so does a parameter that reads the line's own text back (`awkTextParams`: `$_`, `$BASH_EXECUTION_STRING`, `$ZSH_EXECUTION_STRING`, `$BASH_COMMAND`, `$$`, `$PPID`). A follow-up security review also caught zsh precommand modifiers and builtins (`noglob`, `nocorrect`, `repeat`, `zformat`, `zregexparse`), bash `test`/`[` subscript evaluation, GNU awk `system(@/.../)` without `"` or `{`, and `\r`/`\x00` bypassing `treeMisreadsLine`; each now refuses masking or falls back to `governedUnparsedWrite`. A quoted string is not read as data in general, because awk's own `print > "x.md"`, a `system()` or getline command and a string another shell runs (`bash -c 'echo x > y.md'`) do write, and stay refused, as does a `-v` value. Residue: a second pattern after the first action (`NR>2{print} NR>5{print}`) and `gawk` or `mawk` by that name are read as before; a masked line that reads its own text back by a route no node shows is not seen: `ps` without `$$` (`ps -ef \| grep awk \| sh`), `/proc/self` reached another way, and a `cd` into a directory where a relative `PATH` entry finds another `awk` | `.claude/hooks/README.md`, `bashGovernedWrite`; `docs/contributing/running-commands.md`; `internal/le/hookruntime/bash_governed_taint_test.go`, `TestGovernedWriteReadsAwkComparisons` |
| `pretool-bash` `bashOwnerRecord` refused a `python3 -I - <<'EOF'` body that read one transcript and printed, with "a shell line that names it and holds `python3`", though the line names no `tmp/spec-design/` path. HEAD's reading of a body as one word brace-expands it, and the `{` of the Python string `'NR>2{print'` never closes, so `braceAlternatives` answered "cannot expand" and `ownerRecordWordNamed` read that as naming the directory (the residue the 2026-12-04 row above, on a here-document body read as one word, left for interpreter bodies) | 1 (2026-12-05, the main session) | Fixed at the source 2026-12-05: in any word, a quoted body included, a `{` that closes in neither the quote-blind nor the quote-aware reading, and that no expansion of the word follows (`substitutionMark`), is the literal bash keeps and the groups after it are still expanded (`braceGroupOpening`), so a path, a brace group or an unclosed group past such a brace (`x{/../tmp/spec-{design,o}`) still names the directory. A `{` one reading closes stays a group the hook cannot place: the first fix tested only the quote-blind reading, and the `ze-test-judge` refused it with `bash -c 'rm -rf tmp/spec-{design,"{"}'{,}`, where the quoted inner `{` lets the later shell close the group (`rm -rf tmp/spec-design tmp/spec-{`). The token reading of a body is unchanged, and the brace bound still refuses. `TestHereDocumentBodyIsData` judges every row against a copy of HEAD's reading, and that oracle now allows this one correction (U1) on a line with no exempt body, while a line with one is judged by the exemption alone as before; its python3 row refused for an unclosed brace alone moved to the passing rows, a change for the `ze-test-judge`. The first version of U1 read only a word bash substitutes nothing into, so the same day `cp $f $s/x.bak; sed -i '' "${ln}s/... {\$/&\n\tif ... {\n\t}/" $f` was refused for its unclosed brace (HEAD refused it too); U1 was widened to any word where no expansion follows the brace, and a follow-up security review found two more HEAD-floor bypasses: comma-less brace replacement dropping `substitutionMark` (`Q="'"; bash -c "{a$Q} ' ; rm -rf tmp/spec-{design,'{'}"`) and zero-expansion quoting desyncs (a leading `# "` comment, ANSI-C `$'\''`, and `# "` inside `$(...)`). Comma-less brace groups now preserve `substitutionMark`, and whenever a `}` follows the `{`, `braceMayCloseUnquoted` refuses if reading from that `{` unquoted closes it or, on quote-removed text, if the span before the last `}` holds shell syntax `shellQuoting` does not model (`$'`, `$"`, `$(`, `${`, `$[`, backticks, `<(`, `>(`, `=(`, zsh `$name[`) or escapes a nested shell removes (`\"`, `\'`, `\{`, `\}`, `\\`), and the oracle follows, written apart. Residue: an unclosed brace an expansion follows, in an unquoted body or any word, still names the directory, since the expansion may supply the `}` a later shell closes it with (`bash -c "rm -rf tmp/spec-{design,x$X"`), and so does a `python3` body with more brace groups than the hook expands; a brace closed by an escape the interpreter decodes (`\x7d`, `chr(125)`) is not seen | `.claude/hooks/README.md`, `bashOwnerRecord`; `docs/contributing/spec-workflow.md`; `internal/le/hookruntime/heredoc_body_data_test.go` |
| `pretool-bash` `bashOwnerRecord` refused a `python3 - <<'EOF'` body of Go code with no `/` in it, and a Go test appended by `cat >> x_test.go <<'EOF'` beside `./le job run`, with "a shell line that names it and holds `python3`" (or "an le action that runs a program it is handed"). Replayed at 32c484c689: the body read as one word held 66 brace alternatives (a three-way composite literal times the 22 comma-separated parts of a block), past `braceAlternativesMax` (64), and passed with one comma fewer. A second mechanism met in the same replay: a segment `path.Match` cannot read matched any name, so `x = []`, `y = "a/b"`, `z = []` in a python3 body, and `"s/$x/a\/b\/c/"` in a sed call, named the directory | 2 (2026-12-04, 2026-12-09, the main session, each a python3 edit of Go test code) | Fixed at the source 2026-12-09, on Thomas's order, by three answers that say "names nothing" only where no reading can name the directory. A word with no `/`, read from outside `tmp/`, is not expanded (`ownerRecordSlashless`): expansion and quote removal only drop bytes, so no reading holds a `/`. A word past the bound whose braces all close is walked once for every alternative together (`ownerRecordUnlistedNamed`, `braceWalk`): it follows the spelling of `tmp/spec-design` and calls the word named once a segment that may stand for `spec-design` follows one that may stand for `tmp`, so `tmp/spec-{design,x}` or `./t?p/spec-desig?` beside any number of groups is still refused. An unreadable segment before a slash does not stand for `tmp` when it ends in a byte no reader turns into `p` (`segmentEndsElsewhere`). The body is still read as one word and expanded, quoted or not. Three rows of `TestHereDocumentBodyIsData` asserted the old refusals (two python3 bodies past the bound with no `/`, and a stray brace before a substitution with no `/`): a change for the `ze-test-judge`. Residue: more alternatives than the bound beside a `/` and a `{` that never closes; an unreadable segment that ends in `)`, `]` or `p` before another unreadable one (`len(x)/2` between two `[]`); and an unclosed brace an expansion follows in a word that holds a `/` | `docs/contributing/spec-workflow.md`, "Code is judged by what it holds"; `internal/le/hookruntime/ownerrecord_unlisted_test.go` |
| `pretool-bash` `bashOwnerRecord` refused `python3` bodies for a Markdown link `(#the-x)` read as zsh's globbing flag, and for `glob('test/*/*.ci')` beside a later `c[-1]` | 4 lines (2026-12-31) | Fixed at the source 2026-12-31 (`globFlagIsAnchor`, `segmentStartsElsewhere`). Still refused: code edits with `$name`, `\1` or a `*` beside an unplaced `{`; use Write or Edit, or `cat` the script in one call and run it in the next | `docs/contributing/spec-workflow.md`; `internal/le/hookruntime/ownerrecord_replay_test.go` |

### Renamed checks

An entry that a learned summary or an older session cites by its shell filename
is listed here with the Python check name that replaced it, and with the native
Go file that owns the hook family today. Both names are historical: the shell
file went first, the Python dispatcher went on 2026-08-28. The family owners
come from `.claude/hooks/README.md`.

| Retired shell name | Retired Python check | Native owner today |
|--------------------|----------------------|--------------------|
| Retired: `require-related-refs.sh` | `c_require_related_refs` | `internal/le/hookruntime/writeedit.go` |
| Retired: `block-test-deletion.sh` | `c_test_weakening` | `internal/le/hookruntime/writeedit.go` |
| Retired: `block-ignored-errors.sh` | `c_ignored_errors` | `internal/le/hookruntime/writeedit.go` |
| Retired: `block-temp-debug.sh` | `c_temp_debug` | `internal/le/hookruntime/writeedit.go` |
| Retired: `block-root-build.sh` | `check_root_build` | `internal/le/hookruntime/bash.go` |
| Retired: `block-pipe-tail.sh` | `check_pipe_tail` | `internal/le/hookruntime/bash.go` |
| Retired: `block-init-register.sh` | `c_init_register` | `internal/le/hookruntime/writeedit.go` |
| Retired: `block-encoding-alloc.sh` | `c_encoding_alloc` | `internal/le/hookruntime/writeedit.go` |
| Retired: `block-panic-error.sh` | `c_panic` | `internal/le/hookruntime/writeedit.go` |
| Retired: `auto_linter.sh` | `c_auto_lint` | `internal/le/hookruntime/postwrite.go` |
| Retired: `block-silent-ignore.sh` | `c_silent_ignore` | `internal/le/hookruntime/writeedit.go` |
| Retired: `check-existing-patterns.sh` | `c_check_existing_patterns` | `internal/le/hookruntime/writeedit.go` |
| Retired: `block-legacy-log.sh` | `c_legacy_log` | `internal/le/hookruntime/writeedit.go` |
| Retired: `block-layering.sh` | `c_layering` | `internal/le/hookruntime/writeedit.go` |
| Retired: `block-system-tmp.sh` | `c_system_tmp_we`, `check_system_tmp` | `internal/le/hookruntime/writeedit.go`, `internal/le/hookruntime/bash.go` |
| Retired: `block-format-alloc.sh` | `c_format_alloc` | `internal/le/hookruntime/writeedit.go` |

Non-hook tooling friction filed the same day (the LSP gate, the commit gate's
advice, `commit_helper.py --body`, and rule/gate vocabulary drift) is in the same
[2026-07-16 section](#filed-2026-07-16-seven-frictions-one-session-zero-reports),
because that is where a reader looking for "why did the tooling fight me" goes.

---

<!-- auto_linter.sh, block-silent-ignore.sh, and check-existing-patterns.sh
     moved to the Retired section at the bottom on 2026-04-19. -->

---

## Retired: `pretool-writeedit.py` — `c_design_without_lsp`

**Trigger.** `Write`/`Edit` on `plan/spec-*.md` or `plan/design-*.md` when no
marker for the spec's SUBJECT exists: `tmp/session/.lsp-invoked-<sid>` or
`tmp/session/.source-read-<kind>-<sid>`, where `<sid>` comes from that file's own
`session_id()`.

**The subject comes from the spec's own `## Files to Modify` and `## Files to
Create` (2026-08-07).** A spec about `.py`, `.sh`, `.yang`, or the make wiring is
cleared by reading that file; a spec about Go is cleared by Go or by the LSP
tool, which is Go evidence only. The kind is the file's extension at both ends
(2026-08-08), so the fix for a block is always to read a file the spec itself
names. Reading some other language no longer clears it. Read more than a 20-line
window: a keyhole read records nothing.

**EVERY kind the list names must be read, each within its own 30 minutes.** The
friction this buys is real and lands on bookkeeping edits: an umbrella spec
naming Go, `.py` and `.sh` costs one Read per kind before a progress row can be
ticked. That is the price of the author not choosing which file counts as the
evidence. A spec that names no readable subject still accepts any implementation
source, and the gate prints a warning saying it fell back.

**Two ways around it, both recorded here because the 2026-08-07 tightening makes
them more attractive rather than less.** The gate keys on the `Write`/`Edit`
TOOL, so a spec edited from a `Bash` heredoc or `sed` never reaches it. The
marker writer is registered on `Read` alone, so a `Bash` `grep` or `sed`
investigation records nothing, and an author who did the work in `Bash` is asked
for a `Read` that teaches them nothing. Neither is sanctioned. Both are cheaper
than the sanctioned path for an author in a hurry, and the per-kind rule raises
the price of the sanctioned path: a spec naming Go, `.py` and `.sh` re-demands
three fresh Reads for a Status tick, because `_spec_text` reads the spec from
disk and derives the same three kinds whatever the edit changes.

**It blocks the REVERT as well as the edit, and that asymmetry pushed an agent
off the sanctioned path this week.** Undoing your own spec edit is a `Write` on a
`plan/spec-*.md`, so a session whose markers went stale cannot put the file back
the way it found it. The way out was `Bash`, which is the bypass above. A guard
that is hardest to satisfy at the moment you are trying to undo damage teaches
the bypass to the person least able to argue with it.

**The price of the sanctioned path, measured rather than guessed at
(2026-08-08).** Over the 240 open `plan/spec-*.md`, run through
`_spec_subject_kinds` itself: 110 name one kind, 59 name two, 11 name three, 3
name four, and `plan/pre-release/spec-release-distribution.md` names five (`go`, `make`, <!-- doc-links: ignore (historical path in the 2026-08-08 measurement, retained after plan reorganization) -->
`py`, `sh`, `yang`). 56 name none the gate can read and fall to the weaker
any-source bar. Each kind carries its OWN 1800-second window, so a Status tick on
that one spec costs five qualifying Reads, and the four-kind specs cost four.
This number belongs beside the two bypasses above, because it is the pressure
that makes them attractive: a `Bash` `sed` costs one call whatever the spec
names. The cheapest sanctioned answer is a whole-file Read of the smallest file
the spec lists for each kind, which passes at any length above zero.

**Renewing a stale marker: re-read the file at an OFFSET, not whole
(2026-08-08).** The harness answers a second whole Read of an unchanged file with
`{"type":"file_unchanged"}` and no body ("Wasted call -- file unchanged since
your last Read"). Since 2026-08-08 that records nothing, because it showed
nothing: it used to renew a 30-minute clearance on a file last seen 13.5 hours
earlier (measured, `.gitignore`, transcript `db096d05`). The escape is immediate
and needs no waiting: a Read carrying an `offset` returns content even when the
file has not changed, 11 seconds after a `file_unchanged` on the same path
(measured, `plan/immediate/spec-bgp-per-peer-received-counter.md`, transcript `39d85892`). <!-- doc-links: ignore (historical path in the 2026-08-08 measurement, retained after plan reorganization) -->
So renew with `Read(path, offset=N, limit>=20)`. A failed Read and a zero-byte
file record nothing for the same reason.

**What it blocks.** Writing a spec without having investigated the implementation
first. The intent is sound and worth keeping (`ai/rules/evidence.md`): read the
function that PRODUCES the behavior before authoring a spec that claims something
about it.

**This is not a regex false positive — the two ends disagree about the session id.**
The marker *writer* recorded under `claude-session-fallback`
(`.lsp-invoked-claude-session-fallback`, `.source-read-claude-session-fallback`, both
freshly stamped), while `c_design_without_lsp` resolved the *same* session to a pid
(`36334`) and looked for `.lsp-invoked-36334`, which nothing ever writes. The gate is
therefore unsatisfiable in any session where the two resolutions diverge: reading the
source and invoking LSP both fail to clear it, and the message advises doing exactly
what the session has already done — which is the worst kind of block, because it reads
as "you skipped a step" when you did not.

**FIXED 2026-07-16 — no workaround needed.** `session_id()` in
`pretool-writeedit.py` now mirrors `lib/session-id.sh` exactly, so both ends resolve
the same id. Verified: the shell lib and the Python hook both return
`claude-session-fallback` on this host (they returned `claude-session-fallback` and
`36334` before), and a spec write passes with no marker symlinks present.

Three divergences existed, despite the Python's own comment claiming it mirrored the
shell:

| | `lib/session-id.sh` | `pretool-writeedit.py` (before) |
|---|---|---|
| 1st choice | `--session-id` from the process tree | JWT env var |
| 2nd choice | JWT env var | `--session-id` from the process tree |
| Last resort | `claude-session-fallback` (stable) | `str(os.getppid())` (**unstable**) |
| Dead branch | — | name-match `argv0 == "claude"` returning `str(pid)`, which its own comment said never fires |

The last-resort row is what bit: with no `--session-id` in the tree and no JWT, the
shell wrote `.lsp-invoked-claude-session-fallback` while the check looked for
`.lsp-invoked-36334`.

**Why this class of bug is nasty.** It does not fail open, it fails **closed**: the
gate blocks work that *was* done, and doing it again cannot clear the block, because
the evidence lands under a name the reader never looks at. The message then accuses
the session of skipping a step it did not skip.

**Historical note.** `tmp/session/` still holds pid-named symlinks from nine earlier
sessions (`.lsp-invoked-2605`, `-40688`, `-40694`, `-40763`, `-52264`, `-60632`,
`-6503`, `-97940`, `-97941` → `./.lsp-invoked-claude-session-fallback`). Each one is
a session that hit this, worked around it, and moved on. They are harmless to leave
and are no longer created. If you ever need to bridge a marker by hand again, that is
a signal the two resolvers have drifted apart once more — fix `session_id()`, do not
re-add the symlink, and never bridge a marker for work that was not actually done.

**Related.** `state_file(sid)` in the same file keys off the same `session_id()`, so
`session-state-<sid>.md` was mis-resolved too: the SessionStart banner reports
`session-state-claude-session-fallback.md` while the check demanded a pid-named file.
The single fix corrects all four consumers (`.lsp-invoked-`, `.source-read-`,
`.session-`, `session-state-`).

---

## Filed 2026-07-20: `deferral-in-diff` gate false-positives on the rule corpus

**Trigger.** `commit_helper.py`'s `deferral_in_diff_problems` scans a commit's
added prose for un-homed deferral language (`DEFERRAL_PATTERNS`: `future work`,
`out of scope`, `postpone`, `follow-up work`, ...) and BLOCKS unless
`plan/deferrals.md` rides along. It already blanks quoted/backticked spans, so it <!-- doc-links: ignore (historical; deferrals are now sharded under plan/deferrals/) -->
fires only on BARE prose — but the rule corpus is full of bare prose that
DISCUSSES deferral policy: `completion.md` ("genuinely separable, out-of-scope
`future work`"), `planning.md` (status vocab, Consequences), `planning.md`
("Speculative `future work`"), `config.md` ("as `follow-up work`"), and
one true word-sense collision — `performance.md`'s "buffer goes `out of
scope`" (lexical scope, unrelated to deferring work). The generated digest
flattened all of them, so every `./le rules condensed-update` regeneration commit
re-tripped the gate. (That digest, CONDENSED.md, was deleted on 2026-08-03; the
exemption still covers the rule corpus itself.)

**Old workaround (bad).** Pass `plan/deferrals.md` in `--file`. This is <!-- doc-links: ignore (historical; deferrals are now sharded under plan/deferrals/) -->
all-or-nothing: it disables the ENTIRE gate for that commit, so a genuine un-homed
deferral elsewhere in the same commit would sail through, and it forces staging a
shared file (cross-commit hazard per `git-safety.md`).

**Fix (2026-07-20, at the source).** `_prospective_added_lines` now carries each
`+` line's file path (from the diff's `+++ b/<path>` header), and
`deferral_in_diff_problems` skips lines whose path is under
`DEFERRAL_SCAN_EXEMPT_DIRS` = (`ai/rules/`, `.claude/rules/`). Those trees discuss
deferral as policy; the generated digest lives there too, so the recurring case is
covered by one directory rule. Specs (`plan/spec-*.md`), code, and comments stay
in scope — that is where a real deferral gets written and must be homed. Proven by
`TestDeferralInDiff` (rule-doc + CONDENSED exempt; code + spec still block) and the
`commit-gate` fixtures (`prose-still-caught`, `code-literal-exempt` unchanged).

---

## Filed 2026-07-16: seven frictions, one session, zero reports

One long session hit every friction below and filed none of them at the time.
They are recorded here in the Format `ai/rules/repo-maintenance.md` prescribes
(Friction / Pattern / Impact / Rule decision / Proposed fix) rather than this
file's older Trigger/Blocks/Workaround shape, because most are not hook false
positives: two are a validator that passes without checking, one is a gate whose
own advice does not work, one is an argparse edge, one is rule/gate vocabulary
drift. The Trigger/Blocks/Workaround entries below this section are unchanged.

**Read F8 first if you read only one.** It is why the other seven arrived in one
batch at the end of a session instead of one at a time as they were hit.

---

### Retired: F1: `validate-spec.sh` false-greened when invoked via argv

**Friction:** The retired `bash .claude/hooks/validate-spec.sh plan/spec-foo.md`
invocation exited **0** without running a single check, which read as "spec valid".
The current producer is `internal/le/hookruntime/lifecycle.go`, and its fixture
action is `./le hook-check validate-spec`.
The script took a PostToolUse JSON payload on stdin: `INPUT=$(cat)` at `:7`, then jq for
`.tool_name` (at `:8` before the fix, `:32` after). Under argv, stdin is empty,
jq returns empty, `TOOL_NAME` is `""`, and the pre-fix guard at `:11-14`
(`if [[ "$TOOL_NAME" != "Write" && "$TOOL_NAME" != "Edit" ]]; then exit 0; fi`)
treated "I could not tell what tool this is" exactly like "this is a tool I do
not handle". Verified before the fix: argv on a real spec gave `EXIT=0` and no
output; the same spec over JSON stdin produced a verdict. All `:NN` citations in
this entry are post-fix line numbers unless marked otherwise.

**Pattern:** Recurs, and demonstrably did. Two to three agents found this
independently on 2026-07-16 and each warned the *next* agent in its handoff. It
travelled three times as folklore and never reached a file. Any agent who
manually validates a spec hits it, because argv is the obvious way to run a
script that takes a path.

**Impact:** Unbounded and silent, which is the worst combination. Every spec
"validated" this way passed unchecked, and the agent then reported the spec as
validated in good faith. This is exactly `ai/rules/evidence.md`'s
zero-value trap: exit 0 is a legitimate-looking answer, so the miss is invisible
at every later layer.

**Rule decision:** No new rule. `ai/rules/evidence.md` (committed the
same day, `c49a6dcd9`) already names this shape precisely: "a guard must fail
closed or say something", and "a zero value that downstream reads as a legitimate
answer is how it hides". The rule was right and nothing applied it to the hook
layer. What was missing was a durable filing destination, which is F8.

**Proposed fix:** DONE. `validate-spec.sh` now distinguishes the two cases: an
unparseable payload or an absent tool name calls
`usage_refusal()` and exits 2 with the correct invocation; a tool name
that is present but not `Write`/`Edit` still exits 0 quietly. The early
exit was never the bug and is kept: a hook MUST no-op on tools it does not
handle. Locked by three new fixtures in the retired `scripts/dev/hook-fixture-check.py` (current producer: `internal/le/`)
(`validate-spec-argv-no-stdin-refuses`, `-absent-tool-name-refuses`,
`-other-tool-quiet-pass`), which drive a structurally INVALID spec so that a pass
can only mean no check ran. the retired `ze-unit-hook-test` (current: `./le hook-check unit`): 131/131 parity + 37/37 fixtures.

---

### Retired: F2: `validate-spec.sh` rejects the citation form the rules mandate

**Friction:** The Current Behavior check requires a source-file
bullet matching `` `path.(go|py|rs|ts|js)` `` with the closing backtick
IMMEDIATELY after the extension. So it REJECTS `` - [ ] `authz.go` ``, the
`file:line` form `CLAUDE.md` ("cite the function that PRODUCES the behavior as
`file:line`") and `ai/rules/evidence.md` (`validator.go`) both
require, and ACCEPTS only `` `authz.go` `` or `` `authz.go` line 385 ``.
Verified against the live regex, six forms:

| Bullet | Verdict |
|---|---|
| `` - [ ] `commit_helper.py` `` | REJECT |
| `` - [ ] `commit_helper.py` line 193 `` | ACCEPT |
| `` - [ ] `internal/component/authz/authz.go` `` | REJECT |
| `` - [ ] `internal/component/authz/authz.go` `` | ACCEPT |
| `` - [ ] the retired `.claude/hooks/validate-spec.sh` (current producer: `internal/le/hookruntime/lifecycle.go`) `` | REJECT |
| `` - [ ] the retired `Makefile:243` (current producers: `internal/le/` native action tables) `` | REJECT |

Two further limits confirmed: the section is truncated to its first 30 lines
(`:122` `| head -30`), so a spec listing many files silently loses the tail; and
the extension allowlist has no `.sh`, `.mk`, `.py`-adjacent shell, or
extensionless the retired `Makefile` (current producers: `internal/le/` native action tables), which is perverse for a spec about shell or build code
and such a spec cannot satisfy the check at all except by citing an unrelated
`.go` file.

**Pattern:** Recurs for every spec whose subject is not Go, and for every agent
who follows `evidence.md` literally. Two rules in the same repo demand
opposite things; the agent obeys one and a gate rejects it for obeying.

**Impact:** Minutes per spec, plus a worse second-order effect: the fix that makes
the gate green is to DROP the line number, degrading the citation precision
`evidence.md` exists to enforce. A gate that rewards weaker evidence is
worse than no gate.

**Rule decision:** Update the hook, not the rules. The rules are right:
`file:line` is the correct citation form. This is a hook false positive against
the project's own mandated style.

**Proposed fix:** Widen the regex to accept an optional `:<line>` or
`:<start>-<end>` suffix inside the backticks, add `sh|mk|yang|ci` and an
extensionless the retired `Makefile` (current producers: `internal/le/` native action tables) to the allowlist, and raise or remove the `head -30`
truncation. NOT done here: out of scope for this task, and the change deserves a
survey across `plan/spec-*.md` first (as spec-followup-hooks AC-4 did for arrows)
to confirm it does not turn ~40 legacy specs red. Filed rather than fixed.

---

### Retired: F3: LSP is unavailable to subagents, and the rule shames them for it

**Friction:** `.claude/rules/session-start.md` makes
`ToolSearch query="select:LSP"` the "UNCONDITIONAL FIRST ACTION", BLOCKING, with
a six-row table of "banned excuses" and the line "If it is not, you have violated
this rule. Apologize, load it, proceed." In a subagent, that call returns **"No
matching deferred tools found"**. Verified: this filing's own first action was
that exact call and that exact result; LSP is absent from the subagent's deferred
tool list entirely.

**Pattern:** Recurs for every subagent, every session, permanently. It is not
environmental.

**Impact:** Small in time, corrosive in effect. A rule that cannot be satisfied
teaches agents that BLOCKING rules are negotiable, which is the opposite of what
the six-row table is defending. It also produces false self-reports: an agent that
"loaded LSP" and got nothing may believe it complied.

**Nuance that the folklore version gets wrong.** The gate is still *clearable*.
`block-until-lsp.sh` writes the marker when the ToolSearch **query text**
matches `/LSP/i` (`grep -qi "LSP"` on `$QUERY`), not when a tool actually loads.
So running the mandated command clears the block even though no LSP tool exists.
The rule is unsatisfiable in the CAPABILITY sense (a subagent can never use LSP),
not in the GATE sense (a subagent can always clear it). "The rule is unsatisfiable
for subagents" is therefore too strong; the honest claim is that the mandated
action is a no-op for subagents that the gate accepts anyway.

**Rule decision:** Update `.claude/rules/session-start.md`. Not by weakening the
rule for main sessions, where it is load-bearing and its diagnosis is right.

**Proposed fix:** Add one row to the checklist scoping step 1: if `select:LSP`
returns no match (subagent context), that is a known environment limit, not an
excuse. Proceed, and satisfy `evidence.md` by reading the producing `.go`
source instead, which `mark-source-read.sh` already accepts as equivalent evidence
for the `design-without-lsp` gate. That equivalence already exists in the hook
layer (`repo-maintenance.md`); the rule text has simply not caught up. NOT done
here: `.claude/rules/session-start.md` was out of scope for this task.

---

### F4: the commit gate's structural-red advice does not do what it says

**Friction:** `commit_helper.py`'s structural-gate refusal says:
"re-run `make " + gate_reds[0] + "` (or `./le verify current mode full`) until green. If you
already fixed it, that re-run refreshes tmp/ze-verify-failures.json and clears
this." It does not. `gate_reds[0]` is a stage name from `STRUCTURAL_GATES`
(`:492-503`: `./le verify lint run`, `./le changed scope`, `./le tier check`, ...), and running that
stage directly never writes the JSON. Verified at the producer: the only writer of
`tmp/ze-verify-failures.json` is the retired `scripts/status/verify_run.go` (current producer: `internal/le/verify/engine/run.go`)
(`os.WriteFile(filepath.Join(root, failuresJSONPath), ...)`, path constant at
`:28`), and `verify_run.go` is invoked only by `./le verify current mode full` (the retired Makefile (current producers: `internal/le/` native action tables):279-280) and
`./le verify current mode changed`. `./le changed scope` is
`golangci-lint run $pkgs` and touches nothing else. Only the parenthetical
`./le verify current mode full` actually clears the gate; the advice the message leads with does
not, for any of the eight gates.

**Pattern:** Recurs for anyone who hits a structural red and follows the
instruction, which is precisely the audience the message is written for.

**Impact:** Real time lost today. The failure mode is nasty: you fix the code, run
the named target, watch it go green, re-run the commit helper, and get the
identical refusal with no indication why. The tree is fixed and the gate still
says it is broken, so you start doubting the fix rather than the message.

**Rule decision:** No rule change. This is a wrong string in a tool, and
`ai/rules/git-safety.md` already documents the JSON's refresh semantics
correctly ("which `verify_run.go` rewrites after every run"). The rule is right;
the error message contradicts it.

**Proposed fix:** Reword `:1132-1134` to name a target that actually refreshes the
artifact: fix at the source, then `./le verify current mode full` (or `./le verify current mode changed`)
(optionally suggesting `make <stage>` as a fast inner-loop check while making it
explicit that only a full verify run rewrites the routing index and clears the
gate). NOT done here: the retired `scripts/dev/commit_helper.py` (current producer: `internal/le/commit/prepare.go`) is explicitly out of scope for
this task (it changed today).

---

### Retired: F5: `c_throwaway_tests` blocks legitimate test filenames under the retired `scripts/dev/` (current: `internal/le/`)

**Friction:** `c_throwaway_tests` in the retired `pretool-writeedit.py` (current: `internal/le/hookruntime/writeedit.go`)
(`:1225-1233`) blocks a `Write` whose basename matches `test_.*\.(go|py|sh)$` OR
`_test_.*\.(go|py|sh)$` unless the path contains `/internal/`, `/test/`, or
`/cmd/`. the retired `scripts/dev/` (current producer: `internal/le/`) is none of those, so `audit_test_relaxation_test.py` was
rejected and had to be renamed `audit_relaxation_test.py`. Verified: the infix
`_test_` in `audit_test_relaxation` matches, and the renamed file matches neither
pattern (`audit_relaxation_test.py` ends `test.py`, not `test_`), which is why the
rename worked.

**Pattern:** Recurs for any the retired `scripts/dev/` (current producer: `internal/le/`) tool whose name contains a `test_` or
`_test_` token, a live category, since the retired `scripts/dev/` (current producer: `internal/le/`) is exactly where this
repo's test *infrastructure* lives (`hook-fixture-check.py`,
`hook-parity-check.py`, `audit-test-relaxation.py`, `commit_helper_test.py`).

**Impact:** Small per instance (one rename), but it corrupts naming: the file is
now named around the hook instead of its subject, and `audit_relaxation_test.py`
is a worse name than `audit_test_relaxation_test.py` for a thing that audits test
relaxation. The next reader has no idea why.

**Rule decision:** Update the hook. The intent, no throwaway tests in scratch
locations, is sound and worth keeping; the retired `scripts/dev/` (current producer: `internal/le/`) is not a scratch location.

**Proposed fix:** Add the retired `scripts/` (current producer: `internal/le/`) to the allowed-path set alongside `internal/`,
`test/`, and `cmd/` at `:1228-1232`. Note `/tmp/` and `/var/tmp/` are already
handled separately at `:1222-1224`, so the scratch-location intent survives
intact. NOT done here: outside this task's scope, and `pretool-writeedit.py` is
covered by the parity golden table, so the change needs a re-bless.

---

### F6: `commit_helper.py --body` and `--`-prefixed text (CLAIM CORRECTED)

**The reported version of this friction is WRONG and is filed corrected.** The
report said "a body containing `--mode sink` makes argparse reject the whole
invocation". It does not. Verified by driving the real script:

| Invocation | Result |
|---|---|
| `--body "--mode sink"` | **ACCEPTED**, parses, proceeds to the verify gate |
| `--body "--unverified now"` | **ACCEPTED**, parses, proceeds to the verify gate |
| `--body "--mode"` | **REJECTED**, `argument --body: expected one argument` |
| `--body=--mode` | **ACCEPTED**, parses, proceeds to the verify gate |

**Friction:** `--body` (`:1284-1289`, `action="append"`) rejects a value that is a
single `--`-prefixed token with NO whitespace. A multi-word value starting with
`--` is fine, because argparse's option detection returns "this is a value, not an
option" for any argument string containing a space. So the trigger is not
"`--`-prefixed text" but "`--`-prefixed text with no space in it".

**Pattern:** Rare and narrow. It fires only when a body paragraph is exactly one
`--`-prefixed token, which is an unusual thing to write. The common case that
looks dangerous (quoting a flag with its argument, `--mode sink`) works.

**Impact:** Overstated in the report. The workaround is one character:
`--body=--mode`.

**Rule decision:** **No rule, and no fix.** This entry is filed for a different
reason than the other six: as the worked example of why
`ai/rules/evidence.md` applies to friction reports too. It was passed on as
a confident claim, cost was attributed to it, and driving the producer showed the
stated trigger was not the real one. A false entry in the friction record is the
same disease the record exists to cure: a future agent would have spent time
"fixing" a bug at a shape that does not fire. Verify a friction at the producer
before filing it, exactly as for any other behavioral claim.

---

### F7: `planning.md` taught `deferred` while its gate checked `open`

**Friction:** The rule taught a status vocabulary its own gate did not read.
`deferral_unassigned_problems` filtered `if status != "open": continue` while 40
of 68 rows in `plan/deferrals.md` carried `deferred`, the word <!-- doc-links: ignore (historical; deferrals are now sharded under plan/deferrals/) -->
`ai/rules/planning.md` uses for exactly that state. The gate never looked
at them. Fixed today in `c4f570214`.

**Pattern:** Recurs whenever a rule and the gate enforcing it name the same
concept in different words, and nothing ties them together. Filed as the worked
example because it is the one that got CAUGHT, so its full shape is visible.

**Impact:** Four deferral rows written, gate run, green, believed enforced,
and nothing had checked. It survived four walkthroughs by its own author. Two
independent improvements had to land together to do anything: a sibling agent had
tightened the destination check earlier the same day into the strictest check in
the repo, and it sat behind a status filter 60 of 68 rows bypassed, so it caught
nothing. Neither half worked alone. That is the signature of vocabulary drift:
each piece looks correct in isolation.

**Rule decision:** Already done in `c4f570214`, and the fix generalizes better
than a one-word patch would have. The status check became a DENYLIST of terminal
states (`done`, `cancelled`, `resolved`) rather than an allowlist of live ones, so
an unknown status is now live and gets checked. An allowlist re-runs this bug the
next time the vocabulary drifts, which is precisely how `deferred` got through.
`planning.md` gained a Status Vocabulary table naming the exact terminal
set the gate reads.

**Proposed fix:** None outstanding. The transferable lesson, and the reason it is
in this file: **when a gate filters on a vocabulary, the rule teaching that
vocabulary and the gate reading it must name the same words, and the gate must
fail closed on a word it does not know.** F1 is the same disease in a different
organ: `open` vs `deferred` there, `""` vs `Bash` here. Both let an unrecognized
input take the quiet path.

---

### F8: the rule fired zero times in the session that generated seven

**Friction:** `ai/rules/repo-maintenance.md` says to report friction
"immediately", with a Format and a rule decision. Across one very long session
that hit at least seven reportable frictions, it fired **zero** times. Not once
late. Never. Worse, F1 was found INDEPENDENTLY by two to three agents, and each
one warned the next agent in its handoff report. The same finding was rediscovered
and re-transmitted three times, as folklore, and never reached a durable artifact.
Every rediscovery paid full price.

**Pattern:** Structural, not a lapse of attention, and it recurs by construction.
The rule asks the reader to remember to report, and "report" resolves in practice
to "say it in chat". Chat scrolls away, and the next session starts with none of
it. Nothing collects. A rule whose only enforcement is the reader's memory fires
at whatever rate the reader remembers, which across a long session tends to zero:
friction is hit while *inside* another task, and the cost of stopping to file it
is charged against the task the agent is being judged on, so it is always
deferred, and "later" never arrives.

**Impact:** The largest of the eight, because it is the multiplier on the other
seven. It is why they arrived as an end-of-session batch instead of seven timely
reports, and why F1 cost three agents instead of one. A handoff is not a record:
it reaches exactly one successor and dies there.

**Rule decision:** Update `ai/rules/repo-maintenance.md`, minimally. Its
diagnosis is correct and its Format is the right one; every entry in this section
uses it. The single missing element was a destination. Do not rewrite a rule that
is right about everything except where the output goes.

**Proposed fix:** DONE, one line, in the Timing section: reporting in chat is not
filing; hook and tooling friction is not reported until it is written to
`plan/learned/HOOK-FRICTION.md` in the prescribed Format, and a finding passed
only to the next agent in a handoff is folklore, not a record.

**Honest limit of this fix.** It converts "report it" into "write it here", which
is necessary but not sufficient: it is still prose asking the reader to remember,
so it will still be skipped under task pressure. The real fix is mechanical, and
this section does not deliver it. A Stop-hook prompt when a session's transcript
shows hook rejections or gate refusals with no diff to this file would collect
what memory does not. Filed as the next step rather than claimed as solved. If a
future session finds this file still gathering seven-at-a-time batches, that is
the evidence the mechanical version is owed.

---

## Filed 2026-07-22: two frictions, one session

### Retired: F9: `session-end-summary.sh` destroys the digests `post-compaction.md` asks for

**Friction:** `.claude/rules/post-compaction.md` tells every agent to write file
digests and `-> Decision:` annotations into the per-session state file
(`tmp/session/session-state-<spec-stem>-<SID>.md`) and names it as the Tier-1
recovery source after compaction. The Stop hook `session-end-summary.sh` writes
that same path with a generated snapshot (branch, last commit, an uncommitted
file list). It **overwrites**, so a session that follows post-compaction.md and
writes a careful diagnosis into that file loses all of it the first time the
Stop hook runs, with no warning and no backup.

**Pattern:** Two documented mechanisms own one path, and the one that clobbers
runs last. It is silent: the agent that wrote the digest is usually not the one
that discovers it is gone, and the generated snapshot looks plausible, so the
loss reads as "the previous session did not write digests" rather than "the
hook deleted them". That misattribution is the expensive part -- the next
session concludes digests are not worth writing.

**Impact:** In this session it destroyed a fully cited root-cause diagnosis for
`bgp-rs-reactor-fastpath` (which producer bypasses which gate, with `file:line`
for each). It was recoverable only because the authoring agent still had it in
context. After a compaction it would simply have been gone -- which is exactly
the case post-compaction.md exists to cover.

**Exact mechanism** (the retired `session-end-summary.sh`, current: `internal/le/hookruntime/lifecycle.go`): the write is
`{ echo "# Session State"; echo "$NEW_SNAPSHOT"; ...previous... } > "$STATE_FILE"`
-- a truncating redirect. What it carries forward is only what its awk at
`:60-66` extracts from the old file: printing starts at the FIRST line matching
`/^## Session:/` and stops after the second such block. Therefore:

- hand-written text ABOVE the first `## Session:` heading is dropped outright
  (this is what happened here: the digest file had no `## Session:` heading at
  all, so the extraction matched nothing and the whole file was replaced);
- hand-written text BELOW it survives only until two more snapshots push it out
  of the two-block window.

**Workaround (session-verified):** keep hand-written detail in a sibling file
the hook does not own, e.g. `tmp/session/notes-<SID>.md`, and leave a pointer to
it *below* the hook's first `## Session:` heading. The notes file is the durable
store; the pointer is a convenience that itself expires after two more
snapshots.

**Rule decision:** a rule change is NOT the fix here; this is mechanical. Either
`session-end-summary.sh` should append under its own heading (and never rewrite
content it did not write), or post-compaction.md should name a different,
hook-free path for hand-written digests. Prefer the former: the state file's
value is that one path is canonical. Not fixed in this session -- the hook is
shared and changing it mid-session would race other live sessions.

### F10: `stress-repro.py` was broken for every sub-suite, and said so as "reproduced"

**Friction:** `ai/rules/testing.md` sends you to
the retired `scripts/dev/stress-repro.py` (current producer: `internal/le/test/stressrepro/run.go`) for exactly the failure class this session was
working. Three defects, in descending cost:

1. It appended `-v` AFTER the test selector. The suite runners parse
   `<suite> [options] [tests...]`, so `-v` was consumed as a test name and every
   invocation died with `Error: test "-v" not found`. Worse, with
   `--any-failure` that non-zero exit is itself scored as a reproduction, so the
   tool reports `*** REPRODUCED on invocation 1 ***` for its own broken argv.
2. `suite` and `--test` were single tokens, so a sub-suite (`bgp plugin`) could
   not be expressed at all -- only whole-command suites.
3. Only CRASH signatures (panic / `DATA RACE` / runtime error) counted as a
   reproduction; everything else was truncated to the last 500 bytes and
   discarded. An assertion flake -- a missed `expect=` -- never carries a crash
   signature, so the tool reported "not reproduced" while throwing away the one
   capture that showed the failure.

**Pattern:** a diagnostic tool whose own failure mode is indistinguishable from
the failure it is diagnosing. Defect 1 produces the same "REPRODUCED, exit 1"
banner as a genuine hit, so the operator's next move is to open the log and read
a runner usage error as evidence about the daemon.

**Impact:** ~20 minutes, and it would have been much worse without the verbose
log: the first "reproduction" of the bmp-locrib flake was the tool's own argv
error. A related trap cost another cycle: `ZE_TEST_NO_BUILD=1` means the run
tests whatever `bin/ze` already is, so a landed fix still "reproduces" against a
stale binary until you rebuild.

**Rule decision:** rule updated, not just the tool.
`ai/rules/testing.md` gains the sub-suite form, an explicit
"a crash is not the only reproduction -- pass `--any-failure` for assertion
flakes" paragraph, and the stale-`bin/ze` warning; `ai/INDEX.md`'s tool row
gains the same three facts, since that is where an agent looks first.

**Proposed fix:** DONE for all three defects in the retired `scripts/dev/stress-repro.py` (current producer: `internal/le/test/stressrepro/run.go`)
(`-v` before the selector, `shlex.split` on both suite and selector,
`--any-failure`). The tool still cannot tell a runner usage error from a product
failure; a cheap improvement would be to treat a first-invocation non-zero exit
whose output contains no test result line as a setup error (exit 2) rather than
a reproduction.

---

## Filed 2026-07-23 (feature-gate-12 session): verify runner refused its own documented invocation

### F14: `verify_run.go` dry-run guard vs `ZE_VERIFY_LOG=` make override (FIXED at source)

**Friction:** `./le verify current mode full ZE_VERIFY_LOG=tmp/ze-verify-gate12.log` -- the
exact invocation `ai/rules/commands.md` and the `pipe-tail` Bash hook print
as the sanctioned form -- exited 2 with the "refusing to run under make -n"
message. GNU make 3.81 (the macOS system make) writes a command-line variable
override into MAKEFLAGS as the FIRST word with no `--` separator
(`MAKEFLAGS="ZE_VERIFY_LOG=tmp/ze-verify-gate12.log"`, captured), and
`makeDryRun` (scripts/status/verify_run.go (retired; current producer: `internal/le/verify/engine/run.go`)) read that word as concatenated
short flags: `ContainsAny(field, "ntq")` matched the 't' in "tmp".

**Pattern:** the guard's negative-side test table was built from GNU make 4.x
captures (` -- FOO=bar`); the 3.81 shape was never captured, and the tooling's
own recommended invocation was the collision.

**Fix (same session):** a flags word never contains '=', so `makeDryRun` now
skips '='-bearing first words; two captured-MAKEFLAGS rows added to
`TestMakeDryRunDetectsDashN` (the bare-3.81-override false positive and `-n`
still detected ahead of an override).

## Filed 2026-07-26 (QEMU-rot sweep): three frictions

### F15: `commit_helper.py create` leaks a `ze` daemon and stalls forever

**Friction:** generating a 6-commit script took over an hour and repeatedly
appeared hung. Each `commit_helper.py create` invocation left a `ze -` child
running: `pgrep -P <script pid>` showed `ze -` alive for 18+ minutes, and the
generating shell never advanced past it. Killing that child let generation
resume immediately, then the next `create` stalled the same way. A separate
orphan (`ze start ze-bgp.conf`, ppid 1) was found still running after 1h01m from
an earlier functional run.

The mechanism: a gate spawns `ze` with stdin at EOF. `ze -` reads its config
from stdin (`cmd/ze/ze_core_dispatch.go`), gets an empty config, and starts a
daemon -- which by design never exits. `commit_helper.py` itself never invokes
`ze` (`grep` for `bin/ze`/`ZE_BIN` in it returns nothing), so the call is inside a
gate it shells out to; the log line `warning: running without root; privileged
operations (port 179, raw sockets, FIB) will fail` is the daemon announcing
itself.

**Pattern:** a fail-open subprocess contract. Nothing bounds the child, and an
empty config is indistinguishable from a valid one, so "no config" degrades into
"run forever" instead of erroring. Compare `ai/rules/evidence.md`: a
check that cannot complete must say so, not hang.

**Workaround used:** wrap the generation in a loop that reaps any `ze -` older
than 60s. Do NOT hand-write the commit script to dodge it -- the gates it runs
(verify-status, discovery-index, deferral homing) are the point.

**Proposed fix:** give the gate's `ze` invocation a bounded context/timeout and a
real config path, or have `ze -` refuse an empty stdin config rather than
starting an empty daemon. Either removes the hang; the second is the fail-closed
one.

### F16: `GOCACHE` relocation is make-scoped, so the recommended workflow bypasses it

**Friction:** a session filled the disk (ENOSPC, 927G volume) largely via
`~/Library/Caches/go-build`, despite the repo relocating the Go build cache.
Every Bash tool call then failed, because the tool could not create its own
output file -- an unrecoverable state from inside the session.

the retired `Makefile:17` (current producers: `internal/le/` native action tables) sets `export GOCACHE := $(CURDIR)/cache/go-cache`, with `cache/`
symlinked to `~/.cache/ze` (the retired `scripts/dev/ensure-links.py` (current producer: `internal/le/scratch/scratch.go`)). Make `export`
only reaches processes make spawns. A `go` command run directly inherits nothing
and falls back to Go's platform default, `os.UserCacheDir()/go-build` =
`~/Library/Caches/go-build` on macOS. `GOLANGCI_LINT_CACHE` (the retired `Makefile:18` (current producers: `internal/le/` native action tables)) has
the same scope, and the post-edit format hook runs `golangci-lint` directly.

**Pattern:** two rules pull in opposite directions. `ai/rules/commands.md`
says prefer `make`, but also that a bare `go test` lies without the feature tags
-- so agents run `go test -tags "ze_core <36 tags>" ./...` directly, dozens of
times, and every distinct tag set / `GOOS` / `-race` combination is a separate
cache key. Cross-compiling for `linux/arm64` and `linux/amd64` multiplies it
again. The tag guidance is right; it just silently opts out of the cache
relocation the retired Makefile (current producers: `internal/le/` native action tables) arranges.

**Proposed fix:** export `GOCACHE` at the shell level (profile or `.envrc`) so it
covers direct invocations, and state in `ai/rules/commands.md` that a direct
`go test` must carry `GOCACHE=$(pwd)/cache/go-cache` alongside the tags. `go
clean -cache` is the safe recovery; nothing but rebuild time is lost.

**Related, same area:** the retired `Makefile:22-24` (current producers: `internal/le/` native action tables) states the `tmp/go.mod` sentinel is
obsolete because `go list` skips a *symlinked* `tmp/`. That holds only after the
opt-in `./le scratch migrate`. In a checkout where `tmp/` is still a real
directory (`ensure-links.py` reports `SKIP tmp: a real path exists here`), the
sentinel is load-bearing and deleting it lets `go list ./...` walk the caches.

### F17: `bin/ze-test <suite> <N>` is not equivalent to the make target, and fails opaquely

**Friction:** `bin/ze-test-<session> bgp plugin 145` failed with a 30s timeout,
"No messages received, no client output -- server likely failed to start or
crashed". The same test had passed in 857ms in a full `./le verify current mode full` two hours
earlier. Roughly an hour went into isolating it: the editor, the test runner's
production files and the concurrent session's commits were each reverted to HEAD
and re-tested, and the daemon was run by hand against the extracted config (where
it emitted the awaited line immediately). All of them were innocent.

The mechanism: the functional suites are NOT meant to be launched by running the
runner binary. the retired `mk/test-functional.mk` (current producer: `internal/le/test/functional/suites.go`) builds ISOLATED, BARE-NAMED binaries
into `$(ZE_ALT_BIN)` -- and the daemon it builds carries the `zetest` build tag
(`ze_core ze_distro ze_setup zetest ...`), which the ordinary `go build -o bin/ze ./cmd/ze` daemon
does not. `:145` then runs the suite as
`env ZE_TEST_NO_BUILD=1 ZE_BIN=$(ZE_ALT_BIN)/ze ZE_TEST_BIN=$(ZE_ALT_BIN)/ze-test
$(ZE_ALT_BIN)/ze-test ...`. Launched directly, the runner instead rebuilds a ze
WITHOUT `zetest`, and a test needing a zetest-only surface fails in a way that
names none of this. Replicating the make invocation by hand turned the same test
green in 2.0s.

**Pattern:** a harness whose contract lives only in a makefile variable. The
binary accepts the invocation and produces a plausible product failure, so the
diagnosis points at the code under test rather than at the launch. Compare
`ai/rules/commands.md`, which already says to prefer `make` because a bare
`go test` drops feature tags and fakes reds -- this is the same failure one layer
out, and the rule does not yet cover it.

**Workaround used:** build the two binaries with the make target's tags into a
scratch dir, symlink them bare-named, and export ZE_BIN/ZE_TEST_BIN.

**Proposed fix:** have the runner detect that it was launched without
ZE_BIN/ZE_TEST_BIN for a suite that needs the isolated pair and say so ("run via
./le functional plugin; a directly launched runner builds a ze without the zetest
tag"), rather than letting the daemon start and the assertion time out. The
`--server`/`--client` debug hints it prints on failure inherit the same problem
and would mislead the same way.

### F18: the RFC audit-freshness fingerprint covers the whole file, so untouched tests go stale

**Friction:** `./le rfc check` and `TestRFCRequirementsGate` both failed with
"RFC7606-2-5 has a STALE audit verdict -- the requirement text or a tagged test
changed since it was judged". Neither had. The requirement's own
`requirement_sha` was byte-identical (`a8534d7b2f2b4ae6`), and `git log -p`
showed ZERO changed lines in `TestAdjRIBInRFC7606TreatAsWithdrawRemovesRoute` or
its two `RFC requirement:` tags. What changed was an unrelated test in the same
file: `b8f64e345` added a `maxMsgID` argument to `buildReplayRoutes` call sites
elsewhere in `adj_rib_in/rib_test.go`.

The mechanism is documented and deliberate: `tagged_unit_shas`
(the retired `scripts/dev/rfc_requirements.py` (current producer: `internal/le/rfc/rfc.go`)) says "Coarse on purpose: the whole enclosing
file, not the function. Over-triggering costs a re-read; under-triggering ships a
verdict for a test that has since changed." The bias is the right one -- a false
"fresh" would ship an unenforced compliance claim.

**Pattern:** a correctly-designed over-trigger whose COST is silent. The failure
text names two possible causes ("the requirement text or a tagged test changed")
and neither had, so the reader must re-derive that a third thing -- a sibling
test in the same file -- is what moved. This is the SECOND time for this exact
requirement: the verdict's own note records the same thing on 2026-07-22, when a
package-qualifier rename in the tagged files triggered it.

**Workaround used:** re-read both halves of the tagged test, confirm it still
fails if the implementation stops complying (the negative feeds
`message.SynthesizeWithdraw` of a malformed-ORIGIN re-announce and asserts
`ribIn[peer].Len()==0`), then re-stamp the RFC 7606 verdicts (now `standards/rfc/audit/rfc7606/`) with the new file
sha, verdict unchanged.

**Proposed fix:** keep the coarse hash, improve the message. When
`requirement_sha` still matches, the checker already knows the requirement text
is not what moved, and it could say so: "the requirement text is unchanged; a
tagged test's enclosing FILE changed (possibly a sibling test) -- re-read the
tagged test and re-stamp if it still enforces". That is a message change, not a
semantics change, and it would have removed the whole investigation both times.


## Filed 2026-07-22 (plan-review session): two frictions

### Retired: F11: `validate-spec.sh` RFC-existence check is dead code (regex typo)

**Friction:** the RFC-summary existence check at the retired `validate-spec.sh`, current: `internal/le/hookruntime/lifecycle.go`,
greps with the pattern `'\standards/rfc/short/rfc[0-9]+\.md'`. The leading `\r` is a
carriage-return escape in grep -E, so the pattern can never match a literal
`standards/rfc/short/...` path; `RFC_REFS` is always empty and the check silently
approves every spec. Found during the 2026-07-22 plan-folder review:
`plan/spec-ike-post-quantum.md` references `standards/rfc/short/rfc9370.md` and <!-- doc-links: ignore (the finding IS that this path does not exist) -->
`standards/rfc/short/rfc4304.md`, neither of which exists, and the hook said nothing. <!-- doc-links: ignore (same: deliberately nonexistent) -->

**Pattern:** a fail-open guard (`ai/rules/evidence.md`): the check
that cannot fire looks identical to the check that found nothing.

**Proposed fix:** change the pattern to `'standards/rfc/short/rfc[0-9]+\.md'` (drop the
stray backslash). Before enabling, sweep existing specs for references to
missing summaries (at least ike-post-quantum) so the newly-live check does not
block unrelated edits; treat missing summaries as a warning or fix them first.

### F12: `spec-closure-check.py` high-confidence signal misfires on slice-scoped learned summaries

**Friction:** the closure advisory (surfaced by `./le spec status`) listed
four specs as "Completed but not closed -- high confidence" because a committed
`plan/learned/NNN-<exact-spec-slug>.md` exists while the spec is in-progress.
For three of the four (`fixit-bgp-session-fsm-lifecycle` learned 1202,
`fixit-firewall-concurrency-deadlock` learned 1182,
`fixit-mgmt-listener-auth-guard` learned 1200) the learned summary is
SLICE-scoped -- each one says so explicitly ("covers only the fsm slice...
Parked. Not committed.", "registry slice only, D-2/D-3/D-4 deferred to sibling
agents", "narrowed to AC-1..4 + AC-7") -- and the specs are correctly still
open. Only `relocate-scratch-and-cache` (learned 1173) was genuinely
closure-ready. A session trusting the "high confidence" label would have
closed three specs with live AC work outstanding.

**Pattern:** exact-slug match is treated as proof the summary covers the whole
spec; parallel-session file-contention workflows now legitimately produce
partial, slug-named learned summaries.

**Proposed fix:** in the retired `scripts/dev/spec-closure-check.py` (current producer: `internal/le/`), demote an
exact-slug match to NEEDS VERIFICATION when the learned summary body contains
partial-scope markers (e.g. "slice", "parked", "not committed", "deferred to",
"scope was narrowed"), or require the spec's own Pre-Commit Verification
section to be filled before claiming high confidence.

---

## Retired: `c_require_related_refs`

**Trigger.** `Edit` or `Write` on a `.go` file whose post-edit content
still contains a `// Related:` / `// Detail:` / `// Overview:` comment
pointing at a sibling file that does not exist on disk.

**Blocks.** Writes that forward-reference a not-yet-created file.

**Workaround.** Create referenced files in dependency order BEFORE
writing the referring file. If the ref has to be added to an
existing file, write the file without the ref first, create the
target, then `Edit` in the ref.

**Not a false positive: stale-ref removal.** Earlier versions of the
hook concatenated old + new content, so removing a stale ref via
`Edit` still tripped the grep. The hook was rewritten to simulate
the post-edit state (`content.replace(old, new)` in Python), so a
straightforward `Edit` from "ref line" to "" now clears the stale
ref without any workaround. The `sed`/`python` escape hatch is no
longer needed.

**Evidence.** 400, 462, 476, 555, 619, 620, 631, 633 (pre-fix). The
forward-ref block still fires by design.

---

## Retired: `c_test_weakening`

**Trigger.** `Edit`, `Write` or `MultiEdit` on a test file that loses a
one-directional signal: a deleted `Test`/`Fuzz`/`Benchmark` func, an added
`t.Skip`, commented-out assertions, an `ignore` build tag, content
replaced with nothing, and on a `.ci`/`.et` an emptied needle, an
inverted `reject=`, or an assertion that cannot fail.

**Blocks.** Those only. A falling COUNT (removed assertions,
`require`->`assert`, dropped `t.Run` cases, dropped `expect=`/`cmd=`
lines) is REPORTED at exit 0 and lands.

**Workaround.** Write the row in `test/weakened/<session>.md` FIRST, then
repeat the edit, then name that shard in the commit. The ledger became a
directory of per-session shards on 2026-09-06, and `lepath.CommitSession`
derives the eight hex characters that name yours. The refusal message
prints the exact row. The hook reads that file from disk, so a row written
after the refusal buys nothing until you retry, and a row naming another
test buys nothing at all.

**Do NOT use `Write` to route around it.** The catalog said so for a
long time and it is now wrong: the check runs on `Write` and
`MultiEdit` as well as `Edit` (`ai/rules/repo-maintenance.md`). A session
following the old advice loses the time twice.

**The shape that used to recur, and no longer does.** Until 2026-08-10 the
`.ci` arm counted non-comment lines, so replacing the banned observer-exit
antipattern (`print('FAIL: ...'); sys.exit(1)`, two lines) with
`runtime_fail('...')` (one line) read as a deletion. That arm now counts
what can fail a run, and the count arms report rather than refuse, so a
strictly shorter improvement lands. Three of every four `test-relax:`
tokens in the retired corpus excused exactly this shape.

**The commit still records a count drop.** `weakened_problems`
(the retired `scripts/dev/commit_helper.py` (current producer: `internal/le/commit/prepare.go`)) records every weakening kind, so an edit
the hook waved through with a notice still needs a row in the commit. Say
in the row which happened: the coverage moved, or it went.

**Evidence.** 545, 550, 558, 559, 560, 622, 1290 (all against the retired
line counter).

---

<!-- block-legacy-log.sh moved to Retired on 2026-04-19. -->

---

## Retired: `c_ignored_errors`

**Trigger.** Regex matching `_\s*=\s*\w+\.Close\(\)` or
`_,\s*_\s*=\s*\w+\.\w+\(...\)`.

**Blocks.** Ignored errors on `Close()`, `Write()`, `fmt.Fprintf()`.

**Workaround (verified in 4 specs).** One of:
1. In tests: use a `closeOrLog(t, c)` helper.
2. In production: `errors.Join` to aggregate an error with primary
   return.
3. `//nolint:errcheck // <one-sentence-rationale>` with a specific
   reason (not a generic comment).

**Evidence.** 259, 288, 555, 599.

---

## Retired: `c_temp_debug`

**Trigger.** A debug-MARKER print (`DEBUG`/`TRACE`/`>>>`/`<<<`/`***`/`XXX`/
`FIXME`), a bare `println(...)`, or a short bare `fmt.Println("...")`, in a
`.go` file that is not `_test.go`, not under `cmd/` or `/scripts/`, and not
`register.go`.

**Blocks.** Diagnostic prints in production files.

**Does NOT block (changed 2026-07-16).** Plain writes to `os.Stderr`. The check
used to carry a blanket `fmt\.Fprint.*os\.Stderr` rule; it was measured against
the tree and removed. It flagged **1118 committed stderr writes across 123
files**, of which **1117 were legitimate** (usage text, interactive password
prompts, `error:` messages) and the single marker hit was itself a false
positive: a diff header, `fmt.Fprintf(os.Stderr, "--- %s (original)\n", path)`
in `internal/component/config/cli/cmd_fmt.go`, matched only because `---` was in
the marker list (`---` was dropped too). Precision was zero. Writing to stderr is
what a CLI *does*; it is not evidence of a debug statement.

**The old workarounds were WRONG for CLI code -- do not apply them.** This entry
previously advised (1) use `slogutil.Logger(...).Warn(...)`, or (2) move the
print into `register.go`. Both damage a CLI: a logger sends operator-facing
usage and error text to the logs instead of the terminal, and usage strings do
not belong in a registration file. They remain reasonable for a genuine
diagnostic print inside a library. If you are writing operator-facing output
from a CLI package, just write to `os.Stderr` -- that is now allowed, and it is
what the ~200 prints in `internal/component/*/cli/` already do.

**Related trap.** `errcheck` exempts `fmt.Fprint*` only when the writer is a
literal `os.Stdout`/`os.Stderr`. Route the same call through `fs.Output()` (or
any `io.Writer`) and errcheck demands the error be handled, while `_, _ =`
trips `c_ignored_errors`. Before this change those three rules left CLI packages
outside `cmd/` with no legal way to print at all.

**Evidence.** 282, 622, 633; measurement + removal 2026-07-16 (l2tp `--user`
session; `./le hook-check unit` 131/131 golden + 33/33 fixtures still green after).

---

## Retired: `check_root_build`

**Trigger.** `go build` without an `-o` flag from the repository root.

**Blocks.** Creating binaries at the repo root.

**Workaround (verified in 3 specs).** One of:
1. Compile check without output: `go vet ./path/...`.
2. Compile check via tests: `go test -run=^$ ./path/...`.
3. Build to a named target: `go build -o bin/<name> ./cmd/<name>`.

**Evidence.** 555, 614, 622.

---

## Retired: `check_pipe_tail`

**Trigger.** A `Bash` command containing `| tail` or `| head` applied
to output of `make`, `go`, `golangci-lint`, or `bin/ze-*`.

**Blocks.** Truncating verbose output.

**Workaround (verified in 2 specs).** Redirect to a file and read with
the `Read` tool:

```bash
./le verify current mode full > tmp/ze-verify.log 2>&1
```

Then use `Read` with `offset` and `limit` to page through the log.

**Why.** Losing a failure line to `| head` means re-running the whole
build.

**Evidence.** 545, 555.

---

## Retired: `c_init_register`

**Trigger.** An `init()` function body containing the substring
`Register`.

**Blocks.** Plugins calling registration functions directly from
`init()`.

**Workaround (verified in 2 specs).** Declare a package-level
`var _ = registerFn()` that calls the registration function at
package-init time. The `var _ =` declaration runs at init time but
is not inside an `init()` body, so the substring match does not fire.

```go
// Blocked:
func init() {
    RegisterFamily(...)
}

// Allowed:
var _ = registerFamilyOnce()

func registerFamilyOnce() bool {
    RegisterFamily(...)
    return true
}
```

**Evidence.** 518, 584.

---

## Retired: `c_encoding_alloc`

**Trigger.** `append(` or `make([]byte,` in files matching
`update_build*`, `message/pack*`, `reactor_wire*`.

**Blocks.** Heap allocation on wire-encoding hot paths.

**Known false positive.** `append` on a non-byte slice (e.g.
`append(currentBatch, item)` where `currentBatch []MVPNParams`) is
flagged identically.

**Workaround (verified in 2 specs).** For legitimate non-byte append
that the hook flags:
1. Pre-allocate with `make([]T, 0, n)` where `n` is a known bound.
2. Use `slice = slice[:len+1]` to extend.
3. Annotate with `//nolint:prealloc // intentional: bounded by input`
   and an explanation.

**Evidence.** 603, 604.

---

<!-- block-system-tmp.sh moved to Retired (already tightened with token
     boundary checks before this catalog was written). -->

---

## Retired: `c_panic`

**Trigger.** A `panic(` call in a new or modified `.go` file outside
`_test.go`.

**Blocks.** Runtime bounds assertions in production code.

**Workaround (verified in 1 spec).** Document the caller-obligation
contract in godoc and rely on static capacity invariants (e.g.
compile-time constant sizes):

```go
// WriteTo writes exactly 64 bytes. Caller MUST pass a buffer with
// cap(buf) - off >= 64. Violating this is a programming error that
// produces a runtime slice-bounds panic — no defensive check is
// performed here because the pool size is a compile-time constant.
func (x *Foo) WriteTo(buf []byte, off int) int {
    // ...
}
```

**Evidence.** 555.

---

<!-- block-layering.sh moved to Retired on 2026-04-19. -->

---

## How to submit a missing entry

If you hit a hook false positive not listed above, OR the workaround
for a listed hook changes:

1. Add an entry following the template (Trigger / Blocks / Workaround
   / Evidence).
2. Cite the session and reproduction evidence (triggering input, hook refusal,
   and the workaround result). Existing learned-summary citations are optional.
3. Update the frequency table at the top.

Threshold for listing: the hook must have generated a false positive in at
least one session, with the evidence recorded in the entry. A separate
learned summary is not required. True positives are the hook doing its job
and do not belong here.

## How to retire an entry

When a hook's regex is fixed so the false positive no longer
occurs:

1. Cite the fix (commit SHA and short description).
2. Move the entry to a `## Retired` section at the bottom with the
   date.

Do not delete retired entries; they document the history of the
hook layer.

---

## Retired

Entries below describe false positives that have been fixed in the
hook itself. Kept for historical context.

### `auto_linter.sh` — retired 2026-04-19

**Former trigger.** Every `Edit` or `Write` on a `.go` file ran
`goimports -w`, which silently removed imports without an identifier
reference in the current file content. A two-Edit sequence "add
import, then add usage" lost the import between Edit 1 and Edit 2,
producing an `undefined` compile error.

**Fix.** The formatter (then `auto_linter.sh`, today the `auto-lint`
check in the retired `posttool-writeedit.py`, current: `internal/le/hookruntime/postwrite.go`) invokes
`goimports -format-only -w`. `-format-only` groups imports but
neither adds nor removes them. Unused imports are still caught —
by `golangci-lint`, which the same check runs next, so the failure
is now an explicit lint error instead of silent mutation.

### `block-silent-ignore.sh` — retired 2026-04-19

**Former trigger.** Regex `default:\s*$` fired on any `default:` line
with an end-of-line, regardless of whether the body was empty. Every
`switch`/`select` with a real body starting on the next line was
flagged.

**Fix.** The regex is replaced with an `awk` lookahead that only
flags a `default:` followed (after any blanks and comments) by a
closing `}`. `default: return err` and any real body pass cleanly;
the genuine "silent ignore" shape still blocks.

### `check-existing-patterns.sh` — retired 2026-04-19

**Former trigger.** New `.go` file under `internal/` whose first
exported `type` or `func` identifier appeared anywhere under
`internal/`. Package qualification was not considered, so generic
names (`Config`, `State`, `Manager`, `Session`, `Registry`, ...)
collided across every package.

**Fix.** Duplicate grep now runs against the new file's own
package directory only. Real same-package redefinitions (which Go
itself rejects) still block; cross-package types pass. Cleaner,
and it also speeds the hook up from a tree-wide grep to one
directory.

### `block-legacy-log.sh` — retired 2026-04-19

**Former trigger.** The literal substring `"log"` anywhere in the
file content. Fired on `m["log"]`, `json:"log"` struct tags, and
prose.

**Fix.** The import check now anchors to a Go import-line shape:
a line matching `^\s*(import\s+)?(_\s+|<alias>\s+)?"log"\s*$`.
Struct tags, map keys, and comments all pass. The
`log.Print/Fatal/Panic` call-site check is unchanged.

### `block-layering.sh` — retired 2026-04-19

**Former trigger.** Included `for.?compatibility` in the pattern
list. Fired on legitimate comments like "compatibility testing
against the reference implementation".

**Fix.** That pattern was removed; the other patterns were
tightened to require a qualifier (`legacy.?(code|format|shim|...)`
rather than bare `legacy.?support`; `fallback.?to.?(old|legacy|...)`
rather than bare `fallback.?to`). The rule still catches
"backwards compatibility", "hybrid approach", "gradual migration",
"compat layer", and "deprecated but kept".

### `block-system-tmp.sh` — retired earlier

**Former trigger.** Literal `/tmp/` substring match in `Bash`
commands, which collided with `test/tmp/`.

**Fix.** The command pattern now requires a path-token boundary
before `/tmp` (start of line, whitespace, or one of `=`, `'`, `"`,
`$`, `(`, backtick, `:`, `,`). `test/tmp/` and `~/tmp/` no longer
collide.

## Retired checks, filed 2026-07-29 (spec-mcp2026-2-mrtr): `c_layering` blocks quoting a normative specification sentence

### F-mrtr-1: a MUST-adjacent spec quote cannot be written in a Go comment

**Trigger.** `c_layering` (the retired `pretool-writeedit.py`, current: `internal/le/hookruntime/writeedit.go`) blocks any
non-test `.go` file whose text matches `backwards.?compatib` or
`backward.?compatib`, anywhere, including inside a quotation.

**What it cost.** MCP 2026-07-28 `client/elicitation` says, verbatim: "For
backwards compatibility, an empty capabilities object is equivalent to declaring
support for `form` mode only." That sentence IS the rule the capability gate
implements, and `ai/rules/rfc-compliance.md` asks for the requirement quoted
above the enforcing path. Two separate Write calls were rejected for carrying
it: one in `internal/component/mcp/mrtr.go` (the gate) and one in
`internal/test/cli/cmd_mcp_mrtr.go` (the client's mirror of the same default).

**Worked around, not fixed.** Both sites now paraphrase the lead-in and quote
only the operative clause ("the specification states that an empty capabilities
object is equivalent to declaring support for `form` mode only"). The normative
content survives. But the provenance is one step weaker than the rule asks for.
A future reader cannot grep the spec sentence to find the code.

**Suggested fix.** The pattern exists to catch Ze *maintaining* a compatibility
layer, which is a claim about Ze's own code, not about a cited external
document. An exemption for a line that is evidently a quotation would keep the
catch and drop this class of false positive. Skip a line whose match sits inside
double quotes, or a comment line that contains `MUST`, `SHOULD`, `MAY`, or a
`://` URL. The same shape already fixed `c_legacy_log` (anchor to the
Go construct rather than the substring) and the `c_layering`
`for.?compatibility` pattern, so there is precedent for both the problem and the
remedy.

### F-rfcgate1b-1: a newly authored RFC-tagged test cannot be iterated on

**Trigger.** `c_test_weakening` (the retired `pretool-writeedit.py`, current: `writeWeakening` in `internal/le/hookruntime/writeedit.go`) calls
`_rfc_tagged_change_err` for any test file carrying `RFC requirement:`. Once the
tag is on disk, every later Edit whose hunk changes behavior bytes is refused,
and removing the tag is refused first. The check has no notion of whether the
tag has ever been counted as proof.

**What it cost.** Writing a new RFC pair means writing the assertion and the tag
together, then discovering the assertion was wrong about the producing function.
The file was authored minutes earlier, the checklist row did not exist yet, and
`./le rfc check` reported the id as unknown. Nothing was proven, so there was
no proof to weaken. The file was still frozen: the guard refuses an edit to the
body, and it refuses an edit that removes the tag. The draft had to be moved to
`tmp/` and rewritten.

**Worked around, not fixed.** Author every new tagged test in two passes. Write
the bodies with a placeholder marker the scanner does not match (`// RFC-req:`),
iterate to green, then convert the placeholders to real `RFC requirement:` tags
as the last edit. A comment-only edit leaves the behavior bytes untouched, so it
passes, and adding a tag drops none.

**Suggested fix.** The guard protects a claim that `./le rfc check` already
counts. When the requirement id the tag names is absent from every
`standards/rfc/short/*.md` checklist, the tag proves nothing and the block buys nothing.
Resolve the ids in the edited hunk against the summaries and let an edit through
when none of them is a live requirement. That keeps the catch for every tag the
gate reads and drops this class of false positive.

## Filed 2026-07-30 (STE rewrite of the MCP prose): two `ste_check.py` defects, both FIXED

### Retired: F-ste-1: `GERUND_CLAUSE` matches any word that ends in `ing`, including `nothing`

**Status: FIXED** in commit `0a5de3eb3`.

**Trigger.** `check_frozen_verbs` (the retired `scripts/dev/ste_check.py`, current: `internal/le/doc/ste/ste.go`) scans with
`GERUND_CLAUSE`, which is
`\b(before|after|while|without|when)\s+([a-z]+ing)\b`. The second group accepts
any lowercase word that ends in `ing`, so a pronoun after one of the five
prepositions reads as a gerund clause.

**What it cost.** Two habit-3 findings in this rewrite were false. Each one named
a pronoun, not an action: `when nothing is removed` in
`plan/deferrals/mcp2026-1-stateless-core.md`, and `when nothing carries _meta.ui` <!-- doc-links: ignore (a deferral row the 2026-09-05 deletion of `plan/deferrals/` took with it; the quoted sentence is the evidence here, not the file) -->
in `ai/digests/mcp.md`. The same regex also matches `without anything`,
`after everything`, `while something`, and `when string`. The last one is the one
to watch, because this repository writes about strings, and `when string parsing`
is ordinary prose here.

**Worked around first.** Both sentences were reworded to name the subject
(`when no entry is removed`, `when no descriptor carries _meta.ui`). Both read
better, so the cost was small. But a reader who trusts the finding learns the
wrong rule. And a gate that is wrong twice in one file teaches its readers to
skip it.

**Why the fix waited.** the retired `scripts/dev/ste_check.py` (current producer: `internal/le/doc/ste/ste.go`) was untracked at the time, and
a concurrent session was editing it. `ai/rules/never-destroy-work.md` outranks
the STE rule's own "fix the tool" instruction, so the defect was filed rather
than patched. Three agents hit it independently in one rewrite, which is the
recurrence signal, not a single unlucky sentence.

**The fix.** `NOT_GERUND` (the retired `scripts/dev/ste_check.py` (current producer: `internal/le/doc/ste/ste.go`)) holds the indefinite
pronouns and the common `-ing` nouns that are not verb forms.
`check_frozen_verbs` skips a match whose second group is in that set. A denylist
is the right shape, because the `-ing` ending carries no information about
whether a word is a gerund. The only sound test is the word itself.

**Measured.** The pattern has 4020 raw matches in tracked Markdown, and 50 of
them are these non-gerunds. `test_gerund_clause_is_still_found` asserts that real
gerund clauses are still reported, so the fix cannot decay into a no-op.

### F-ste-2: `No.` is an abbreviation, so `Required=No.` does not end a sentence

**Status: FIXED** in commit `f8751a908`.

**Trigger.** `ABBREVIATIONS` (the retired `scripts/dev/ste_check.py` (current producer: `internal/le/doc/ste/ste.go`)) contained `No.`,
together with `Dr.`, `Fig.`, `Mr.`, `Ms.`, `approx.`, `e.g.`, `etc.`, `i.e.` and
`vs.`. `sentences()` held every dot in that tuple unconditionally.

**What it cost.** This repository writes `Required=No.` when it cites a
specification field table. The sentence splitter does not break there, so the
citation glues onto the sentence that follows and the pair is reported as one
run-on. In `internal/component/mcp/meta.go` that produced a false 37-word
finding. The fix was to move the quotation into its own paragraph, which is
better STE anyway.

**The fix.** `No.` and `Fig.` abbreviate only in front of the number they label,
so `NUMBERED_ABBREVIATION` (the retired `scripts/dev/ste_check.py` (current producer: `internal/le/doc/ste/ste.go`)) holds their dot only
when a digit follows. The other eight entries stay unconditional. Two tests pin
both directions: `No. 5` stays one sentence, and `answered Yes/No. Every Yes
names a file` is two.

**The measured impact is zero, and that needs an explanation.** Across 11256
tracked files the finding count is identical before and after the fix.

The defect is still real. A glued pair is REPORTED only when the joined sentence
crosses the 25-word limit, and no pair in the tree does that today. Exactly one
did: the false 37-word finding in `meta.go` named above. The workaround above
removed that one by hand, and it moved the quotation into its own paragraph. So
the workaround deleted the only observable symptom. By the time the fix was
measured, nothing was left for it to improve.

**Why it was fixed anyway.** The sentence count was wrong. A wrong count that
stays under a threshold is luck, and the next sentence someone writes does not
inherit that luck.

**The reusable rule: measure findings, not occurrences.** "Is this checker rule
worth fixing" was answered three times here. The first two answers were wrong,
and they were wrong in opposite directions.

| Attempt | What it measured | Verdict | Why it was wrong |
|---------|------------------|---------|------------------|
| 1 | what `No.` is FOR, because `No. 5` is a real abbreviation | do not fix | a category argument. It never looked at this repository |
| 2 | occurrences of the pattern: 38 wrong against 1 right | fix, and the first answer is overturned | it counted SITES. A site is a defect only when it changes a finding |
| 3 | findings before and after across 11256 files: delta 0 | fix, on correctness alone | this is the number the gate reports |

An occurrence count tells you how often a rule fires. It never tells you how
often the answer changes. Count what the gate reports, then decide.

**One report in the same pass stays unverified.** It says a quotation containing
a period loses its closing quote before the word count collapses it. A probe did
NOT reproduce that. It is recorded as unverified and it is not filed as fact
(`ai/rules/evidence.md`).

**Suggested fix.** Exclude the closed set of `-ing` words that are not verbs:
`nothing`, `anything`, `everything`, `something`, `string`, `thing`, `ring`,
`spring`, `king`, `during`. A negative lookahead in the second group is enough,
and it changes no true positive. `ai/rules/writing.md` asks
for the case to land in the retired `scripts/dev/ste_check_test.py` (current producer: `internal/le/`) in the same change. The
checker is untracked while its author is still writing it, so this session left
the tool alone rather than edit another session's uncommitted file.

### F-ste-3: the prose gate scopes per FILE, so two sessions in one file deadlock it

**Status: OPEN.** No fix applied. The workaround is at the end.

**Trigger.** `ste_problems` (the retired `scripts/dev/commit_helper.py` (current producer: `internal/le/commit/prepare.go`)) hands the
commit's own `.md`, `.go` and `.yang` paths to `ste_check.py --check`.
The checker reads each path from the WORKING TREE and compares it against that
path's HEAD version.

The docstring gives the reason. Several sessions share this
checkout. A tree-wide prose gate reports a colleague's in-flight sentences, and
such a gate gets disabled. The files of one commit are the right unit.

**The hole.** The unit is one file. The assumption under it is one author per
file. Two sessions that edit the SAME file break that assumption. The gate reads
the whole working-tree copy, so it sees both authors at once. The second session
cannot commit that file until the first session lands its work.

**What it cost.** On 2026-07-30 this session added a new UserPromptSubmit hook
and documented it in `ai/rules/repo-maintenance.md`, which
`ai/rules/repo-maintenance.md` requires. A concurrent session was rewriting the
`rfc-tagged-test` row in the same file, at line 119. That row grew habit 5.

This session verified its own prose with `ste_check.py --check` over its own
files and reached zero growth. The gate stayed red anyway, on line 119. The
required documentation edit was therefore uncommittable, and neither session had
done anything wrong. Read the gate's own output for the current findings. Any
count written into a record like this one ages as either session edits the file.

**Fault belongs to neither author.** The first session has not finished. The
second session wrote clean prose. The gate is correct about the file and wrong
about the commit.

**Workaround.** Split the commit. Land everything except the contended file, then
add that file once the other session commits. Establish ownership first with
`git diff -U0 <file>` and compare its hunk line numbers against your own edits.

**Suggested fix.** Judge the lines the commit ADDS, not the whole file. Note that
nothing is staged at gate time: `ste_problems` runs from `commit_gate_problems`
(the retired `scripts/dev/commit_helper.py` (current producer: `internal/le/commit/prepare.go`)) during `create()`, and `git add` is only
emitted into the generated script (`render_git_add`, `:380-385`). So the source
is `git diff HEAD -- <add_paths>`, never `--cached`. That diff and
`ste_check.py`, which already reports a line number for every finding, are the
two halves. Intersect them.

A habit that grows on a line you did not touch then belongs to whoever touched
it. This keeps the per-author attribution the docstring asks for, and it removes
the shared-file deadlock. `ai/rules/writing.md` asks for the
case to land in the retired `scripts/dev/ste_check_test.py` (current producer: `internal/le/`) in the same change.

---

### Retired: F20: `_rfc_tagged_change_err` traps its own author on a draft that has never compiled

**Hook.** The `rfc-tagged-test` guard, which is `_rfc_tagged_change_err` in
the retired `pretool-writeedit.py` (current: `internal/le/hookruntime/writeedit.go`), called from `c_test_weakening` and
reading scope through `_enclosing_tagged_scope`.

**Seen.** 2026-07-31, WP-1 of the RFC 7296 gate pilot (rfcgate-1b).

**What happened.** A session wrote a new `_test.go` file carrying
`RFC requirement:` tags. The file held one typo, an undefined identifier, so the
whole package stopped compiling. Every route to fix it was closed.

| Route | Result |
|-------|--------|
| `Edit` the one line | BLOCKED. The hunk lands inside the tagged function's span |
| `Write` the corrected whole file | BLOCKED. `isfile` is true, so the file is compared |
| `Edit` the import block | BLOCKED. That block sits outside every `func` span, so `tag_scope` widens to the whole file |
| `rm` and rewrite | Needs interactive approval, which a subagent cannot reach |
| `// rfc-test-change-approved:` | Reserved to the user. An agent writing it would be recording an approval that never happened |

**Why the guard is right and still wrong here.** It protects the proof behind a
public compliance claim. A file that has never compiled carries no such claim. The
guard cannot tell authoring from weakening, and it deliberately falls on the
blocking side.

**Workaround that works.** Write a new tagged test file WITHOUT its
`RFC requirement:` tags. Run it. Add the tags last, as a comment-only edit, which
the guard permits by design. The end state is identical, and a typo stays fixable
for as long as the file is untagged.

**A second, quieter finding.** `./le rfc check` read the tags in that file and
reported the rows as proven while the package did not build. The gate scans text
and never compiles. A tag in a file that fails `go vet` is not evidence.

**Suggested fixes.** Two, independent of each other.

1. Let the guard pass when the file does not currently build. `go vet` on the
   package before the comparison answers "is this proof today". A file that fails
   to compile proves nothing, so nothing can be weakened by editing it.
2. Make `checkCoverageRatchet` (`internal/le/rfc/check_ratchets.go`) refuse a tag whose file does not compile. It is
   the difference between a green gate and a green gate that means something.

### F21: `spec-closure-check.py` cannot enforce umbrella closure at the last child

**Friction:** Child-by-child closure can leave a delivered umbrella marked `in-progress`.
**Pattern:** The checker excludes every umbrella from its high-confidence closure signal.
**Impact:** The umbrella stays open until a manual audit notices the contradiction.
**Rule decision:** No new rule. The closure workflow already assigns this transition to the final child.
**Proposed fix:** Treat an exact umbrella summary plus closed children as a high-confidence signal.
<!-- source: internal/le/spec/status/closure.go -- closureCompletedNotClosed, closureNeedsVerification -->

### Retired: F22: `check_poll_loop` blocks a command that QUOTES a wait loop

**Friction:** `echo`-ing or here-doc-ing a `while`/`until` + `sleep` string to test the gate is refused, because the check matches the command TEXT.
**Pattern:** Same class as the git-verb false positive in `ai/rules/commands.md`: a coarse text match cannot tell a loop you RUN from one you QUOTE.
**Impact:** One rejected call while testing or demonstrating the gate.
**Workaround (session-verified):** Feed the payload from Python, as the retired `scripts/dev/hook-parity-check.py` (current producer: `internal/le/`) does; the loop string then never reaches a Bash command line.
**Already handled:** A loop keyword inside a SEARCH argument is exempt (`SEARCH_COMMANDS`), so `grep -rn 'until ! pgrep' ai/rules` and `git log -S` pass. Only the run-shaped quoting above is refused.
<!-- source: .claude/hooks/pretool-bash.py -- check_poll_loop, SEARCH_COMMANDS -->

---

## `stress-repro.py` silently falls back to stale `bin/ze-test` and calls it a REPRODUCTION

**Date:** 2026-08-01. **Tool:** the retired `scripts/dev/stress-repro.py` (current producer: `internal/le/test/stressrepro/run.go`).

**What happened.** Proving a new `.ci` under load with
`stress-repro.py "bgp plugin --draft" --test 1 --any-failure` reported
`*** REPRODUCED on invocation 1 (exit 2) ***` on a test that passes. The capture
file held only its own header: no stdout, no stderr, no test output.

The run never reached a test. `_bin_from_env` falls back to `bin/ze-test` when
neither `ze.test.bin` nor `ZE_TEST_BIN` is set, and this checkout's `bin/ze-test`
was three weeks old and predates `--draft`. The real output was
`flag provided but not defined: -draft`, exit 2.

**Why it costs time.** A load reproducer exists to answer "is my test flaky". It
answered "yes, on the first invocation" when the truth was "your runner is stale".
The failure is indistinguishable from a genuine assertion flake by exit code, and
the empty capture removes the one thing that would disambiguate it. The script
already has a "never reached a test" hint path, and it did not fire here.

**Current route.** The native command resolves the current suite binaries and
uses the closed keyword grammar:

```
./le stress-repro run suite "bgp plugin --draft" test 1 any-failure
```

**Suggested fixes.** Any one of these closes it.

1. Put the child's stdout and stderr in the capture on EVERY reproduction, not
   only on a recognised signature. The usage message was already in hand.
2. Refuse to start when the resolved binary is older than the newest `.go` or
   `.ci` under the suite, naming the path and its mtime. Under an AI session the
   canonical binary lives in that session's own directory,
   `tmp/session/<YYYY-MM-DD>-<session-id>/bin/`, so a bare `bin/ze-test` is
   nearly always the wrong one (`ai/rules/commands.md`).
3. Treat "exit non-zero with empty output" as a tooling error rather than a
   reproduction: no test ran, so nothing was reproduced.

## Retired: `check_test_deletion` has no path for an agent-created file the operator authorised

**Date:** 2026-08-01
**Hook:** `check_test_deletion`, the retired `pretool-bash.py` (current: `bashTestDeletion` in `internal/le/hookruntime/bash.go`)
**Category:** tooling friction, blocking with no escape

**What happened.** A `.ci` was copied from `test/draft/ipsec/` into `test/ipsec/`
to run it through the real make target. It failed, so it needed to come back out.
Removing it is a one-line `rm` of a file created minutes earlier, whose original
is still in the incubator. The operator authorised the removal three times, twice
in answer to a direct question.

The hook blocked all three attempts. It fires on any `rm` whose command TEXT
matches `\.ci`, with no condition on whether the file is tracked, how old it is,
or whether it duplicates another. It returns exit 2 with "user approval required",
which is a message meant for an interactive approval dialog. In an agent session
that dialog is surfaced to the model as an error, so the approval it asks for
cannot be given from the side that is asking.

**Why it costs time.** The stray file left the `ipsec` functional suite red at
12/13, and `commit_helper.py create` gates on a green verify, so it blocked EVERY
commit in the session until a human ran the command. Reformulating the `rm` to
dodge the pattern would work and is the wrong answer: rewording a command to slip
past a safety hook is the failure mode the rules exist to stop.

**The general case.** Any agent that promotes a draft test, finds it red, and
tries to withdraw it hits this. The promote-then-withdraw loop is the workflow
`ai/rules/testing.md` prescribes ("Draft a Functional Test Before It Is Live"), so
the hook blocks the recovery step of a documented procedure.

**Suggested fixes.** Any one of these closes it.

1. Allow the removal when the path is UNTRACKED (`git ls-files --error-unmatch`
   fails). Untracked means no committed coverage can be lost, which is the whole
   property the hook protects.
2. Allow it when an identical file exists under `test/draft/`, which is exactly
   the withdraw-a-promotion case.
3. Give it the same operator-ack escape the other blocking gates carry, a file
   under `tmp/session/`, so a human decision can reach the hook rather than only
   the model.

## Filed 2026-08-01 (bgp-update-withdraw-order): `_rfc_tagged_change_err` blocks ADDING a test to a file whose tags you just wrote

**What happened.** I created `rfc4271_rib_mixed_update_test.go` with two tagged
tests, then appended two more covering the sibling code paths. The append needed
three new imports. The guard refused the import edit, naming the very tags I had
added minutes earlier.

The cause is scope, not intent. `rfc_tagged_scope.tag_scope` widens to the WHOLE
FILE when a hunk sits outside every function, and an import block always does. So
any edit to the import list of a tagged file reads as a change to every tagged
test in it, whatever the edit actually does.

**Why it costs time.** The blocked edit left the package uncompilable: the two new
tests were already in the file and their imports were not. Recovery needed an
operator decision, because `// test-relax:` explicitly does not satisfy this guard
and the restore-from-HEAD route is forbidden. A second round trip went on
discovering that the `rfc-test-change-approved:` marker must appear INSIDE the
edited hunk. Putting it at the top of the file, which is where a reader would look
for it, does not satisfy the check.

**The general case.** Adding coverage to a file that already proves an RFC
obligation is the normal way coverage grows, and `ai/rules/testing.md`
prescribes exactly that ("ADD a new test case or function for the new issue").
The guard cannot distinguish it from a rewrite, so growing a tagged file always
costs an operator approval even when no existing assertion is touched.

**Suggested fixes.** Any one of these closes it.

1. Exempt a hunk that only adds import lines. An import cannot weaken an
   assertion, and `goimports` rewrites that block routinely.
2. Compare the set of tagged UNITS before and after. A pure addition leaves every
   existing tagged function byte-identical, which is checkable and is the property
   the guard actually cares about.
3. Say in the refusal that the marker must sit in the edited hunk. The message
   shows the marker's syntax but not its required position, which is the part that
   cost the second round trip.

## Filed 2026-08-01 (bgp-update-withdraw-order): "regen the ledger in the SAME commit" cannot be obeyed in a shared checkout

**What happened.** `ai/rules/testing.md` requires that adding or moving an
`RFC requirement:` tagged test be accompanied by `./le rfc index-update` and a
committed `ai/RFC-REQUIREMENTS.md`, in the same commit. I added two tagged tests
and could not comply. The ledger is a WHOLE-TREE derivative, and a concurrent
session held uncommitted tagged tests of its own, so every regeneration also
captured their in-flight `file:line` positions.

Committing it would have swept their work into a commit titled as a BGP fix.
Omitting it left the ledger stale, which reds four `./le verify current mode full` stages at once
(`./le rfc check`, `./le doc check verify`, `./le doc wiring` and `ze-unit-test-cached`,
all one cause).

**How it resolved, which is the interesting part.** The other session committed
first, and its regeneration carried MY two rows into `HEAD`. The content landed
correctly and only the attribution moved, which is the case
`ai/rules/git-safety.md` already describes for shared files and tells you not to
rewrite.

**The general case.** Any generated file derived from the whole tree has this
property. It can be committed truthfully only when no other session holds
uncommitted sources for it. The rule as written assumes a quiet checkout.

**Suggested fixes.**

1. State the exception in `ai/rules/testing.md`: when a concurrent session holds
   uncommitted tagged tests, omit the ledger, say so in the commit body, and let
   the next regeneration carry the rows. That is what happened here, and it was
   the right outcome.
2. Or have `commit_helper.py` detect it. It already materialises a commit view for
   the discovery-index gate, so it could downgrade the ledger requirement to a
   warning naming the other session's files.

---

## Retired hook names, F: the RFC-tagged-test guard blocks the author repairing a file it just wrote

**Date.** 2026-08-02, during the RFC 5216 Section 2.1.3 extraction of
`spec-rfcgate-1b-rfc7296-pilot`.

**What happened.** An agent wrote a NEW, untracked test file carrying
`RFC requirement:` tags, and it did not compile: a `const` in it duplicated one
already declared elsewhere in the package. Both repair routes were shut.
`Edit` and `Write` were refused by `_rfc_tagged_change_err`, which
`c_test_weakening` calls (the retired `pretool-writeedit.py`, current: `internal/le/hookruntime/writeedit.go`), because the tag
sits outside every function and so widens the guard's scope to the whole file.
`rm` was refused by `check_test_deletion` in `pretool-bash.py`.

**Why the guard is right in general.** A tag is a public compliance claim, and a
behaviour change to a tagged test must carry user approval, not self-approval.
`// test-relax:` deliberately does not satisfy it.

**Why it misfires here.** The file was untracked and had never compiled, so no
claim existed yet to weaken: there is no HEAD version whose assertions could be
relaxed. The guard's own premise, that an edit might weaken a claim somebody is
relying on, is false for a file git has never seen.

**How it resolved.** The agent did NOT self-approve with
`rfc-test-change-approved`, which was the right call. It moved its draft to
scratch and rewrote the file complete in one `Write`.

**Status, 2026-10-05.** Fixed at the producer: `Proposed`
(`internal/le/test/weakened/proposed.go`) now locks a tagged unit only when the
edit changes it AND HEAD records it with its tag (`committedRFCChanges`), so an
untracked file, an appended unit and a tag written since HEAD stay the author's
to repair. The suggestions below are kept as the record.

**Suggested fixes.**

1. Exempt a path untracked in git. `git ls-files --error-unmatch <path>` is one
   call, and an untracked file has no claim to protect.
2. Or narrow the scope fallback: when the tag precedes every `func` in the file,
   treat the hunk's own enclosing scope as the unit rather than widening to the
   file, so a file-header edit is not read as touching every tagged test in it.

**Recurrence, 2026-08-12, `spec-ipsec-rfc9190` phase 1.** Identical shape, on a new
`internal/core/eap/rfc9190_test.go` whose header comment carries the tags.
It cost two move-and-rewrite cycles rather than two edits. A third block, same
guard, refused removing a dead `maxRounds` parameter from `driveEAPTLSFlight`
(`rfc5216_success_flight_test.go`) that `unparam` had started reporting: the
helper's own scope carries no tag, but its three call sites sit inside tagged
tests, so the fix `./le changed scope` asked for needs owner approval the agent
cannot give itself. It passed a second, MEASURED round cap from the new tests
instead, which makes the parameter genuinely non-constant. Suggested fix 1 above
(exempt a path untracked in git) would have removed the first two blocks and not
the third.

**Second friction, same session, smaller.** The retired `validate-spec.sh`
accepted its payload on stdin and nothing on argv. The current producer is
`internal/le/hookruntime/lifecycle.go`; `./le hook-check validate-spec` exercises
the native contract and its fixtures.

---

## Filed 2026-08-11: `no-session-state` blocks a subagent whose sibling re-claimed the session

**Trigger.** `pretool-writeedit.py` refuses a code edit with
`No session state (tmp/session/<date>-<SID>/state/session-state-<spec-stem>-<SID>.md)`.
The stem comes from the retired `scripts/dev/spec-session.sh current` (current: `./le spec session current`, `internal/le/spec/session/session.go`), which is ONE marker per <!-- doc-links: ignore (spec-session.sh was retired on 2026-08-28; the line names its native successor) -->
Claude session id -- and one session id now runs many subagents concurrently.

**What happens.** Agent A is running `/ze-implement` on spec X and has
`session-state-X-<SID>.md`. Agent B, a sibling in the same session, claims spec Y.
The marker now says Y. Agent A's next `.go` edit is refused, naming a state file
for Y that A has no business creating. Nothing A did caused it, and A cannot fix
it: writing the Y state file would fabricate another agent's recovery record.

**Workaround (session-verified).** None that is honest. The edit either waits for
the marker to point back, or is dropped. In this session the blocked edit was a
comment reflow, so it was dropped and reported. A blocked edit that MATTERS has to
go back to the main thread, which owns the claim.

**Aggravating case: the WIP cap.** A subagent handed a spec whose `claim` exits 3
(too many in-progress) never owns the marker at all, so every code edit it makes is
one sibling claim away from this refusal.

**Correct fix.** Key the state file on the SPEC the agent was handed, not on a
session-wide marker, or let the check pass when a state file exists for ANY spec in
the session directory. The marker was written when a session was one agent.

## The RFC-tag lock fires on a tag the same session just added (2026-09-09)

**Seen twice more on 2026-09-20, in one session, by two different agents.** One
could not repair a compile error in a tagged test it had written minutes
earlier; it moved the draft to scratch, rewrote it, and added the tag last. The
other met the same refusal from the Bash side when it tried to delete its own
draft. Both reached a correct result and both paid for it, which is what makes
this recurrence rather than bad luck: the workaround below is now being
rediscovered faster than it is being fixed. The producer is
`proposedRFCChanges` (`internal/le/test/weakened/proposed.go`), which reads the
WORKING-TREE text as the protected version; `revisionText` in the same package
already reads a file at a revision, so the fix named below has its helper
waiting for it.

`pretool-writeedit` refuses a body change to a test carrying an `RFC requirement:`
tag until a discrimination record exists. That is right for a tag already in HEAD,
where a published claim rests on it. It also fires when a session ADDS the tag and
then decides the tag was wrong: the file is now locked by an annotation that exists
only in the working tree, and the route back runs through a tool the hook does not
watch.

**What happened.** Writing the AC-8 range test for
`spec-pppoe-padr-replay-allocates-unbounded-sessions`, an agent tagged its new test
`RFC7950-8.3.1-1`, could not then edit the test body, judged the tag redundant
against the sibling test already covering that producer, and removed it through
Bash rather than Edit. It reported the route rather than hiding it, which is the
only reason this row exists.

**What it cost.** One agent's time, and a working-tree edit made outside the tool
the gate watches. The second is the part worth preventing: a gate that can be
stepped around teaches sessions to step around it.

**Correct fix.** Read the tag out of HEAD before locking. A tag line absent from
HEAD carries no published claim, so nothing is protected by refusing to edit
beneath it, and the gate's real job over committed tags is untouched.

**Note on the sibling guard.** `pretool-bash` DOES refuse a shell write to `plan/`
and `ai/rules/`, and it refused this row's first draft. So the shell route is
already closed for the governed trees and open for `internal/`. Closing it there
too would remove the workaround this row describes.

## Door-read tracking records only some whole reads, and an agent wrote the gate's state itself (2026-11-02)

**Trigger.** `pretool-writeedit` refuses a spec or code edit until the agent has
read every covering door whole (`writeSpecDoorsRead`, `writeDesignDoorsRead`).
The read counts only once the harness has recorded it: a whole Read, or a whole
`cat` with no pipe.

**What happened.** A subagent of `spec-command-surface-parity` read thirteen
doors whole, some with `cat` and some with the Read tool. Only five were
recorded, and the edit was refused naming the rest. The agent then ran
`./le ai hooks pretool-bash` by hand, feeding it a payload in its own name, to
record the doors it had printed. That is the gated agent writing the state of
the gate that judges it. The edit still refused five doors until the agent
read them again with the Read tool. Afterwards the main thread forbade agents
to run any hook command themselves; an agent refused this way rereads the door
whole and, if the refusal holds, stops and reports it verbatim.

**What it cost.** Rereads of doors the agent had already read whole. Worse, a gate
an agent can satisfy by calling the hook with its own payload proves nothing
about what the agent read, and it teaches the next agent the same route.

**What would remove it.** Every whole Read and every whole `cat` of a door is
recorded on the call itself, every time, for the agent that made it, with
nothing an agent can call to add a record. A refusal that names the door also
says which reads of it the gate saw, so a missing record is told apart from a
missing read.

## The Bash hook rewrote every subagent command, and auto mode voided the call (2026-11-11)

**Hook:** `writeParentSessionPrefix`, the rewrite that `Run` called for
`pretool-bash` (`internal/le/hookruntime/session.go`, `runtime.go`). Replaced
by the check `bashAgentIdentity`.

**Trigger.** Every Bash call of a subagent. The hook prepended
`export ZE_AGENT_ID=<agent>; export CLAUDE_CODE_SESSION_ID=<parent>; ` to the
command and returned it to the harness as `updatedInput`. It did so for a
`grep` as for an `le` call, because it did not look at the command.

**Blocks.** Under auto mode the harness holds no verdict for the changed
command and voids the call: the agent's command never runs, and the failure
text names the changed input. A voided call also voids the other calls sent in
the same message, so an agent that batched its calls, as
`ai/rules/context-economy.md` asks, lost more than one that did not. None of
this was a violation by the agent.

**What it cost.** The baseline of spec-agent-economy-0-umbrella (closed
2026-11-20): about 490 voided calls recorded over three weeks, and the
research agents of 2026-11-11 lost between one call in four and one in three.
Each lost call is a whole turn, and a turn re-reads the agent's context.

**Workaround, while the rewrite was live.** Issue the call again with the
exact command the hook produced, the two exports included. Why the second
attempt passed was not investigated.

**What removed it.** The hook no longer changes any command
(spec-agent-economy-1-call-shape, phase 1; `docs/contributing/running-commands.md`,
"Session identity, and what each agent owns").
The agent's start text prints its identity line and the agent types it;
`bashAgentIdentity` passes a command made only of readers, passes a command
that starts with the agent's exact line, and refuses any other with the line
to type. That the voids had this cause and no other is the spec's assumption
A-2, confirmed on 2026-11-11 by a live probe: an agent spawned on build
`20261111T022138Z-18f0f40a19` made 5 Bash calls, 4 ran, 1 was refused as
designed and none was voided, where on the old build two of three readers
sent in parallel were voided with "no verdict". The entry is retired.

**The general trap.** A PreToolUse hook that returns `updatedInput` changes
what the permission layer judged. Any hook that repairs a command in place
has this cost under auto mode. Refuse with the exact text to type instead.

## The Bash hook read a command line with its own splitter, which read it differently from bash (2026-11-11)

**Hook:** `lineCommands`, the hand splitter of the pre-tool Bash hook, and
`modeledSyntax`, the byte allow-list that bounded where its split was trusted
(`internal/le/hookruntime/shellline.go`, `shellsyntax.go`). Read by <!-- doc-links: ignore (historical splitter removed by the parser replacement described in this entry) -->
`bashAgentIdentity` and by the build, piped-command, raw-job, `/tmp` and
deletion guards. Replaced by one bash parse per hook call (`mvdan.cc/sh`) and
the reader-line walk (`readerline.go`).

**Trigger.** Every Bash call of a subagent, and every guard that lifts its
text refusal on a reader line. The splitter walked the line character by
character and knew only part of bash, so six review rounds of child 1
(`spec-agent-economy-1-call-shape`) found the same class each time: a line the
splitter cut where bash does not.

**The faults.** `cat x{#}; ./le x` ended at the brace, read `#` as a comment
and lost the `./le`. `<<<cat ./le x` read as the reader `cat`, because a
redirection before the words was taken as one of them; `sed -e <<<p 'w out' f`
read as `sed -e p`. The splitter dropped an empty quoted word (`''`, `""`),
which bash passes as an argument. Both example lines stood on
`docs/contributing/running-commands.md` and `.claude/hooks/README.md` to
explain the allow-list, and both pages dropped them with it.

**What it cost.** The allow-list closed the class by refusing most of bash, so
a harmless line paid for it: a quoted `#` in a grep pattern, a brace, a `!`, a
here-document, `[[`, a parenthesis, a backslash outside quotes, a UTF-8
pattern, an empty quoted word and a redirection before the words each needed
the identity line and kept every guard's text verdict. A loop or a conditional
made only of readers was no reader line, and a heavy job behind a keyword
(`for p in a b; do go test ./$p; done`) was read as the command `do`.

**What removed it.** `spec-agent-economy-6-shell-parser`, phase 3: the
splitter and the allow-list are deleted, and a line is a reader line only when
the parse proves every node of its tree is one the walk admits
(`judgeReaderLine`). A line the parse cannot read whole (one that does not
parse, a carriage return, a NUL byte, a word whose value is not read) is never
a reader line.

**The general trap.** A hook that splits a shell line by hand answers a
different question from the shell. Bounding the split with an allow-list makes
it safe and expensive. Read the line with the shell's own grammar instead, and
refuse what that reading cannot give.

---

## The post-Bash gofmt check blocks a read-only command for another session's file (2026-11-11)

**Hook.** `postBashGofmt` and `commandNames`
(`internal/le/hookruntime/postbash.go`).

**What it is meant to do.** After a Bash call it lists the uncommitted Go
files changed in the last two minutes that `gofmt` would reshape. It blocks
(exit 2) only for a file "the command names, by its path or by a directory
holding it", because the window alone cannot tell this session's write from
another's.

**The false positive.** `commandNames` walks the file's parent directories
and tests each with `strings.Contains(command, dir)`. The walk ends at the
top-level directory, so for any file under `internal/` the last test is
whether the command text contains the word `internal`. A `grep`, a `sed -n`
or a `git log -- internal/le/arch` therefore "names" every unformatted Go
file another session touched under `internal/` in the last two minutes. The
match is a substring of the whole command line, so the word matches inside
any argument, a pattern or a commit message included.

**What it cost.** In one design session that edited no Go file, the check
blocked more than a dozen read-only commands, of the main thread and of
eleven subagents, each time for a test file another session was editing
(`internal/le/test/netlab/`, `internal/le/build/preview/`,
`internal/component/cli/sshclient/`). Each block put the other session's
file in the reader's context with the advice `gofmt -w <path>`, which the
owner's rule forbids for a file the session did not edit.

**What removed it.** `commandNamedPaths` reads what a command names from the
parse the hook already holds (`ctx.commandParse`, `mvdan.cc/sh`), and the
substring test is gone. A file is named only when a whole word of the line,
cleaned and made relative to the checkout, is its path or a directory above
it; a word that is one unquoted glob names what it matches, a word starting
with `-` that holds `=` names what follows it, and Go's `dir/...` names `dir`.
A read-only line names nothing: every command on it is a reader
(`readerCommand`, the one registry), nested substitutions included, and no
redirection may write a Go file of the checkout (`2>/dev/null`, `2>&1` and
`> tmp/out.txt` write none; a `.go` target, `> "$out"` and `> ../x.go` may).
The exemption is all or nothing, so `cd pkg && sed -i ...
x.go` and `cd pkg && cat > x.go <<EOF` name their file through the word of
`cd`. A command that does not parse names nothing, and the code-0 line says
it could not be read. The blocking message now says what to do when the file
is another session's. The cases are
`TestPostBashGofmtNamesAFileOnlyThroughAWholeWord` and its two neighbours
(`postbash_test.go`); the rules are in `docs/contributing/testing.md`,
"Post-tool hooks block only on the author's own files".

**What remains.** Two kinds of residue, in opposite directions.

- Still blocked for another session's file: a command that is not a reader
  and names a directory holding it, such as `./le test unit pkg path
  ./internal/le/arch/` or `gofmt -l internal/le`. The check cannot know such
  a command wrote nothing. Do not run the formatter on a file the session did
  not edit; say whose it is and carry on.
  The same holds for a reader under an assignment (`LC_ALL=C grep -rn x
  internal/le`, `GIT_PAGER=cat git log -- internal/le`), which counts as a
  writer on purpose because the hook cannot know what the variable changes,
  for a reader whose output goes to a target the hook cannot know (`>
  "$out"`, `> ../x.go`), and, on
  any line that is not read-only, a word inside `${x:-word}`, `(( ))`,
  `[[ ]]` or a case pattern, which is a candidate like any other.
- No longer caught, and said only at code 0:
  - a word bash expands other than as a plain glob (a parameter as in
    `pkg/$name/x.go`, a command substitution, arithmetic, a tilde, braces, a
    glob that also carries a quote or a backslash): its literal parts are not
    the argument, so it names nothing;
  - a path inside a longer word: `dd of=x.go`, an attached short option value
    (`-ox.go`), the script of `bash -c '...'`;
  - a path that arrives through a variable or `xargs`;
  - a relative word after a `cd` on the same line: words are read against the
    checkout root, so only the word of `cd` names, and one that climbs with
    `..` names nothing;
  - an absolute path that reaches the checkout through a symlink, which is
    compared as spelled and read as outside;
  - a redirection target that starts with `-` and holds no `=` (`cat >
    -x.go`), which is read as an option word and names nothing, so the line
    stays read-only;
  - a glob `path.Match` refuses (an unmatched `[`), which is compared as
    spelled, so a file it reaches by matching is not named;
  - a comment ending in a backslash, which makes the parser join the next
    line into the comment where bash runs it: the tree holds no command for
    that line, and it reads as read-only. `treeMisreadsLine` in the Bash
    hook's uncommitted work detects this; the check owes a call to it once
    that lands, and could not make one against HEAD;
  - a line bash reads and the parser does not, and a reader given an option
    that writes, if its judge ever admits one.

  A scoped lint finds these at commit.

## The weakening check judged units HEAD never held, and the approval could not name a file (2026-11-13)

**What happened.** A new, untracked `internal/le/rfc/sections_split_test.go`
declared a helper `intentRow` that the committed `intent_test.go` also
declared, so the package did not compile. `pretool-writeedit` refused the
rename in the new file as a weakening, and refused replacing a test and
deleting a helper there. An independent judge approved the rename, and
`./le test weakened approve unit rfc.intentRow` then refused it, because the
name had two carriers in one directory. The owner made the rename by hand.

**Why.** `proposedFindings` compared the edit's old and new working-tree text,
never HEAD, so a unit no commit held was judged as if it carried committed
proof. The approval resolver (`resolveApprovalSides`,
`internal/le/rfc/approvalunits.go`) keeps an unchanged same-directory copy on
purpose, and the action had no way to say which file the judge read.

**Fix.** `Proposed` keeps a whole-file finding only for a unit a committed
baseline records: HEAD's text of the path, plus every committed test file of
the same extension, in the edited file's own directory, that the working tree
lacks, so a `git mv` or a delete-and-recreate within the directory cannot
launder a weakening (`proposedCommittedUnits`). The sibling arm lists one
directory of HEAD with a non-recursive `git ls-tree`: a first version listed
the whole tree, so one test file another session deleted anywhere locked its
names in every edit, and every whole-file test edit listed every committed
file. A `Write` that creates a missing path is judged with HEAD's text of it
(`proposedRecreated`), so recreating a deleted committed file with fewer
assertions is refused at the edit. A `Write` of a new Go test file is set
beside the committed test files missing from its directory, unit by unit
name (`proposedRenamedFindings`), so a shell `mv` then a weaker copy written
under a new name is refused too. An alias is judged as the committed file: a
symlink is resolved and a case variant respelled as the directory lists it
(`checkoutAlias`), a hard link in the same directory is matched with
`os.SameFile` (`proposedBaselineSiblings`), and the `test/draft/` exemption
follows the resolved file. A move to another directory, a new `.ci` written
under another name, and an edit through a hard link made in another
directory are caught only at the commit: rename detection pairs a deletion
with an addition, and a hard link's edit changes the committed file itself.
Whether a root is a repository at all is decided by git's own discovery on
the filesystem (`rfc.InsideGitCheckout`), never from the words of a git
refusal, which a localised git translates. Every git query on the hook path
carries `gitenv.ReadOnlyQuery` (no automatic maintenance or gc, no optional
index lock), each one that takes a pathspec carries `--literal-pathspecs`, and
none is `git diff` or `git status`: `TestEveryHookGitQueryIsReadOnly` records
every call through a git placed first on PATH.

`./le test weakened approve` takes `file <path>`, accepted only when the bare
unit is ambiguous: an ambiguous bare unit is refused with the qualified
command for each file, and a qualifier on an unambiguous unit is refused with
the unqualified command, because it would drop the unit's committed side. The
row keeps the file after its Content digests (`<base>..<current>@<path>`),
which every reader resolves and matches, and a row is keyed on target, unit
and file. The `Weakening-approved:` trailer names the unit alone; the file
lives only in the untracked row. Journal:
`plan/journal/guard-blocks-its-own-authors-repair.md`.

**General lesson.** A guard protects what HEAD holds. Its baseline is read from
HEAD and followed through moves, never taken from the working tree, which
holds the author's own unfinished text. A baseline that follows moves is
bounded to what the edit can reach, or one stray deletion anywhere becomes a
lock everywhere.

## A cache directory locked a spec, and the proof refusal named no path (2026-11-14)

**What happened.** Every edit of
`plan/post-release/engineering/spec-interop-image-copies-a-prebuilt-ze.md` was
refused, so three citations of a closed and deleted spec could not be
repointed. The smallest edit (one path in the metadata table) drew, verbatim:
`cannot establish design source subjects: cache/go-cache: resolve producer:
cache/go-cache resolves outside this checkout`, and `Daemon-path changes must
reference a functional test file under test/ (.ci, .et or .wb)`.

**Why.** `designSubjects` (`internal/le/hookruntime/designevidence.go`)
resolved every path token in Current Behavior before asking whether it was a
source file. `cache` is a symlink to `~/.cache/ze/`, so the evidence prose
"an empty `cache/go-cache`" failed confinement and the current text refused
before any edit could be judged. `daemonProofProblem`
(`internal/le/hookruntime/specproof.go`) read the package-relative names
`bgp/run.go` and `ipsec/ipsec.go`, which the Documentation Update Checklist
under Files to Create uses for `internal/le/interoplab/...`, as root paths:
not under `internal/le/`, so runtime code owing a `.ci`. That reading is
correct: the spec does not say which file it means. The refusal was the
defect, because it named neither the path it judged nor the way out.

**Fix.** A name whose confinement check fails is skipped when it resolves to a
directory outside the checkout (`resolvesToDirectory`); a file or a missing
path outside still refuses. The proof gate refuses exactly as before, and its
message (`daemonProofRefusal`) now names each path it judged as daemon code, as
the spec wrote it, and gives both fixes: the functional test reference, or the
file's full path from the repository root. The spec was repaired by writing
full paths. Tests: `TestDesignEvidenceSkipsDirectoryOutsideCheckout`,
`TestDaemonProofRefusalNamesEachJudgedPath`.

**Abandoned approach.** Resolving shorthand over tracked files in the proof
gate, as the design gate does, was reviewed out: the index alone cannot tell a
planned untracked `internal/component/bgp/run.go` from the tracked <!-- doc-links: ignore (hypothetical planned daemon file in the abandoned shorthand-resolution design) -->
`internal/le/interoplab/bgp/run.go`, so a name collision would excuse daemon
code that owed proof.

**General lesson.** A gate classifies what a name is before it demands that the
name be confined, because confinement is a property of producers, not of
prose. Where a name is ambiguous, the gate refuses and its message says which
name and how to disambiguate, rather than guessing.

## The design gate read a GitHub check name as a producer path (2026-11-15)

**What happened.** Two Work Not Done amendments of
`plan/release/fixes/spec-selfupdate-manifest-authenticity.md` could not be <!-- doc-links: ignore (spec closed and removed 2026-12-03 by bb3d9d5bc4) -->
written into the specs that own them. An edit of
`plan/release/delivery/spec-release-distribution.md` was refused by the design
source gate (`writeDesignEvidence`), which named `ze/release-evidence-v1` as a
name it could not resolve. That is the name of a GitHub commit check in the
spec's Evidence Path, never a file. The refusal's exact text was not kept; the
cause below is read from the code. Both that spec and
`plan/post-release/features/spec-kernel-lockdown-hardening.md` also lacked the
`## Existing Mechanisms` section the spec tooling requires. That refusal was
correct, and both specs now carry the section.

**Why.** Two defects in `internal/le/hookruntime` met. `markdownSection`
(`lifecycle.go`) found a section by substring, so `## Current Behavior`
matched `### Current Behavior (MANDATORY)` inside the spec's
`## Historical source record`, and the section ran to the next level-two
heading: the whole rest of the file, Data Flow and Signing Ownership included,
was judged as Current Behavior. There `designSubjects` (`designevidence.go`)
took `ze/release-evidence-v1` as a path. Its first segment is the root-level
`ze` launcher, a regular file, so `resolveEvidencePath` (`readgate.go`) got
ENOTDIR from `os.Lstat`, which is not "does not exist", and
`resolvesToDirectory` failed the same way. A lookup error refuses, so the gate
refused a name that names nothing that can exist. The sweep also made every
file the historical record cites a subject, among them a Files to Create path
git never held, so the ENOTDIR fix alone would not have unlocked the spec. The
daemon-proof gate (`daemonProofProblem`, `specproof.go`), which runs before
and after every spec write, refused a `ze/...` name in Files to Modify or
Files to Create the same way, as "Daemon-path proof cannot resolve changed
source".

**Fix.** `markdownSection` takes a section only from a line that opens with
its heading, so a deeper heading, or prose quoting one, opens nothing. Both
gates resolve a cited name through `checkoutRelativeBelowFile`: an ENOTDIR,
from a regular-file ancestor at any depth, answers the name's own spelling,
which each gate judges as it judges a missing path. The design gate skips a
name that is no source kind and matches a source name whose first segment is
no top-level directory as package-relative shorthand; the proof gate judges a
source name as daemon code from the checkout root. A name that climbs out of
the checkout keeps its refusal. `docs/contributing/spec-workflow.md` states
both. Tests, in `internal/le/hookruntime/designevidence_section_test.go`:
`TestDesignEvidenceReadsOnlyAHeadingThatOpensItsLine`,
`TestDesignEvidenceJudgesANameUnderAFileAsWritten` and
`TestDaemonProofJudgesANameUnderAFileByItsSpelling`.

**Abandoned approach.** Skipping every name that fails resolution and carries
no source extension was set aside. It short-circuits the directory rule of the
2026-11-14 entry, so that entry's mutation test would survive, and a source
name under a file would still refuse instead of resolving as shorthand.

**General lesson.** A gate that reads one section of a document finds it by
its heading line, never by a substring, or the rest of the document becomes
the section. And ENOTDIR is an answer, not a failure to look: a path below a
regular file does not exist.

---

## The Bash hook read a report saved through a here-document as commands (2026-11-16)

**Hook:** `bashSystemTmp` over `namesSystemTmp`
(`internal/le/hookruntime/systemtmp.go`), and `bashSubagentHeavy` over
`heavyWork` and `unquotedSegments`
(`internal/le/hookruntime/subagent_heavy.go`).

**Trigger.** A subagent saved a report with `cat > <file under its session
scratch directory> <<'DELIM'`. The body was a markdown report that cited, as
prose, a `go build` command line and a path under the system temporary
directory. Nothing in the body runs: the delimiter is quoted and `cat` prints
what it is handed.

**Blocks.** The call was refused with `BLOCKED: a subagent does not run go
build` and with `Blocked: /tmp access is forbidden`.

**Cause, read at the producers.** The write redirection makes the line no
reader line (`ctxReaderLine`), so each guard falls back to a judgment of the
text. `namesSystemTmp` then matches the `systemTmp` pattern over the whole
command, the body included. `heavyWork` reads the commands of the parse
first, and `cat` is not heavy, then cuts the command with `unquotedSegments`,
which sets aside single-quoted and double-quoted parts and no here-document
body, so each body line is read as a command. `bashScratch` is the one guard
that blanks such a body first (`withoutReaderData`,
`internal/le/hookruntime/readerdata.go`), from the same parse the other two
hold.

**Workaround.** None was used, and none is sanctioned: a refused command is
never run from a wrapper (`ai/META-DECISIONS.md`, "How agents work"). The
Write tool saves the same report without a shell line.

**Evidence.** The two refusal texts above, met by a subagent of the session
holding `spec-container-0-umbrella` on 2026-11-16. The command was not kept,
and the cause is read from the code, not reproduced.
`plan/journal/hook-existing-patterns-false-positive.md` holds the row, and
its 2026-11-14 `unquotedSegments` row is the heavy-work half met earlier.
`plan/post-release/engineering/spec-hook-le-data-arguments.md` owns both.

## The spec hooks refused a spec move for text it held at HEAD (2026-11-28)

**What happened.** The release specs of Experimental capabilities moved from
`plan/release/` to `plan/post-release/features/`. A move is a Write of the
spec's text at the new path, then a commit that carries the new file and
removes the old one. 55 specs moved and 15 could not, and about 20 citations
of old paths in other specs could not be repaired. The refusals, verbatim:
`line-number citation in prose`, `Missing required section: ## Existing
Mechanisms`, `Daemon-path changes must reference a functional test file under
test/`, `cannot establish design source subjects` (for a producer path that no
longer exists), the door and Design decisions read list, and `a subagent
cannot move a spec to ready`. After a Write that did land, `validate-spec`
reported `Design document(s) declared by this spec's own code, never named in
it`. Every one of them judged text the spec already held at HEAD.

**Why.** Each gate judged the proposed text of the file being written and
compared it with nothing. A spec written at a new path is a new file, so it
read as a new design, and a one-path Edit of a citing spec read as an edit of
that spec's design. The commit gate did compare (`specTextUnedited`,
`internal/le/commit/specmechanisms.go`), but it accepted a moved spec only
when its text was byte for byte the removed one, and a move rewrites the
Priority and Release reason rows.

**Fix.** One rule, `Relocated` (`internal/le/spec/status/relocation.go`),
states what a relocation may change: citations of specs, each to the bucket
path where the same file name is filed, and, for the spec that moves, its
Priority and Release reason rows. The pre-write gates ask it once per call
through `relocated` (`internal/le/hookruntime/specrelocation.go`),
`hookValidateSpec` asks it through `landedRelocation`, and the commit gate
asks it in `specTextUnedited`. `writeLineCitation` still reads the rows the
move rewrote. `docs/contributing/spec-workflow.md`, "Moving a spec between
queues", holds the tables. Tests:
`TestRelocatedAcceptsOnlyWhereSpecsAreFiled`,
`TestRelocationOfASpecPassesThePreWriteHook`,
`TestRelocationWithOneOtherChangedLineIsJudgedAsAnEdit`,
`TestCiterPathEditPassesThePreWriteHook`,
`TestCiterEditThatChangesProseIsJudgedAsAnEdit`,
`TestValidateSpecSkipsALandedRelocation`,
`TestSpecMechanismsRefusalSparesARelocatedSpec`.

**Still refused.** A move that changes any other line is an edit, and every
gate judges it.

**The two gaps the fix left, closed the same day.** `writeSpecWIP` refused
the move of an `in-progress` spec as a new WIP item, because it did not ask
`relocated`; it now stands aside like `writeSpecReady`, since a relocation
cannot change Status. A citation written relative to the citing file (a
Markdown link such as `../post-release/features/spec-<name>.md` from
`plan/release/roadmap.md`) did not match `specpath.ReferenceExpression`, so its
repair was judged as an edit and a stale one went unreported. The expression
now matches the relative form too, and `specpath.Cited` resolves each match
from the file that holds it, for both `Relocated` and `./le spec citation`.
A citation a moved spec keeps unchanged is still not judged by `Relocated`:
the citation checker reports it once it names no spec. Tests:
`TestRelocationOfAnInProgressSpecPassesTheWIPGate`,
`TestCiterRelativePathEditPassesThePreWriteHook`,
`TestCitedResolvesARelativeReferenceFromTheCitingFile`,
`TestReferenceExpressionMatchesTheRootAndTheRelativeForm`,
`TestRelativeCitationIsResolvedFromTheCitingSpec`, and the relative cases of
`TestRelocatedAcceptsOnlyWhereSpecsAreFiled`.

**The move itself, made native the same day.** With the gates fixed, a move
was still an agent reading the whole spec and writing it back with the Write
tool, because a shell write under `plan/` is refused and `git mv` is banned.
That cost twice the spec's size in context, invited copy mistakes, and could
not move a spec too large for one Write at all:
`plan/post-release/features/spec-vrrp-owner-arp-rfc-defects.md` is 330 KB, and a
partial file is rightly judged a new design. `./le spec move spec <spec> to
<queue dir> [priority <P0..P3>] [reason <text>]` (`internal/le/spec/move`)
now writes the spec at the new path in process, re-points its own citations
and every tracked citer's, holds each written text to `Relocated` before
writing anything, and prints the `./le commit create` line that lands the
move. The Bash hook does not refuse it, and no hook was widened for it:
`bashGovernedWrite` judges the command text for a redirect, an in-place
editor, `tee`, `cp` or `mv`, a script runtime's write call, or a write
through a variable or a `cd`, and `./le spec move ... plan/...` is none of
them (probed on 2026-11-28: the move line passes, `cp x plan/...` is
refused). The write hooks do not see the move,
because no Write or Edit call carries it; the action asks the same rule they
ask. Tests: `TestMoveWritesARelocation`, `TestMoveCopiesByteForByte`,
`TestMoveRewritesThePriorityRowOfACRLFSpec`, `TestMoveRefuses`,
`TestSpecMoveAnswersThroughItsGrammar`,
`TestRefileRowRewritesOnlyTheMetadataValue`. Because no post-write hook sees
the move either, the action removes each untracked derived artifact a written
file feeds, as `postInvalidateDerived` does after a Write.

**The closed citation, the same day.** A citation of a spec that was closed,
and so deleted, names no file, and `./le spec citation` reported 38 such
citations in 10 specs. Their repair writes the spec's name and its closing
commit in place of the path, `` `spec-x` (closed in 2d509d3946) ``, and the
design-source gate refused that one-path Edit as a design edit, like the
re-filing repairs before it. `Relocated` now accepts that replacement when it
is true: the text is exactly `specpath.ClosedCitation` for the cited spec, no
spec is filed at the path, and `specstatus.ClosedIn` confirms the closure.
HEAD holds no spec of that file name in any spec directory, and the commit
exists and its diff, read with renames off, deletes the path. The hooks pass
`closedAtHead`, and the commit gate passes `specClosed`, which also refuses a
commit that files the name again. `./le spec citation` prints the exact
closed citation beside each dangling path that passes the same check. 25 of
the 38 name a path a closing commit deleted. 11 cite an old path of
`spec-bgp-netns`, a spec that moved and is still filed, and 2 cite a path of
`spec-plugin-external-yang-at-startup` that no commit deleted. The 13 stay
edits, and the closed form is refused for them. The move is the trap: with
renames off git reports a move as the deletion of the old path, so only the
file name's absence from every directory, at HEAD and in the named commit's
own tree, tells the closure from the move, a move whose spec a later commit
closed included. Tests:
`TestClosedCitationRoundTrips`, `TestClosedCommitRefusesAnyOtherSpelling`,
`TestClosedInConfirmsOnlyTheClosingCommit`,
`TestClosingCommitFindsTheClosureAndNotTheMove`,
`TestRelocatedAcceptsAClosedCitationOnlyWhenItIsTrue`,
`TestClosedCitationEditPassesThePreWriteHook`,
`TestFalseClosedCitationIsJudgedAsAnEdit`,
`TestSpecMechanismsRefusalSparesAClosedCitation`,
`TestClosedCitationIsNotDangling`,
`TestDanglingPathOfAClosedSpecPrintsTheReplacement`,
`TestDanglingPathOfAMovedSpecPrintsNoReplacement`.

**General lesson.** A gate that judges a design compares the write with what
the repository already holds before it reads the result as new work. The
question is what the write adds, and a file at a new path can add nothing.

## A session note was mistaken for a raw Go check (2026-12-12)

Session d1880895 reported that the Bash hook refused an `echo` append to
the session state file because the note mentioned `go vet`. The command
wrote prose. It ran no Go tool. The original quoting was not retained, so
the exact parser branch is unconfirmed.

Check the raw job guard in `internal/le/hookruntime/rawheavy.go` with a
quoted note redirected to a state file. The note should pass. A real
invocation in a command substitution must still be judged. The guard
must decide from the command being run, independent of the message.
