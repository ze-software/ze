# Discrimination records

One file per requirement, `standards/rfc/discrimination/<stem>/<requirement-id>.json`: a
JSON array of that requirement's records. The path names the RFC and the
requirement, so two sessions proving different requirements never edit the same
file. Written by `./le rfc record`, re-verified by `./le rfc check`
on every run. A per-RFC file of the retired layout is refused by every loader;
`./le rfc evidence-split` converts it.

Spec: `plan/spec-rfc-tag-claim-discrimination.md`. Page: <!-- doc-links: ignore (the spec closed on 2026-09-01 in `59830c5e63`; the page named next is what survives it) -->
`docs/contributing/rfc-conformance-gates.md`, "The discrimination record".

## What this artifact is

An RFC tag is `RFC requirement: <ID> <polarity>` followed by prose stating what
the test demonstrates. `parseTagRest` (`internal/le/rfc/tags.go`) reads the
structured half. No gate reads the prose, because it is a sentence. A tag can
therefore advertise an assertion its body never makes, and every other gate in
`internal/le/rfc/` stays green.

A record says that a named tagged unit was OBSERVED to fail under a named break
of the code the claim rests on. "The prose is true" is unfalsifiable by a
machine. "This break makes this unit red" is decidable and replayable.

## What this artifact is NOT

**It is not a judgement that the break is a GOOD break.** The gate judges that a
break was recorded, that it lies in a producer the tree still holds, and that
the tagged unit it reddened is still the unit the record names. Whether the
break engages the claim's subject is a reading, and `break` is stored so a
reviewer can make it.

**It is not a re-run.** `./le rfc check` is the third stage of every full
verify, and one interop scenario alone costs 21 to 150 seconds warm. The gate
compares the fingerprints the proof was taken against, which is what
`checkAuditFreshness` already does for an audit verdict. A verified record says
the red WAS observed, and that the code it was observed over has not moved
since. It does not say the red would happen again on a machine that never ran
it.

A `{partial}` row scopes all its tags to the declared Tested selector. The
independent partial audit binds that selector to the existing claim records;
the records themselves still prove only their own claim paragraphs. Adopting
or changing scope does not re-key, copy or rewrite unchanged observations, but
does stale their audit binding. Partial judgment requires a verified mutant or
revert for every cover; no-break, missing and stale records do not qualify.
Record proof counts count tag claims, never whole requirements.

**It is not a bound over the standing corpus.** 3,923 tags are in scope today
and almost none carry a record. The obligation is change-scoped and keyed on the
tagged UNIT: a unit the TIP COMMIT added against `HEAD^`, on a gated
requirement of an enrolled RFC, owes its record in that commit. Both sides are
COMMITTED (owner decision, 2026-09-01), so a tag sitting only in somebody's
working tree bills nobody, and the author meets the violation where
`./le verify worktree` checks their own commit out detached. What is unproven is
published as `owed`, and what the unpushed commits added is MEASURED against
`origin/main` on a line of its own that changes no exit code, never claimed
away.

## Fields

| Field | Authored or derived | Meaning |
|---|---|---|
| `rid` | authored, cross-checked | the requirement the record proves; must be declared in `standards/rfc/short/<stem>.md` and must equal the file name |
| `polarity` | authored | `positive` or `negative`, the direction it proves |
| `unit` | authored | the tagged unit key: `<path>::<FuncName>`, or a bare `<path>` when the whole file is the unit. `UnitAt` (`internal/le/rfc/goscope.go`) is the one definition of that unit |
| `unit-sha` | derived | the unit's behavior hash when the red was observed |
| `claim-sha` | derived | the hash of what the TAG claims: the comment paragraph its `<ID> <polarity>` opens |
| `route` | authored | `mutant`, `revert`, or `no-break` |
| `producer` | authored | the code the break was applied to, in the same key form; a method is `<path>::<Type>.<Method>` whatever its receiver, and a bare name several methods share is refused as ambiguous (`docs/contributing/rfc-conformance-gates.md`). Required for a proof route. An escape names it too, unless its reason is `foreign-producer`, because the reason is a claim ABOUT that code |
| `producer-sha` | derived | that function's behavior hash when the break was applied. It records which version of the producer was broken, for a reviewer; no verdict reads it, because a proof belongs to its test and a producer change leaves it standing (`ai/META-DECISIONS.md`, "Test changes") |
| `break` | derived | what was done to the producer: the mutant's substitution, or the disabled body. No gate parses it; a reviewer reads it |
| `paired` | derived | the further breaks applied in the SAME broken run, each with its own `producer`, `producer-sha` and `break`, for a property two checks guard on one path so that neither break alone reddens the unit. Absent on a single-break record. Each paired producer is resolved and fingerprinted when the record is taken exactly as `producer` is, and like it is never judged for drift |
| `solo` | derived | present exactly when `paired` is: each break of the set applied ALONE, one entry per break, `producer` first, with `producer`, `break`, `seconds` and `green` (the line that showed the unit passing). The recorder writes the pair only when every solo run stayed green, so each break is shown to be needed. One exception to "present exactly when": a paired record written before solo runs existed carries no `solo` list; it still loads, so the derived files stay readable, but it verifies as `solo-owed` and `./le rfc check` reports it as a violation until `./le rfc record` re-takes it. A `solo` list that is short, out of order or misattributed is refused outright |
| `citation` | authored | the assertion a proof, or a `foreign-producer` escape, rests on: a `fail(N, ...)` number an interop checker writes out, a directive line for a `.ci`. Required for a functional or interop proof and for `foreign-producer`, refused for a unit record and for the two escapes that name a producer. An assertion numbered by expression cannot be cited. On a `kernel-producer` escape it is instead a span of at least three words copied from the tag's own claim, the words that state the kernel's behavior, and it is required there |
| `reason` | authored | why no break exists, for the escape only. One of the closed vocabulary below |
| `kernel-functions` | authored | the Linux functions that produce the behavior, each as `<linux source path>::<function>` (`net/ipv4/ip_forward.c::ip_forward`), at least one. Required on a `kernel-producer` escape and refused on every other record. The RFC summary's `Implementation reason` names each in the same spelling, as a whole token |
| `ze-state-excluded` | authored | on a `kernel-producer` escape, one `producer` and `reason` per Ze package the unit's file imports (`internal/test/` apart): the reason names the producer and says why the state it installs does not decide the outcome. Refused on every other record |
| `later-route` | authored | the route, not built yet, that could still observe the red the escape leaves unobserved. `patched-kernel` is the only value: a broken run on a kernel carrying one patch that breaks `kernel-function`, designed in `plan/post-release/kernel/spec-rfc-kernel-patch-discrimination-route.md`. Required on a `kernel-producer` escape and refused on every other record |

All three fingerprints are minted by `sealDiscrimination`
(`internal/le/rfc/discriminate.go`), the one place a fingerprint is computed. A
hand-written fingerprint is refused for shape, and a hand-written record whose
fingerprints happen to parse is refused the moment one of them stops matching
the tree.

## Why the key is a name and a behavior hash

The RFC 7606 verdict file of that time (now `standards/rfc/audit/rfc7606/`) records the cost of the alternative. It hashed the
enclosing FILE, so a 9-line inserted header shifted every key and two whole
paragraphs of that artifact exist to describe the mechanical re-stamping.

A record here names the function and hashes what that function DOES.
`behaviorBytes` (`internal/le/rfc/tags.go`) strips comments and whitespace, so a
reworded comment, a reflow, an inserted header and a blank line each leave the
record verified, while a changed assertion or a rewritten producer voids it. It
is also the predicate `ChangedTags` uses to answer "did this unit's behavior
change", so a record goes stale exactly when the obligation says the unit moved.
A line number is refused outright: `fingerprintKey` rejects the retired
`<path>:<line>` form for both keys.

Measured over this checkout's own records: a nine-line header prepended to every
file they name, which is the edit that cost the audit artifact two paragraphs,
leaves all three verified (`TestDiscriminationRealRecordsSurviveAMechanicalRename`).

## Why the claim is hashed apart from the unit

`behaviorBytes` strips comments, and an RFC tag's claim IS a comment. Without a
field of its own, a proof sealed against a modest claim survives that claim
being widened: an author proves what the body checks, then rewrites the sentence
to say more, with no code edit at all, and the gate publishes the wider claim as
proven. That is the over-claim this artifact exists to refuse, in its cheapest
form, and every mechanism watching for a changed ASSERTION misses it.

`claim-sha` hashes the comment PARAGRAPH the tag opens: the words after the
polarity on the tag's own line, plus every comment line under it, up to the next
tag, an empty comment line, or the first line that is not a comment. 2,701 of
this checkout's 3,900 tags carry a claim that runs past the tag's own line, so
hashing one line would leave two thirds of the corpus free to widen. Whitespace
runs collapse to one space, so re-wrapping a sentence changes nothing.

The accepted cost is stated rather than hidden: rewording a claim, a typo fix
included, stales the record and owes a re-record. An unrelated comment elsewhere
in the unit does not, which is the pair that makes it a property rather than a
rule that fires on every edit.

## The routes (closed set)

| Route | Means | Counted as |
|---|---|---|
| `mutant` | one line of the producer was replaced from a gomu-format report entry, which gomu made or an author wrote | proven |
| `revert` | the producer was disabled by hand, which is the method `docs/contributing/testing.md` already prescribes | proven |
| `no-break` | no expressible break exists | escaped |

`no-break` is DEBT, not evidence, and is counted apart everywhere it is
published. It carries no `producer-sha` and no `break`, because it states there
is nothing to observe. It still names what ties it to THIS claim, and which field
carries that tie depends on the reason.

A `mutant` record is recorded from a gomu-format report. The recorder applies
the entry the selector names, whatever its status, resolves the mutated line to
its enclosing producer function (`functionAtLine`), and runs two consecutive
broken observations under the same overlay. Both runs MUST fail naming the
tagged unit. If the second pass stays green, `./le rfc record` refuses the flaky
red and writes nothing. Recording a `mutant` record over an existing `revert`
record on the same cover replaces the `revert` record in place. A hand-written
entry breaks one statement (`docs/contributing/rfc-conformance-gates.md`,
"Producing a record: the two proof routes"). The proposer is narrower. Only a
KILLED mutant inside code the tagged unit's own coverage profile executes is
ever proposed: a NOT_VIABLE mutant does not compile, a SURVIVED one is noticed
by no test in the package, and a mutant the unit never reaches cannot redden it.
`./le rfc discriminate <selector> report <path>` prints the candidates for
unproven unit tags, best first, where best is the count of symbols the tag's own
prose names that the break's text touches. Adding `upgrade`
(`./le rfc discriminate stem <stem> report <path> upgrade`) runs the same
proposer over existing verified `revert` records on mutatable Go unit carriers.

A `revert` record disables one producing FUNCTION, which is the method
`docs/contributing/testing.md` prescribes. The body is replaced by a halt, and
`break` records that. `./le rfc record` applies it, runs the tagged unit, and
requires a failure that NAMES that unit.

**Route ratchet for unit carriers:** a new or changed proof on a Go unit carrier
whose producer `gomu` can mutate (a readable `.go` file declaring at least one
function, carrying no Go build constraint or GOOS/GOARCH filename suffix, and
not under `.gomuignore`) MUST take the `mutant` route. Both `./le rfc record`
and `./le rfc check` refuse a new or changed `revert` record on a mutatable Go
unit carrier, and fail closed when the producer file cannot be read. Proof
strength is also monotonic: replacing a `HEAD^` or `HEAD` `mutant` record with a
`revert` record on the same cover is refused. Untouched grandfathered `revert`
records present at `HEAD^`, unmutatable Go unit producers, and `.ci` or interop
carriers with a valid `citation` remain admitted on `revert`.

## The escape's reasons (closed set, each precondition checked)

An escape says no break exists. That is a claim about the tree, and the gate
goes and checks it, in the shape `checkSuperseded` already has for its four
dispositions. An unconditioned reason would make the escape cheaper than a
proof, so the escaped count would climb faster than the proven one.

Each reason's fact is about a FILE or a CARRIER KIND, and neither is about one
tag: a declaration-only file exists in every package, and `interop` is a property
of 37 tags at once. So each reason ALSO carries a tie to the claim it discharges,
and both halves are checked.

| Reason | Claims | The gate CHECKS | The tie to the claim |
|---|---|---|---|
| `foreign-producer` | the behavior is produced by an implementation this repository does not build, so no edit here can falsify the claim | the carrier kind is `interop`, and the record names no producer | the `citation` names a `fail(N, ...)` number the tagged checker writes out |
| `declaration-only` | the code the claim rests on holds no function body: a table, an embed, a registration list | the named producer file declares no function | the tag's own claim names an identifier that file declares |
| `generated-producer` | the producer is generated, so a break is undone by the next generator run | the named producer's file carries the `// Code generated ... DO NOT EDIT.` line | the same: the tag's claim names something that file declares |
| `kernel-producer` | the Linux kernel produces the behavior from the packet alone, and no state Ze installs decides it, so no break of Ze's code can falsify the claim | the carrier kind is `unit` and its file builds for Linux and for no other system; the record names no producer; the RFC summary's `Implementation` is `mixed` or `third-party` and its reason names each of the record's `kernel-functions`; every Ze package the unit imports carries a `ze-state-excluded` entry | the `citation` is a span of at least three words of the tag's own claim. The record also names `later-route: patched-kernel`, because a patched kernel could prove it, so every such row stays owed work |

Coverage cannot supply the second tie. A declaration-only file carries no
statement, so a coverage profile holds no block for it and can never show the
tagged unit reaching it. The claim is what is left, and `claim-sha` pins its
wording.

Both producer-naming reasons owe a third fact, and it is about the FILE the
record picked. The producer must be code the tagged unit REACHES: for a Go unit,
its own package or a package its file imports; for a `.ci` or an interop
scenario, which runs the whole daemon, any file the Go tool compiles, and
nothing under `testdata/`. Without it the two facts above are properties of a
file rather than of this test, and 605 of the 4,020 claims in the tree carry a
whole word that some function-free file somewhere declares (measured
2026-08-31), so an author who could not prove a claim could go and find the file
that fits the words. A producer naming a function its file does not declare is
refused for the same reason: each fact reads the whole file, so an unresolved
symbol would sit in the record read by nothing.

One refusal comes before the reason is read: a `unit`-carrier tag whose producer
resolves and sits in a file `gomu` mutates is REFUSED the escape whatever reason
it offers. A break can be generated for it, so "no break exists" is false about
it. Both this escape refusal (`escapeCheck.gomuCanBreak`) and the route ratchet
(`checkDiscriminationRatchet`) share one mutatable-producer predicate
(`judgeProducerMutability` and `fileHasBuildConstraint` in
`internal/le/rfc/discriminate_escape.go`). It runs on the GATE's own path, so a
hand-written record meets it too.

## Refusals

`./le rfc check` refuses, and each refusal reds the gate rather than skipping a
record. A corrupt or unreadable file is refused whole: a record that cannot be
read must never present as a corpus with nothing proven
(`ai/rules/principles.md`).

| Refuses | Why |
|---|---|
| A file that cannot be parsed, an unknown JSON key, a record whose `rid` disagrees with its file name, or a per-RFC file of the retired layout | A half-read record is the shape a false proof takes |
| A polarity, a route, a key or a fingerprint outside its closed form | The same |
| A record naming a requirement no summary declares | A proof of an obligation nobody wrote down proves nothing |
| Two records claiming one requirement, polarity and tagged unit | The proven count is published, and a duplicate inflates it |
| A record whose `unit-sha` or `claim-sha` no longer matches COMMITTED code | Nothing observed the red in the test that was committed, or it was observed about a different sentence. A change to the producer, changed, renamed or removed, is not refused: the proof belongs to its test, and the unchanged test still catches what it caught (`ai/META-DECISIONS.md`, "Test changes"). The drift is judged against HEAD (owner decision, 2026-08-31), at the granularity the record fingerprints; one staled by an edit nobody has committed is reported on a `discrimination:` line, counted as proven by nothing, and reds the gate at the commit that carries the edit |
| A tagged unit the TIP COMMIT added against `HEAD^`, on a gated requirement of an enrolled RFC, with no verified record | The obligation is what a CHANGE adds, and a floor that only forbids going below zero proves nothing. A tag nobody has committed is not that change |
| A record committed at HEAD, deleted from the tree, while its tag is still there | The proven set only goes up |
| A functional or interop record citing an assertion its carrier does not contain, or citing none at all | No generated break reaches either carrier, so the citation is what ties the recorded red to one assertion rather than to the whole suite |
| A new or changed `revert` record since `HEAD^` on a mutatable Go unit carrier, or an unreadable unit producer | A unit producer `gomu` can mutate MUST take `route mutant` rather than a whole-function panic halt. Untouched grandfathered `revert` records, unmutatable unit producers, and `.ci` or interop carriers with a `citation` remain admitted |
| A `HEAD^` or `HEAD` `mutant` record replaced by a `revert` record on the same cover | Proof strength is monotonic. A cover proven by a targeted `mutant` break cannot downgrade to a whole-function `revert` halt |
| An escape whose reason is outside the closed set, whose precondition no longer holds, that names code the tagged unit does not reach, or that is not tied to the claim it discharges | A reason checked on its own discharges every tag equally, which is a blanket opt-out with a green bar on top |

One state is NOT refused. A record whose TAG is gone -- the test deleted, or its
function renamed -- is REPORTED as removable on a `discrimination:` line of its
own and counted as proven by nothing. A record dies with the tag it proves, so
an orphan has nothing left to be wrong about, and billing the session that
correctly deleted a tag would make deleting one more expensive than leaving it.

## Derived versus authored

Only `rid`, `polarity`, `unit`, `route`, `producer`, `citation`, `reason`,
`kernel-functions`, `ze-state-excluded` and `later-route` are
authored. All three fingerprints are DERIVED, and so is `break` and every
published count. Editing a
fingerprint to make a red go green fails the shape check, and matching one by
hand publishes a red nobody observed, which is the single failure this artifact
exists to prevent.
