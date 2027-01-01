# Committing

`./le commit create` is the only staging and commit route in this repository.
It writes a message file and an executable script; you run the script. There is
no hand-written fallback.

What you OWE around a commit is `ai/rules/git-safety.md`. This page is how the
command works.

## Why one command owns it

Several sessions share this checkout, so they share one git index and one
working tree. A loose `git add` followed by a `git commit` therefore carries
whatever another session staged in between, and `git add` reads the working
tree, so it also carries whatever another session wrote into a file your commit
names.

The generated script answers both. It commits from an index of its OWN, seeded
from HEAD when the script runs, so the commit's population is exactly the paths
the block names. And it commits the blob each path held when `create` READ it,
so an edit that arrives afterwards stays in the working tree for whoever wrote
it to commit under their own subject.

Neither property depends on you noticing anything. Eight rows in
`plan/journal/concurrent-session-corruption.md` are one session's unfinished
work published under another session's message, and the last of them happened
to an author who had been warned about those exact files minutes beforehand.

## The keywords

`./le commit create` takes keywords, not flags. Every one takes a value except
the switches `append`, `replace` and `dry-run`. `./le commit create --help`
prints the same table from the grammar the command reads.

A value never begins with a dash (`ai/rules/cli.md`): `body "- item"` is
refused, because `- item` stands where a value goes and reads as an option.
Write a bullet as `body "* item"`, or put a word before the dash, as in
`body "Changes: - item"`.

| Keyword | Repeats | Meaning |
|---------|---------|---------|
| `subject` | no | The one-line commit subject. At most 72 characters, and a longer one is refused with the count and the overage |
| `body` | yes | One body chunk, wrapped to 72 characters without breaking a word, each emitted line keeping its input line's indent. A single word longer than the line with its indent (a URL, a path, a hash) is accepted and takes a line of its own; a line of several words still wraps. Fixture approval records beginning `Test-judge: ` remain whole physical lines so the approval reader can count them. Two chunks run together, so a paragraph break is an empty `body ""` between them |
| `body-file` | no | A file whose text is the whole body, read from the working directory. Each of its lines is wrapped and judged as a `body` chunk's lines are, and a blank line is a paragraph break. Write the file with the Write tool when the body's prose names an environment-changing word (`export`, `env`, `unset`) or quotes a heavy command (`go build ./...`): typed inline, that text is a shell word of the Bash call, and the Bash hook refuses the call as if it ran. Refused beside `body`, and for a file that is missing or holds no text, each refusal naming the fix |
| `file` | yes | One explicit file to stage. Never a directory |
| `file-list` | yes | A file holding one path to stage per line. Blank lines and `#` comments are skipped |
| `hunks` | yes | Two values, `hunks <path> <patch-file>`: commit HEAD's blob of `<path>` with only the hunks in `<patch-file>` applied, and leave the working-tree file as it is. See "Committing some hunks of a shared file" below. Refused with `attest`, and for a path also named by `file` or by `hunks` twice |
| `remove` | yes | One tracked file to delete, named exactly: a directory or a glob is refused at create time, because the script removes one index entry by its literal name. The commit removes it from Git, then the script deletes the working-tree copy when that copy is what the commit removed. Leave the file in place: no `rm` beforehand |
| `remove-list` | yes | A file holding one tracked path to delete per line, each handled as `remove` handles one |
| `rfc-approval` | yes | Two values, `rfc-approval <revision> <unit>`: publish the judge's pending approval of that exact historical change and canonical unit. Revisions resolve once. Missing, replayed and ambiguous same-unit selections refuse |
| `replace` | no | Start a fresh script. Use it for the first commit of a session |
| `dry-run` | no | Print the message and the script it would write, and write neither |
| `append` | no | Add another commit block to a script that already exists. A script an older `./le` prepared, whose blocks do not record the commits they publish, is refused: prepare a fresh one with `replace` |
| `script` | no | The script to append to. `create` with no `script` always gets a distinct path |
| `session` | no | The eight-hex commit namespace. `./le commit session` creates or reuses this harness session's |
| `tag` | no | The block tag inside the script |
| `attest` | no | Two values: a commit and the owner's words, `attest <commit> "<owner words>"`. Prepares an EMPTY commit (its parent's tree) whose message carries `Owner-attested: <stable patch-id>: <owner words>`, which answers every person act the named commit owes. Takes no `file` or `remove`: an attestation that changed the tree would carry code the owner never judged. Takes no `no-test`, `no-compile`, `review-override`, `rfc-change-ok` or `ledger-carried` either: each acts on a commit that changes files, and an attestation changes none and runs no gate, so the value would be recorded nowhere. The refusal is derived from the create grammar (`createParameters`) and its policy (`createPolicy`), so a keyword added to the grammar is refused with `attest` until its policy declares it allowed. Refused for a commit already on the upstream, one not on this branch, and one carrying no owed trailer |
| `ledger-carried` | yes | Only on the ledger-deletion commit (`remove` paths, no `file`): `"<sha> <gate key>: <reason>"`, the gate key `review-override` or `rfc-change-ok`. Writes one `Ledger-carried:` trailer. A row on a commit already on the upstream carries no patch-id and is audit only; a row on an unpushed commit carries that commit's stable patch-id, computed here and never given, and holds the push until it is answered |
| `no-test` | no | The reason a commit carries no test evidence |
| `no-news` | no | The reason a spec closure, or a commit outside a spec that changes a command or a setting, carries no news fragment: `no-news "tooling: no operator-visible change"`. It names each YANG module and Go package whose settings or commands changed. A closure gives it on commit B, the commit that removes the spec. It writes the `No-news: <reason>` trailer just before `Spec-work:`. Outside the Ze checkout it records nothing. "What the command refuses" names the fragment owed otherwise |
| `no-compile` | no | The reason the commit is prepared without the scoped compile of the packages it reaches: `no-compile "the gate is what this commit repairs"`. The report prints `compile=SKIPPED (no-compile: <reason>)`, and the lint report still runs. It exists for a defect of that gate, which would otherwise refuse its own repair; a break the gate found is fixed by carrying the missing file. "What the command refuses" describes the compile |
| `handover-retired` | no | Why a handover tied to an open spec or set is retired because every item in it has already landed or moved into its owning spec: `handover-retired "<reason>"`. Writes a `Handover-retired: <reason>` trailer before `Spec-work:`. Refused when no handover or no held handover is removed, when the reason spans lines, with `attest`, outside the Ze checkout, or when a holding set's state is `cannot tell` |
| `decision-change` | no | Thomas's words, `decision-change "<what he said>"`, for a commit that changes or removes a row of a page's `## Design decisions` section outside a spec. Admitted only from his terminal, as `attest` is. The decision-row check then accepts the change, and the message carries one `Decision-changed: <page>: <his words>` trailer per page whose rows changed. Refused when the commit changes no decision row, when the words span lines, with `attest`, and outside the Ze checkout |
| `rfc-change-ok` | no | The reason a commit changes an RFC-tagged test unit the owner has not approved yet. Instead of refusing, the message carries one `RFC-approval-owed: <package>.<TestName>: <reason>` trailer per unapproved unit, and the push derivation holds the push until the owner answers |
<!-- source: internal/le/commit/actions.go -- createParameters, createPolicy -->
<!-- source: internal/le/commit/prepare.go -- refuseAttestAdmission -->

Issuing an `attest` or a `decision-change` requires the owner's interactive
terminal on both stdin and stdout, including for `dry-run`. A pipe or an
unanswered terminal check refuses before a session directory, message or
script is written, and the refusal prints the whole line for Thomas to run.
Reading an existing `Owner-attested:` or `Decision-changed:` trailer remains
noninteractive.
<!-- source: internal/le/commit/prepare.go -- Create -->
<!-- source: internal/le/commit/authorization.go -- requireOwnerTerminal, ownerRetryArguments -->
<!-- source: internal/le/commit/designapproval.go -- decisionChangedTrailers -->

`Message` in `internal/le/commit/input.go` enforces the subject limit and the
body wrap (`wrapBody`), and appends one `RFC-approved: <package>.<TestName>: <reason>`
trailer line, never wrapped, for each `ze-test-judge` approval the commit uses. The
approval is written once, by `./le rfc approve unit <package>.<TestName> reason
"<the judge's verdict>"`, into `tmp/commit-rfc-approved-<session>.md`; the
generated script drops the used rows from that file after `git commit`
succeeds, so the trailer in the commit is the only record
(`docs/contributing/rfc-implementation-guide.md`).
<!-- source: internal/le/commit/input.go -- Message, wrapBody -->

An approval-only publication names `rfc-approval` without files and uses the same
private-index publication route without changing the tree. It cannot combine
`attest`, `no-test`, `review-override` or `rfc-change-ok`. Selected targeted rows
carry their original judge reason as `RFC-approved: <unit>: <reason>` and a
same-carrier `RFC-approved-for: <fullSHA> <unit>` companion. Unselected rows stay
pending. Preparation and failed publication prune nothing; only successful
publication prunes the exact selected target rows.
Every CAS attempt checks the actual parent's reachable history for an already
published exact target/unit binding, so two independently prepared scripts cannot
spend one approval twice.

A judge-approved test weakening is carried the same way, after the RFC
approvals: one `Weakening-approved: <package>.<TestName>: <the judge's verdict>`
line per weakened test, never wrapped. `./le test weakened approve unit
<package>.<TestName> reason "<the judge's verdict>"` writes the approval into
`tmp/commit-weakening-approved-<session>.md`, and the script drops each used row
after `git commit` succeeds (`docs/contributing/testing.md`, "When a test must be
weakened"). A weakening no approval names refuses the commit, and no keyword
admits it.

Before every publication attempt, the script checks the exact ordinary RFC and
weakening verdict lines it captured against its actual parent's history. An
earlier block of the same script spends a verdict just like any other commit;
pruning its pending row does not renew it. This read-only check issues no
approval and does not reread pending rows as authority. Refusal leaves the
unpublished block's message and unrelated pending approvals intact.
The native read-only consumer is `./le commit approval parent <fullSHA>
verdict "<whole verdict line>"`; `verdict` repeats when the block selected
several ordinary approvals.

Approval upserts and post-publication cleanup share a process lock on a stable
sidecar and replace the ledger through a unique sibling file. A failed staged
write leaves earlier rows intact. Cleanup removes only the exact captured
whole rows, so a renewed verdict for the same unit survives. Missing ledgers
stay missing, and preparation or failed publication consumes no row.
The generated script calls `./le commit approval clean kind <rfc|weakening>
session <eight-hex namespace> row "<exact consumed ledger row>"`; `row` repeats
for each consumed row. The source kind and approval namespace are captured
during preparation and never inferred from the script's runtime session.
Using the default HEAD launcher avoids a synchronous working-tree `go build` on
every approval-bearing commit and keeps cleanup independent of unrelated peers'
uncommitted edits. A failed cleanup leaves its pending rows available for the
same native command. The cleanup runs after the shared-index repair, as the
block's last step ("What the generated script contains", step 10): its failure
never leaves the shared index behind HEAD, and it is reported with the landed
commit's SHA and the command that drops the rows once the cause is fixed.
<!-- source: internal/le/commit/approval_actions.go -- approvalTable, answerApprovalClean, approvalCleanCommand -->
<!-- source: internal/le/rfc/approval_storage.go -- withApprovalLedgerLock, PruneApprovals -->
<!-- source: internal/le/commit/script.go -- renderPublish, renderEmptyPublish -->
<!-- source: internal/le/commit/prepare.go -- checkSourceGates, mergeRFCApprovals -->

A live weakening or RFC approval also enters the message when its existing
selected test unit changed without a structural finding, including a comment-only
edit. This selection tries weakening approvals first, then RFC approvals. An RFC
row selected here and by the RFC behavior gate produces one trailer and is
removed once. An edit to `//` comments in Go, or to whole-line `#` comments in
`.ci`, `.et` and `.py` files, that keeps every requirement tag ID leaves the RFC
behavior fingerprints unchanged, so only this selection carries its row. An
edit to a Go `/* */` comment or a trailing `#` comment, or one that drops or
renames a tag ID, is an RFC change. Either way the row is spent: a later change
to the same unit carries a verdict only through a fresh judge row, and needs
one when it weakens the unit or changes its RFC behavior.
An unchanged unit, an excluded hunk or another session's approval contributes
nothing. Preparation keeps the row. The successful script removes it, and a
verdict already carried by a commit cannot be used again. A new test function
or an entirely new test file does not spend a semantic approval.

A changed existing unit that no live row claims, while an unlanded row naming
it is stale (the unit changed after the verdict), refuses preparation. The
refusal names the unit and the stale reason, and gives the fix: run
`ze-test-judge` again and record a fresh row with the approve command it
prints, or remove the stale row. A row a landed commit already carried stays
silent.

A helper is a function in a `_test.go` file that is not a `Test`, `Fuzz` or
`Benchmark` unit, `TestMain` included. A weakening the detector finds inside
a helper stays the helper's own finding and needs the helper's own row
(`<package>.<helperName>`), whose content digests make it stale once the
helper changes again. A changed, added or removed helper also makes every
existing test that calls it, in a file the commit carries, a changed unit: its
live row is spent and a stale row refuses. The call rule is by name, over the
committed side of the `_test.go` files of the same directory: the test names
the helper as a call or a function value, never after a selector's dot,
directly or through other package-level helpers. A file the commit does not
carry is read at the anchor and skipped when it does not parse there; a file
the commit carries that does not parse refuses. A helper no test calls keeps
its finding.
<!-- source: internal/le/test/weakened/helpers.go -- attributeHelpers, callingTests, packageUnits -->
<!-- source: internal/le/test/weakened/testweakened.go -- Check, staleRowProblem -->

Go units end at their matching body brace, including one-line functions. Adding
a separator or another declaration cannot spend an unchanged unit's approval.
Valid bodyless declarations end at their signature and do not hide later tests.
If an existing unit's boundary is incomplete, preparation refuses to guess it.
<!-- source: internal/le/test/weakened/testweakened.go -- Check, comparePath, claimFinding -->
<!-- source: internal/le/commit/script.go -- renderApprovalPrune -->

Each admission the gates grant is recorded the same way, as one trailer line
after the approvals (`Prepared.Trailers`):

| Admission | Trailer | Read by the push derivation |
|-----------|---------|-----------------------------|
| `review-override "<reason>"` on a closure with no clean review | `Review-owed: <spec stem>: <reason>` | yes, until a clean review, a recorded Review Gate or the owner's attestation answers it |
| `rfc-change-ok "<reason>"` | `RFC-approval-owed: <package>.<TestName>: <reason>`, one per unit | yes, until a unique same-carrier `RFC-approved:` plus `RFC-approved-for: <fullSHA> <unit>` binds the verdict to that exact change, or the owner's attestation answers it. An unbound `RFC-approved:` answers only its own carrier |
| Automatic when a selected summary adds or rewords `{linux-limit: LL-ID; reason}` | `Linux-limit-owed: <RID>: <LL-id>`, one per changed annotation | yes, until the owner's attestation of that commit; an RFC approval or review does not answer it |

`Decision-changed: <page>: <his words>` records Thomas's change of a design
decision. `Create` writes it from `decision-change` after the change-set
checks, one per page, before `No-news:` and `Spec-work:`. The push derivation
owes nothing for it (`OwesNothing`), and a hand-written one is refused like any
declared key.

`Design-approved: <spec stem> <design digest>: judged <date> "<the judge's
sentence>"` carries the independent `ze-design-judge` approval of a spec's
design into history, so a worktree and the other machine see it where the local
records under `tmp/spec-design/` do not reach. `Create` writes one, with no
keyword, for each spec the commit carries whose text, as the commit carries it,
matches the digest the judge approved and passes `./le spec design check`,
when no commit reachable from HEAD already carries that stem and digest
(`designApprovedTrailers`, `specdesign.OwedApprovalTrailer`). Thomas runs
nothing for it.

An approval of the same digest that Thomas recorded himself comes before the
judge's, and the value then takes one of two other forms:

| Local record | The value after `<spec stem> <digest>: ` |
|--------------|------------------------------------------|
| `./le spec design approve`, from his terminal, which no spec needs | `<date> <his words>` |
| `./le spec design carry` (`docs/contributing/spec-workflow.md`, "An approval carries over to his own decisions") | `carried <approved digest> <date carried> judge "<the judge's sentence>" approved <date> <his words>` |

History also holds lines whose value is `away <from>..<until>`, from when only
a judged fix spec could start while he was away. The lookup still reads them
(`docs/contributing/spec-workflow.md`, "While Thomas is away").

A removed spec carries no text, so a closure writes
none. The line closes the message after `Decision-changed:` and before
`No-news:`; the push derivation owes nothing for it (`OwesNothing`), and a
hand-written one is refused like any declared key. `./le spec claim` and the
ready-edit hook read it back through the same lookup
(`docs/contributing/spec-workflow.md`).
<!-- source: internal/le/commit/designapproval.go -- designApprovedTrailers -->
<!-- source: internal/le/spec/design/admission.go -- OwedApprovalTrailer -->
<!-- source: internal/le/spec/design/approval.go -- FormatApprovalTrailer, DesignApprovedTrailer -->

Two trailers record a fact rather than an admission. A commit whose
`no-news "<reason>"` is accepted carries `No-news: <reason>`, which `Create` writes from
`newsFragmentRefusal`'s answer directly before `Spec-work:`. The push
derivation owes nothing for it (`OwesNothing` in `declaredTrailers`), and a
hand-written `No-news:` line is refused like any declared key.

The other is the attribution. A native commit that
changes files, prepared while the session claims a spec (`./le spec claim`, or
the parent's claim for an agent that claimed none), ends with
`Spec-work: <spec stem>`. The action layer reads the claim through
`spec.ClaimedSpec`, keyed by the harness session and agent as the marker is,
and an unreadable claim refuses the commit rather than attributing nothing. An
attestation, a commit with no claim, and a commit outside the Ze checkout carry
none. The push derivation reads the line and owes nothing for it
(`OwesNothing` in `declaredTrailers`), so it never holds a push. A spec
closure reads it: the review artifact must cover every code file of every
commit carrying the closed spec's `Spec-work:` line, matched as a whole line,
plus the earlier blocks of the closure's own script (commit A, not yet
landed), plus the closure commit itself
(`docs/contributing/spec-workflow.md`, "What each closure gate reads"). A
commit made before the trailer existed carries none and is not searched for.
<!-- source: internal/le/commit/actions.go -- createAdmitted, declaredTrailers -->
<!-- source: internal/le/commit/review.go -- SpecWorkPopulation, scriptPaths -->

An admission no gate used records nothing. A reason spanning lines is refused,
because a trailer is one line. `Message` refuses a subject or a body line that
starts with any declared trailer key (`declaredTrailers` in
`internal/le/commit/actions.go`, which also lists `Owner-attested:`,
`Ledger-carried:`, `No-news:`, `Spec-work:`, `Decision-changed:` and
`Design-approved:`), naming the line and the one route that writes it: a
trailer is a record the derivation reads back, never the author's prose.

Linux-limit approval needs no admission keyword. `create` compares the selected
summary blobs with its recorded HEAD through the RFC summary parser and writes
the obligation automatically. An unchanged annotation in an edited summary owes
nothing; a new annotation, a different register ID or a reworded reason owes
the owner's approval. Removing the annotation creates no new obligation.
Whole-file snapshots and `hunks` selections are judged from the same immutable
blobs the script commits, not the shared index or unselected working-tree text.
Before parsing, `create` checks the Git modes of every `standards/rfc/short/*.md` entry
the prospective commit retains, including untouched summaries from recorded
HEAD. Each must be a regular file (executable files are regular too), and its
`standards`, `standards/rfc` and `standards/rfc/short` ancestors must be Git trees, not links or other files.
A link at any ancestor or at a summary is refused even when only its target
was selected: following it would let an annotation change outside the approval
selector. Remove the linked entry explicitly; a replacement summary must be a
regular file under real directories. Selected descendants establish their
prospective tree ancestors without consulting checkout modes. A regular
replacement owes approval for every Linux-limit annotation it carries; the
old link's text is not an approved summary baseline. Unselected checkout and
shared-index modes do not change this judgement.
The commit can land before approval, but its push waits. After the owner
approves the instance, prepare an empty attestation with
`./le commit create subject "<subject>" attest <commit> "<owner words>"`.
The attestation must be in the range the push publishes; one after the selected
push target cannot answer that push.
<!-- source: internal/le/commit/linux_limit.go -- linuxLimitTrailers, linuxLimitHead -->
<!-- source: internal/le/commit/owed_trailers.go -- readPersonActs, answering.answered -->

No admission exists for a red. A red prevents a release, never a commit
(`ai/META-DECISIONS.md`, "Ze is pre-release"), so `create` reads no failure
index and refuses nothing a test, lint, a structural check or a generated-file
check found, whether or not the commit caused it. Name each red you know of in
the body; it is owed at the release check.
<!-- source: internal/le/commit/actions.go -- createParameters -->

Lint is reported, never refused. `create` lints the packages the commit adds
Go lines to and prints every finding on a line the commit adds on its `lint=`
line ("The lint report", below), and `./le commit push` prints the same report
for the range it publishes ("Pushing"). Neither refuses anything for a
finding, nor for a lint that could not run: a finding is simple to fix, so
the author fixes it before asking for the push, and GitHub CI's lint stage
never meets it.
<!-- source: internal/le/commit/lintgate.go -- lintChange, LintState.label -->

The scoped compile ("What the command refuses", `compileRefusal`) is not a red
check, and `no-compile` is not an admission for a red. A red is a failure the
tree already holds, and the compile never refuses one: a package that did not
compile before the commit is reported and the commit is prepared. It refuses
only a package the commit itself stops compiling, which judges what the commit
adds, as the weakening and journal gates do.
<!-- source: internal/le/commit/compilegate.go -- compileRefusal -->

## Committing some hunks of a shared file

Sessions share one checkout and routinely edit the same files. When the affected
code compiles, commit the whole changed files with `file`, including the
dependencies the selected snapshot needs. Acknowledge carried concurrent changes
in the body. Do not wait for sole authorship or use hunk selection merely to
separate authors.

Use `hunks` only when a genuinely separate change cannot land in the same coherent
chunk. For example, another change in the file may require unfinished source
elsewhere. Leave every session's edits in the working tree and select the coherent
change in a private patch:

```bash
dir=$(./le session scratch ensure)
git diff -- internal/le/commit/prepare.go > "$dir/prepare.patch"
# Keep only the independently coherent change in this patch, then:
./le commit create subject "<subject>" file <your other files> \
  hunks internal/le/commit/prepare.go "$dir/prepare.patch"
```

`create` reads HEAD once, before it takes any content, and applies the patch to
that HEAD's blob in a private index with `git apply --cached`. The working tree
and the shared index are never written. That HEAD is the block's recorded
`PreparedHead`, so the script's existing check refuses the commit when a peer
changed the path after the blob was built. The blob is in the object database
from then on, and the script commits its `git ls-files -s` line as it commits a
`file` snapshot.

The patch is refused, naming the path and the fix, when it is empty, does not
apply to HEAD's blob, changes binary content (commit it whole with `file`),
changes nothing, changes another path as well, or deletes the path (use
`remove`). A hunk with no context line on a side where the file goes on, as
`git diff -U0` writes, is refused too, because `git apply` anchors a hunk with
no trailing context at the end of the file: save the patch with git's default
context. Git paths are read and written NUL-delimited. Spaces, quotes,
backslashes, non-ASCII and leading or trailing spaces retain their exact
identity; NUL, tab, carriage return and newline are refused. A `hunks` path is
validated with the `file` and `remove` paths, before the session directory or
anything else is written, so a refused path records nothing under `tmp/`.
<!-- source: internal/le/commit/hunks_select.go -- normalizeHunkPaths -->

A selected path whose entry is not a `git ls-files -s` line for that path is an
error at every gate that reads it, never a fall back to the working-tree file,
which holds hunks the commit does not carry. `no-test` does not waive it, and
a test file selected that way does not count as the commit's test: the
test-coverage gate reads it first.

These gates judge the selected blob, never the working-tree file, because each
reads a hunks path through `hunks.Selection.Read`: the weakening gate and the
prospective index it renames from, the RFC-tagged change gate, the automatic
Linux-limit approval obligation, the test-coverage gate, the journal shape check
and the owned-row guard (an owner entry or an open row that only the working tree
holds counts as absent), the spec-closure sides, and the review pin.

The review pin compares like with like. Record the review of a hunks code file
with the same pair, `./le spec review record spec <stem> verdict clean rounds
<n> hunks <path> <patch-file>`, which pins HEAD's blob with the patch applied.
A pin taken over the working-tree file is stale, and a hunks path the artifact
does not pin is unreviewed. Either way no review saw the content the commit
carries, and the only fix is a new review of that content. The refusal says
so, and names the verb the reviewer records the new verdict with as its usage
shape, this commit's stem and each stale or unreviewed hunks path with its
patch filled in, the reviewer's own words left as `...`:

```
./le spec review record spec <stem> ... hunks <path> <patch-file>
```

A record replaces the artifact rather than adding to it
(`internal/le/spec/review.go`, `recordReview`), so the new record names every
code file the commit carries, not only the paths the refusal named: each hunks
path with `hunks <path> <patch-file>` and every other one with `file <path>`.
A path the record leaves out is unreviewed at the next `./le commit create`.
Which paths count as code is `IsReviewCode`'s answer, the one list both the
recorder's check and this gate read. Markdown is never pinned, so a spec edited
under `plan/` after the review neither needs a pin nor makes one stale
(`docs/contributing/spec-workflow.md`, "What each closure gate reads").
<!-- source: internal/le/spec/review.go -- recordReview, IsReviewCode -->
<!-- source: internal/le/commit/review.go -- hunksReviewRefusal -->

The refusal prints no command that pins anything by itself. A printed re-pin
command was tried and removed: whatever it carried, pasting it vouched for
content no reviewer had read, which cleared the gate's own refusal.

Whole-file snapshots and hunk blobs are captured before content gates. Every
content gate reads those immutable blobs. The closure review reads one
prospective tree built from the recorded HEAD, earlier script blocks in order,
the current snapshots and hunks, then removals; historical `Spec-work` paths
never read unrelated concurrent checkout bytes.

The comparison baseline is the same retained tree after earlier blocks, not
necessarily a commit object. A readable tree with no such path is a known
absence; a missing revision or blob is an unreadable baseline and refuses
preparation, never a reason to treat an existing file as newly added.

The generated review check receives the originating artifact path and the actual
proposed tree inside every compare-and-swap attempt, including retries. It checks
hunks, modes and removals as well as whole-file content. An unavailable blob
refuses publication. Only the drift note leaves hunk paths out, because their
working-tree content differs intentionally. Verification is reported stale for
hunks because its manifest hashes working-tree files.

After the commit lands, the script's shared-index repair
(`renderSharedIndexRepair`) writes HEAD's entry for every named path, hunks
paths included, into the shared index, so the other session's hunks show as
unstaged changes against the new commit. The packages the commit reaches were
compiled when it was prepared, on HEAD plus the patch, as for any commit
(`compileRefusal`, "What the command refuses"), and the whole tree it holds is
compiled by CI's verify run on the pushed commit.
<!-- source: internal/le/commit/hunks/hunks.go -- Apply, Selection -->
<!-- source: internal/le/commit/hunks_select.go -- selectHunks -->
<!-- source: internal/le/commit/review.go -- hunksReviewRefusal -->
<!-- source: internal/le/commit/prepare.go -- Create, checkVerificationGates -->
<!-- source: internal/le/commit/review.go -- closureStemSelected, checkReviewSelected -->
<!-- source: internal/le/spec/review.go -- recordedFile, ReviewFile -->
<!-- source: internal/le/commit/script.go -- renderSharedIndexRepair -->

## What the command refuses

A refusal's exit code says which kind it is. `create`, `message` and `session`
answer 2 when they refuse the keywords the line gave (`append` with `replace`,
no file named, a malformed session id, a subject the message rules refuse), 3
when the operation could not run (no HEAD to prepare against, a file a gate
must read is unreadable, the checkout is not found), and 1 when it ran and a
gate or git refused it. `check` answers 1 for a review that is not
clean. The generated script runs under `set -e`, so any non-zero code stops it.

<!-- source: internal/le/commit/exitcode.go -- exitCodeOf, refusedKeywords, couldNotRun -->
<!-- source: internal/le/commit/actions.go -- prepareCreate, createAdmitted, answerSession, answerReviewCheck -->

`normalizePath` and `validateAddPath` (`internal/le/commit/input.go`) refuse a
path before the script is written:

- A path outside the repository, or a `..` component.
- Anything under `.git/`.
- A root agent instruction file: the generated `AGENTS.md`, and `CLAUDE.md`, which must not exist.
- A path `git check-ignore` matches. The index is consulted, so a TRACKED file
  that matches an ignore pattern is committable: git already carries it, and the
  pattern governs what is added under that path next.
- A path that does not exist. Use `remove` for a tracked deletion. For a
  relocation, write the destination and leave the source in place; name the old
  path with `remove` and the new one with `file`, because `git mv` stages.
  The same spec filename carried into a different category is a relocation,
  not closure, including migration from the old root, `immediate`,
  `pre-release`, or `to-review` layout into the current categories.
  A changed filename is a rename, not closure, only when exactly one added
  spec absent at HEAD has text equal to the old spec at HEAD with every
  occurrence of the old stem replaced by the new stem. Pairing is one to one.
  Other edits in a stem rename make the removal a closure: rename first and
  edit later (`renamedSpecs`, `docs/contributing/spec-workflow.md`).
  A removed spec is split, not closed, when the same commit adds two or more
  specs absent at HEAD whose metadata tables each carry the one row
  ``| Split from | `spec-<removed stem>` |``. Name every piece with `file` and
  the original with `remove`: a split closes no spec,
  so it owes no review and no departure correction. It owes news only when it
  also changes a command or a setting, as any other commit does (`splitSpecs`,
  `docs/contributing/spec-workflow.md`, "What each closure gate reads").
<!-- source: internal/le/spec/path/closure.go -- renamedSpecs, splitSpecs -->

- A directory. Scripts stage explicit files. A symlink is one Git entry and
  can be committed even when its target is absent.

`validateRemovePath` refuses a `remove` path that is not tracked, so you never
have to run `git ls-files --error-unmatch` yourself.

`rfcChangeProblems` (`internal/le/commit/rfcchange.go`) refuses a commit that
changes an RFC-tagged test unit no row in this session's
`tmp/commit-rfc-approved-<session>.md` names, and prints the `./le rfc approve`
command for each unit. `rfc-change-ok "<reason>"` admits the commit with one
`RFC-approval-owed:` trailer per unit instead; a gate that could not name the
units it judged is refused even then, because it has nothing to record. A row a landed commit already carries as a trailer approves
nothing further, and the next successful commit drops it from the file.

`dependencyRefusal` (`internal/le/commit/dependencies.go`) allows full use of
ordinary modules already declared in HEAD's `go.mod`. Circl remains restricted
to its approved package/importer pairs. The gate refuses an added import that
neither allowance permits, a ledger row no `./le deps approve` recorded, or the
ledger's removal. A new module lands in a dependency-only commit before its
first use; an uncommitted declaration cannot supply the existing-module
allowance. See [dependency approval](dependency-approval.md) for the refusal
and the owner-only approval command.
<!-- source: internal/le/commit/dependencies.go -- dependencyRefusal -->

`handoverRefusal` (`internal/le/commit/handover.go`) runs right after the
dependency gate. A commit that removes a handover under `plan/handover/` is
refused when the handover is tied to a spec set that `DeriveSets`
(`internal/le/spec/status/setstate.go`) answers live, stalled or cannot tell,
or to an open spec, set member or not: the handover is the committed record of
where that work stands. The tie is one rule over the handover's file name
split at hyphens. A set is tied when the name holds the set's prefix as
contiguous tokens, a one-token prefix included, because a set prefix names a
family of numbered specs (`42-container-support.md` belongs to set
`container`): this is the set view's own `handovers` list. A handover that
carries a closed child's full stem and no open child's full stem belonged to
that closed child alone and is omitted from the set's `handovers` list. An open spec, in
a set or outside every set, is tied when the name holds its whole stem as
contiguous tokens and that stem has two tokens or more (`HandoverNamesSpec`):
a one-token stem such as `vrf` or `cgnat` names a topic rather than one piece
of work, so `2026-11-20-vrf-leak.md` is no handover of spec `vrf`, and
`agent-economy` never ties `agent-econ`. So a handover named for an open
child of an idea set (`2026-11-14-agent-economy-2-second.md`) is refused,
while the idea set's own prefix-only handover passes. The one spec the stem
rule skips is a number-less umbrella (`spec-<prefix>.md`): its stem is the
prefix, so the set's state decides it. The state is derived over the tree the commit produces,
so a spec the same commit removes counts as closed; the gate extends the
record of closed specs to HEAD and reads the claims with the reaper's
verdict, only when the commit removes a handover. A record the gate cannot
extend is not computed, never the record as the file holds it, which may
predate a closure. The refusal names the set, its state and each open child
with its Status, or the open spec, and ends with the `remove` keyword to
drop. A cannot tell carries its reason and what settles it: `./le spec
status set list` for a record not computed, the repair of the named error
for claims that could not be read, waiting on the holder for a claim whose
holder cannot be judged. The handover of an idea set, of a set whose children
all closed, of a closed child when no open child is named, of a closed spec, or
of the last open child the same commit closes is removed freely. When a
handover tied to a live or stalled set or an open spec has had every item land
or move into its owning spec, `handover-retired "<reason>"` admits its removal
and records `Handover-retired: <reason>` before `Spec-work:`; it is refused
when no held handover is removed, when the reason spans lines, outside the Ze
checkout, or when a holding set's state is `cannot tell`. `plan/handover/README.md` is no handover and is
never judged (`IsHandover`). A spec the gate cannot read answers exit 3,
never a pass.
<!-- source: internal/le/commit/handover.go -- handoverRefusal, handoverProblem -->
<!-- source: internal/le/spec/status/setstate.go -- HandoverNamesSpec, IsHandover, setHandovers -->

`changeCheckRefusal` (`internal/le/commit/changechecks.go`) runs right after
the handover gate and runs every change-set check registered in the
`changecheck` seam (`internal/le/commit/changecheck`). The commit code names
no check: a check package calls `changecheck.Register` from its own `init()`
with its command name and a `Judge` over a `changecheck.Change`, and the
composition root links it. `Change.After` reads the carried selection, so a
`hunks` commit is judged on the blob it carries, and `Change.Before` reads the
tree the commit starts from. `Change.BeforeUnder` reads every file that tree
holds under one directory in a single git batch, for a check that must find
which files of a corpus concern the commit, where `Before` would cost a git
call per file. A check judges only what the commit adds and
never an instance its parent already held: a refusal names the check
(`./le arch operator-error check refused what this commit adds`) and carries
the check's own text, and a check that cannot judge answers exit 3, never a
pass. The checks registered today:

| Check | What it refuses in what the commit adds | Page |
|-------|------------------------------------------|------|
| `arch compound-guard` | a newly added terminating `if a \|\| b { leave }` guard in shipped Go | `docs/contributing/go-style/control-flow.md` |
| `arch doctor-coverage` | a `Warn` or `Error` log line or report-bus raise under `internal/component`, `internal/plugins` or `cmd/ze` that names no doctor code a registered doctor check declares, and a `diagnostic.Diagnostic` finding in shipped Go with no `Fix` | `docs/architecture/doctor-and-health-checks.md`, "Every problem site names a doctor code" |
| `arch error-inventory` | a `plain` or `plain-names-command` message handed to a surface writer neither check above judges (a local `ze` stderr write or refusal, an MCP error result, a REST error body, a web `http.Error`, a gNMI or gRPC status error, an `./le` refusal or finding); a writer call on a line one of them names is theirs | `docs/contributing/error-inventory.md`, "The check and the commit gate" |
| `arch error-wrap` | a newly added `fmt.Errorf` wrap whose `: `-separated prefix segment before `%w` is already carried by the wrapped error | `docs/contributing/go-style/errors.md`, "A wrap" |
| `arch metric-form` | a metric registered by its whole name (`Counter`, `GaugeVec` and the other methods of `metrics.Registry`) that `docs/plugin-development/metric-names.tsv` has no row for, or whose name is no literal and no constant; a row that is new in that list; and a row whose registration the commit takes away. Every package the commit touches is compared on both sides, so the unfinished work of another session is not judged. It does not see a commit that carries the list alone and removes a row whose metric is still registered: the same check over the whole tree, a stage of the verification, does | `docs/plugin-development/metrics.md`, "Naming Policy" |
| `arch operator-error` | a plain `errors.New` or `fmt.Errorf` returned from a registered command handler, RPC handler or config verifier, and a `plugin.StatusError` answer whose `Error` text the handler wrote rather than built with `plugin.OperatorErrorResponse` | `docs/architecture/cli/error-surface.md`, "The operator error" |
| `arch refuse-by-default` | a newly added unannotated plausible default (unmatched switch returning nil error, miss answered as a hit, ADD-PATH ID compared with zero, state from a literal, or error dropped below WARN) | `docs/contributing/go-style/zero-values.md` |
| `commit refusal-advice` | a newly added guard or gate refusal message advising banned commands, loose `tmp/` paths or retired scripts | `internal/le/commit/refusal_advice.go` |
| `commit secrets` | newly added credential files, private keys outside test fixtures, API token prefixes, live secret-named environment values, or the committer's local home directory path (a deliberate synthetic fixture marks that line with `secret-scan: allow`) | `ai/rules/git-safety.md` |
| `deps credits` | a third-party dependency change whose `website/data/dependencies.json` or generated `internal/core/credits/data/` is missing or stale | `docs/contributing/dependency-approval.md`, "What a new dependency owes" |
| `doc consistency` | in a carried or removed `.md` page's `## Design decisions` section: a row whose cells break the page format, or a shape problem (wrong columns, a repeated heading, no row) the parent's side did not hold; a newly added `## Design decisions` row under `docs/features/` or `docs/guide/` instead of `docs/architecture/`; a shipped Go or YANG file changed beside a newly added `## Design decisions` row that is bound to none of those decision pages via `// Design:` (for Go) or a `<!-- source: -->` anchor on a `docs/architecture/` page (for Go and YANG); and a row present at the parent that the commit changes or removes, unless `decision-change` carries Thomas's words or an approved `departs` row of a spec names the page and the row. A row the commit leaves alone is never judged, and adding a bound row on a `docs/architecture/` page or reordering rows needs nobody. The same one check judges the `## Facts` section of a carried page under `docs/`: a fact row the commit adds or changes that breaks the page format, or a shape problem the parent's side did not hold; changing or removing a well-formed fact row needs nobody | `docs/architecture/README.md`, "Page format" |
| `feature` | a plugin or component directory that registers for the first time, by a package `init` or a YANG module, while no `features/*.md` declaration names it or a path below it (a directory that moved is not new, and a declaration with Scope `rejected` does not count); a declaration that is new and does not parse, or no longer parses; and an added `RFCs` entry that is no document's name, or whose RFC has no summary or is not accounted for | `docs/contributing/feature-maturity.md`, "What a commit is refused for" |
| `repo go-style` | an un-gofmt'd or mis-grouped Go file, or newly added shipped Go lines carrying banned patterns (`fmt.Sprintf/Printf/Fprintf`, `strconv.FormatInt/FormatUint`, legacy `log.*`, `os.Exit` outside entrypoints including registration files, direct `os.Getenv("ZE_*")`, `.String() ==`, fake `BufHandle`, `switch args[0]`, `go func`, `init()` outside `register*/init/all`, or unexplained `//nolint`) | `docs/contributing/ze-go-style.md` |
| `rfc` | an RFC proof record under `standards/rfc/discrimination/` that verifies against the parent and no longer verifies against what the commit leaves, because the commit changed its tagged unit or its claim, or deleted it while its tag stays (a commit that changes only a producer the record broke stales nothing: the proof belongs to its test); the refusal names each record, why, and the `./le rfc record` line that re-takes it. Shipped Go that starts to cite, by section, an RFC nothing accounts for. A summary, or its extraction sign-off, changed or removed so that the RFC leaves the published count or its requirements lose their gate. A requirement row dropped, with no paragraph that retires it, from the summary of any publisher. A scope record that did not come from Thomas's terminal, and a new summary with no such record | `docs/contributing/rfc-conformance-gates.md`, "The commit carries the record it stales" and "What a commit is refused for" |

<!-- source: internal/le/arch/compoundguard/change.go -- judgeChange -->
<!-- source: internal/le/arch/errorwrap/change.go -- judgeChange -->
<!-- source: internal/le/arch/metricform/metricform.go -- judgeChange, checkTree -->
<!-- source: internal/le/arch/operatorerror/report.go -- judgeChange -->
<!-- source: internal/le/arch/refusebydefault/change.go -- judgeChange -->
<!-- source: internal/le/rfc/discriminate_commit.go -- judgeStaleRecords -->
<!-- source: internal/le/rfc/change.go -- judgeChange -->
<!-- source: internal/le/arch/doctorcoverage/report.go -- judgeChange -->
<!-- source: internal/le/arch/errorinventory/report.go -- judgeChange -->
<!-- source: internal/le/doc/consistency/decisionschange.go -- judgeDecisionRows, approvedDeparture -->
<!-- source: internal/le/doc/consistency/decisionsbinding.go -- isNotDecisionPage, unboundDecisionSources, sourceAnchorPaths -->
<!-- source: internal/le/doc/consistency/register.go -- judgeDocRows -->
<!-- source: internal/le/doc/consistency/factschange.go -- judgeFactRows -->
<!-- source: internal/le/feature/change.go -- judgeChange -->
<!-- source: internal/le/repo/gostyle.go -- CheckAddedGoStyle -->
<!-- source: internal/le/commit/changechecks.go -- changeCheckRefusal -->
<!-- source: internal/le/commit/secrets/secrets.go -- judgeChange -->
<!-- source: internal/le/commit/changecheck/changecheck.go -- Register, Run -->

`departureRefusal` (`internal/le/commit/designapproval.go`) runs right after
the review gate, so a closure still learns first that it owes its review. It
judges a spec closure (the commit that removes the spec, as `closedSpecStem`
decides) whose `## Design documents` table, as the spec stood at the parent,
carries `departs` rows, and refuses each row in one of two ways:

- A row no approval or judge review of this design text lists: the refusal names
  the page departed from and the `./le spec design check` and `ze-design-judge`
  commands needed to approve the departure. The lookup is
  `specdesign.ApprovedOrJudged` (a current `ze-design-judge` approval, a
  historical owner or carried approval, or a reachable `Design-approved:`
  trailer), so an approval of an earlier text of the design lists nothing.
- A row whose page the spec's change set does not modify: once Thomas agrees
  to a departure, the page it departs from is corrected in the same work. The
  change set is the one the closure review covers (`closureChangeSet`): every
  commit carrying `Spec-work: <stem>`, the earlier blocks of the script the
  closure appends to, and the closure itself. The refusal names the page and
  its section, and says to commit the correction under the spec before
  preparing the closure again.

Two rules decide what counts as that correction:

- **A child spec may use a correction of its umbrella.** One commit names one
  spec, and work on a set is often committed under the umbrella, so a commit
  with `Spec-work: <umbrella stem>` corrects the page for the child too
  (`umbrellaChangeSet`). The commits of a sibling or of any other spec do not.
  The umbrella is the one `GroupSets` names, read from the tree before the
  commit ([spec-workflow.md](spec-workflow.md), "Spec sets"), so close the
  children before their umbrella.
- **A departure from a published standard is corrected in Ze's summary of it.**
  Nobody edits `standards/rfc/full/rfc4271.txt`, so the check asks for
  `standards/rfc/short/rfc4271.md` (`correctablePage`). The same holds for
  every publisher under `standards/`, and for `standards/rfc/drafts/`.

A closure of a spec with no `departs` row, and a commit that closes no spec,
owe nothing here. A spec, a record or a history the check cannot read answers
exit 3, never a pass.
<!-- source: internal/le/commit/designapproval.go -- departureRefusal, closedSpecPath, closureChangeSet, umbrellaChangeSet, correctablePage -->

`rfcGapsRefusal` (`internal/le/commit/rfcgaps.go`) runs right after it. It
reads the `RFC gaps` row of every spec the commit closes, moves, renames,
splits or edits, as the parent held it, and refuses each item that no spec of
the tree the commit leaves names and that still owes work there. A spec names
an item with the item itself or with the stem of its whole RFC, and every spec
file in a current bucket counts. So a gap passes when the spec keeps it, when
the pieces of a split share it, and when another spec takes it over in its own
`RFC gaps` row.

| Item | Still owes work while |
|------|-----------------------|
| A requirement of a summary under `standards/rfc/short/` | `./le rfc next` would say so: Ze code, or a test of the layer under Ze for a `{lower-layer}` row |
| A `{rollup}` row | A row it sums does, or it sums a row no summary lists, an RFC that is not enrolled, or itself |
| A requirement of another publisher's summary | The summary marks it `{gap}` or `{partial}` |
| A whole RFC | One of its MUST rows does and no spec names that row, or it has no valid extraction sign-off |
| A row, or the whole, of a numbered RFC whose summary the published count leaves out: `out-of-scope`, `non-normative`, `source-restricted`, `third-party` or `foundation` | Never. Thomas's scope record or its state before this check accounts for the RFC (`docs/contributing/rfc-conformance-gates.md`, "Whether an RFC is accounted for"). A draft or another publisher's contract needs no record to be marked so, and its rows owe work by the rows above |
| An id no summary lists | At a closure, unless a paragraph under `standards/rfc/corrections/` retires it. An edit may drop one that the parent's summaries did not list either, which is how a misspelled id is corrected |

The refusal names each item, what it owes and the fixes: finish it, or add it
to the `RFC gaps` row of the open spec that takes it over and to the
`Work Not Done` table. An edit is first told to put the item back in the row,
which a closure cannot do. The figures are derived from an export of the tree the
commit leaves, made only when no spec names some item and removed before
`create` answers, so an ordinary commit pays for none. A spec, a tree or a
summary the check cannot read answers exit 3 and names it, never a pass.
<!-- source: internal/le/commit/rfcgaps.go -- rfcGapsRefusal, unownedGapClaims, judgeGapClaims, readExportedTree -->
<!-- source: internal/le/rfc/gapitems.go -- JudgeGaps, ListedGaps, GapNames -->

`specSubsystemRefusal` (`internal/le/commit/specsubsystem.go`) runs right
after the Existing Mechanisms gate. It judges every spec the commit carries,
edited or not, at the path the commit files it, against the catalogue
`website/data/release-components.json` the commit leaves, with the rule
`components.Declared` states (`docs/contributing/gh-pages.md`, "Homepage
countdown to the first release"): a spec under `plan/release/` or
`plan/post-release/` with a missing, empty, repeated or unknown `Subsystem`
row is refused, and so is a release spec naming a component after the
release and a spec that both carries a row and is listed in the catalogue.
A post-release spec may name any component, a release one such as `bgp` or
one after the release such as `fleet`; a catalogue list naming it does not
stand in for its row. A proposal under `plan/proposals/` owes no row. A
commit that carries the catalogue has
every spec the tree will hold judged against it, so an id it drops cannot
orphan a spec it does not touch; a commit that removes the catalogue is
refused. A tree with no catalogue has no countdown and is not judged.
<!-- source: internal/le/commit/specsubsystem.go -- specSubsystemRefusal -->

`newsFragmentRefusal` (`internal/le/commit/newsfragment.go`) runs right after
the Existing Mechanisms and Subsystem gates, in the Ze checkout only. A spec closure (the
commit that removes the spec, as `closedSpecStem` decides) is refused unless
the tree the commit produces holds `website/changes/fragments/<spec stem>.md`
written by this spec's work, or the closure gives `no-news "<reason>"`. The
refusal names the file to write, its front matter (`spec`, `topic`, the page
answers `feature`, `pages` and `compare`, optional `checked` and `found-by`) and the six headings `## Before`, `## After`,
`## Corrects`, `## Exposure`, `## Upstream` and `## Asked by`, which
`newsHeadings` declares once; `website/changes/fragments/README.md` is the
format page and is never judged as a fragment. Carry the fragment in commit A
of the closure script: the gate reads the tree the commit produces, earlier
script blocks included, never the working tree, so a fragment left
uncommitted does not count. A fragment the gate cannot read answers exit 3,
never a pass.

"Written by this spec's work" means a commit carrying `Spec-work: <stem>`
touched the fragment, an earlier block of the script the closure appends to
carries it, or the closure commit itself does: the same population the closure
review covers. For a child spec, a commit under its umbrella counts too, for the
fragment and for the pages it names. It adds no page to those the child's closure
owes. The closure's fragment must also name the stem in its `spec`
key. Four more refusals follow from that rule. A fragment at the stem's path
that no work of the spec touched is stale, left by an earlier spec of the same
name; the refusal names the path, and a closure that gives `no-news` instead
is prepared, since that text is not its news. A closure that carries its own
fragment and also gives `no-news` says two opposite things and is refused. A
fragment whose `spec` key names another spec is refused, naming the key to
set. The fourth is a `no-news` reason that leaves out a change, below.

**A closure's reason names every command and setting the work changed**, so the
reviewer judges it against facts. The gate compares each landed commit
attributed to the spec with its parent, and the tree the script produces with
the `HEAD` it starts from (`newsClosureSurface`,
`internal/le/commit/newssurface.go`). The reason holds the name of each YANG
module and Go package that differs, as a whole name: `ze-bgp-conf` does not name
`ze-bgp`, and a longer path does not name a package inside it. A change a later
commit took back is still named. The refusal lists each missing name with what
differs, at most three differences of one name and eight in all, and ends with
the line to write. A reason that still holds that line's
`<why operators need no news of it>` is refused too. No check judges whether the
reason is true.
<!-- source: internal/le/commit/newssurface.go -- newsClosureSurface, newsReasonProblem, newsNamesWhole, newsSurfaceText -->

**A commit outside a spec that changes a command or a setting says so too**
(`newsDirectFix`). It carries a fragment it adds or edits, or a `no-news` reason
that names each module and package. The refusal ends with both, ready to copy.

| The commit | What it owes |
|------------|--------------|
| carries `Spec-work:` for an open spec | nothing: that spec's closure answers. `no-news` is refused as stating nothing |
| changes no command and no setting | nothing. `no-news` is refused as stating nothing |
| changes one, with no `Spec-work:` or one that names a spec no longer open | a fragment or a reason. A new fragment and a reason together are refused |
| splits, renames or relocates a spec | the same three rows apply (`newsAnswersForItself`) |

What counts as a command or a setting is in `docs/architecture/le-tooling.md`,
"What a change does to commands and settings". The comparison runs only when the
commit carries a shipped `.yang` file or product Go, so a commit of docs, specs
or tests pays nothing for it. One that cannot be made answers exit 3, never
"nothing changed".
<!-- source: internal/le/commit/newssurface.go -- newsDirectFix, newsAnswersForItself, newsSurface, newsDirectFixOwed -->
<!-- source: internal/le/doc/surface/surface.go -- Concerns, Compare -->

The closure's fragment also says which public pages the change reached
(`newsClosurePagesProblem`, `internal/le/commit/newspages.go`), because the
site is rebuilt from those pages and a page nobody updated is published wrong.
Three front matter keys each take a value or `none: <reason>`:

| Key | Value | What refuses it |
|-----|-------|-----------------|
| `feature` | The id of the `features/<id>.md` declaration the change belongs to, which the feature status page is rendered from | No such declaration in the tree the commit produces, so a new feature lands its declaration first |
| `pages` | The pages under `docs/` or `website/` that now describe the change, separated by commas | A path that is not such a page (`website/changes/` is news and `website/blog/` holds articles), a comparison page, one the tree does not hold, one the website does not publish, or one that no work of the spec or its umbrella changed |
| `compare` | The pages under `website/compare/` the change made different. `docs/comparison.md` is not published, so its website copy `website/compare/bgp.md` is updated beside it and named | A path outside `website/compare/`, or any of the last three reasons above. A page counts as changed when the data file its tables come from changed (`website/data/comparisons/`) |

The website publishes a guide only when `internal/le/site/docsmanifest.go`
names it, so a new guide lands its row there. The project page
(`website/project/index.md`) has a renderer of its own and needs no row. The gate reads that file from the tree the commit produces, never from
the running `le`, so a row commit A adds counts. A website `index.html` is
published where it stands. When other work already described the change on a
page, the answer is `none: <page> was updated by <commit or spec>`. When the
key already names other pages, that page goes under `checked`.
<!-- source: internal/le/commit/newspages.go -- SitePages -->

An unanswered key and a `none` with no reason are refused, and one refusal
names every fault. The gate does not judge whether a reason is true: the
closing agent's documentation review does. A fragment that closes no spec owes
none of the three.

**A page the work left alone is answered for too** (`newsOwedPages`,
`internal/le/commit/newsowed.go`). These pages are owed when the website
publishes them:

| Owed | Tie |
|------|-----|
| The `Page` and `Docs` of the declaration `feature` names | the declaration, whether or not its `Components` hold the change |
| A page written only for the website, or a comparison page | its source link names a file the work changed. A link to a directory does not count |

`feature: none` leaves the second row alone. The refusal names each owed page
that has none of these answers, with what ties it and the line to write:

| Answer | Meaning |
|--------|---------|
| the work changed the page, or the data file of a comparison page | the page is up to date |
| for a child spec, a commit under its umbrella changed the page, and `pages` or `compare` names it | the page is up to date. Unnamed, it is still asked about |
| `checked: <page>, <page>` | somebody read the page against the change, and it is still right |
| `none: <page> was updated by <commit or spec>` under `pages` or `compare` | other work updated the page the reason names whole. A reason that names no owed page answers for none |

`checked` is optional. Each entry is a published page of the tree the script
produces, that this work did not change, named once. A page the work changed goes
under `pages` or `compare` instead, so no page is under two keys. No check judges
whether the page was read: the reviewer reads it. Changing a page of the `Docs`
row also owes a renewed `Doc review` ([feature maturity](feature-maturity.md),
"Attestations").

Everything is read from the tree the script produces. The manifest of published
pages is read only when a page may be owed or is named, and a manifest that
cannot be read answers exit 3, never "no page owed". A declaration that does
not parse is refused, because its pages are unknown.
With `ZE_REPLAY=1`, `TestReplayNewsGate` (`internal/le/commit/newsreplay_test.go`)
replays both the command/setting check and closure owed-page counts over landed
history since 2026-11-25.
<!-- source: internal/le/commit/newsowed.go -- newsOwedPages, newsReach.owed, newsCheckedPages, newsDeclinedNaming, newsOwedText -->
<!-- source: internal/le/commit/newsreplay_test.go -- TestReplayNewsGate, reportClosureOwedPages -->
<!-- source: internal/le/commit/newspages.go -- newsPageAnswers, newsClosurePagesProblem, newsFeatureProblem, newsPagesProblems -->

A closure's report carries a `site=` line: how many operator-visible changes
the published site lacks, the closing spec's own among them, and their names. It
counts the fragments added between the commit the site was generated from, the
`revision` in the published `data/release-roadmap.json`, and the tree the
closure produces. It reads `origin/gh-pages` as this checkout last fetched it,
and a partial site build that refreshes that file moves the revision too, so
the count can then miss a change. It refuses nothing, because the site is
published on Thomas's order; the report to him repeats it.
`site=unknown: <why>` means git could not answer.
<!-- source: internal/le/commit/newspages.go -- sitePendingReport -->

A closure also prints `pages=` lines and one `wiki=` line. They tell the
reviewer what is left to read and refuse nothing. An input that cannot be read
prints `unknown: <why>`.

| Line | What it says |
|------|--------------|
| `pages=` with a fragment | how many further pages are tied to the change, how many of them it left alone, and the `./le doc pages list spec <stem>` that lists them once the script has run. A second line follows when the fragment names no feature, or one that holds no changed file, with the features that hold most of it |
| `pages=` with `no-news` | each page written only for the website, and each comparison page, tied to the change. Such a closure has no fragment to answer in, so the gate asks it about no page |
| `wiki=` | the wiki pages behind a page this work changed, then how many are behind in all and how many name no page they follow. The wiki is the checkout beside this one, `../wiki`, read at its `HEAD` |
<!-- source: internal/le/commit/newsreport.go -- newsClosureReports, newsReach.furtherReport, newsReach.websiteReport -->
<!-- source: internal/le/site/wiki/behind.go -- Behind, Report -->

Every commit that carries a file under `website/changes/fragments/`, a closure
or not, has each one judged, so a fix outside a spec owes a valid fragment
too. One refusal names every fragment at fault and, for each, what is wrong
and the fix: a file that is not one `<name>.md` directly in the directory; a
missing or unclosed front matter, an unknown, repeated or empty key; none, or
more than one, of `spec`, `journal` and `change`; a `change` that is not the
file's name without `.md`, or whose name an open spec or another fragment
already holds; no `topic`, or one that is not a tag family of
`website/data/topics.json`, read from the tree the commit produces, so a family
the same commit adds is accepted; a `found-by` outside the closed list
`newsFoundBy` declares, which the refusal lists; text before the first heading,
a heading that is missing, empty, unknown, repeated or out of order, and
`none` alone under `## Before` or `## After`. `none` is accepted under the
other four.
<!-- source: internal/le/commit/newsfragment.go -- newsFragmentRefusal, newsHeadings, newsFragmentOwed, newsFragmentClosureProblem -->
<!-- source: internal/le/commit/designapproval.go -- closureChangeSet, umbrellaChangeSet -->
<!-- source: internal/le/commit/newsfragment.go -- newsFragmentsCarried, parseNewsFragment, newsIdentityKeys, newsFoundBy -->
<!-- source: internal/le/commit/newssurface.go -- newsChangeNameProblem -->
<!-- source: internal/le/site/topics/topics.go -- Parse -->

`compileRefusal` (`internal/le/commit/compilegate.go`) runs last, after every
gate that starts no compiler, so a commit another gate refuses pays for no
compile. It refuses a commit that breaks a package: one that compiles in the
tree the commit starts from and does not compile in the tree the commit
produces. Both are the prospective trees the content gates read, so the
earlier blocks of the same script, `hunks` blobs and removals are in them, and
the working tree is never compiled. It is the check behind "the committed
snapshot includes the dependencies it needs" (`ai/rules/git-safety.md`):
commit ce33b20113 carried test files that called a signature whose production
half stayed uncommitted, and HEAD did not compile those test packages until
CI reported it.

The compile is scoped to what the commit reaches. A commit that carries and
removes no Go file starts nothing. Otherwise `JudgeChange`
(`internal/le/repo/compiles/change.go`) exports the tree the commit produces
with `export.Commit`, writes its generated YANG glue, and lists the module's
packages once. It judges the packages a carried or removed Go file sits in,
and the packages that import one of those from their compiled or their test
files. Each is compiled with its tests by `go list -export -test`, which links
and runs nothing, under `ze_core` and every gate tag the exported
`feature-gates.txt` declares, for the host's operating system, on the shared
build cache. Only when a package fails does the gate rewrite the commit's
paths in the export to what the starting tree holds and compile the failing
packages again. A package that fails there too was already broken: the report
names it, and the commit is prepared. A package that compiled there is the
commit's break. A package the commit adds whole has no earlier state: it is
the commit's break when the compiler or the loader names an error with it,
and the refusal marks it `(added by this commit, and it does not compile)`.
That holds even when the error comes from a package HEAD already fails to
load, because what the commit adds is a package that does not compile.

The refusal names each broken package with the compiler's words and ends with
the create line that repairs it:

```
this commit breaks 1 package(s) that compile without it: <import path>
<why>: <the compiler's words>
fix: ./le commit create ... file <missing path>
```

The missing files are found by compiling, never guessed. The gate takes the Go
files the working tree changed that neither this commit carries whole or
removes, nor an earlier block of the same script carries or removes, in the
broken packages' directories and in the directories of the packages they import, writes them over the export
and compiles the broken packages again. When they compile, each file is taken
back out in turn and stays out if they still compile, so the files named are
the ones needed; above six candidates the set is named whole and said to be
enough rather than minimal. A `hunks` path whose working-tree file holds the
missing piece is named too, with the advice to replace `hunks <path> <patch>`
with `file <path>` or add the hunk to the patch. When no unselected file
repairs the break, as for a removal an importer still needs, the fix line asks
for the files the named packages need.

The create report carries the answer on its `compile=` line:

| `compile=` | Meaning |
|------------|---------|
| `OK (...)` | The count of packages compiled with their tests. It also names each reached package that did not compile before the commit either, on this host and tag set (name a real red among them in the body), and each carried Go file no package compiled on this host or under its tags |
| `NOT-APPLICABLE (...)` | The commit carries no Go file, or none in a package this host compiles under the tags |
| `NOT-JUDGED (...)` | The compile could not answer, and the commit is prepared. The reasons: the commit changes `go.mod`, `go.sum` or `vendor/`, which reaches every package; it reaches more than 150 packages; the 4-minute bound ended the run; the tree holds no `feature-gates.txt`; the export, the YANG generator or the Go toolchain failed |
| `SKIPPED (no-compile: <reason>)` | `no-compile` was given |

A run that cannot answer never refuses, because it has found nothing the
commit adds, and a wide or slow compile is CI's: a repo-wide compile is a
whole-tree check no commit pays (`ai/META-DECISIONS.md`, "How agents work").
A change to a package many others import recompiles each importer, so on a
cold build cache it often ends as `NOT-JUDGED`. A commit that reaches a few
packages on a warm cache adds about ten to thirty seconds: the export, the
glue, one listing and one compile.

The export is not a second place where work happens. Nothing in it is edited
or tested, no test binary is linked or run, and it is removed before `create`
answers. It is the tree the commit will hold, read once to judge that commit,
as `./le repo compiles check` reads an export of HEAD
(`docs/architecture/testing/tracked-build-gate.md`).

What the gate does not see:

- A file for another operating system, or behind a tag outside `ze_core` plus
  the gate tags. From macOS that is every `//go:build linux` file; the `OK`
  line names each such carried file.
- The other tag sets: a build with one feature left out, `ze_distro`,
  `ze_appliance`, `ze_setup`, `ze_installer`, `ze_le`.
- A package that breaks without importing a changed package, through a type
  another package re-exports.
- A new error added to a package that was already broken.
- A break that comes from a file that is not Go: a YANG source, an embedded
  file, `go.mod`.

Each of these is still found by CI's verify run on the pushed commit.
<!-- source: internal/le/commit/compilegate.go -- compileRefusal, compileBreak, unselectedPaths -->
<!-- source: internal/le/repo/compiles/change.go -- JudgeChange, changeDeadline, changeReachMax, missingExactMax -->
<!-- source: internal/le/commit/actions.go -- Prepared.Text -->

### The lint report

After the compile, `create` lints the lines the commit adds and prints the
answer on its `lint=` line. It never refuses the commit, whatever the lint
finds or fails to find (`ai/META-DECISIONS.md`, "Ze is pre-release"). A commit
the compile refuses is not linted.

The added lines come from `git diff -U0` between the tree the commit starts
from and the tree it produces, the same two trees the compile reads: for each
Go file, the new-side line range of every hunk. A deletion adds no line, and a
deleted file adds none. Files CI's `./...` lint does not reach are left out:
the `vendor/` tree at the root, and every directory named `testdata` or
starting with a dot or an underscore. The packages linted are the directories
the remaining lines sit in, and not their importers. When the compile judged the commit, the lint
runs in the compile's own export, after the compile's answer and before the
export is removed (`Change.Inspect`); when the compile did not run (`no-compile`)
or could not answer, the lint exports the tree itself (`InspectTree`). Either
way the working tree is never linted.

The lint is the host pass of `./le go lint run`: the exported tree's
`.golangci.yml` and the build tags it declares, the toolchain's environment,
and the real golangci-lint past the `le` shims, outside job admission, as the
compile is. Every finding is kept (the per-linter and same-text caps would hide
one behind older findings), and only a finding on an added line is reported. A
package that does not type-check under the lint configuration had none of its
linters run, so it makes the lint `NOT-JUDGED`, never `OK`. The run is bounded
at five minutes: a package the size of the BGP reactor takes a few minutes on
a warm cache, and a commit then holds its session for at most the compile's
four minutes plus five.

| `lint=` | Meaning |
|---------|---------|
| `OK (<n> package(s))` | The packages were linted and no finding sits on a line the commit adds |
| `FINDINGS (<n>) on lines this commit adds; ...` | Each finding follows on its own indented line, `path:line:col: message (linter)`. The commit is prepared; fix each finding before the push, then check with the `./le go lint run scope "<packages>"` line the report prints |
| `NOT-APPLICABLE (...)` | The commit adds no line to a Go file CI lints, or none in a package this host compiles under the tags |
| `NOT-JUDGED (<why>): lint did NOT run ...` | The lint could not answer, and the commit is prepared. The reasons: the five-minute bound ended it; the tree holds no `.golangci.yml`; golangci-lint could not be resolved or started, or stopped with a code other than findings; golangci-lint is not the release the repository pins, or cannot say which release it is; a package does not type-check under the lint configuration; the export failed. It ends with the exact `./le go lint run scope "<packages>"` line to run. For a linter of another release, the reason names the installed and pinned releases, and that line is preceded by CI's install of the pinned one, as one command: `cd <checkout> && CGO_ENABLED=0 go install -mod=vendor github.com/golangci/golangci-lint/v2/cmd/golangci-lint && ./le go lint run scope "<packages>"` (`testing.md`, "The linter is the pinned release") |

What the lint does not see: the other passes of `./le go lint run` (the Linux
integration build, the platforms, the capability and compile-out builds), and a
finding a change causes on a line it did not add. CI's lint stage still judges
both on the pushed commit.
<!-- source: internal/le/commit/lintgate.go -- lintChange, lintStateOf, LintState.label, createLintBound -->
<!-- source: internal/le/go/lint/added.go -- AddedBetween, ParseAddedLines, LintAdded, addedArgv -->
<!-- source: internal/le/go/lint/release.go -- Linter -->
<!-- source: internal/le/repo/compiles/change.go -- Change, InspectTree -->

A list keyword buys one thing: a population too large to type stays explicit. It
broadens nothing else. Every line is validated as its own path, and the script
spells each one in its block marker and in its index entries. Write the list
with a command that answers what changed, then read it before you pass it:

```bash
cd ../gh-pages && git -c core.quotePath=false status --porcelain |
  grep -v '^ D' | sed 's/^...//' > "$dir/add.txt"
```

The command reports the verification certificate for the named file
population and never refuses a commit for a missing verification: no agent runs
any `./le verify` command, and GitHub CI verifies the pushed commit. Its
`verify=` line reads `FRESH (...)` when a record Thomas's own run left covers
those paths, and `CI (...)` otherwise; neither asks for a run. Its output also
carries one `debt=` line, the push debt read from the derivation below. When
nothing is owed it reads `debt=nothing owed`. Otherwise it carries the same
headline as the session-start warning, a count of the refusals and of the open
person acts (`debt=1 person act(s) owed`), followed by each reason the push is
refused, separated by `; `. It never reads as a count of zero and never names a
verify. `debt=cannot answer: <why>` means the derivation could not answer.
Nothing is written: no commit carries a debt file.
<!-- source: internal/le/commit/push.go -- debtReport, headline -->
<!-- source: internal/le/commit/verification.go -- VerificationState.label -->

Each command derives the debt afresh. Within that one derivation, RFC
obligations on the same immutable commit share its changed-unit read,
including a read failure. Each obligation still receives its own decision and
diagnostic. The saved read ends with the command; it is never kept on disk or
reused by a later command.
<!-- source: internal/le/commit/owed_trailers.go -- answering, changedUnits, answered, carriedItems -->

## Pushing

`./le commit push "<owner authorisation>"` is the one push route, and only the
owner orders it (`ai/rules/git-safety.md`). It derives the push debt from git
and the commit trailers, and its push target P is HEAD. It reads no verify
record and never asks for a verify: no agent runs one, and GitHub CI verifies
the pushed commit. It is refused, exit 1, naming what clears each reason, when
nothing is ahead of the upstream, when the upstream does not fast-forward to P
(`git pull --rebase --no-autostash`, then `./le commit push`), when a commit
`P ^@{u}` publishes carries a trailer nobody can read, or while a person act is
open on one of those commits. It answers exit 3 when the derivation cannot
answer, such as a branch with no upstream
(`git branch --set-upstream-to=origin/<branch>`).
<!-- source: internal/le/commit/owed.go -- deriveDebt, chooseTarget, pushRefusal -->

Preparing this script also issues the owner's instruction: stdin and stdout
must both be terminals. A pipe or an unanswered terminal check refuses with
exit 2 before any session-directory or script write, including replacement of
an existing push script. Once prepared, the script remains agent-executable and
noninteractive; its debt re-check and exact push target are unchanged.
<!-- source: internal/le/commit/push.go -- preparePush, renderPushScript -->

When it admits, it writes a push-only script at the session's `script=` path
and prints that line and the commit it pushes. The script makes no commit. It
re-runs `./le commit debt-status commit <P>` and pushes nothing when that
fails (a moved upstream, a rebase that took P off the branch, a person act
now open), then runs `git push <remote> <P>:<upstream branch ref>`. It pushes P
by SHA, never the branch tip, so a commit that lands after the script was
prepared is not published. Outside the Ze checkout P is HEAD and the script
carries no re-check.

Once the push is prepared, and before its `script=` line, it prints a `lint=`
line for the range it publishes: the lines the range adds, from where P leaves
the upstream (`git merge-base @{u} P`) to P, linted in an export of P, with
the vocabulary of the create report ("The lint report"). It refuses nothing:
the push is prepared whatever the line says, and a finding is fixed and
committed before the script runs. It is bounded at fifteen minutes, three
times a commit's, because the range can span many commits and Thomas prepares
it from his own terminal. Outside the Ze checkout it reads
`lint=NOT-APPLICABLE`. `./le commit debt-status` prints no lint: the push
script runs it as its re-check, and a lint there would only slow the push.
<!-- source: internal/le/commit/push.go -- pushLint, pushPrepared.Text -->

After the `lint=` line and before `script=`, it prints a `push-check=` line:
what the last `./le push check` found about P, read from its record ("Checking
before a push", below). Like the lint it refuses nothing, and it runs no
check: a red is fixed and committed, and the check run again, before the
script runs.

| `push-check=` | Meaning |
|---------------|---------|
| `CLEAN at <sha>` | The last check started on P and every stage passed. `; run: ./le push check` follows when HEAD moved during that check |
| `RED at <sha> (<n> stage(s)); fix each red, then run: ./le push check` | The last check started on P and `<n>` stages were red; `./le push check` names each with its fix |
| `NOT RUN on <P>, only on its ancestor <sha>: CLEAN; run: ./le push check` | The last check started on `<sha>`, an ancestor of P, and every stage passed there. No check judged P |
| `NOT RUN on <P>, only on its ancestor <sha>: RED (<n> stage(s)); fix each red that is left, then run: ./le push check` | The same, with `<n>` stages red; a commit made since may have fixed some |
| `NOT RUN on <P> (last run on <sha>); run: ./le push check` | The last check started on a commit that is not an ancestor of P, so its verdict is left out. When git could not say whether it is one, `; whether <sha> is an ancestor could not be read: <why>` follows the parenthesis |
| `NOT RUN on <P> (no push check is recorded in this checkout); run: ./le push check` | No check has run in this checkout |
| `NOT RUN on <P> (the record ... could not be read: <why>); run: ./le push check` | The record is unreadable or malformed, and is read as no record |
| `NOT-APPLICABLE (...)` | Outside the Ze checkout, where no push check runs |

Two notes can follow a `CLEAN` or a `RED` verdict in parentheses, after the
stage count of a red. `HEAD moved to <sha> during the run, so its stages may
have read content that is not in <start>` says another commit landed while the
check ran. `working tree had uncommitted changes` says uncommitted work sat in
the checkout when the check started or when it ended.
<!-- source: internal/le/commit/push.go -- pushCheckLine -->
<!-- source: internal/le/push/record/record.go -- Line, lineOf, lineOfAncestor, lineOfAnother, lineWithoutRecord, detail -->

| Script already at the session's path | `./le commit push` | `create ... append` |
|--------------------------------------|--------------------|---------------------|
| commit blocks not yet run | refused: run that script first, then push | as before |
| a push-only script | prepared again in place, P chosen again | refused: an appended commit would not be published; run the push script first, or use `replace` |

`./le commit debt-status` answers exit 0 when P is HEAD and nothing is owed, 1
when anything is owed (listing it, P included), and 3 when it cannot answer
because the checkout, its upstream or git could not be read. `./le commit push`
answers 2 when it refuses the authorisation the line gave, 1 when the
derivation or a commit script with a block not yet run refuses the push, and
3 when it cannot prepare the push because the checkout, its upstream, a file
or git could not be read.
`debt-status commit <rev>` answers 0 when `<rev>` is an admissible push target
with no open item in `<rev> ^@{u}`, whatever follows it on the branch.
<!-- source: internal/le/commit/push.go -- preparePush, pushScriptPath, renderPushScript, answerDebtStatus -->

An owner attestation is `./le commit create subject "<subject>" attest <commit>
"<owner words>"` with no file. Its empty commit leaves HEAD's tree the green
tree, so the push that follows needs no new verification. The script builds it
on its parent's tree and refuses it if the diff names any path.
<!-- source: internal/le/commit/attest.go -- attestationTrailer, ledgerCarriedTrailers -->
<!-- source: internal/le/commit/script.go -- renderEmptyPublish -->

## Checking before a push

`./le push check` runs the gates of CI's `verify` workflow that judge
structure or text and finish in minutes, in this checkout, so a red is met
before `git push` rather than in the workflow after it. It is not a
`./le verify` command: it runs no test, and an agent runs it. It lints, so it
is heavy: the main thread runs it, and a subagent hands it back as an owed
command.

**What it runs.** Every stage of the verify populations that declares the
`structure` class (`CheckStages`, `internal/le/verify/engine/stages.go`): the
doc, arch, plugin, config, rule and RFC gates, the CLI grammar gate, the checks
that a derived file is current, and `go lint run changed`, the lint of every
package the change set reaches, which reports every finding in those
packages, as CI's lint stage does. The class is declared on each stage where
its population lists it, so a stage added later runs here or not by its own
declaration ("What each stage costs" in
`docs/architecture/testing/verify-freshness-scope.md`).

**What it leaves to CI.** The stages of the other classes: the unit, race and
functional tests, the ExaBGP suite, the hook golden rows and the allocation
benchmarks (`tests`); the Staticcheck matrix, the whole-module lint, the
whole-tree compile and the evidence vet (`whole-tree`); and `govulncheck`,
which needs the network (`host`).

**What it judges.** The change set `./le verify changed` reads: from the anchor
(`ResolveAnchor`, the merge base of HEAD and its upstream, or of HEAD and
`refs/remotes/origin/HEAD`) to HEAD, plus the uncommitted work, in the main
checkout and never in a worktree or an export. It publishes that scope once,
as a scoped verify run does, so every stage that reads the scope judges the
same change set. A checkout with no anchor is refused, exit 3, with the
command that sets the upstream.

**How it runs.** It claims the `push-check` label in the job registry, so it
waits for a slot like any heavy job, and a second check of the same tree
shares the running one's verdict and names its log, not a commit. Each stage runs through the verify stage
runner (`verifydispatch.RunAction`) inside that slot, one at a time, in
declared order. A red stage or one that could not run does not stop it, so one
run names every red. An interrupt stops it before the next stage.

**What it answers.** One line per stage (`pass`, `RED`, `could not run`, `not
reached`), the counts, then each red and each stage that could not run with
the last twenty lines it printed, its whole log under `tmp/push-check/`, and
the `./le` line that reruns that stage alone. A stage that exits 2 or 3 said
it could not judge its subject, so it is `could not run`, never red. It
refuses nothing. The exit code is 0 when every stage passed, 1 when a stage
was red, and 3 when none was red but a stage could not run, an interrupt
stopped it, or it could not start.

```text
push check of 3f2a... (working tree: clean), change set since 9b1c... (@{u})
pass           arch tier/check            2.1s
RED            doc wiring                14.0s
pass           go lint/run/changed       95.3s
result: 1 red, 0 could not run or not reached, 2 passed, of 3 stage(s)

RED: doc wiring (exit 1)
  | doc wiring: docs/guide/x.md cites internal/le/y.go, which does not exist
  log: tmp/push-check/check-123/02-doc-wiring.log
  fix what it names, then rerun it with:
  ./le doc wiring

record: written to tmp/ze-push-check.status; ./le commit push prints it as push-check=RED at 3f2a... (1 stage(s)); fix each red, then run: ./le push check
when every stage is fixed, run the whole check again: ./le push check
```

**The record.** A run that reached every stage and found it clean or red
writes `tmp/ze-push-check.status`, beside the verify records, by one rename:
the commit it started on (`start-commit`), the commit HEAD named when it ended
(`end-commit`), whether the working tree held uncommitted changes (a tree
dirty at the start or at the end of the run counts as dirty), the verdict, the
stage counts and the time. The start commit is read once the job slot is held,
so a commit that lands while the check waits in the queue is part of what it
starts on. A run with no red and a stage that could not run, an interrupted
run, and a run that could not read HEAD or the working tree write none, and
leave the previous record, which is still true about its own commit. The
report's `record:` line says which. `./le commit push` reads the record for its
`push-check=` line ("Pushing", above).

**When HEAD moves during the run.** The verdict is recorded against the start
commit, and the `record:` line names the start commit and the one HEAD moved
to. The check never claims to have judged the new HEAD: a push of it reads
`NOT RUN on <P>, only on its ancestor <start>`. The verdict is not about the
start commit alone either. Each stage reads the working tree as it is when that
stage runs, so a later stage can read what a commit made during the run
changed, as every stage reads the uncommitted work in the checkout. A red may
come from that content, and a pass may depend on it. The record keeps both
commits so the reader is told so, and CI judges the pushed commit alone.

Two checks can overlap: one starts on A, B lands, and a second starts on B and
finishes first. The first then leaves the record alone, because the verdict
about B is the newer one, and its `record:` line says so and prints that
verdict. The rule covers a record about any commit that landed while the check
ran.
<!-- source: internal/le/push/check.go -- begin, check, record, judgedSince, gitQuery -->
<!-- source: internal/le/push/report.go -- fillStages, codeOf -->
<!-- source: internal/le/push/record/record.go -- Write, Read, Parse -->
<!-- source: internal/le/verify/engine/check.go -- RunChecks, checkVerdict -->
<!-- source: internal/le/verify/engine/stages.go -- CheckStages, Class -->

## Worked invocations

```bash
# Single commit, the common case:
./le commit create \
  replace \
  subject "hook: allow tee pipe, per-session log paths" \
  body "Explanation of why the change was made." \
  file internal/le/hookruntime/bash.go \
  file ai/rules/points/commands/<section>/<point>.md

# A second commit in the same script:
./le commit create \
  append \
  script tmp/commit-<session>-<tag>-<random>.sh \
  subject "feat: add widget support" \
  body "Implements widget rendering for the dashboard." \
  file internal/component/web/widget.go \
  file internal/component/web/widget_test.go

# Spec closure, removing the spec file:
./le commit create \
  append \
  script tmp/commit-<session>-<tag>-<random>.sh \
  subject "spec: close spec-widget" \
  remove plan/release/fixes/spec-widget.md \
  no-news "tooling: no operator-visible change"
```

Leave `no-news` off when commit A carried the spec's news fragment. When the
work changed a command or a setting, the reason names each module and package.

The `script=` line the command prints is the only authoritative path. Its name
carries a random suffix, so no guess reaches another agent's script. Copy it;
never construct it from the session id.

The `message=` line carries a random suffix for the same reason, so a script and
its message are one artifact. A second `create` under the same tag therefore
allocates a second message and cannot write over the first one's. Until
2026-09-05 it could, and the first script then made its commit under the second
one's subject with nothing printed to say so
(`plan/journal/pointer-shared-across-the-names-it-indexes.md`).
<!-- source: internal/le/commit/script.go -- nextTag, allocateMessage, allocateScript -->

## What the generated script contains

`renderBlock` (`internal/le/commit/script.go`) is the only native source that
spells the raw staging and commit verbs, and it emits them rather than running
them. One commit block holds, in order:

1. A `# Commit <tag>: <subject>` comment and a `# ze-commit-block:` marker
   naming the tag and every path.
2. The critical-review gate re-check, when the commit closes a spec.
3. Before the loop, four checks on the message and the signing setting, then
   the starting point. A missing message file is refused first: a block deletes
   its message once its commit lands, so a missing one on a rerun means the
   block already published or the file was cleaned up, and the refusal says to
   check `git log` for the subject and prepare whatever is still uncommitted
   again. The message is then passed through `git stripspace`, the cleanup
   `git commit -F` applies, and an empty result is refused, as `git commit`
   refuses it. Next, `git hash-object -- "$_ze_message"` is checked against the
   Git blob hash `create` recorded for the prepared message, so a
   post-preparation edit cannot smuggle unchecked trailers or an unvalidated
   subject past the gates. `commit.gpgSign` is read with `git config --type=bool`: unset
   means unsigned, as with `git commit`, and a value git cannot read as a
   boolean is refused rather than read as unset. Last, `_ze_parent` is set to
   the block's recorded `PreparedHead`, the HEAD `create` read just before it
   took this block's snapshot. Each block records its own, so an appended block
   prepared later compares with its own moment.
   The loop starts here and runs to the swap in step 6. Each attempt keeps the
   HEAD it compares with in `_ze_seen`, then reads the parent ONCE:
   `_ze_parent=$(git rev-parse --verify 'HEAD^{commit}')`. On the first attempt
   `_ze_seen` is the recorded `PreparedHead`; on a later one it is the parent
   the attempt before it read. Before building on the parent, the block lists
   the commits between `_ze_seen` and the parent which change a path it names,
   leaving out, by exact SHA, the commits this script published itself
   (`_ze_own`), because an appended block may name a path an earlier block
   committed. Any left is a peer's change the snapshot never held, so the block
   refuses, names the paths, and asks for a fresh `create`: building on it would
   write content prepared before the change over it. Then
   `git read-tree "$_ze_parent"` into `<script-path-without-.sh>.index`, the
   private index this block commits from. Steps 4 to 6 run inside the same
   loop, and a refused swap in step 6 whose HEAD moved sends it round again.
4. `git update-index --index-info` with one `git ls-files -s` line per path,
   written by `snapshotIndexEntries` when `create` ran. The line names the blob,
   so the content is fixed at preparation time. A blob a `git gc --prune` has
   collected since is refused here, naming every path whose content is gone.
5. For any `remove` paths, their `git ls-files -s` lines captured from the
   private index into `_ze_removed`, then `git update-index --force-remove`.
   The captured lines are the entries the parent holds, mode included, and step
   9 compares against them.
6. The publish (`renderPublish`). `git write-tree`, then `git commit-tree -p
   "$_ze_parent"` with the stripped message. A failure there, signing as a
   rule, is refused with HEAD untouched. `git commit` is not used, because it reads HEAD a
   second time for the parent: a peer's commit landing between the two reads
   became the parent of a tree that never held the peer's work, and every path
   the block did not name was silently reverted (450f9f1ee0 and d621be6677 on
   2026-10-14). `git commit-tree` ignores `commit.gpgSign`, so the script reads
   it and passes `-S`, which signs with `user.signingKey` as `git commit` does.
   No git hook runs; none is installed. The commit is then checked against its
   parent: it MUST change at least one path, and no path the block does not
   name, or the script refuses with HEAD untouched. Last, `git update-ref -m
   "commit: <subject>" HEAD <commit> <parent>` moves the branch only if it still
   names that parent. When the swap fails, HEAD is read again. If a peer moved
   it, the block goes round again on the new HEAD, up to 5 times, and step 3's
   check refuses if that peer changed a named path. If HEAD did not move, git
   refused for another reason, a stale ref lock or a permission, so the script
   stops with git's own error rather than retrying and reporting a race that
   never happened. When git names a lock file, the refusal names it too, and
   says to run the script again once the other git command finishes, removing
   the lock only when no git process is running: git waited only
   `core.filesRefLockTimeout`, so the holder may be a live git that is slow.
   Every refusal before the branch moves opens `ERROR: commit <tag> (<subject>) was not published`,
   with one exception: a block whose message file is gone opens `ERROR: commit
   <tag> (<subject>) was not run`, because a missing file means the block most
   likely published on an earlier run of the script. Both lines say HEAD is
   unchanged by that block, never by the run, since an earlier block of the same
   script can have published in this run. The subject the refusal prints is
   quoted once as a whole, so no character in it is shell syntax.
7. The shared-index repair (`renderSharedIndexRepair`): one atomic
   `git update-index -z --index-info` transaction that clears every touched path
   (`Paths` and `Removed`) with a mode-0 entry and then streams live `HEAD`'s
   `git --literal-pathspecs ls-tree -z HEAD -- <all>` entries into the same
   invocation, pointing the SHARED index at live `HEAD` for every path the
   block touched. Reading live `HEAD` for both added and removed paths preserves
   a peer's concurrent re-creation of a removed path and clears a path a peer
   concurrently deleted. Without it every other session reads those paths as
   staged changes of yours that reverse the commit. It is the first step after
   the publish, because every later one can fail: on 2026-11-18 the approval
   cleanup of step 10, then rendered before the repair, failed twice on a
   working-tree build another session's uncommitted edit had broken, `set -e`
   stopped the script with the commit landed, and the shared index described
   the tree before the commit until `git read-tree HEAD` repaired it. While git
   refuses over a `.git/index.lock` that a peer holds, the repair retries once
   a second for up to 30 seconds. Any other failure, or a lock still held after
   that, prints `ERROR: commit <sha> landed, but the shared index could not be
   pointed at it.`, the paths left stale, and the exact command to run from
   the checkout once the lock is released. The block's other steps still run,
   so its message is deleted and its removals happen, and the script stops at
   the end of the block: a later block in the same script has not run.
   Only then is the landed commit printed, as `[<short-sha>] <subject>` with
   its stat (`renderLandedStat`), through `git --no-pager` and never fatal: a
   caller reading the output through `| head` closes the pipe, git dies of
   SIGPIPE, and under `set -e` that display, printed before the repair, would
   stop the script with the shared index behind HEAD. After a repair that
   gave up the display is left out, so the repair commands stay the last
   lines of the output.
8. A drift note, then the message file is deleted. The note stages the working
   tree into a throwaway index and reports any named path, other than a `hunks`
   path, whose content, mode,
   or existence moved since preparation. It never refuses: the commit is safe,
   and the difference is still in the working tree. `git update-index
   --refresh` looks like the tool for this and is not, twice over: it rewrites
   the entry it reports, and it refreshes the whole index rather than the
   pathspec. Git holds the message once the commit lands, and the file is what
   holds the block's tag: an automatic tag is taken while any message carries
   it, so a kept file would never free its letter and a session would run out
   after 26 commits. `set -e` keeps a failed commit's message, whose script
   still runs.
9. For a block with `remove` paths, the working-tree deletion
   (`renderWorkingTreeRemoval`). Each removed path's copy is staged into a
   throwaway index, and the copy is deleted only when its entry line is one of
   the lines step 5 captured. The captured lines reach `grep -q` as a
   here-string, never through a pipe: under `set -o pipefail`, grep's exit at
   its first match killed the `printf` still writing the capture with SIGPIPE,
   and the pipeline read as a miss, so commit da39ab438f kept ten of its
   hundred removed files although each one was the removed blob byte for byte.
   A copy whose content or mode differs, a copy Git
   cannot read or stage, a path HEAD never held, and a directory (a removed
   file replaced by one, or a submodule)
   each leave the path in place and print `NOTE: kept <path>: ...` on stderr,
   because that content is in no commit and somebody has to decide about it.
   The note says to delete the copy or commit it with `./le commit create`, and
   ends with the command that shows what it holds: `git show <commit>~1:<path> |
   diff - <path>` for a file, `ls -la <path>` for a directory. A path already absent is
   skipped in silence. The step runs after the publish under `set -e`, so a
   failed commit deletes nothing, and a deleted copy is always one `git show`
   away. A spec closure therefore leaves no file behind: commit A carries the
   spec's final content with `file`, and commit B's `remove` finds the copy
   equal to it.
10. The private index is deleted, then a commit carrying RFC or weakening
    approvals drops the rows it used from the session's approval files
    (`renderApprovalPrune`). The cleanup runs an `le` of its own, so it can
    fail for a reason the commit does not hold. A failure prints `ERROR:
    commit <sha> landed, but the <kind> approval rows it carries as trailers
    were not dropped from approval namespace <namespace>`, below the cleanup's
    own error, and the exact command that drops them once the cause is fixed.
    The rows stay in the file, the shared-index repair of step 7 has already
    run, and the script stops at the end of the block.
<!-- source: internal/le/commit/script.go -- renderBlock, renderPublish, renderMessageIntegrity, renderPrivateIndex, renderLostBlobs, publishAttemptsMax, renderWorkingTreeRemoval, renderSharedIndexRepair, renderLandedStat, renderApprovalPrune, indexLockWaitSecondsMax -->

The script opens with `set -euo pipefail` and a `cd` to the checkout it was
PREPARED for, named as an absolute path, so a failed step stops it and a script
prepared for one tree never stages in another. A commit script never pushes:
a push is a script of its own (Pushing, above).

The script verifies the message file's Git blob hash against the prepared
message bytes before `git commit-tree`, so editing the message file on disk
after `create` is refused; to change the message, prepare the commit again with
`./le commit create` so every gate and trailer matches the message.

## Never put a backtick in an argument

`./le commit create` is invoked from Bash, so `subject`, `body` and every
override reason are shell words before the command sees them. Inside a
double-quoted argument a backtick opens command substitution. A body reading
``the block declares `encoder json` `` runs `encoder json`, prints
`encoder: command not found` to stderr, and substitutes the EMPTY STRING into
the message.

The failure is silent where it matters: the command still writes its message
file and prints `script=`, so the tail of the output reads as success while the
sentence is already mutilated. Quote code in a commit message with plain double
quotes, or name the thing without quoting it.

Two habits make it self-checking. Read the generated message file before running
the script, at the path on the `message=` line. And treat `command not found`
anywhere in the output as a failed invocation rather than noise.

## Committing a sibling checkout

`ZE_REPO_ROOT` points the command at another tree, which is how the published
site and the wiki are committed from the Ze checkout:

```bash
ZE_REPO_ROOT=../gh-pages ./le commit create replace \
  subject "site: republish the generated tree" \
  file-list "$dir/add.txt" remove-list "$dir/del.txt"
```

The gates that read Ze's own sources do not run there, and `lepath.IsCheckout`
decides it: a tree with no `go.mod` beside `feature-gates.txt` is not the Ze
checkout. It holds no test ledger, no discovery index, no verification
certificate and no `plan/` specs, so each of those gates would refuse the commit
for want of a file that tree never had, or read a path that means something else
in it. `verify=NOT-APPLICABLE` says so in the output, nothing is derived, and
`./le commit push` there prepares a push of HEAD with no re-check.

Path validation, the message contract, the private index the script commits
from, and the push authorisation apply in every tree.

## After the script runs

A commit carrying Go, module, or vendor paths owes the scoped tests of the
packages it reaches, run before the script, and nothing wider. `create` has
already compiled those packages, with their tests, on HEAD plus the selection
(`compileRefusal`, "What the command refuses"), so a file the change needs and
the selection left out is refused before the script exists. The
committed-tree compile of every package in every flavor,
`./le repo compiles check`, is a repo-wide compile: GitHub CI runs it in the
verify workflow on the pushed commit, and no session starts it on its own
initiative after a commit.

Report the commit SHA, the included files, the message file, the script path,
the push status, and the verification evidence or the skip reason.

## When a commit fails

A failed commit leaves the SHARED index exactly as it found it. The staging
happens in the block's private index, and the shared one is written only after
the branch holds the commit, so a failure really is "nothing happened". Fix the
cause and run the script again.

A signing failure is the usual trigger, because it fails LAST, after every gate
has passed.

On `gpg failed to sign` or `cannot open /dev/tty`, ask the user to run
`! echo test | gpg --clearsign` to unlock the agent, then re-run the script.

## Rebasing onto a diverged main

A rebase of local commits onto a diverged `origin/main` can re-conflict on a
generated file git still tracks. The rendered rules and
`docs/features/test-health.md` are the ones to expect. Rewrite the conflicted
file with its own generator at each rebase stop and continue. A DERIVED artifact
is never one of them: it is untracked, so a rebase cannot conflict on it. Which
files those are is `derived.All`'s answer rather than a list here, and
`./le ai hooks session-start` prints each one it builds. The RFC ledger and
its shards left git on 2026-09-11 and joined that set. Finish the rebase before repairing
bookkeeping, never mid-rebase, then recompute any derived ratchet the rebase
loosened.

`git rebase --continue` refuses with a misleading "You must edit all merge
conflicts" whenever there are unstaged tracked changes, not only when index
entries are unmerged: `ACTION_CONTINUE` in git's `builtin/rebase.c` checks
`has_unstaged_changes()`. Read `git status` for the unstaged tracked files and
stage or discard them. The message names conflicts you do not have.

Thomas's standing request, October 1, 2026:

> do a git pull --rebase and make sure we do this before first edit on any new sessions

On October 3, 2026 Thomas narrowed it to its purpose: a session never edits on
top of a branch that is behind its upstream. This checkout is shared and always
dirty with other sessions' work, so demanding a clean pull blocked every session
even when origin had nothing new.

Before its first edit an agent runs `git fetch` and `git rev-list --count
HEAD..@{u}` under `ai/rules/git-safety.md`, "Never edit behind the upstream". A
count of zero needs no pull, and a dirty tree does not stop it. A failed fetch
or a missing upstream stops the session, because the check has no answer. Only a
count above zero owes the same-branch `git pull --rebase --no-autostash`, and
only then do a dirty tree, a merge or rebase in progress, or a failed pull stop
the session. That standing authorization does not authorize a direct `git rebase` or
integrating a worktree branch. If the pull conflicts, stop and report it;
conflict resolution requires the user's direction.
