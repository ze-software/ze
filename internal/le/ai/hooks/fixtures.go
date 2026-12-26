// Design: docs/architecture/core-design.md -- native Go gates run through le
// Overview: hookcheck.go -- selftest orchestration and structured report
//
// Typed fixture data owns the former producer population. Native probes protect
// each category, and a source digest detects drift in the actual hook files.
package aihooks

import (
	stdcontext "context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	docconsistency "github.com/ze-software/ze/internal/le/doc/consistency"
	"github.com/ze-software/ze/internal/le/hookruntime"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/rfc"
	"github.com/ze-software/ze/internal/le/spec/design/designtest"
	testweakened "github.com/ze-software/ze/internal/le/test/weakened"
)

const (
	fixtureSitesExpected       = 413
	fixtureChecksExpected      = 574
	fixtureUniqueNamesExpected = 574
	fixtureCategoriesExpected  = 27
)

var (
	// Re-sealed 2026-09-25 for the same spec, Phase 2: one site message names
	// `./le ai rules index-update` (since renamed `ai rules update index`).
	// No exit code changed.
	// Re-sealed 2026-09-26: the owner removed the hooks that judged wording. The
	// Stop hook no longer matches phrases, and the agent-brief gate, the LSP gate
	// and the two per-prompt reminders are gone with their fixtures.
	// Re-sealed 2026-10-23 for spec-plan-release-organization: the delegation
	// message names plan/post-release/engineering/spec-fixture.md. No verdict,
	// fixture identity, generator or population changed.
	// Re-sealed 2026-10-23: the spec validator asks for any `./le test` or
	// `./le verify` command rather than `./le verify worktree`, and the site
	// validate-spec-verify-current-fast-accepted names the targeted form.
	// Re-sealed 2026-10-24 for spec-weakening-approval-lives-in-the-commit: the
	// weakened-hatch sites expect the `./le test weakened approve` command in
	// place of a ledger shard row.
	// Re-sealed 2026-10-26 for spec-le-cli-usability D-P4-reseal (owner
	// approved): the rendered-rule site expects `./le ai rules update index`,
	// the Phase 4 spelling of `ai rules index-update`. No exit code changed.
	// Re-sealed 2026-10-26 when test changes moved from the owner to the
	// ze-test-judge agent: the weakened-missing-row site expects
	// `/ze-test-judge` in place of `ask Thomas first`. No exit code changed.
	// Re-sealed 2026-11-09 for spec-tooling-one-off-defects P-8: the
	// rendered-rule site expects `./le ai rules update render`, the command
	// writeRenderedRule now names; `update index` was retired with
	// ai/rules/INDEX.md. No exit code changed.
	// Re-sealed 2026-11-10 for the same P-8 work: the rendered-rule site also
	// expects `./le ai rules update condensed`, the second command
	// writeRenderedRule names, and keeps its exit-2 refusal.
	// Re-sealed 2026-11-11 for spec-agent-economy-1-call-shape phase 4: the
	// session-id site that pinned the deleted command rewrite gives way to four
	// identity-check sites (AC-1 to AC-4, two of them exit-2 refusals), and the
	// three parent-export sites are named identity-line with their exits kept.
	// Re-derived 2026-11-11 for spec-agent-economy-6-shell-parser (phases 2-5).
	// Phase 5: five session-id sites join, one per BASH_GOLDEN row the parse
	// tree loosened, each run as a subagent with no identity line and expecting
	// exit 0. 396 sites are 401. No existing site changed.
	// Re-sealed 2026-11-12 for spec-lint-backlog-3-test-tooling: the
	// validate-spec-verification-status-accepted site's not-contains needle is
	// `is not a declared status`, the reworded undeclared-Status refusal in
	// specstatus.go, in place of `Invalid Status`. No exit code changed.
	// Re-sealed 2026-11-13 for spec-main-thread-schedules-heavy-work: five
	// session-id sites join for the subagent heavy-work check
	// (bashSubagentHeavy), three exit-2 hand-backs that name the header and end
	// with the typed command, and two exit-0 lines that start nothing heavy.
	// 401 sites are 406. No existing site changed. Sealed after the
	// independent review, which was the closure review of that spec.
	// Re-sealed 2026-11-14 for spec-agent-economy-3-preamble: two
	// subagent-context sites join for the agent rule set, one for an agent
	// type whose mirrored definition omits the instruction files (the start
	// text carries the rule set) and one whose definition loads them (it
	// carries none), each run through the hook by
	// TestSubagentRuleSetSitesMatchTheHook. 406 sites are 408. No existing site
	// changed. Sealed after five independent reviews.
	// Re-sealed 2026-11-20 for spec-design-needs-owner-approval: three
	// categories join, design-decisions-read (writeDesignDoorsRead owes the
	// Design decisions section of each page a file's // Design: header names),
	// owner-record (bashOwnerRecord refuses a shell write under
	// tmp/spec-design/) and spec-ready (writeSpecReady refuses a subagent's
	// ready move and an unapproved one). 408 sites are 411. No existing site
	// changed. Sealed after the independent closure review of that spec.
	// Re-sealed 2026-11-29 for the Subsystems changed rule: two validate-spec
	// sites join, a spec declaring only `## Subsystems changed` accepted and one
	// declaring neither it nor `## Files to Modify` refused (exit 2), each run
	// through the hook by TestSubsystemsValidateSpecSitesMatchTheHook; and the
	// design-gate-message-names-both-sections needle names the reworded
	// design-evidence refusal, which says a declared directory names no
	// producer. 411 sites are 413. No exit code changed.
	fixtureSiteDigest = [sha256.Size]byte{
		0x6d, 0x81, 0x86, 0x74, 0xe1, 0xae, 0xeb, 0xb1,
		0x51, 0x87, 0x2f, 0x2e, 0x2a, 0x5d, 0x4b, 0xf6,
		0xdd, 0x16, 0xc2, 0xef, 0x62, 0xb7, 0x90, 0xe3,
		0x50, 0x65, 0xb4, 0xad, 0x84, 0x42, 0xf2, 0x3c,
	}
	// Re-sealed 2026-09-25 for the same spec, Phase 2: it hashes the site and
	// category text above, which name the subject-first commands.
	// Re-sealed 2026-09-26: the owner removed the hooks that judged wording. The
	// Stop hook no longer matches phrases, and the agent-brief gate, the LSP gate
	// and the two per-prompt reminders are gone with their fixtures.
	// Re-sealed 2026-10-23 for spec-plan-release-organization: the expanded
	// delegation fixture carries the same relocated spec path as its site.
	// Re-sealed 2026-10-23: the expanded catalog carries the new
	// validate-spec-verify-current-fast-accepted fixture.
	// Re-sealed 2026-10-24 for spec-weakening-approval-lives-in-the-commit: the
	// weakened-hatch fixture tree writes the owner's approval file under the
	// main thread's commit namespace instead of a ledger shard.
	// Re-sealed 2026-10-26 for spec-le-cli-usability D-P4-reseal (owner
	// approved): the expanded rendered-rule fixture carries the same
	// `./le ai rules update index` text as its site.
	// Re-sealed 2026-10-26 when test changes moved from the owner to the
	// ze-test-judge agent: the expanded weakened-missing-row fixture carries
	// the same `/ze-test-judge` needle as its site in place of
	// `ask Thomas first`. No exit code changed.
	// Re-sealed 2026-11-09 for spec-tooling-one-off-defects P-8: the expanded
	// rendered-rule fixture carries the same `./le ai rules update render`
	// needle as its site.
	// Re-sealed 2026-11-10: the same fixture also carries the
	// `./le ai rules update condensed` needle. No site was removed.
	// Re-sealed 2026-11-11 for spec-agent-economy-1-call-shape phase 4: the
	// same four identity-check rows and three renamed identity-line rows as
	// fixtureSiteDigest; the rewrite row is gone.
	// Re-derived 2026-11-11 for spec-agent-economy-6-shell-parser (phases 2-5).
	// Phase 5: the same five reader-row sites as fixtureSiteDigest expand to
	// five fixtures. 541 fixtures are 546.
	// Re-sealed 2026-11-12 for spec-lint-backlog-3-test-tooling: the expanded
	// validate-spec-verification-status-accepted fixture carries the same
	// `is not a declared status` needle as its site.
	// Re-sealed 2026-11-13 for spec-main-thread-schedules-heavy-work: the same
	// five heavy-work sites as fixtureSiteDigest expand to five fixtures, and
	// every fixture after them moves five sites down. 546 fixtures are 551.
	// Sealed after the independent review, which was the closure review of
	// that spec.
	// Re-sealed 2026-11-14 for spec-agent-economy-3-preamble: the same two
	// subagent rule-set sites as fixtureSiteDigest expand to their fixtures.
	// Sealed after five independent reviews.
	// Re-sealed 2026-11-20 for spec-design-needs-owner-approval: the same three
	// sites as fixtureSiteDigest expand to 19 fixtures (10 design-decisions-read,
	// 5 owner-record, 4 spec-ready), and the design-ref allow tree also writes
	// the page its header names. 553 fixtures are 572. Sealed after the
	// independent closure review of that spec.
	// Re-sealed 2026-11-29 for the Subsystems changed rule: the same two
	// validate-spec sites as fixtureSiteDigest expand to two fixtures, every
	// fixture after them moves two sites down, and the renamed design-gate
	// needle is carried. 572 fixtures are 574.
	fixtureCatalogDigest = [sha256.Size]byte{
		0x6a, 0xe1, 0xb4, 0x25, 0x79, 0x14, 0x4c, 0x88,
		0x80, 0xe1, 0x3d, 0x6b, 0x8b, 0xcc, 0x6b, 0x8c,
		0xc6, 0x3e, 0xe6, 0xc8, 0x87, 0x8e, 0xd6, 0x59,
		0x1f, 0x03, 0xf4, 0xf1, 0x68, 0xed, 0x6d, 0xf2,
	}
	// Re-sealed 2026-09-24 for spec-le-subject-first-command-tree:
	// the design-ref producer moved from internal/le/consistency to
	// internal/le/doc/consistency. One producer path, no category or verdict.
	// Re-sealed 2026-09-25 for the same spec, Phase 2: the raw-job-admission
	// category's allowed example is `./le test unit core`.
	// Re-sealed 2026-09-26: the owner removed the hooks that judged wording. The
	// Stop hook no longer matches phrases, and the agent-brief gate, the LSP gate
	// and the two per-prompt reminders are gone with their fixtures.
	// Re-sealed 2026-10-23 for spec-plan-release-organization: governed-doc
	// allow/refuse examples use the current post-release/engineering category.
	// The category population and producer mappings are unchanged.
	// Re-sealed 2026-10-23: the validate-spec allow probe names
	// `./le verify current fast` instead of `./le verify worktree`.
	// Re-sealed 2026-11-09 for spec-tooling-one-off-defects P-8: test-first's
	// producer moved from writeSpecStatus, which judges spec status, to the
	// commit gate's testCoverageProblemsSelected, and its allow and refuse
	// values became the commit's paths.
	// Re-sealed 2026-11-20 for spec-design-needs-owner-approval: three
	// categories join with their producers (design-decisions-read on
	// writeDesignDoorsRead, owner-record on bashOwnerRecord, spec-ready on
	// writeSpecReady), 24 categories are 27, and the design-ref allow value is
	// spelled from probeDesignPage. Sealed after the independent closure review
	// of that spec.
	fixtureCategoryDigest = [sha256.Size]byte{
		0x80, 0x0d, 0xce, 0x57, 0xee, 0x42, 0x40, 0xa8,
		0xcd, 0x7d, 0x5c, 0x1e, 0x55, 0x68, 0x18, 0x0e,
		0x7e, 0xdc, 0x34, 0x66, 0x5d, 0xda, 0xc7, 0x30,
		0x87, 0x29, 0x7e, 0xed, 0xc0, 0xe2, 0x18, 0x3b,
	}
	// Re-sealed 2026-09-25 for spec-le-subject-first-command-tree:
	// the weakened-test action and proposed-edit owners moved from
	// internal/le/testweakened to internal/le/test/weakened. Two owner paths,
	// no boundary or verdict.
	fixtureBoundaryDigest = [sha256.Size]byte{
		0xe7, 0x36, 0xfc, 0xa9, 0x7d, 0x8e, 0xc4, 0x31,
		0x7a, 0x8a, 0xd8, 0xad, 0x70, 0x07, 0x8e, 0xa4,
		0xbc, 0x4d, 0xe3, 0x06, 0xdd, 0x30, 0x9e, 0x40,
		0x53, 0xc2, 0xe6, 0x97, 0xb3, 0x02, 0xa5, 0xb0,
	}
	// Updated 2026-09-11: postInvalidateDerived joined posttool-writeedit and
	// preMaterializeDerived joined pretool-bash, with the two hardcoded
	// os.Stat blocks in hookSessionStart replaced by a loop over
	// internal/le/derived. Neither check judges an edit, so neither adds a
	// refusal this population would describe: each answers by removing or
	// rebuilding a file, and its polarities are driven through hookruntime.Probe
	// in internal/le/hookruntime (postwrite_test.go, bash_test.go) and end to
	// end in internal/le/derived/derived_test.go.
	//
	// Moved again on review: the write check now accumulates its refusals
	// instead of returning at the first, `tracked` fails CLOSED on a stat error
	// that is not ErrNotExist, and the read check matches a directory holding
	// an artifact as well as its full path. Each polarity is driven through
	// Probe in that package's own tests.
	//
	// Moved a third time on review round 2: hookSessionStart went back to
	// rebuilding only an ABSENT artifact, because the hook carries a 5 second
	// timeout in .claude/settings.json. None of that adds a refusal this
	// population describes; TestSessionStartLeavesAPresentArtifactAlone
	// (internal/le/hookruntime/lifecycle_test.go) holds the bound.
	//
	// Moved a fourth time, over the four commits of the derived-indexes spec
	// that landed after the third move: bd11ff12af, 8ae7424594, 6126dad349 and
	// 940fb364fb. Three producer changes and one comment. A read now asks
	// whether the artifact is WHOLE rather than whether it is PRESENT, which is
	// a question a stat cannot settle for a directory (artifactWhole, bash.go).
	// Session start builds only an artifact whose registration says so, because
	// the renders are not the same size and the hook's budget is fixed
	// (derived.SessionStartPolicy, lifecycle.go). An invalidation removes a
	// directory artifact whole, because os.Remove refuses a directory that holds
	// anything and such an artifact would otherwise sit there stale
	// (removeArtifact, postwrite.go). None of the three adds a refusal this
	// population describes, so no fixture is owed.
	// Updated 2026-09-21: the owner removed the review model restriction.
	// TestReviewAgentHasNoModelRestriction covers the dispatcher behavior.
	// Updated 2026-09-24 for b9779d6fbb, which removed the verification-archive
	// exemption from the weakened-test actions, and 90f52dabe9, which makes
	// AGENTS.md the one instruction file. The write hook refused both root
	// instruction files before and still does; only the refusal text for
	// CLAUDE.md changed. Neither adds a refusal this population describes, so
	// no fixture is owed.
	//
	// Re-sealed 2026-09-24 for spec-le-subject-first-command-tree:
	// the hook sources import the moved packages under their new paths
	// (internal/le/ai/sync, internal/le/ai/rules, internal/le/doc/ste,
	// internal/le/doc/index) and name `le ai hooks` and `le ai sync update` in
	// comments and messages. No hook decision changed.
	// Re-sealed 2026-09-25 for the same spec: writeedit.go imports the
	// weakened-test checker from internal/le/test/weakened, under the alias
	// testweakened that goimports writes because the package clause no longer
	// matches the directory name. One import line, no hook decision changed.
	// Re-sealed 2026-09-25 for the same spec, Phase 1c: bash.go admits the
	// renamed harness. harnessRunner treated the harness binary names (and
	// their cross-build suffixes) as the functional runner, and
	// heavyArea reads the subject-first `le test <suite>` spelling, with `test
	// harness` heavy. Pinned by TestBashHookAdmitsLeTest in bash_test.go.
	// Re-sealed 2026-09-25 for the same spec, Phase 2: heavyArea in bash.go
	// treats `le go lint` as heavy (the new name of `verify lint`), and the
	// parity model in parity.go reads `ai hooks unit` beside `hook-check unit`.
	// Pinned by TestLossyPipeReadsTheTwoWordArea.
	// Re-sealed 2026-09-25 for the same spec, Phase 3: heavyArea in bash.go
	// reads a suite only under `test`, because the retired top-level suite names
	// answer `unknown command`. Pinned by TestLossyPipeReadsTheTwoWordArea.
	// Re-sealed 2026-09-25 for the same spec, final pass: goimports names the
	// moved packages lepath, leroot and specpath in the hookruntime import
	// blocks, because their package clauses no longer match the directory
	// names. Import lines only, no hook decision changed.
	// Re-sealed 2026-09-25 at closure: the heavyArea comment in
	// hookruntime/bash.go lost stale text. Comment only, no hook decision changed.
	// Re-sealed 2026-09-26: the owner removed the hooks that judged wording. The
	// Stop hook no longer matches phrases, and the agent-brief gate, the LSP gate
	// and the two per-prompt reminders are gone with their fixtures. The same
	// seal covers bash.go, whose test-deletion check now reads each command's own
	// operands.
	// Re-sealed 2026-09-26 again: the bash.go test-deletion check is line-wide and fail-closed.
	// Re-sealed 2026-09-27: writeStyleGuideRead refuses a Go write until the
	// context read the style guide, recorded by hookSourceRead and bashStyleGuideRead.
	// Pinned by styleguide_test.go in hookruntime. Only a whole read counts:
	// a Read with no offset and a limit that reaches the last line, or a Bash
	// cat, bat, nl, less or more of the file with no pipe, redirection,
	// substitution or +N start line.
	// Re-sealed 2026-09-27 after lint and compound-guard fixes: split guards in
	// runsDeletion, testPath and hookStop; hookSessionStart returns nothing.
	// Re-sealed 2026-10-05 over unchanged committed source inputs.
	// Re-sealed 2026-10-12 over three reviewed edits that change no verdict:
	// runtime.go checkName uses strings.CutLast (59e2927e52), lifecycle.go
	// reads the spec Status vocabulary from specstatus (69893c680c), and the
	// bash.go staging refusal names `remove` without a prior rm (07ad5adb5d).
	//
	// Re-sealed 2026-10-14 over the per-agent identity: session.go exports
	// ZE_AGENT_ID beside the parent session id and reads a spec claim per
	// agent with the parent's as fallback, lifecycle.go and writeedit.go read
	// claims through it, and writeWeakening keys the shard on the payload's
	// agent and the RFC approval on the main thread's namespace. Review round
	// 1: the prefix writer blocks (exit 2) an agent id that cannot name a file
	// instead of prefixing nothing, runtime.go returns that code, and the
	// style-guide marker joins session and agent through
	// lepath.AgentFingerprint. Review round 2: an agent id with an absent or
	// unsafe payload session id blocks the Bash prefix and the weakening check
	// (exit 2) instead of running as the main thread. 2026-10-18: the
	// wait-loop refusal names `./le verify current`, the removed `mode full`
	// spelling gone.
	// Re-sealed 2026-10-20 for the design-door gate: writeDesignDoorsRead
	// (writeedit.go, with its door parsing in readgate.go, now a hashed
	// source) refuses a Go, YANG or templ write until the context read
	// ai/doors/system.md and every door whose
	// door-base header is the longest prefix of the file, each in full. The
	// style guide and the doors share one read record (documentReadMarker,
	// gatedDocument), so bashStyleGuideRead became bashDocumentRead and the
	// style-guide marker is now .doc-read-<escaped path>-<fingerprint>. Pinned
	// by doorgate_test.go and styleguide_test.go in hookruntime. No fixture
	// category is owed: the style gate it extends has none, and Probe reaches
	// the new check through the registry. Review round 1: a page under
	// ai/doors other than README.md with no usable header refuses, a file
	// outside the checkout after symlink resolution is not gated, the
	// unreadable-doors refusal is split by cause, and the marker escapes `+`.
	// Re-sealed 2026-10-23 for spec-plan-release-organization: subagent context
	// resolves the claim in current categories (and explains resolution errors),
	// validation refuses obsolete categories, and design evidence uses current
	// spec discovery. Also includes the previously committed a887d11f38 cleanup:
	// FieldsSeq in doorBases and AsType in writeDesignDoorsRead, with unchanged
	// behavior. The prior seal matches the sources immediately before that commit.
	// Re-sealed 2026-10-23: validateSpecText accepts any `./le test` or
	// `./le verify` command in place of the literal `./le verify worktree`.
	// Re-sealed 2026-10-23 (spec-verification-debt-derived, phase 4b): the
	// session-start hook reports the derived verification debt
	// (reportDerivedDebt over commit.DebtWarning) in place of the ledger, and
	// the bash parity allows the `push` verb in place of the retired debt verbs.
	// Re-sealed 2026-10-23 (spec-verification-debt-derived, review round 2):
	// the reportDerivedDebt comment now defers to derivedDebt.owed and names
	// the warning for a covered HEAD whose push is refused. Comment only.
	// Re-sealed 2026-10-24 for spec-weakening-approval-lives-in-the-commit:
	// writeWeakening keys the approval on the main thread's commit namespace,
	// and the session-start text no longer names ledger shards. Re-sealed
	// again for its review: the hook reads approvals through the shared
	// LoadApprovals, which refuses a bare unit and a row a landed commit used.
	// Re-sealed again for its second review: the audit skips a message line
	// whose unit is malformed, the shared approval code refuses one unit
	// changed in two directories (SharedUnits), and rfc.TrailerLanded exempts
	// only git's exact "not a git repository" message.
	// Re-sealed 2026-10-25: the lossy-pipe refusal and the spec checklist
	// hint name `./le verify changed` (35421aae45), and the weakening approve
	// action's parameters declare their kind and help (f21dd47e50). Text and
	// metadata only; no verdict changed.
	// Re-sealed 2026-10-25 for D-P7-short-long (AC-55): the weakened area's
	// actions declare a one-line Summary and its keyword Help lines fit 60
	// characters. Text only; no verdict changed.
	// Re-sealed 2026-10-25 for the Phase 4 rename of `ai sync write` to `ai
	// sync update`: the session-start hint names the new spelling. Text only;
	// no verdict changed.
	// Re-sealed 2026-10-26 for the Phase 4 rename of `le test rpki` to `le
	// mock rpki` (c699212581): one bash.go comment names the new spelling.
	// Comment only; no verdict changed.
	// Re-sealed 2026-10-26 for the Phase 4 move of `le commit audit` to `le
	// test weakened check`: weakened/actions.go gains the check action and a
	// Does word on proposed. The proposed hook's answer is unchanged.
	// Re-sealed 2026-10-26: postFormatGo says a lint run that did not complete
	// as not run instead of passing it, and posttool-bash (postbash.go, now in
	// the runtime source scope) names Go files a shell command left unformatted. Neither
	// refuses an edit this population describes: both report after the tool
	// ran, and their polarities are driven through Probe and postLintVerdict in
	// internal/le/hookruntime (postbash_test.go, postwrite_test.go).
	// Re-sealed 2026-10-26: the post-edit lint blocks only on the edited file
	// or a package that does not build, the post-command gofmt blocks only on a
	// file the command names, and a blocking run drops code-0 hints. Each is a
	// post-tool report that blocks less; none refuses an edit this population
	// describes (postwrite_test.go, postbash_test.go, runtime_test.go).
	// Re-sealed 2026-10-29 over three committed changes and one lint repair:
	// 8a109bc036 lets the weakening check pass a file outside the checkout
	// (TestWeakeningPassesAFileOutsideTheCheckout), 9b751cd2fc moves the plan
	// file refusal from .claude/plan/ to plan/drafts/ze-plan-<name>, and
	// 85e880d9aa makes the startup hook name TRIGGERS.md. The lint repair
	// ranges over strings.FieldsSeq in postbash.go and names the Bash tool
	// through the toolBash constant in runtime.go; neither changes a verdict.
	// Each committed change states its own refusal change and carries its own
	// test.
	// Re-sealed 2026-10-31: writeSpecDoorsRead (specdoors.go, now in the
	// population) refuses a spec write until system.md and the doors covering
	// the paths the spec names are read, and writeDesignDoorsRead shares its
	// door computation through unreadDoors with no verdict changed
	// (specdoors_test.go, doorgate_test.go).
	// Re-sealed 2026-10-31: writeSpecMechanisms (specmechanisms.go, now in the
	// population) refuses a spec edit whose result claims a design (design,
	// ready, in-progress, verification) with no Existing Mechanisms table row
	// (specmechanisms_test.go).
	// Re-sealed 2026-11-02: c3e5b84658 adds the bash-timestamp case to
	// runLifecycleHook (lifecycle.go), a display-only hook that answers 0 and
	// never blocks (TestBashTimestampPrintsOncePerQuietGap). No other source in
	// the population changed, and no existing verdict changed.
	// Re-sealed 2026-11-02: timestamp.go, the bash-timestamp hook body, joins
	// the population like every other hook body, and the bash-timestamp case
	// in lifecycle.go answers 0 itself because hookBashTimestamp now returns no
	// exit code (an unparam finding: it always answered 0). The hook still
	// answers 0 and never blocks; no existing verdict changed.
	// Re-sealed 2026-11-02: no agent runs any ./le verify command
	// (ai/META-DECISIONS.md), so the session-start check reportDerivedDebt
	// (lifecycle.go) is named "push debt", its comment and stderr note say
	// push debt, and the warning it prints from commit.DebtWarning names no
	// verify. The lossy-pipe refusal (bash.go) teaches a scoped test run in
	// place of ./le verify changed, and the spec validator's message
	// (lifecycle.go validateSpecText) no longer names a verify. It still never
	// blocks; no existing verdict changed.
	// Re-sealed 2026-11-06: the design-evidence gate (designevidence.go
	// designSubjects) judges existence only for paths the proposed spec text
	// still cites, so the edit that corrects a stale citation is no longer
	// refused by the path it removes. A kept or added missing path refuses as
	// before; no other verdict changed.
	// Re-sealed 2026-11-07: designSubjects judges an ambiguous path (one that
	// matches several files) only in the proposed text, so the edit that
	// replaces a bare name with its full path is no longer refused by the name
	// it removes. A kept or added ambiguous name refuses as before.
	// Re-sealed 2026-11-08: specmechanisms.Problem (census.go, criteria.go,
	// now in the population) also refuses a design-or-later spec written from
	// the current template (a Changed-Wire Census heading or a Permitted
	// Survivors column) whose census leaves a wire without a writer or reader
	// row, or whose Acceptance Criteria row states only an absence or leaves
	// Permitted Survivors empty (internal/le/spec/one_off_proof_test.go). A spec
	// carrying neither structure keeps its verdict, and the Existing Mechanisms
	// verdict is unchanged.
	// Re-sealed 2026-11-09 for spec-tooling-one-off-defects P-8: the scope
	// gains internal/le/commit (test-first's producer), writeRenderedRule names
	// `./le ai rules update render`, and preserveState in internal/le/session
	// starts a snapshot only at a block start.
	// Re-sealed 2026-11-10 for P-8: writeRenderedRule names both generators,
	// and preserveState keeps a Markdown code fence and a non-first title
	// inside their authored block, and ends a block at its separator.
	// Re-sealed 2026-11-11 for spec-agent-economy-1-call-shape (18f0f40a19,
	// 614ce4ebea, 48a98fb9d4): the hook checks the identity line a subagent
	// types instead of rewriting its command, the guards judge commands on a
	// modeled reader line and keep HEAD's text verdict elsewhere, the build
	// guard refuses a whole-tree build (umbrella D-4), the piped-command and
	// test-deletion refusals name the admitted form, and a refused call costs
	// no budget. Each commit carries its own tests.
	// Re-sealed 2026-11-11 for spec-agent-economy-2-scoped-test phase 6: the
	// raw-job refusal (rawheavy.go, moved out of bash.go) names the short
	// package action for a go test or go vet it expresses exactly and refuses
	// a raw go vet, which nothing refused before (stricter, AC-7); commit
	// create gains the body-file keyword in internal/le/commit; the review
	// fixes I1 and N1-N5 reword the refusals. Pinned by the raw tests in
	// hookruntime/bash_test.go, refusal_messages_test.go and body_file_test.go.
	// Re-sealed 2026-11-11 for spec-agent-economy-6-shell-parser phase 2
	// (e7e1d95731, 04caac807e, 1c2220b392, ff53c0b945, 2ec3034f3d): a lone
	// source builtin behind a wrapper is refused and the raw-job refusal
	// advises the quiet form; the guard verdicts are recorded as a table the
	// parser replacement must keep; launcher option values, toolchain build
	// flags (-toolexec, -overlay, -modfile) and braced tmp paths are refused by
	// the text judgement; each line is parsed once with mvdan.cc/sh, a parser
	// panic reads as did-not-parse. Also covers 9e21d84edf (doc-links ignore
	// comments on test fixtures only). Each commit carries its own tests; the
	// strongest-tier phase 2 review found 0 BLOCKER and its issues are fixed.
	// The spec re-derives the seal again in phase 5.
	// Re-derived 2026-11-11 for spec-agent-economy-6-shell-parser (phases 2-5):
	// phase 3 (acaa1826a2) reads the line from one bash parse tree and deletes
	// the hand splitter; phase 4 (870b838478) judges raw jobs and lossy pipes
	// at any depth of the tree and lifts the scratch guard on a reader line;
	// AC-36 (02692d2ed8) adds ProbeBash, so the bash parity golden is judged by
	// the hook itself; phase 5 adds no hook source.
	// Re-derived 2026-11-12 for spec-lint-backlog-3-test-tooling: d3b523bb85
	// made form-only lint fixes in internal/le/rfc (reseal_head.go,
	// goscope.go), and batch 3 reworded one error message in
	// internal/le/spec/status/specstatus.go (the missing metadata table), which
	// no fixture matches. This change rewords a second message there, the
	// refusal of an undeclared Status, and updates the one fixture row that
	// names it (validate-spec-verification-status-accepted). None of these
	// changes what a hook decides, so the fixture population still describes
	// the producers.
	// Re-sealed 2026-11-12 for spec-hook-git-verb-prefix-match phase 2:
	// bash.go's gitVerbRun matches a pattern that ends in the verb only where
	// the verb ends (gitNameByte), so `git merge-base` passes, and
	// bashBranchMove names the eight git commands that perform a merge into
	// the index. Pinned by the four new tests of hookruntime/bash_git_test.go
	// and the BASH_GOLDEN row `git merge-base --is-ancestor abc main`.
	// Re-sealed again in the review fix round: a comment in bashBranchMove
	// was reworded, with no change of behavior.
	// Re-sealed 2026-11-12 for spec-hook-worktree-copy-refusal-names-banned-verbs:
	// the refusal text of bashWorktreeCopy names `./le commit create` and the
	// user's `git rebase <branch>` instead of two banned verbs. The guard's
	// condition and every verdict are unchanged. Pinned by
	// TestWorktreeCopyRefusalNamesTheRouteThatWorks in
	// hookruntime/refusal_messages_test.go.
	// Re-sealed 2026-11-13 for spec-main-thread-schedules-heavy-work:
	// subagent_heavy.go joins the population with bashSubagentHeavy, which
	// refuses a subagent's test, build, lint, formatter or heavy `./le` action
	// and hands the command back; the build, piped-command and raw-job guards
	// refuse such a line with no text (withoutHandedBackAdvice); session.go
	// gains the one caller predicate (fromSubagent); bash.go and lossypipe.go
	// read heavy work from what each area declared (leroot.HeavyLine) in place
	// of a list of areas; postFormatGo formats a subagent's Go edit and starts
	// no linter for it; postBashGofmt names the Edit route to a subagent; and
	// the subagent start text carries seven call rules. The main thread's
	// verdicts are unchanged. Pinned by subagent_heavy_test.go,
	// heavy_declared_test.go and the subagent tests of postwrite_test.go,
	// postbash_test.go and lifecycle_test.go in hookruntime, and by the five
	// heavy-work fixture sites (subagent_heavy_sites_test.go). Sealed after
	// the independent review, which was the closure review of that spec: it
	// added `go fmt` and `go fix` to the verbs heavyTool refuses, pinned by
	// two rows of heavyToolLines in subagent_heavy_test.go. The value is the
	// digest of the committed tree's content, computed with another session's
	// uncommitted edits in internal/le/rfc replaced by their HEAD blobs, so
	// the seal test is red in a working tree that still holds those edits and
	// green on a clean checkout of the commit.
	//
	// 2026-11-13, the caller-identity fix: a caller is a subagent exactly when
	// its payload carries an agent id, and the fork variable is read nowhere
	// (fromSubagent in hookruntime/session.go, TranscriptPath in
	// spec/model.go). Pinned by session_caller_test.go in hookruntime and
	// model_fork_setting_test.go in spec. Re-sealed after an independent
	// review of that change, again over the committed tree's content.
	//
	// 2026-11-14, the weakening check judges only what HEAD holds: a whole-file
	// edit keeps a finding only for a unit the committed tree records, so a
	// unit HEAD never held can be renamed or removed (Proposed and
	// proposedCommittedUnits in test/weakened/proposed.go); a file reached
	// through a symlink, a hard link or a case variant is judged as the
	// committed file; a Write that recreates a committed path, and an edit of
	// a file that stands in for a committed sibling missing from its directory,
	// are judged against the committed text; an approval names its file when
	// its unit is declared in more than one (ApproveIn, rowCovers); the draft
	// exemption needs a path that resolves into test/draft/ (writeWeakening);
	// and every git call of the hook path runs read-only
	// (gitenv.ReadOnlyQuery). internal/le/gitenv is an imported helper, not a
	// direct producer, so it stays outside hookSourcePackages; the read-only
	// property is pinned by TestEveryHookGitQueryIsReadOnly instead. Pinned by
	// proposed_head_baseline_test.go,
	// proposed_fake_git_test.go and proposed_git_readonly_test.go in
	// test/weakened, writeweakening_head_test.go in hookruntime,
	// approval_carrier_test.go in rfc and gitenv_query_test.go. Sealed after
	// five independent reviews: the last confirmed that proposed.go differs
	// from the reviewed logic in message text and comments only. No other
	// session held an uncommitted edit in these packages, so the value is the
	// digest of the working tree and of the commit alike.
	//
	// Re-sealed 2026-11-14: the design-evidence gate (designevidence.go
	// designSubjects) skips a name whose confinement check fails when it
	// resolves to a directory (resolvesToDirectory), so evidence prose naming
	// `cache/go-cache`, a symlink out of the checkout, no longer refuses every
	// edit. A file outside, a missing path outside and a failed stat refuse as
	// before. The daemon-path proof (specproof.go daemonProofProblem) judges
	// the same population and reaches the same verdicts: only its refusal text
	// changed (daemonProofRefusal), which names each path judged as daemon
	// code, as the spec wrote it, and both fixes. Pinned by
	// TestDesignEvidenceSkipsDirectoryOutsideCheckout and
	// TestDaemonProofRefusalNamesEachJudgedPath in
	// hookruntime/specproof_resolution_test.go. No fixture row changed: the
	// two validate-spec rows still match the refusal. Sealed after two
	// independent reviews; the first removed a shorthand resolution that
	// would have excused planned daemon code.
	//
	// Re-sealed 2026-11-14 for spec-agent-economy-3-preamble: the subagent
	// start hook carries the agent rule set (hookSubagentContext,
	// agentOmitsInstructions), session and agent ids are bounded in length
	// (lepath sessionIDLengthMax, IDRule), and internal/le/ai/rules/ruleset
	// joins the watched packages. Sealed after five independent reviews.
	// Re-sealed 2026-11-14 for the same spec, phase 2: hookSubagentContext's
	// start text for a payload with no session id, and where it prints the
	// identity sentence. Sealed after an independent review.
	//
	// Re-sealed 2026-11-15 for the same spec, phase 6, and for
	// spec-agent-economy-4-supervision, package 1: the start hook lists the
	// decisions sections an agent reads only before the work each names
	// (ruleset.SituationalDecisions, agentRuleSet), and one function decides
	// what a spec set is (specstatus.GroupSets). Sealed after two independent
	// reviews of each.
	//
	// Re-sealed 2026-11-15 for both specs. The predicate that reads an agent
	// definition's frontmatter moved from hookruntime to ruleset
	// (ReadAgentStart), a move with the same answer for every input. The
	// after-hook of an Agent call tells the main thread its context size past
	// the handoff threshold (hookAgentSpawned, contextsize.Last), and
	// internal/le/ai/tokens/contextsize joins the watched packages. The
	// judgement of which commit closed a spec moved from commit to specpath
	// (ClosedStems), and specstatus keeps the record of closed specs
	// (LoadClosedSpecs, ReadClosedSpecs) and lists a set's closed children.
	// internal/le/derived, whose atomic writer saves that record, and
	// internal/le/repo/objects, which reads the blobs the judgement compares,
	// are imported helpers and not direct producers, so they stay outside
	// hookSourcePackages, as gitenv does. The reaper calls a session dead only
	// on proof, keeps one written within session.IdleAge or whose claim
	// marker it cannot read, refuses to judge with no Claude CLI visible, and
	// removes the markers of a dead session that owns no directory
	// (session.judge, ListClaims, lepath.ParseSpecClaimMarker). Sealed after
	// independent reviews: one round for the move, two for the notice, four
	// for the record and three for the reaper, whose three changed test
	// inputs an independent judge approved.
	//
	// Re-sealed 2026-11-15 for the worktree-copy guard. bashWorktreeCopy
	// judges the commands a line runs rather than its text (worktreecopy.go,
	// worktreeplace.go, worktreehanded.go, worktreeprograms.go,
	// worktreebind.go): a write counts as into the main tree only when its
	// destination resolves inside the main checkout outside .claude/worktrees
	// and tmp/, an unplaceable destination counts as main, a session rooted
	// in a worktree is judged against the main checkout, and remote lines
	// (ssh, rex) and le carriers (leroot.CarriedArgv) are judged where they
	// run. By the owner's ruling it targets an honest agent's mistake, never
	// deliberate evasion, and its known limits are listed on
	// bashWorktreeCopy. One launcher declaration (heavytool launchers)
	// replaces heavytool's launcher tables and afterline's identityWrappers,
	// matched by base name and read as getopt reads options. Payload carries
	// the session cwd, and context drops its transcript copy. Sealed after
	// four independent reviews (the last limited to the final round's fixes
	// by the owner's cap) and three test-judge rounds approving five changed
	// test units. The design-evidence gate takes a spec section only from a
	// line that opens with its heading (markdownSection, shared with
	// validateSpecText and daemonProofProblem), and judges a name under a
	// regular file (ENOTDIR, such as ze/release-evidence-v1 under the ze
	// launcher) as written through checkoutRelativeBelowFile instead of
	// refusing it as a lookup error, in the design gate and the daemon-path
	// proof gate. Sealed after one independent review, whose findings were
	// fixed before sealing.
	//
	// Re-sealed 2026-11-18 for the per-checkout read gates. The style guide,
	// doors, design-evidence, mechanisms and WIP gates record and require each
	// read for the checkout whose copy it read (the session root, a worktree
	// under it, or a checkout outside it), placed by gatedCheckout. The Bash
	// route credits only a plain read line (plainDocumentReads): an optional
	// first cd, then cat [-n] or nl of readable regular files, each resolved
	// physically by a hand walk (plainReadPhysical), none of the session cwd,
	// the cd target, an operand or a link on the way under /proc or /dev, and
	// at most plainReadPrintMax (25000) printed bytes, line numbers counted.
	// Sealed after four independent reviews.
	//
	// Re-sealed 2026-11-19 for the governed-write guard. Its routes keep their
	// patterns; bashGovernedWrite now drops the checkout root from absolute
	// paths (rootRelative, so `> <root>/plan/x` is refused) and hides the tree
	// names inside a literal relative path below an ordinary directory
	// (withoutNestedTreeNames, so an in-place edit of
	// internal/le/ai/rules/x.go passes). Sealed after two independent reviews,
	// whose admitted spellings are blocked rows of
	// TestGovernedPathStartsAtTheTree.
	//
	// Re-sealed 2026-11-20 for spec-design-needs-owner-approval. The code and
	// spec door gates (unreadDoors) also owe the ## Design decisions section of
	// every page a // Design: header names, recorded per agent by section digest
	// (sectionread.go, internal/le/doc/readrecord), the header read by the one
	// reader docconsistency.DesignHeader; the door index moved to
	// internal/le/doc/doorindex. writeSpecReady refuses a subagent's move of a
	// spec to ready and an unapproved one (specdesign.Admit), and
	// writeOwnerRecord and bashOwnerRecord refuse writes under tmp/spec-design/.
	// hookSourcePackages gains internal/le/doc/readrecord and
	// internal/le/spec/design. Sealed after the independent closure review of
	// that spec, whose one ISSUE (three header readers) was fixed before sealing.
	// Re-sealed 2026-11-20 in the same closure: internal/le/doc/index reads the
	// // Design: header through docconsistency.DesignHeader too (its 25-line
	// HeaderLines is deleted), and DesignLink gains its Topic.
	//
	// Re-sealed 2026-11-20 for the panic check (owner-approved). writeGoPatterns
	// judges only the disallowed panic calls an edit adds, compared by text
	// with those the current file holds (addedForbiddenPanic over
	// forbiddenPanics), and reads the current file for a Write too, so a file
	// that already re-raises a recovered value no longer refuses every edit.
	// Sealed after one independent review, whose two ISSUEs (an overclaiming
	// README and docstring, an untested unreadable-file refusal) were fixed
	// before sealing; a deliberate whole-file break turned
	// TestPanicJudgmentSkipsCallsAlreadyInFile red on all three tools.
	// Recomputed 2026-11-21 when this seal was rebased onto e1cfe24443 (the
	// derived spec-set state seal): the digest covers both changes, neither
	// of which altered the other's hook sources.
	//
	// Re-sealed 2026-11-21 for spec-host-resource-trend-alerts, on the worktree
	// branch worktree-host-trend-alerts. A judge in a worktree finds its read
	// records: the checkout label and key moved into one resolver
	// (readrecord.CheckoutLabel, CheckoutKey, Store, Stores) that the read hook
	// and spec/design's judge both call, and worktreeMainCheckout moved to
	// lepath.WorktreeMainCheckout; main-checkout marker names are unchanged.
	// A spec bullet's every path is read (speccitation.BulletPaths): a span in
	// a parenthesis is skipped, a bare name resolves beside the path before it.
	// Sealed after two rounds of independent review; round 1 found two ISSUES
	// in the bullet reader, fixed before sealing.
	// Recomputed 2026-11-21 when that branch was cherry-picked onto main over
	// the panic-check seal: the digest covers both changes, neither of which
	// altered the other's hook sources.
	// Re-sealed 2026-11-22 for system-audit hook fixes: blank reader
	// here-document bodies in bashSystemTmp and bashSubagentHeavy
	// (withoutReaderData), match golangci-lint v2 exclusions on YAML configs
	// only, label exit-1 writeGoPatterns warnings WARN:, raise
	// startTextSectionsMax to 2350, and skip re-injecting Hard Bans in
	// SubagentStart when the agent definition already embeds them.
	// Re-sealed 2026-11-22 for system-audit journal check capture: add
	// internal/le/commit/refusal_advice.go (CheckRefusalAdvice registered via
	// changecheck.Register) to refuse guard/gate refusal messages advising
	// banned commands, loose tmp/ paths, or retired scripts/markers.
	// Re-sealed 2026-11-22 for system-audit knowledge-base freshness: extend
	// internal/le/doc/index (anchorDirs in codetodocs.go) to scan and validate
	// `<!-- source: -->` anchors in ai/patterns/ alongside docs/.
	// Re-sealed 2026-11-22 for unified Go style engine and hook improvements:
	// writeGoPatterns delegates to internal/le/go/style (diff-scoped AST/token
	// analysis with file:line reporting), posttool-writeedit and postFormatGo/
	// postInvalidateDerived cover MultiEdit, and postLintVerdict raises the
	// per-file displayed issue cap from 3 to 15.
	// Re-sealed 2026-11-22 for the cherry-pick refusal: bashBranchMove refuses
	// `git cherry-pick` (git-safety.md bans integrating a branch from a tool
	// call), and both git guards read their verbs from one package-level table
	// each (destructiveGitVerbs, branchMoveVerbs) with no other verb changed.
	// Pinned by the cherry-pick rows of TestEveryBranchMovingVerbIsRefused and
	// TestReadingBranchesIsNotMovingThem in hookruntime/bash_git_test.go.
	// Re-sealed 2026-11-23 for the owner-ordered fix of a false test-deletion
	// refusal: bashTestDeletion judges each simple command by what it deletes
	// (deletionReach, hookruntime/testdeletion.go), so a test path that is
	// only an argument of another command on the line, such as a `file`
	// operand of `./le commit create` beside an rm of the spent script, is no
	// longer refused. plainRmArguments and the line-wide word list are gone;
	// parsedcommands.go gains stagesFeed. Pinned by
	// TestTestDeletionJudgesEachCommandByWhatItDeletes in hookruntime/bash_test.go.
	// Re-sealed 2026-11-28 for the owner-ordered spec relocation rule: a write
	// that only re-files a spec between plan/ subfolders is judged once
	// (specstatus.Relocated, ctx.relocated in hookruntime/specrelocation.go) and
	// the design gates in writeedit.go, specdoors.go, specmechanisms.go,
	// specready.go and lifecycle.go stand aside for it, as the commit gate in
	// commit/specmechanisms.go does. Pinned by specrelocation_test.go and
	// status/relocation_test.go.
	// Re-sealed 2026-11-28 for the two gaps the relocation rule left:
	// writeSpecWIP (hookruntime/specwip.go) asks ctx.relocated and stands aside
	// for a move of an in-progress spec, and a citation written relative to the
	// citing file (./spec-x.md, ../release/fixes/spec-x.md) is matched by
	// specpath.ReferenceExpression and resolved by specpath.Cited, so
	// specstatus.Relocated judges its rewrite as the path it names. Pinned by
	// TestRelocationOfAnInProgressSpecPassesTheWIPGate and
	// TestCiterRelativePathEditPassesThePreWriteHook in specrelocation_test.go.
	// Re-sealed 2026-11-28 for the hook halves le spec move shares: the
	// derived-artifact removal of invalidateFed (hookruntime/postwrite.go)
	// moved into derived.Invalidate and derived.Tracked, which the move calls
	// too, and writeLineCitation (hookruntime/writeedit.go) asks
	// linecitation.Find (internal/le/doc/linecitation) in place of its own two
	// expressions, the check the move asks of a Release reason. The verdicts
	// and their messages are unchanged; the index query of derived.Tracked is
	// bounded at 30 seconds where the hook's own was 60. Pinned by derived_lock_test.go,
	// TestTrackedFailsClosedWhenTheCheckoutCannotBeRead and the writeLineCitation
	// golden rows.
	// Re-sealed 2026-11-28 for the closed citation: specstatus.Relocated
	// (internal/le/spec/status/relocation.go) accepts the path of a closed and
	// deleted spec replaced by specpath.ClosedCitation, "`spec-x` (closed in
	// <commit>)", when the caller's Closed check confirms it, and
	// judgeRelocation (hookruntime/specrelocation.go) passes closedAtHead,
	// specstatus.ClosedIn over HEAD. Every other write keeps its verdict and
	// message. Pinned by TestClosedCitationEditPassesThePreWriteHook,
	// TestFalseClosedCitationIsJudgedAsAnEdit and
	// TestRelocatedAcceptsAClosedCitationOnlyWhenItIsTrue.
	// Re-sealed 2026-11-29 for the Subsystems changed rule: validateSpecText
	// (hookruntime/lifecycle.go) requires `## Subsystems changed` or, in an
	// older spec, `## Files to Modify`; daemonProofProblem (specproof.go) judges
	// each declared directory (declaredDaemonDirs, holdsDaemonCode);
	// specmechanisms.Problem refuses a declaration that is empty, names a file
	// or sits beside a file section (spec/mechanisms/subsystems.go); and
	// specDoorReason and the design-evidence refusal name the declared
	// directories. speccitation gains SubsystemsHeading and SpecSubsystemDirs.
	// specDesignPages (hookruntime/sectionread.go) owes a spec edit the Design
	// decisions of exactly the pages specdesign.DerivedPages derives once, for
	// the spec as the edit leaves it (the spec on disk when the edit lands
	// nothing), in place of every page and code header the spec text names; the
	// spec door gate owes exactly system.md plus the doors that derivation lists
	// (derivedDoors, doorindex.Index.Holds). Pinned by
	// TestSpecDoorGateOwesOnlyTheDerivedPages. This re-seal also covers the
	// review fixes: canonical declared paths and their refusals, table-row file
	// sections (FileSectionPaths), Pages under declared directories, the judge
	// owing each derived page's Design decisions read, Subsystems changed in the
	// approval digest, and the bounded Design header read
	// (docconsistency.ReadDesignHeader).
	// Pinned by specsubsystems_test.go, mechanisms/subsystems_test.go and
	// TestSubsystemsValidateSpecSitesMatchTheHook.
	// Re-sealed again for the second review: the digest and carry read only the
	// declared directories of Subsystems changed, a bullet counts only
	// slash-holding path spans, and a legacy file-section path that is not a
	// source file owes its covering doors.
	// Re-sealed after the independent security review of the read-refusal
	// rework: the owner-record guard judges a line that names the records
	// whole, derived artifacts are named by whole words and shell scripts, and
	// the identity walk reads function bodies and literal indexes.
	// Re-sealed after the reviewed pre-tool hook change in hookruntime
	// (bash.go, bash_governed_taint.go, ownerrecord.go, readerline.go).
	// Re-sealed after the 5th independent security review (PASS) of
	// bash_governed_redirect.go awk masking and ownerrecord.go U1 brace
	// parsing, plus hookruntime lint cleanups (b53b9e4a15).
	// Re-sealed to the clean committed HEAD digest over hookSourcePackages
	// after 257e991312 (arch/tier), 5aacbdaa0a (ownerrecord/doc/consistency),
	// 027e25c7f8 (doc/consistency), and 730beae438 (doc/ste/readability.go),
	// excluding uncommitted working-tree edits in the shared checkout.
	// Re-sealed after the owner-record guard's false-refusal repair
	// (ownerrecord.go, ownerrecordtext.go, new ownerrecordbrace.go), which
	// passed four rounds of independent security review, and its prealloc
	// lint fix in braceSpanAlternatives.
	// Re-sealed after unifying doc/index (bidirectional CODE-TO-DOCS/DOCS-TO-CODE,
	// AnchoredDocumentsByPath, features/ and ai/doors/ anchorDirs), tightening
	// doc/consistency (leading-header design check, gokrazy component walk),
	// wiring AnchoredDocumentsByPath into hookruntime/sectionread.go,
	// spec/design, and spec/citation, adding doc/doorindex to
	// hookSourcePackages (bf866a40d2), and incorporating 63d387aa9a
	// (hookruntime/specproof.go .claude/ and .agents/ exemption).
	// Re-sealed for spec-docs-read-before-authoring Phases 1/3/4/5: doc/index
	// subsystem README parser/coverage, RegisterCoverageCheck,
	// filterGitignored, and opererr.Wrap on actions.go; doc/readrecord
	// per-agent markdown read ledger; hookruntime writeDocsCovered,
	// writeDocsRead, bashDocRead, agentDocsRead, and Antigravity
	// invoke_subagent, edit_file Edits, and exit-1 WARN: parity; and
	// spec/design subsystem README and primary design doc derivation. Sealed
	// after two rounds of independent review (PASS).
	// Re-sealed for spec-retire-coarse-group-doors: doc/index expanded
	// RequiredSubsystemDirs and SubsystemOf; spec/design carry retired-door
	// drop exception; spec/mechanisms and hookruntime singular platform-door
	// wording; and removal of unused hookruntime/doors_covering.go.
	// Re-sealed 2026-12-14 for spec-governing-rfc-design-gate: added
	// internal/le/standards to hookSourcePackages; widened readrecord ledger
	// and plain-text section/whole-read span recording (including
	// RecordTextRead for standards/ full texts with `#` lines); widened
	// hookruntime docsread/lifecycle/sectionread recording for standards/ full
	// texts; and added governing-standard derivation, Floor + obsoletes
	// lineage check, and 3-harness standard-read judging in spec/design.
	// Re-sealed 2026-12-14: a plan or spec Write/Edit owes only each named
	// path's subsystem README and primary design doc (checkPlanDocsRead,
	// subsystemEntryPages); the declared // Design: pages become advisory
	// there, while a code edit still owes them.
	// Re-sealed 2026-12-15: a _test.go edit owes its own // Design: pages
	// (codeEditOwedPages), the subsystem README and primary design doc; the
	// pages docindex adds for it from its stem or package become advisory.
	// Re-sealed 2026-12-15: the spawn gate (agentDocsRead) owes the spawner
	// only the subsystem README for a directory or not-on-disk path, and the
	// README plus a named file's Design pages for a file; the brief still names
	// the README and primary design doc (briefRequiredPages,
	// directoryBriefPages, fileBriefPages).
	// Re-sealed 2026-12-15: restore the full read fallback in
	// directoryBriefPages when a subsystem README declares no primary design
	// doc, and include the primary design doc in fileBriefPages read set so
	// named-file briefs match the cited set.
	// Re-sealed 2026-12-15: the main session's move to ready of a design
	// Thomas approved stands the three read gates aside when only the Status
	// row changes, design to ready (approvedReady, specapprovedready.go).
	// Re-sealed 2026-12-16: a spec removed in the commit that adds two or more
	// new specs, each declaring a Split from metadata row naming it, is a split
	// and no closure (specpath.ClosedStems, splitSpecs); one added Split from
	// row passes the spec read gates like an added Subsystem row
	// (specstatus.ExemptRowAdded); the metadata table grammar moved from
	// specstatus to specpath (MetadataSpan, MetadataRowField).
	// Re-sealed 2026-12-20: committed work from edeae7f945 to 1ce22fdf81
	// changed the hook sources without re-sealing: website and browser-lab
	// edits owe no daemon-path proof; the docs gate covers third_party
	// scripts, new test-only files and website/ anchors; the skill handoff
	// lookup; the verify shards and the RFC vet runner; the shared RFC text
	// cut and corpus collection; the declaration-reading gates; the
	// generated-YANG refusal; the tool tests following the code they read;
	// and the owner-record guard skipping nameless here-doc bodies.
	// Re-sealed 2026-12-21: the design judge accepts unnumbered Antigravity
	// read_file output (19745eec07); the commit command reports lint findings
	// on the lines a commit or push adds (3323b75168) and prints the push
	// check record before a push (d4642590db); the post-edit lint and the
	// commit lint report refuse a golangci-lint of another release than the
	// pinned one (d9e65d1455).
	// Re-sealed 2026-12-21 again: committed work from 6066861a81 to 99cb3d5d85
	// changed the hook sources without re-sealing: a push check verdict
	// survives HEAD moving; the doc check lists every shipped tree; the RFC
	// check knows the tags of other publishers' contracts; the secrets scan
	// skips AWS's one published example key, matched whole; and the commit
	// gates for the website's counts refuse more than before.
	// Re-sealed 2026-12-21 for the test judge's brief: a ze-read agent told to
	// run ze-test-judge owes the subsystem README.md and primary design doc of a
	// named file, not every page the file declares (testJudgeBrief). Any other
	// brief owes what it did. Pinned by TestAgentDocsReadTestJudgeBrief.
	// Re-sealed 2026-12-21 for parallel golangci-lint runners: postLintCommand
	// passes -j (gotoolchain.CoresPerJob) and --allow-parallel-runners instead
	// of serializing on $TMPDIR/golangci-lint.lock.
	// Re-sealed 2026-12-21 for e5e098f99f, which moved the proof-gated rows of
	// internal/le/rfc into one function and changed no hook decision.
	// Re-sealed 2026-12-21 for the audit gate that accepts a positive test alone on
	// a {lower-layer} row (polaritiesOwed, heldOwed, checkAuditLowerLayer in
	// internal/le/rfc), which changes no hook decision.
	// Re-sealed 2026-12-22 for the build load changes: bashCacheEmpty refuses
	// emptying the shared Go build cache, postFormatGo refuses a file gofmt
	// cannot parse or did not finish, and the commit gate's note for such a file
	// names gofmt -e.
	// Re-sealed 2026-12-22 for the ze_exabgp gate: the tier check lets a gated
	// package import a feature its own gate requires. Three repeated literals of
	// hookruntime became one constant, which changes no hook decision.
	// Re-sealed 2026-12-22 for the byte order mark: the digest of a line that was
	// read leaves out the mark a text opens with (lineDigest in readrecord), as
	// the Read tool does, so a judge that read such a text can record a verdict.
	// Re-sealed 2026-12-24: Thomas removed the manual terminal design-approval
	// requirement; judged clean specs move straight to ready and implementation.
	// Re-sealed 2026-12-26: internal/le/commit approval cleanup invokes the
	// default HEAD launcher instead of `--name commit-approval-<session>`,
	// generated scripts verify the prepared message blob hash before
	// `git commit-tree`, and shared-index repair syncs Paths and Removed against
	// live HEAD in one atomic `update-index -z --index-info` transaction. No
	// hook decision changed.
	// Re-sealed 2026-12-26: internal/le/commit (compilegate.go, lintgate.go,
	// push.go) and internal/le/hookruntime/postwrite.go record elapsed durations
	// to tmp/.ze-unadmitted-duration.txt via job.RecordUnadmitted. No hook
	// decision changed.
	// Re-sealed 2026-12-26: internal/le/rfc splits verified mutant vs revert
	// discrimination counts in CheckReport and refuses assertionless Go unit
	// tests on route revert in discriminate_action.go. No hook decision changed.
	// Re-sealed 2026-12-26: internal/le/commit/compilegate.go reuses the
	// exported tree for lint on ChangeNotJudged (including compile timeout),
	// and internal/le/commit/rfcgaps.go excludes vendor/ and unrelated non-RFC
	// directories from its tree export. No hook decision changed.
	// Re-sealed 2026-12-26: internal/le/hookruntime/postwrite.go caps
	// concurrent unadmitted post-edit lints to two flock slots under tmp/ with
	// a 15s wait budget, reporting lintNotRun when all slots stay busy.
	// Re-sealed 2026-12-26: internal/le/hookruntime/postwrite.go records wait,
	// run, and outcome in post-edit-lint telemetry (including slot-full);
	// internal/le/rfc/discriminate_action.go excludes non-failing testing.T
	// metadata/logging methods (t.Parallel, t.Log, etc.) from satisfying
	// revertUnitRequiresTestingUse. No hook decision changed.
	// Re-sealed 2026-12-26: internal/le/commit/snapshot.go captures earlier
	// script paths once during prospectiveTree's single walkScriptBlocks pass,
	// removing five redundant scriptPaths re-parses across compilegate.go,
	// designapproval.go, newsreport.go, newssurface.go, and prepare.go. No hook
	// decision changed.
	// Re-sealed 2026-12-26: internal/le/hookruntime/docsread.go aligns
	// fileBriefPages for _test.go files with codeEditOwedPages so a subagent
	// brief naming a test file owes the subsystem README, primary design doc,
	// and the test file's own // Design: pages instead of every sibling
	// production file's cross-cutting docs.
	hookSourcesDigest = [sha256.Size]byte{
		0x74, 0xef, 0x13, 0xf0, 0xba, 0x8a, 0x0d, 0x93,
		0x27, 0x3a, 0xf4, 0xcc, 0xaf, 0x84, 0x05, 0xf7,
		0x3e, 0x5e, 0xca, 0xd1, 0x8d, 0x5a, 0x5d, 0x48,
		0xd9, 0x59, 0x45, 0xad, 0x1a, 0x57, 0x4a, 0xbf,
	}
)

type fixtureMessage struct {
	match string
	text  string
}

type fixtureNameGenerator struct {
	prefix string
	suffix string
	labels []string
}

type fixtureSite struct {
	category     string
	name         string
	generator    fixtureNameGenerator
	expectedExit int
	messages     []fixtureMessage
}

type fixtureSpec struct {
	category     string
	name         string
	expectedExit int
	messages     []fixtureMessage
	site         int
	variant      int
}

type fixtureCategory struct {
	name     string
	runner   string
	owner    string
	evidence string
	allow    string
	refuse   string
}

var fixtureCategories = [...]fixtureCategory{
	{categoryFormatAlloc, "run_format_alloc", hookWriteEditFile, "func writeGoPatterns(", "return fmt.Errorf(\"x\")", "return fmt.\u0053printf(\"%d\", n)"},
	{categoryDesignRef, "run_design_ref", "internal/le/doc/consistency/consistency.go", "func (c *checker) checkDesignRefs(", "// Design: " + probeDesignPage + "\npackage x", "package x"},
	{categoryTestFirst, "run_test_first", commitPrepareFile, "func testCoverageProblemsSelected(", probeGoPath + " " + probeGoTestPath, probeGoPath},
	{categoryRenderedRule, "run_rendered_rule", hookWriteEditFile, "func writeRenderedRule(", "ai/rules/points/commands/x.md", "ai/rules/commands.md"},
	{categoryRFCLanguage, "run_rfc_language", hookWriteEditFile, "func writePointLanguage(", "The caller MUST stop.", "The caller stops."},
	{categoryValidateSpec, "run_validate_spec", hookLifecycleFile, "func hookValidateSpec(", probeCompleteSpec, "# Spec: probe\n"},
	{categoryCommitGate, "run_commit_gate", hookPostWriteFile, "func postDeferral(", "implemented now", "deferred to later"},
	{categorySessionID, "run_session_id", "internal/le/hookruntime/session.go", "func runSessionID(", "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee", "../shared"},
	{categoryRFCTestGuard, weakenedProposedFixture, hookWriteEditFile, writeWeakeningAnchor, probeUntaggedEdit, probeTaggedEdit},
	{categoryWeakenedHatch, weakenedProposedFixture, hookWriteEditFile, writeWeakeningAnchor, probeLedgeredSkip, probeUnledgeredSkip},
	{categoryRFCApproval, weakenedProposedFixture, hookWriteEditFile, writeWeakeningAnchor, probeLedgeredEdit, probeUnledgeredEdit},
	{categoryDraftIncubator, "run_draft_incubator", hookWriteEditFile, writeWeakeningAnchor, "test/draft/probe_test.go", "test/unit/probe_test.go"},
	{categoryGovernedDocEdit, "run_governed_doc_edit", hookBashFile, "func bashGovernedWrite(", "cat plan/post-release/engineering/spec-x.md", "echo x > plan/post-release/engineering/spec-x.md"},
	{categoryMarkSourceRead, "run_mark_source_read", hookLifecycleFile, "func hookSourceRead(", "internal/probe/probe.go", "docs/probe.md"},
	{categoryDesignGate, "run_design_gate", hookWriteEditFile, "func writeDesignEvidence(", "source-read", "no-source-read"},
	{categoryDelegation, "run_delegation", hookLifecycleFile, "func hookStop(", "no-claimed-spec", probeClaimedSpec},
	{categorySessionState, "run_session_state", hookLifecycleFile, "func hookEndSummary(", sessionStateKept, sessionStateRotated},
	{categorySessionStateLocation, "run_session_state_location", hookLifecycleFile, "func stateFile(", "/state/session-state-", "tmp/session/shared/"},
	{categorySubagentContext, "run_subagent_context", hookLifecycleFile, "func hookSubagentContext(", probeClaimedSpec, "no-claimed-spec"},
	{categoryRawJobAdmission, "run_raw_job_admission", hookBashFile, "func bashRawHeavy(", "./le test unit core", "go test ./..."},
	{categoryJournalRowShape, "run_journal_row_shape", hookPostWriteFile, "func postJournal(", "| 2026-08-22 | spec-x | hooks | symptom | fixed: fix |", "| 2026-08-22 | spec-x | hooks | broken |"},
	{categoryScriptWeakeningArms, "run_script_weakening_arms", hookWriteEditFile, writeWeakeningAnchor, "self.assertEqual(1, f())", "@pytest.mark.xfail\nself.assertEqual(1, f())"},
	{categoryCISleepMarker, "run_ci_sleep_marker", hookWriteEditFile, "func writeCISleep(", "# sleep(timer): tracker ticks\ntime.sleep(2)", "time.sleep(2)"},
	{categoryYangDescription, "run_yang_description", hookWriteEditFile, "func writeYangDescription(", yangProbeAllow, yangProbeRefuse},
	{categoryDesignDecisionsRead, "run_design_decisions_read", hookWriteEditFile, "func writeDesignDoorsRead(", probeSectionRead, "no-" + probeSectionRead},
	{categoryOwnerRecord, "run_owner_record", hookOwnerRecordFile, "func bashOwnerRecord(", "cat tmp/spec-design/away.md", "echo x > tmp/spec-design/away.md"},
	{categorySpecReady, "run_spec_ready", hookSpecReadyFile, "func writeSpecReady(", probeReadyApproved, probeReadyUnapproved},
}

type fixtureProducerBoundary struct {
	category       string
	actionOwner    string
	actionEvidence string
	nativeOwner    string
	nativeEvidence string
}

var fixtureProducerBoundaries = [...]fixtureProducerBoundary{
	{
		categoryRFCTestGuard,
		weakenedActionsFile,
		proposedVerbAnchor,
		weakenedProposedFile,
		"func proposedRFCChanges(",
	},
	{
		categoryWeakenedHatch,
		weakenedActionsFile,
		proposedVerbAnchor,
		weakenedProposedFile,
		"func proposedFindings(",
	},
	{
		categoryRFCApproval,
		weakenedActionsFile,
		proposedVerbAnchor,
		weakenedProposedFile,
		"func proposedLedger(",
	},
}

// hookSourcePackages bounds the source proof to direct producer and policy
// authority packages, not their recursive import closure. Discovery includes
// all platforms' non-test Go files; a new authority package needs a disposition.
var hookSourcePackages = [...]string{
	// The agent rule set reader: the hard bans section, the every-agent
	// decisions range, the rule file paths and the agent definitions mirror
	// that hookSubagentContext sends or names to an agent that omits the
	// instruction files. Only this child package is listed, not the rules
	// generator internal/le/ai/rules that also reads it for the payload report.
	"internal/le/ai/rules/ruleset",
	// The context size of a model call and the transcript tail reader the
	// agent-spawn hook (mark-agent-spawned) decides its handoff notice from.
	// Only this child package is listed, not the token report
	// internal/le/ai/tokens that also reads it for its totals.
	"internal/le/ai/tokens/contextsize",
	"internal/le/arch/tier",
	// The test-first category asks the commit gate's test-coverage refusal.
	"internal/le/commit",
	"internal/le/doc/consistency",
	// The door-base header parser and longest-prefix matcher that
	// writeDesignDoorsRead and writeSpecDoorsRead decide edit refusals from.
	"internal/le/doc/doorindex",
	"internal/le/doc/index",
	// The section read record and the whole-read marker name: the Read hook
	// writes them and the door and Design decisions gate reads them.
	"internal/le/doc/readrecord",
	"internal/le/doc/ste",
	// The heavy-tool definition bashSubagentHeavy and the raw-job guard read.
	"internal/le/heavytool",
	"internal/le/hookruntime",
	"internal/le/le/path",
	"internal/le/rfc",
	"internal/le/session",
	"internal/le/spec",
	"internal/le/spec/citation",
	// The design admission writeSpecReady asks (specdesign.Admit): the
	// approval lookup, the away record and the check it re-runs.
	"internal/le/spec/design",
	"internal/le/spec/journal",
	"internal/le/spec/mechanisms",
	"internal/le/spec/path",
	"internal/le/spec/status",
	// The pure-leaf standards path and prefix authority that readrecord and
	// hookruntime read to validate tracked standards/ full-text reads.
	"internal/le/standards",
	"internal/le/test/weakened",
}

func runFixtures(root string) ([]Result, int) {
	results := make([]Result, 0, len(fixtureCategories)+2)
	results = append(results,
		checkFixturePopulation(fixtureCategories[:], fixtureSites[:], fixtureCatalog),
		checkHookSources(root))
	for _, category := range &fixtureCategories {
		results = append(results, checkFixtureCategory(category, fixtureCatalog))
	}
	return results, len(fixtureCatalog)
}

func checkFixturePopulation(
	categories []fixtureCategory,
	sites []fixtureSite,
	fixtures []fixtureSpec,
) Result {
	result := Result{Name: "behavioral-fixture-population", Passed: true}
	if len(sites) != fixtureSitesExpected {
		result.Passed = false
		result.Code = 2
		var tb textbuf.Buffer
		result.Message = tb.Str("typed Results.check population is ").Int(int64(len(sites))).
			Str(" sites, want ").Int(fixtureSitesExpected).String()
		return result
	}
	if current := fixtureSiteContentDigest(sites); current != fixtureSiteDigest {
		result.Passed = false
		result.Code = 2
		result.Message = fmt.Sprintf("typed Results.check site content changed: got %x, want %x", current, fixtureSiteDigest)
		return result
	}
	if len(fixtures) != fixtureChecksExpected {
		result.Passed = false
		result.Code = 2
		var tb textbuf.Buffer
		result.Message = tb.Str("expanded fixture population is ").Int(int64(len(fixtures))).
			Str(" rows, want ").Int(fixtureChecksExpected).String()
		return result
	}
	if current := fixtureDigest(fixtures); current != fixtureCatalogDigest {
		result.Passed = false
		result.Code = 2
		result.Message = fmt.Sprintf("expanded fixture content changed: got %x, want %x", current, fixtureCatalogDigest)
		return result
	}
	type identity struct {
		site    int
		variant int
	}
	identities := make(map[identity]struct{}, len(fixtures))
	names := make(map[string]struct{}, len(fixtures))
	for _, fixture := range fixtures {
		key := identity{site: fixture.site, variant: fixture.variant}
		if _, exists := identities[key]; exists {
			result.Passed = false
			result.Code = 2
			result.Message = "expanded fixture identity is duplicated"
			return result
		}
		identities[key] = struct{}{}
		names[fixture.name] = struct{}{}
	}
	if len(names) != fixtureUniqueNamesExpected {
		result.Passed = false
		result.Code = 2
		var tb textbuf.Buffer
		result.Message = tb.Str("expanded fixture names contain ").Int(int64(len(names))).
			Str(" unique values, want ").Int(fixtureUniqueNamesExpected).String()
		return result
	}
	if len(categories) != fixtureCategoriesExpected {
		result.Passed = false
		result.Code = 2
		var tb textbuf.Buffer
		result.Message = tb.Str("typed category population is ").Int(int64(len(categories))).
			Str(" rows, want ").Int(fixtureCategoriesExpected).String()
		return result
	}
	if current := categoryDigest(categories); current != fixtureCategoryDigest {
		result.Passed = false
		result.Code = 2
		result.Message = fmt.Sprintf("typed category or producer mapping changed: got %x, want %x", current, fixtureCategoryDigest)
		return result
	}
	if current := producerBoundaryDigest(fixtureProducerBoundaries[:]); current != fixtureBoundaryDigest {
		result.Passed = false
		result.Code = 2
		result.Message = fmt.Sprintf("typed native producer boundary changed: got %x, want %x", current, fixtureBoundaryDigest)
	}
	return result
}

// hookSourceFiles discovers direct package members under the supplied root.
// Files in child packages and test files are outside this bounded source claim.
func hookSourceFiles(root string) ([]string, error) {
	checkout, err := openHookSourceRoot(root)
	if err != nil {
		return nil, err
	}
	paths, readErr := hookSourceFilesIn(checkout)
	return paths, errors.Join(readErr, checkout.Close())
}

// openHookSourceRoot refuses ambiguous filesystem identities before opening the
// supplied root. The ancestor loop ends at the filesystem root.
func openHookSourceRoot(root string) (*os.Root, error) {
	if root == "" {
		return nil, errors.New("hook source proof requires an explicit checkout root")
	}
	// Cleaning a parent traversal first could hide a symlinked ancestor.
	for component := range strings.SplitSeq(filepath.ToSlash(root), "/") {
		if component == ".." {
			return nil, errors.New("hook source root must not contain parent traversal")
		}
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve hook source root: %w", err)
	}
	for directory := absolute; ; directory = filepath.Dir(directory) {
		info, err := os.Lstat(directory)
		if err != nil {
			return nil, fmt.Errorf("read hook source root ancestor %s: %w", directory, err)
		}
		if err := hookSourceDirectoryInfo(directory, info); err != nil {
			return nil, err
		}
		if parent := filepath.Dir(directory); parent == directory {
			break
		}
	}
	checkout, err := os.OpenRoot(absolute)
	if err != nil {
		return nil, fmt.Errorf("open hook source root %s: %w", absolute, err)
	}
	return checkout, nil
}

func hookSourceDirectoryInfo(path string, info os.FileInfo) error {
	if !info.IsDir() {
		return fmt.Errorf("hook source scope or ancestor %s is not a regular directory", path)
	}
	if info.Mode().Perm()&0o444 == 0 {
		return fmt.Errorf("hook source scope or ancestor %s has no read permission", path)
	}
	if info.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf("hook source scope or ancestor %s has no search permission", path)
	}
	return nil
}

// hookSourceFilesIn visits only the declared packages and their finite direct
// directory entries. Every scope must contain at least one usable source.
func hookSourceFilesIn(checkout *os.Root) ([]string, error) {
	var paths []string
	for _, scope := range hookSourcePackages {
		relative := filepath.FromSlash(scope)
		for directory := relative; directory != "."; directory = filepath.Dir(directory) {
			info, err := checkout.Lstat(directory)
			if err != nil {
				return nil, fmt.Errorf("read hook source scope %s: %w", directory, err)
			}
			if err := hookSourceDirectoryInfo(directory, info); err != nil {
				return nil, err
			}
		}
		directory, err := checkout.Open(relative)
		if err != nil {
			return nil, fmt.Errorf("open hook source scope %s: %w", scope, err)
		}
		entries, readErr := directory.ReadDir(-1)
		if err := errors.Join(readErr, directory.Close()); err != nil {
			return nil, fmt.Errorf("discover hook source scope %s: %w", scope, err)
		}
		found := false
		for _, entry := range entries {
			if !strings.HasSuffix(entry.Name(), ".go") {
				continue
			}
			if strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			path := scope + "/" + entry.Name()
			info, err := checkout.Lstat(filepath.FromSlash(path))
			if err != nil {
				return nil, fmt.Errorf("read hook source %s: %w", path, err)
			}
			if err := hookSourceRegularInfo(path, info); err != nil {
				return nil, err
			}
			paths = append(paths, path)
			found = true
		}
		if !found {
			return nil, fmt.Errorf("hook source scope %s contains no production Go sources", scope)
		}
	}
	slices.Sort(paths)
	return paths, nil
}

func hookSourceRegularInfo(path string, info os.FileInfo) error {
	if !info.Mode().IsRegular() {
		return fmt.Errorf("hook source %s is not a regular file", path)
	}
	if info.Mode().Perm()&0o444 == 0 {
		return fmt.Errorf("hook source %s has no read permission", path)
	}
	return nil
}

// hookSourceContentDigest length-frames sorted relative identities, canonical
// regular-file modes and content. It reads only root, never committed or host
// fallback sources. Source bodies stream through one reusable bounded buffer.
func hookSourceContentDigest(root string) (digest [sha256.Size]byte, err error) {
	checkout, err := openHookSourceRoot(root)
	if err != nil {
		return digest, err
	}
	defer func() { err = errors.Join(err, checkout.Close()) }()
	paths, err := hookSourceFilesIn(checkout)
	if err != nil {
		return digest, err
	}
	sum := sha256.New()
	var frame textbuf.Buffer
	for _, scope := range hookSourcePackages {
		frame.Reset().Str("scope:").Int(int64(len(scope))).Byte(':').Str(scope)
		sum.Write(frame.Bytes()) //nolint:errcheck // hash.Hash.Write never returns an error.
	}
	var buffer [32 * 1024]byte
	for _, path := range paths {
		if err := hashHookSourceFile(checkout, sum, &frame, buffer[:], path); err != nil {
			return digest, err
		}
	}
	sum.Sum(digest[:0])
	return digest, nil
}

func hashHookSourceFile(
	checkout *os.Root, sum hash.Hash, frame *textbuf.Buffer, buffer []byte, path string,
) (err error) {
	relative := filepath.FromSlash(path)
	identity, err := checkout.Lstat(relative)
	if err != nil {
		return fmt.Errorf("identify hook source %s: %w", path, err)
	}
	if err := hookSourceRegularInfo(path, identity); err != nil {
		return err
	}
	source, err := checkout.Open(relative)
	if err != nil {
		return fmt.Errorf("open hook source %s: %w", path, err)
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	info, err := source.Stat()
	if err != nil {
		return fmt.Errorf("inspect hook source %s: %w", path, err)
	}
	if !os.SameFile(identity, info) {
		return fmt.Errorf("hook source %s changed identity while opening", path)
	}
	mode := "100644"
	if info.Mode().Perm()&0o111 != 0 {
		mode = "100755"
	}
	frame.Reset().Str("file:").Int(int64(len(path))).Byte(':').Str(path).
		Byte(':').Str(mode).Byte(':').Int(info.Size()).Byte(':')
	sum.Write(frame.Bytes()) //nolint:errcheck // hash.Hash.Write never returns an error.
	// LimitReader bounds the read by the observed size and uses the shared buffer
	// instead of os.File.WriteTo's independently allocated copying buffer.
	length, err := io.CopyBuffer(sum, io.LimitReader(source, info.Size()), buffer)
	if err != nil {
		return fmt.Errorf("read hook source %s: %w", path, err)
	}
	// A size bound alone is not evidence that the source reached EOF.
	extra, readErr := source.Read(buffer[:1])
	if extra != 0 {
		return fmt.Errorf("hook source %s exceeded its observed length", path)
	}
	if readErr != io.EOF {
		if readErr != nil {
			return fmt.Errorf("finish reading hook source %s: %w", path, readErr)
		}
		return fmt.Errorf("hook source %s did not establish EOF", path)
	}
	current, err := source.Stat()
	if err != nil {
		return fmt.Errorf("reinspect hook source %s: %w", path, err)
	}
	if length != info.Size() {
		return fmt.Errorf("hook source %s changed length while reading", path)
	}
	if current.Size() != info.Size() {
		return fmt.Errorf("hook source %s changed length while reading", path)
	}
	if current.Mode() != info.Mode() {
		return fmt.Errorf("hook source %s changed mode while reading", path)
	}
	return nil
}

func checkHookSources(root string) Result {
	return checkHookSourcesAgainst(root, hookSourcesDigest)
}

func checkHookSourcesAgainst(root string, expected [sha256.Size]byte) Result {
	result := Result{Name: "hook-source-drift", Passed: true}
	current, err := hookSourceContentDigest(root)
	if err != nil {
		result.Passed = false
		result.Code = 2
		result.Message = err.Error()
		return result
	}
	if current != expected {
		result.Passed = false
		result.Code = 2
		result.Message = fmt.Sprintf("actual hook or native producer changed: got %x, want %x", current, expected)
	}
	return result
}

func checkFixtureCategory(category fixtureCategory, fixtures []fixtureSpec) Result {
	var tb textbuf.Buffer
	result := Result{Name: tb.Str("fixture-").Str(category.name).String(), Passed: true}
	found := false
	for _, fixture := range fixtures {
		if fixture.category == category.name {
			found = true
			break
		}
	}
	if !found {
		result.Passed = false
		result.Code = 2
		result.Message = "typed fixture category is missing"
		return result
	}
	allowed, err := categoryVerdict(category.name, category.allow)
	if err != nil {
		result.Passed = false
		result.Code = 2
		result.Message = "native probe could not run: " + err.Error()
		return result
	}
	if !allowed {
		result.Passed = false
		result.Code = 1
		result.Message = "native allow probe was refused"
		return result
	}
	refused, err := categoryVerdict(category.name, category.refuse)
	if err != nil {
		result.Passed = false
		result.Code = 2
		result.Message = "native probe could not run: " + err.Error()
		return result
	}
	if refused {
		result.Passed = false
		result.Code = 1
		result.Message = "native refusal probe was allowed"
	}
	return result
}

func expandFixtureSites(sites []fixtureSite) []fixtureSpec {
	count := 0
	for _, site := range sites {
		if site.name != "" {
			count++
			continue
		}
		count += len(site.generator.labels)
	}
	fixtures := make([]fixtureSpec, 0, count)
	for siteIndex, site := range sites {
		if site.name != "" {
			fixtures = append(fixtures, fixtureSpec{
				category: site.category, name: site.name, expectedExit: site.expectedExit,
				messages: site.messages, site: siteIndex + 1, variant: 1,
			})
			continue
		}
		for variantIndex, label := range site.generator.labels {
			fixtures = append(fixtures, fixtureSpec{
				category:     site.category,
				name:         site.generator.prefix + label + site.generator.suffix,
				expectedExit: site.expectedExit,
				messages:     site.messages,
				site:         siteIndex + 1,
				variant:      variantIndex + 1,
			})
		}
	}
	return fixtures
}

func fixtureSiteContentDigest(sites []fixtureSite) [sha256.Size]byte {
	var tb textbuf.Buffer
	for _, site := range sites {
		tb.Str(site.category).Byte(0).Str(site.name).Byte(0).
			Str(site.generator.prefix).Byte(0).Str(site.generator.suffix).Byte(0)
		for _, label := range site.generator.labels {
			tb.Str(label).Byte(0)
		}
		tb.Int(int64(site.expectedExit)).Byte(0)
		for _, message := range site.messages {
			tb.Str(message.match).Byte(0).Str(message.text).Byte(0)
		}
	}
	return sha256.Sum256([]byte(tb.String()))
}

func fixtureDigest(fixtures []fixtureSpec) [sha256.Size]byte {
	var tb textbuf.Buffer
	for _, fixture := range fixtures {
		tb.Str(fixture.category).Byte(0).Str(fixture.name).Byte(0).
			Int(int64(fixture.expectedExit)).Byte(0).
			Int(int64(fixture.site)).Byte(0).Int(int64(fixture.variant)).Byte(0)
		for _, message := range fixture.messages {
			tb.Str(message.match).Byte(0).Str(message.text).Byte(0)
		}
	}
	return sha256.Sum256([]byte(tb.String()))
}

func categoryDigest(categories []fixtureCategory) [sha256.Size]byte {
	var tb textbuf.Buffer
	for _, category := range categories {
		tb.Str(category.name).Byte(0).Str(category.runner).Byte(0).
			Str(category.owner).Byte(0).Str(category.evidence).Byte(0).
			Str(category.allow).Byte(0).Str(category.refuse).Byte(0)
	}
	return sha256.Sum256([]byte(tb.String()))
}

func producerBoundaryDigest(boundaries []fixtureProducerBoundary) [sha256.Size]byte {
	var tb textbuf.Buffer
	for _, boundary := range boundaries {
		tb.Str(boundary.category).Byte(0).
			Str(boundary.actionOwner).Byte(0).Str(boundary.actionEvidence).Byte(0).
			Str(boundary.nativeOwner).Byte(0).Str(boundary.nativeEvidence).Byte(0)
	}
	return sha256.Sum256([]byte(tb.String()))
}

// yangProbeAllow and yangProbeRefuse are the two YANG bodies the summary gate
// must separate: a ze:help inside the bounds, and one past the 96-character cap
// writeYangDescription enforces. The summary is the ze:help statement; the
// description beside it is the long explanation and carries no cap.
const (
	yangProbeAllow  = "leaf a {\n  ze:help \"A short summary.\";\n}"
	yangProbeRefuse = "leaf a {\n  ze:help \"" +
		"A summary written far past the ninety-six character cap so the gate has something it must refuse here.\";\n}"
)

// categoryProbe binds one fixture category to the producer that DECIDES its
// verdict. Exactly one of three fields names that producer: check is a Go
// function registered in hookruntime's nativeHookActions, resolved there rather
// than listed twice; lifecycle is a kind runLifecycleHook serves; finding is
// the consistency check whose silence means "allowed", for the one category
// whose producer is not a hook at all.
//
// tool is the Claude tool the payload claims, file the path it carries, and
// slot the payload field the category's allow/refuse value fills. wrap is a
// format string with one %s when the producer needs the value inside a larger
// document; an empty wrap passes the value through.
type categoryProbe struct {
	check     string
	lifecycle string
	finding   string
	// gate names a commit gate in commitGates: the producer of a rule that
	// `./le commit create` enforces rather than a hook.
	gate string
	tool string
	file string
	slot string
	wrap string
	// session is the id the payload claims. A check that resolves a session
	// reads it before it reads the checkout, so setting it makes such a check
	// answer about a tree the probe controls rather than about the tree the
	// running session happens to be in.
	session string
	// tree builds a throwaway checkout for the value under test and returns its
	// root. It is set for a check whose verdict comes from FILESYSTEM state
	// rather than from the payload: a session marker, a claimed spec, the file
	// as it stands on disk. An unset tree leaves the check over the real
	// checkout, which is right for a check that reads only what it is handed.
	tree func(value string) (string, error)
	// answer reads the producer's response and reports whether it ALLOWED the
	// value. The default reads the exit code, which is the whole of what a
	// check says. A hook that answers with the TEXT it wrote, or with a FILE it
	// left in the tree, names the function that reads that instead.
	answer func(said probeAnswer) (bool, error)
}

// probeAnswer is everything one producer said: its exit code, the two streams
// it wrote joined, the tree it judged, and the raw value it judged.
type probeAnswer struct {
	code   int
	output string
	root   string
	value  string
}

// probeSession is the session id every tree-building probe claims. It is not a
// real session: it names the marker files the probe writes under its own
// throwaway root, and lepath.ValidSessionID is the only thing it must satisfy.
const probeSession = "probe-fixture-session"

// The paths every tree-building probe writes to. One name per kind of file
// keeps the trees and the payloads that address them in step.
const (
	probeSpecName    = "spec-probe.md"
	probeTestPath    = "probe/probe_test.go"
	probeJournalPath = "plan/journal/probe.md"
	probeGoPath      = "internal/probe/probe.go"
	probeDesignPage  = "docs/x.md"
)

// probeGitTimeout bounds each local Git operation that builds a probe tree.
const probeGitTimeout = 30 * time.Second

// probeTree makes a throwaway checkout holding files, each keyed by a
// slash-separated path under its root. Every tree-building probe goes through
// it, so a tree that cannot be built answers with the error that stopped it
// rather than with an empty root the caller would read as a refusal.
func probeTree(name string, files map[string]string) (string, error) {
	root, err := os.MkdirTemp("", "ze-probe-"+name+"-")
	if err != nil {
		return "", err
	}
	for path, body := range files {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			return root, err
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			return root, err
		}
	}
	return root, nil
}

// blankProbeTree builds an empty checkout, for a hook whose verdict comes from
// what it WRITES into a tree rather than from anything it reads there. It also
// keeps such a hook off the real checkout, where it would leave its marker or
// its snapshot behind.
func blankProbeTree(string) (string, error) {
	return probeTree("blank", nil)
}

// sourceReadTree provides the real readable path the read probe names. A marker
// for a nonexistent file is not evidence that any source could be read.
func sourceReadTree(value string) (string, error) {
	return probeTree("source-read", map[string]string{value: probeGoSource})
}

// designGateTree records evidence through the actual lifecycle producer. It
// never manufactures a timestamp, content digest or private marker format.
func designGateTree(value string) (string, error) {
	if value != "source-read" {
		return probeTree("design-gate", nil)
	}
	root, err := probeTree("design-gate", map[string]string{
		"internal/probe/probe.go": probeGoSource,
	})
	if err != nil {
		return root, err
	}
	code, output, found := hookruntime.ProbeLifecycle("mark-source-read", hookruntime.Payload{
		SessionID: probeSession, ToolName: toolReadName,
		ToolInput:    map[string]any{toolInputFilePath: filepath.Join(root, "internal", "probe", "probe.go")},
		ToolUseID:    "fixture-design-read",
		ToolResponse: json.RawMessage(fmt.Sprintf(`{"type":"text","file":{"filePath":%q,"content":"package probe\n","startLine":1,"numLines":2,"totalLines":2}}`, filepath.Join(root, "internal", "probe", "probe.go"))),
	}, root)
	if !found || code != 0 {
		return root, fmt.Errorf("record design probe source: code %d, found %v: %s", code, found, output)
	}
	return root, nil
}

// The checkout designDecisionsTree lays out: one code file under the system
// door, whose header names a page carrying a Design decisions section, and the
// value that makes the tree record a read of that section.
const (
	probeDecisionsCode = "internal/probe/decisions.go"
	probeDecisionsPage = "docs/architecture/probe.md"
	probeDecisionsText = "# Probe\n\n## Design decisions\n\n| Decision | It forbids | Source | Date |\n|---|---|---|---|\n" +
		"| The probe answers data | Rendering text in the probe | ai/doors/system.md | 2026-11-20 |\n"
	probeSectionRead = "section-read"
)

// designDecisionsTree records every read through the actual Read hook, never
// a marker the fixture forges: the whole read of ai/doors/system.md always,
// and for probeSectionRead a Read that returned the whole page, so the verdict
// comes from the section record the gate reads.
func designDecisionsTree(value string) (string, error) {
	root, err := probeTree("design-decisions", map[string]string{
		"ai/doors/system.md": "# System\n\n<!-- door-base: internal -->\n",
		probeDecisionsCode:   "// Design: " + probeDecisionsPage + " -- the probe\n\npackage probe\n",
		probeDecisionsPage:   probeDecisionsText,
	})
	if err != nil {
		return root, err
	}
	reads := []hookruntime.Payload{{
		SessionID: probeSession, ToolName: toolReadName,
		ToolInput: map[string]any{toolInputFilePath: filepath.Join(root, "ai", "doors", "system.md")},
	}}
	if value == probeSectionRead {
		page := filepath.Join(root, filepath.FromSlash(probeDecisionsPage))
		lines := strings.Count(probeDecisionsText, "\n")
		response, err := json.Marshal(map[string]any{"type": "text", "file": map[string]any{
			"filePath": page, "content": probeDecisionsText, "startLine": 1, "numLines": lines, "totalLines": lines,
		}})
		if err != nil {
			return root, err
		}
		reads = append(reads, hookruntime.Payload{
			SessionID: probeSession, ToolName: toolReadName,
			ToolInput: map[string]any{toolInputFilePath: page}, ToolUseID: "fixture-decisions-read", ToolResponse: response,
		})
	}
	for i := range reads {
		code, output, found := hookruntime.ProbeLifecycle("mark-source-read", reads[i], root)
		if !found || code != 0 {
			return root, fmt.Errorf("record the design decisions probe read: code %d, found %v: %s", code, found, output)
		}
	}
	return root, nil
}

// The spec the ready-edit probe moves to ready, and the two texts it proposes:
// probeReadyApproved is the design Thomas approved, probeReadyUnapproved the
// same spec with a ## Task he never saw, so the design digests differ.
const (
	probeReadySpec   = "plan/post-release/engineering/spec-ready-probe.md"
	probeReadyStatus = "| Status | ready |"
	probeReadyHead   = "# Spec: ready probe\n\n| Field | Value |\n|-------|-------|\n" + probeReadyStatus + "\n" +
		"| Priority | P2 |\n| Updated | 2026-11-20 |\n\n## Task\n\n"
	probeReadyTail = "\n\n## Acceptance Criteria\n\n| AC ID | Input | Expected |\n|---|---|---|\n" +
		"| AC-1 | a probe | the probe answers |\n"
	probeReadyApproved   = probeReadyHead + "Answer the probe as Thomas approved it." + probeReadyTail
	probeReadyUnapproved = probeReadyHead + "Answer the probe in a way Thomas never saw." + probeReadyTail
)

// specReadyTree lays out the checkout writeSpecReady judges: the probe spec on
// disk in Status design, so either proposed text moves it to ready, a git
// history with no commit, since the approval lookup refuses a history it
// cannot read (AC-26), and Thomas's approval of probeReadyApproved written in
// the spelling designtest holds to its reader. The value does not change the
// tree: the proposed text alone decides the verdict.
func specReadyTree(string) (string, error) {
	design := strings.Replace(probeReadyApproved, probeReadyStatus, "| Status | design |", 1)
	root, err := probeTree("spec-ready", map[string]string{probeReadySpec: design})
	if err != nil {
		return root, err
	}
	if err := initProbeRepository(root); err != nil {
		return root, err
	}
	if err := designtest.SeedApproval(root, probeReadySpec, probeReadyApproved, "2026-11-20", "approved for the probe"); err != nil {
		return root, err
	}
	return root, nil
}

// The test file the weakening probes judge, and the edits of it they hand the
// gate. Each RFC requirement tag sits INSIDE a function body on purpose:
// rfc.UnitAt widens a tag written above the func line to the whole file, and
// every edit anywhere in the file would then change that tag.
const (
	probeTaggedTest = `package probe

func TestTagged(t *testing.T) {
	// RFC requirement: RFC4271-6.2-1 -- the tagged unit
	if hold(1) != 1 {
		t.Fatal("one")
	}
}

func TestPlain(t *testing.T) {
	if hold(2) != 2 {
		t.Fatal("two")
	}
}
`
	probeUntaggedEdit = `package probe

func TestTagged(t *testing.T) {
	// RFC requirement: RFC4271-6.2-1 -- the tagged unit
	if hold(1) != 1 {
		t.Fatal("one")
	}
}

func TestPlain(t *testing.T) {
	if hold(2) != 3 {
		t.Fatal("two")
	}
}
`
	probeTaggedEdit = `package probe

func TestTagged(t *testing.T) {
	// RFC requirement: RFC4271-6.2-1 -- the tagged unit
	if hold(1) != 9 {
		t.Fatal("one")
	}
}

func TestPlain(t *testing.T) {
	if hold(2) != 2 {
		t.Fatal("two")
	}
}
`
)

// Two tagged units, and the edit of each. Which unit an edit reaches is the
// whole difference the RFC approval file turns on.
const (
	probeTwoTaggedTests = `package probe

func TestLedgered(t *testing.T) {
	// RFC requirement: RFC4271-6.2-1 -- the unit the ledger names
	if hold(1) != 1 {
		t.Fatal("one")
	}
}

func TestUnledgered(t *testing.T) {
	// RFC requirement: RFC4271-6.3-1 -- the unit no row names
	if hold(2) != 2 {
		t.Fatal("two")
	}
}
`
	probeLedgeredEdit = `package probe

func TestLedgered(t *testing.T) {
	// RFC requirement: RFC4271-6.2-1 -- the unit the ledger names
	if hold(1) != 9 {
		t.Fatal("one")
	}
}

func TestUnledgered(t *testing.T) {
	// RFC requirement: RFC4271-6.3-1 -- the unit no row names
	if hold(2) != 2 {
		t.Fatal("two")
	}
}
`
	probeUnledgeredEdit = `package probe

func TestLedgered(t *testing.T) {
	// RFC requirement: RFC4271-6.2-1 -- the unit the ledger names
	if hold(1) != 1 {
		t.Fatal("one")
	}
}

func TestUnledgered(t *testing.T) {
	// RFC requirement: RFC4271-6.3-1 -- the unit no row names
	if hold(2) != 9 {
		t.Fatal("two")
	}
}
`
)

// The same two units untagged, and a t.Skip added to each in turn. Adding a
// skip stops the unit running, which is what the weakening ledger authorizes
// one row at a time.
const (
	probeUntaggedTests = `package probe

func TestLedgered(t *testing.T) {
	if hold(1) != 1 {
		t.Fatal("one")
	}
}

func TestUnledgered(t *testing.T) {
	if hold(2) != 2 {
		t.Fatal("two")
	}
}
`
	probeLedgeredSkip = `package probe

func TestLedgered(t *testing.T) {
	t.Skip("probe")
	if hold(1) != 1 {
		t.Fatal("one")
	}
}

func TestUnledgered(t *testing.T) {
	if hold(2) != 2 {
		t.Fatal("two")
	}
}
`
	probeUnledgeredSkip = `package probe

func TestLedgered(t *testing.T) {
	if hold(1) != 1 {
		t.Fatal("one")
	}
}

func TestUnledgered(t *testing.T) {
	t.Skip("probe")
	if hold(2) != 2 {
		t.Fatal("two")
	}
}
`
)

// probeLedgerUnit is the one unit the probe ledger approves. The weakening
// ledger and the session's RFC approval file parse through the same table
// grammar, so one writer serves both.
const probeLedgerUnit = "probe.TestLedgered"

// rfcGuardTree builds a checkout holding the tagged test as it stands and no
// RFC approval file, so an edit that changes what the tagged unit proves has
// nowhere to be authorized.
func rfcGuardTree(string) (string, error) {
	return committedProbeTree("rfc-guard", map[string]string{probeTestPath: probeTaggedTest})
}

// rfcApprovalTree adds the session's RFC approval file, the one `./le rfc
// approve` writes under tmp/, to two tagged units, one of which a row names.
func rfcApprovalTree(string) (string, error) {
	return probeLedgerTree("rfc-approval", probeTwoTaggedTests, lepath.SessionCommitSession, rfc.ApprovalPath)
}

// weakenedHatchTree adds the owner's weakening approval file to two untagged
// units, one of which a row names.
func weakenedHatchTree(string) (string, error) {
	return probeLedgerTree("weakened-hatch", probeUntaggedTests, lepath.SessionCommitSession, testweakened.ApprovalPath)
}

// probeLedgerTree writes the ledger rows at the path THIS tree resolves for
// the running session, rather than at a fixed file name. The hook derives the
// same path from the same identity, so the fixture proves the derivation as
// well as the row matching: a file written anywhere else would read as absent.
// namespace is the resolver the reader keys the file on: the main thread's,
// for a weakening approval and an RFC approval alike.
func probeLedgerTree(name, test string, namespace func(root string) (string, error), ledgerPath func(session string) string) (string, error) {
	root, err := committedProbeTree(name, map[string]string{probeTestPath: test})
	if err != nil {
		return root, err
	}
	session, err := namespace(root)
	if err != nil {
		return root, err
	}
	ledger := filepath.Join(root, filepath.FromSlash(ledgerPath(session)))
	if err := os.MkdirAll(filepath.Dir(ledger), 0o750); err != nil {
		return root, err
	}
	// The real writer records the row, so it carries the content digests of
	// the committed unit the probe edit then changes (rfc.ApproveInto).
	_, err = rfc.ApproveInto(root, rfc.ApprovalFile{
		Path:    ledgerPath(session),
		Header:  "# Probe approvals\n\n" + rfc.ApprovalTableHeader,
		Command: "probe ledger",
	}, probeLedgerUnit, "the row the probe authorizes")
	return root, err
}

// draftIncubatorTree holds one tagged test twice, inside the draft incubator
// and outside it. Only the path differs, which is what the exemption reads.
func draftIncubatorTree(string) (string, error) {
	return committedProbeTree("draft-incubator", map[string]string{
		"test/draft/probe_test.go": probeTaggedTest,
		"test/unit/probe_test.go":  probeTaggedTest,
	})
}

// journalTree builds a checkout holding one journal file: the header row every
// journal owes, and the row under test beneath it. postJournal re-reads the
// file from disk, so the row has to be written there rather than passed.
// specjournal.ValidateFile also reads the file at git HEAD to tell a new row,
// which the length cap binds, from one already committed, so the tree is a git
// repository. Its HEAD has no commit, so the row under test is a new row and the
// cap binds it.
func journalTree(value string) (string, error) {
	root, err := probeTree("journal", map[string]string{
		probeJournalPath: "| Date | Spec | Surface | Symptom | Fix |\n" +
			"| --- | --- | --- | --- | --- |\n" + value + "\n",
	})
	if err != nil {
		return root, err
	}
	return root, initProbeRepository(root)
}

// probeCompleteSpec is a spec body that satisfies every section, citation and
// checklist item validateSpecText requires. Its Status is skeleton because that
// is the one status hookValidateSpec judges without also auditing design
// document anchors, which no throwaway tree carries.
const probeCompleteSpec = `# Spec: probe

| Field | Value |
|---|---|
| Status | skeleton |
| Updated | 2026-01-01 |

## Task

Give the validate-spec probe a body the hook accepts.

## Required Reading

- ai/rules/testing.md

## Current Behavior

- [ ] ` + "`internal/probe/probe.go`" + `

## Data Flow

### Entry Point

The hook payload.

### Transformation Path

The probe body.

### Boundaries Crossed

None.

### Integration Points

None.

## Wiring Test

| Entry Point | Feature Code | Test |
| probe -> hook | probe | probe |

## 🧪 TDD Test Plan

### Unit Tests

| Test | Asserts |
| probe | probe |

## Files to Modify

- ` + "`internal/probe/probe.go`" + `

## Implementation Steps

1. Probe.

## Checklist

- [ ] Tests written
- [ ] Tests FAIL
- [ ] Tests PASS
- [ ] ./le verify current fast
`

// validateSpecTree writes the spec body under test where hookValidateSpec reads
// it. The hook re-reads the file from disk rather than judging what the payload
// carried, so the body has to exist under a root the probe owns.
func validateSpecTree(value string) (string, error) {
	return probeTree("validate-spec", map[string]string{"plan/post-release/engineering/" + probeSpecName: value})
}

// probeClaimedSpec is the fixture value that asks claimedSpecTree for a
// checkout whose session claims a spec.
const probeClaimedSpec = "claimed-spec"

// claimedSpecTree builds a checkout whose session claims a spec, or claims
// none. Naming the parent's spec is the one thing in the subagent context that
// the tree decides, and a claim with no subagent spawned is the open state the
// stop hook warns about.
func claimedSpecTree(value string) (string, error) {
	if value != probeClaimedSpec {
		return probeTree(probeClaimedSpec, nil)
	}
	return probeTree(probeClaimedSpec, map[string]string{
		"tmp/session/.session-" + probeSession: probeSpecName + "\n",
		// ready, not in-progress: the stop hook warns about an in-progress claim
		// too, and that second reason would keep the delegation probe refused
		// after the delegation reminder itself was gone.
		"plan/post-release/engineering/" + probeSpecName: "| Status | ready |\n",
	})
}

// The two values the end-of-session summary must separate: a handoff heading,
// which survives whatever else rotates out, and a snapshot heading pushed past
// the two-snapshot window by the filler, which does not.
const (
	sessionStateKept    = "## Phase 4 handoff"
	sessionStateRotated = "## Session: 2019-12-31T00:00:00Z"
	sessionStateFiller  = "\n\n## Session: 2020-01-01T00:00:00Z\n\nBranch: probe\n"
)

// sessionSummaryTree builds a checkout the summary hook will write in, runs the
// hook once, then appends the value to the state file THAT run chose. The
// producer is asked where its state file lives rather than told, because a
// probe that rebuilt the path would carry a copy of the naming rule it exists
// to hold the producer to.
//
// The summary writes nothing unless git reports a dirty tree, so the tree is a
// repository with one untracked file in it.
func sessionSummaryTree(value string) (string, error) {
	root, err := probeTree("session-state", map[string]string{"PROBE": "probe\n"})
	if err != nil {
		return root, err
	}
	if err := initProbeRepository(root); err != nil {
		return root, err
	}
	if _, _, found := hookruntime.ProbeLifecycle("session-end-summary", hookruntime.Payload{}, root); !found {
		return root, errors.New("hookruntime serves no session-end-summary hook")
	}
	states, err := stateFilesUnder(root)
	if err != nil {
		return root, err
	}
	if len(states) != 1 {
		return root, fmt.Errorf("the summary hook wrote %d state files under the probe tree, want 1", len(states))
	}
	file, err := os.OpenFile(states[0], os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // the path is the state file the hook just wrote under the probe tree
	if err != nil {
		return root, err
	}
	_, writeErr := file.WriteString(sessionStateFiller + "\n\n" + value + "\n\nBranch: probe\n")
	return root, errors.Join(writeErr, file.Close())
}

// committedProbeTree records the original test in HEAD before a Write proposal
// is judged. An initialized repository without HEAD cannot prove ownership.
func committedProbeTree(name string, files map[string]string) (string, error) {
	root, err := probeTree(name, files)
	if err != nil {
		return root, err
	}
	if err := initProbeRepository(root); err != nil {
		return root, err
	}
	for _, args := range [][]string{
		{"add", "."},
		{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
			"-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "Original probe"},
	} {
		ctx, cancel := stdcontext.WithTimeout(stdcontext.Background(), probeGitTimeout)
		command := exec.CommandContext(ctx, "git", args...) //nolint:gosec // Fixed git binary and literal argv above; fixture content never becomes an argument.
		command.Dir = root
		output, err := command.CombinedOutput()
		cancel()
		if err != nil {
			return root, fmt.Errorf("git %s in the probe tree: %w: %s", args[0], err, strings.TrimSpace(string(output)))
		}
	}
	return root, nil
}

// initProbeRepository makes the probe tree a git repository. session.EndSummary
// reads `git status --porcelain` and returns without writing when it is empty,
// so a plain directory would leave the probe with no answer at all.
func initProbeRepository(root string) error {
	ctx, cancel := stdcontext.WithTimeout(stdcontext.Background(), probeGitTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, "git", "init", "--quiet")
	command.Dir = root
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("git init in the probe tree: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

// stateFilesUnder answers the session state files a hook wrote under root.
func stateFilesUnder(root string) ([]string, error) {
	return filepath.Glob(filepath.Join(root, "tmp", "session", "*", "state", "*.md"))
}

// designRefTree writes the Go file under test where the consistency walk finds
// it. checkDesignRefs judges a file only under internal/, pkg/ or cmd/. The
// tree also holds the page the allowed header names, because checkDesignRefs
// refuses a header naming a `.md` page that does not exist: without it the
// valid header would be refused as dangling.
func designRefTree(value string) (string, error) {
	return probeTree("design-ref", map[string]string{probeGoPath: value, probeDesignPage: "# Probe\n"})
}

// saidTheValue reports whether the hook's own text carries the value. It is the
// verdict for a hook whose answer IS what it wrote: the delegation reminder, or
// the path a state file went to. Such a hook exits 0 whatever it says, so its
// exit code separates nothing.
func saidTheValue(said probeAnswer) (bool, error) {
	return strings.Contains(said.output, said.value), nil
}

// wroteASourceMarker reports whether hookSourceRead left a marker in the tree.
// The hook exits 0 for every path it is handed, so the marker file is the only
// thing that tells a source read from a document read.
func wroteASourceMarker(said probeAnswer) (bool, error) {
	markers, err := filepath.Glob(filepath.Join(said.root, "tmp", "session", ".source-read-*-"+probeSession))
	if err != nil {
		return false, err
	}
	return len(markers) != 0, nil
}

// namedTheClaimedSpec reports whether the subagent context carries the spec the
// parent session claimed.
func namedTheClaimedSpec(said probeAnswer) (bool, error) {
	return strings.Contains(said.output, "plan/post-release/engineering/"+probeSpecName), nil
}

// keptTheStateText reports whether the value survives in the state file the
// summary rewrote. Rotation is the behavior under test and the hook exits 0
// either way, so the file it left behind is the answer.
func keptTheStateText(said probeAnswer) (bool, error) {
	states, err := stateFilesUnder(said.root)
	if err != nil {
		return false, err
	}
	if len(states) != 1 {
		return false, fmt.Errorf("the summary hook left %d state files under the probe tree, want 1", len(states))
	}
	body, err := os.ReadFile(states[0]) //nolint:gosec // the path is the state file the hook wrote under the probe tree
	if err != nil {
		return false, err
	}
	return strings.Contains(string(body), said.value), nil
}

const (
	slotContent   = "content"
	slotPath      = "path"
	slotCommand   = "command"
	slotSessionID = "session-id"
	// slotOffPayload says the value never reaches the payload at all: it shapes
	// the throwaway tree, or the answer looks for it in what the hook wrote. It
	// is named rather than left blank so no probe can forget to say where its
	// value goes.
	slotOffPayload = "off-payload"
)

// categoryProbes is the set of categories whose verdict asks the producer
// instead of restating it. A category is here or on the ungroundedCategories
// baseline in fixture_grounding_test.go, and that test refuses a third state.
//
//nolint:gochecknoglobals // fixture data, read by the category probes
var categoryProbes = map[string]categoryProbe{
	categoryFormatAlloc:     {check: "writeGoPatterns", tool: toolWriteName, file: probeGoPath, slot: slotContent},
	categoryRenderedRule:    {check: "writeRenderedRule", tool: toolWriteName, slot: slotPath},
	categoryRFCLanguage:     {check: "writePointLanguage", tool: toolWriteName, file: "ai/rules/points/probe/probe/probe.md", slot: slotContent, wrap: "---\nkind: directive\nstage:\n---\n%s\n"},
	categoryCISleepMarker:   {check: "writeCISleep", tool: toolWriteName, file: "./test/probe/probe.ci", slot: slotContent},
	categoryGovernedDocEdit: {check: "bashGovernedWrite", tool: toolBashName, slot: slotCommand},
	categoryRawJobAdmission: {check: "bashRawHeavy", tool: toolBashName, slot: slotCommand},
	// The Bash half of the owner-record guard: a reader line naming the
	// records passes, a redirection into them is refused. writeOwnerRecord,
	// its Write and Edit half, is judged by TestOwnerRecordWriteRefused in
	// hookruntime.
	categoryOwnerRecord:     {check: "bashOwnerRecord", tool: toolBashName, slot: slotCommand},
	categoryYangDescription: {check: "writeYangDescription", tool: toolWriteName, file: "internal/plugins/probe/yang/probe.yang", slot: slotContent},
	categoryDesignGate:      {check: "writeDesignEvidence", tool: toolWriteName, file: "plan/post-release/engineering/" + probeSpecName, slot: slotContent, session: probeSession, tree: designGateTree},
	// The value says whether the context read the page's Design decisions
	// section; the Write proposes no text, so the header on disk is the link.
	categoryDesignDecisionsRead: {check: "writeDesignDoorsRead", tool: toolWriteName, file: probeDecisionsCode, slot: slotOffPayload, session: probeSession, tree: designDecisionsTree},
	// The main session's Write that makes a design spec ready: admitted for
	// the text Thomas approved, refused for one he did not. The subagent
	// refusal and the already-ready survivor are judged by
	// TestSpecReadyRefusedFromSubagent and TestSpecReadyNeedsTheApproval in
	// hookruntime, since a probe payload carries no agent id.
	categorySpecReady: {check: "writeSpecReady", tool: toolWriteName, file: probeReadySpec, slot: slotContent, tree: specReadyTree},
	// commit-gate's deferral refusal in ./le commit create is RETIRED, never
	// rebuilt: a hook checks what a command, path or file is, never how a
	// message is worded (ai/META-DECISIONS.md). The live consumer of deferral
	// language is the postDeferral advisory, which warns and refuses nothing;
	// TestHistoricalHookIntentHasCurrentConsumer (hookruntime) holds both.
	categoryCommitGate: {check: "postDeferral", tool: toolWriteName, file: "docs/probe.md", slot: slotContent},
	// test-first's edit hook was lost in the Go port. Its rule (ai/rules/testing.md,
	// "A test MUST exist") is consumed today by the commit gate's test-coverage
	// refusal, so the category asks that gate.
	categoryTestFirst:            {gate: gateTestCoverage, slot: slotOffPayload, tree: commitPathsTree},
	categoryJournalRowShape:      {check: "postJournal", tool: toolWriteName, file: probeJournalPath, slot: slotOffPayload, tree: journalTree},
	categoryRFCTestGuard:         {check: weakeningCheckName, tool: toolWriteName, file: probeTestPath, slot: slotContent, tree: rfcGuardTree},
	categoryRFCApproval:          {check: weakeningCheckName, tool: toolWriteName, file: probeTestPath, slot: slotContent, tree: rfcApprovalTree},
	categoryWeakenedHatch:        {check: weakeningCheckName, tool: toolWriteName, file: probeTestPath, slot: slotContent, tree: weakenedHatchTree},
	categoryDraftIncubator:       {check: weakeningCheckName, tool: toolWriteName, slot: slotPath, tree: draftIncubatorTree},
	categoryValidateSpec:         {lifecycle: "validate-spec", tool: toolWriteName, file: "plan/post-release/engineering/" + probeSpecName, slot: slotOffPayload, tree: validateSpecTree},
	categorySessionID:            {lifecycle: "session-id", slot: slotSessionID},
	categoryMarkSourceRead:       {lifecycle: "mark-source-read", tool: toolReadName, slot: slotPath, session: probeSession, tree: sourceReadTree, answer: wroteASourceMarker},
	categoryDelegation:           {lifecycle: "block-premature-stop", slot: slotOffPayload, session: probeSession, tree: claimedSpecTree},
	categorySubagentContext:      {lifecycle: "subagent-context", slot: slotOffPayload, session: probeSession, tree: claimedSpecTree, answer: namedTheClaimedSpec},
	categorySessionStateLocation: {lifecycle: "pre-compact-save", slot: slotOffPayload, tree: blankProbeTree, answer: saidTheValue},
	categorySessionState:         {lifecycle: "session-end-summary", slot: slotOffPayload, tree: sessionSummaryTree, answer: keptTheStateText},
	categoryDesignRef:            {finding: "design-refs", slot: slotOffPayload, tree: designRefTree},
}

// probeVerdict asks the producer whether it allows this value. It answers an
// ERROR, never a bare false, when it could not put the question: a tree that
// failed to build, a check hookruntime no longer registers, a lifecycle kind it
// no longer serves. False is the REFUSAL, and a probe that could not run must
// not be read as one.
func probeVerdict(probe categoryProbe, value string) (bool, error) {
	root := ""
	if probe.tree != nil {
		built, err := probe.tree(value)
		if built != "" {
			defer func() { _ = os.RemoveAll(built) }()
		}
		if err != nil {
			return false, fmt.Errorf("build the probe tree for %q: %w", value, err)
		}
		root = built
	}
	code, output, err := askProducer(probe, value, root)
	if err != nil {
		return false, err
	}
	if probe.check == weakeningCheckName && code != 0 {
		if code != 2 {
			return false, fmt.Errorf("weakening probe returned unexpected code %d: %s", code, output)
		}
		if !strings.Contains(output, "proposed test evidence change is not authorized") {
			return false, fmt.Errorf("weakening probe failed before judging authorization: %s", output)
		}
	}
	if probe.answer != nil {
		return probe.answer(probeAnswer{code: code, output: output, root: root, value: value})
	}
	return code == 0, nil
}

// askProducer runs the one producer this probe names and answers its exit code
// with everything it wrote.
func askProducer(probe categoryProbe, value, root string) (int, string, error) {
	switch {
	case probe.finding != "":
		return consistencyVerdict(probe.finding, root)
	case probe.lifecycle != "":
		code, output, found := hookruntime.ProbeLifecycle(probe.lifecycle, probePayload(probe, value), root)
		if !found {
			return 0, "", fmt.Errorf("hookruntime serves no lifecycle hook named %q", probe.lifecycle)
		}
		return code, output, nil
	case probe.gate != "":
		return commitGateVerdict(probe.gate, value, root)
	case probe.check != "":
		code, message, found := hookruntime.Probe(probe.check, probePayload(probe, value), root)
		if !found {
			return 0, "", fmt.Errorf("hookruntime registers no check named %q", probe.check)
		}
		return code, message, nil
	default:
		return 0, "", errors.New("the probe names no producer: set check, lifecycle, finding or gate")
	}
}

// consistencyVerdict walks the tree with the consistency gate and refuses when
// the named check reported on it. design-ref's producer is that gate rather
// than a hook, so it is the one category asked here.
func consistencyVerdict(finding, root string) (int, string, error) {
	if root == "" {
		return 0, "", errors.New("the consistency gate needs a tree of its own to walk")
	}
	for _, one := range docconsistency.Check(root).Findings {
		if one.Check == finding {
			return 2, one.Message, nil
		}
	}
	return 0, "", nil
}

// probePayload builds the hook envelope the producer reads.
func probePayload(probe categoryProbe, value string) hookruntime.Payload {
	input := map[string]any{}
	if probe.file != "" {
		input[toolInputFilePath] = probe.file
	}
	payload := hookruntime.Payload{ToolName: probe.tool, ToolInput: input}
	if probe.session != "" {
		payload.SessionID = probe.session
	}
	if probe.wrap != "" {
		value = fmt.Sprintf(probe.wrap, value)
	}
	switch probe.slot {
	case slotContent:
		input["content"] = value
	case slotPath:
		input[toolInputFilePath] = value
		input["content"] = "probe"
	case slotCommand:
		input["command"] = value
	case slotSessionID:
		payload.SessionID = value
	}
	if probe.lifecycle == "mark-source-read" {
		payload.ToolUseID = "fixture-source-read"
		payload.ToolResponse = json.RawMessage(fmt.Sprintf(`{"type":"text","file":{"filePath":%q,"content":"package probe\n","startLine":1,"numLines":2,"totalLines":2}}`, value))
	}
	return payload
}

func categoryVerdict(category, value string) (bool, error) {
	if probe, bound := categoryProbes[category]; bound {
		return probeVerdict(probe, value)
	}
	if category == categoryScriptWeakeningArms {
		// UNGROUNDED, and ungroundedCategories says so. This restates a rule
		// that lives in testweakened.detectPythonVerdicts, which no hook
		// reaches: testweakened.Proposed returns before it for every path that
		// is not a _test.go or a .ci/.et under test/, so a Python test file is
		// never judged by writeWeakening at all.
		return !strings.Contains(value, "@pytest.mark.xfail") &&
			!strings.Contains(value, "@unittest.expectedFailure"), nil
	}
	return false, fmt.Errorf("category %q has neither a probe nor a baseline restatement", category)
}

// The fixture catalog's own vocabulary: the message match kinds, the behavioral
// category names, the producer files a category is bound to, and the message
// fragments and generator labels that more than two rows repeat.
const (
	matchContains                = "contains"
	matchNotContains             = "not-contains"
	matchEquals                  = "equals"
	matchSuffix                  = "suffix"
	categoryFormatAlloc          = "format-alloc"
	categoryDesignRef            = "design-ref"
	categoryTestFirst            = "test-first"
	categoryRenderedRule         = "rendered-rule"
	categoryRFCLanguage          = "rfc-language"
	categoryValidateSpec         = "validate-spec"
	categoryCommitGate           = "commit-gate"
	categorySessionID            = "session-id"
	categoryWeakenedHatch        = "weakened-hatch"
	categoryRFCApproval          = "rfc-approval"
	categoryDraftIncubator       = "draft-incubator"
	categoryGovernedDocEdit      = "governed-doc-edit"
	categoryDelegation           = "delegation"
	categoryDesignGate           = "design-gate"
	categoryRFCTestGuard         = "rfc-test-guard"
	categoryJournalRowShape      = "journal-row-shape"
	categoryRawJobAdmission      = "raw-job-admission"
	categoryScriptWeakeningArms  = "script-weakening-arms"
	categoryCISleepMarker        = "ci-sleep-marker"
	categoryYangDescription      = "yang-description"
	categoryDesignDecisionsRead  = "design-decisions-read"
	categoryOwnerRecord          = "owner-record"
	categorySpecReady            = "spec-ready"
	hookSpecReadyFile            = "internal/le/hookruntime/specready.go"
	hookOwnerRecordFile          = "internal/le/hookruntime/ownerrecord.go"
	categorySessionStateLocation = "session-state-location"
	categorySessionState         = "session-state"
	categoryMarkSourceRead       = "mark-source-read"
	categorySubagentContext      = "subagent-context"
	hookLifecycleFile            = "internal/le/hookruntime/lifecycle.go"
	weakenedActionsFile          = "internal/le/test/weakened/actions.go"
	weakenedProposedFile         = "internal/le/test/weakened/proposed.go"
	delegationHeading            = "Delegation:"
	missingSectionNeedle         = "Missing required section: "
	planningRule                 = "planning.md"
	goSuffix                     = ".go"
	governedPrefix               = "governed-"
	kindMakefile                 = "makefile"
	kindShell                    = "shell"
	kindYang                     = "yang"
	labelDot                     = "dot"
	entryPointPlaceholder        = "Entry Point contains placeholder"
	writeWeakeningAnchor         = "func writeWeakening("
	removingExpectations         = "removing expectations"
	statesNoRFCLevel             = "states no RFC 2119 level"
)

// The remaining producer files and repeated fixture strings.
const (
	labelDotDot             = "dot-dot"
	ribHoldsApproval        = ".TestRibHolds reason \""
	hookWriteEditFile       = "internal/le/hookruntime/writeedit.go"
	hookBashFile            = "internal/le/hookruntime/bash.go"
	hookPostWriteFile       = "internal/le/hookruntime/postwrite.go"
	toolWriteName           = "Write"
	toolReadName            = "Read"
	toolBashName            = "Bash"
	toolInputFilePath       = "file_path"
	weakeningCheckName      = "writeWeakening"
	weakenedProposedFixture = "test-weakened proposed"
)

// proposedVerbAnchor is the registration line that binds the weakened proposed
// action to its command surface.
const proposedVerbAnchor = `Verb:   "proposed"`

// labelTrailingNewline is the generator label for a trailing-newline input.
const (
	labelTrailingNewline = "trailing-newline"
)
