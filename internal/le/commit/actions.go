// Design: docs/architecture/core-design.md -- one structured commit workflow command
package commit

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	docconsistency "github.com/ze-software/ze/internal/le/doc/consistency"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/rfc"
	"github.com/ze-software/ze/internal/le/spec"
	specdesign "github.com/ze-software/ze/internal/le/spec/design"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
	testweakened "github.com/ze-software/ze/internal/le/test/weakened"
)

const area = "commit"

const leLauncherPath = "./le"

// The keywords the table declares and the bodies read, each spelled once.
const (
	keywordSubject     = "subject"
	keywordBody        = "body"
	keywordBodyFile    = "body-file"
	keywordFile        = "file"
	keywordFileList    = "file-list"
	keywordRemove      = "remove"
	keywordRemoveList  = "remove-list"
	keywordScript      = "script"
	keywordTag         = "tag"
	keywordAppend      = "append"
	keywordReplace     = "replace"
	keywordNoTest      = "no-test"
	keywordDryRun      = "dry-run"
	keywordSpec        = "spec"
	keywordCommit      = "commit"
	keywordRFCApproval = "rfc-approval"
	keywordArtifact    = "artifact"
	keywordTree        = "tree"
	keywordParent      = "parent"
	keywordVerdict     = "verdict"
	// valuePath names the value slot of every keyword that takes one path.
	valuePath = "path"
	// valueAuthorisation is push's one positional value: the owner's words,
	// one quoted word read as typed.
	valueAuthorisation = "owner authorisation"
)

const actionApprovalCheck = "approval"

// keywordPush is the push verb. It is the one push route: create carries no
// push keyword.
const keywordPush = "push"

// keywordDebtStatus is the verb that answers the derived push debt.
const keywordDebtStatus = "debt-status"

// The create keywords that admit a commit the gates would otherwise refuse.
// Each one's reason is the operator's, and the admission it grants is
// unchanged by the derived debt.
const (
	keywordSession        = "session"
	actionReviewCheck     = "check"
	keywordReviewOverride = "review-override"
	keywordRFCChangeOK    = "rfc-change-ok"
	// keywordAttest prepares the owner's attestation: an empty commit whose
	// only content is its Owner-attested: trailer (D-7).
	keywordAttest = "attest"
	// keywordLedgerCarried names one person-act row the ledger-deletion
	// commit carries as a Ledger-carried: trailer (D-4).
	keywordLedgerCarried = "ledger-carried"
	// keywordNoNews states that a spec closure carries no news fragment
	// because operators see no change: a No-news: trailer (newsfragment.go).
	keywordNoNews = "no-news"
	// keywordDecisionChange carries Thomas's words, from his terminal, for a
	// commit that changes or removes a row of a page's Design decisions
	// section: one Decision-changed: trailer per page (designapproval.go).
	keywordDecisionChange = "decision-change"
	// keywordNoCompile gives the reason a commit is prepared without the
	// scoped compile of what it reaches (compilegate.go). It is the way past
	// a defect of that gate, which would otherwise refuse its own repair.
	keywordNoCompile = "no-compile"
)

// The commit message trailers that record a person act or an admission. Each
// key is the line's prefix, its value follows. The derivation (owed.go) reads
// each one back.
const (
	// trailerReviewOwed is `Review-owed: <spec stem>: <reason>`.
	trailerReviewOwed = "Review-owed: "
	// trailerRFCApprovalOwed is `RFC-approval-owed: <package>.<Test>: <reason>`.
	trailerRFCApprovalOwed = "RFC-approval-owed: "
	// trailerLinuxLimitOwed is `Linux-limit-owed: <RID>: <LL-id>`.
	trailerLinuxLimitOwed = "Linux-limit-owed: "
	// trailerOwnerAttested is `Owner-attested: <stable patch-id>: <owner words>`.
	trailerOwnerAttested = "Owner-attested: "
	// trailerLedgerCarried is `Ledger-carried: <sha> [<stable patch-id>] <gate key>: <reason>`.
	trailerLedgerCarried = "Ledger-carried: "
	// trailerSpecWork is `Spec-work: <spec stem>`: the spec the session that
	// prepared the commit had claimed. It owes nothing; a closure reads it to
	// gather the spec's change set (specWorkPopulation).
	trailerSpecWork = "Spec-work: "
	// trailerNoNews is `No-news: <reason>`: why a spec closure carries no
	// news fragment. It owes nothing; the weekly writer reads it.
	trailerNoNews = "No-news: "
)

// declaredTrailers is every trailer create writes itself, with the one route
// that writes it. A subject or body line that starts with a key is refused
// (refuseHandWrittenTrailer), because the derivation would read it as the
// record: a hand-written `Owner-attested:` would answer an obligation the
// owner never answered.
//
// OwesNothing marks a trailer that records a fact rather than a person act:
// the push derivation neither shape-checks it as `<subject>: <reason>` nor
// lists it as owed (readLine). A hand-written one is refused all the same,
// because a closure reads it to decide what its review must cover.
var declaredTrailers = []struct {
	Key         string
	WrittenBy   string
	OwesNothing bool
}{
	{trailerReviewOwed, `create ... ` + keywordReviewOverride + ` "<reason>"`, false},
	{trailerRFCApprovalOwed, `create ... ` + keywordRFCChangeOK + ` "<reason>"`, false},
	{trailerLinuxLimitOwed, "create automatically from added or reworded Linux-limit annotations", false},
	{trailerOwnerAttested, `create ... ` + keywordAttest + ` <commit> "<owner words>"`, false},
	{trailerLedgerCarried, `the ledger-deletion commit: create ... remove <path> ` + keywordLedgerCarried + ` "<sha> <gate key>: <reason>"`, false},
	{rfc.ApprovalTrailer, "create from ./le rfc approve", false},
	{rfc.ApprovalForTrailer, "create rfc-approval <revision> <unit>", true},
	{testweakened.ApprovalTrailer, "create from ./le test weakened approve", false},
	{trailerNoNews, `the spec closure: create ... remove <spec> ` + keywordNoNews + ` "<reason>"`, true},
	{trailerSpecWork, "./le commit create under a claim (./le spec claim), from the claimed spec", true},
	{docconsistency.DecisionChangedTrailer, `create ... ` + keywordDecisionChange + ` "<owner words>" from Thomas's terminal`, true},
	{specdesign.DesignApprovedTrailer, "create from Thomas's approval record (./le spec design approve), the record that carries it to a later text (./le spec design carry), or his away admission", true},
}

// retiredVerbs maps each verb the derived debt removed to what replaced it. It
// feeds only the refusal: none of these verbs dispatches.
var retiredVerbs = map[string]string{
	"debt-list":      "run ./le commit " + keywordDebtStatus + " instead",
	"debt-clear":     noVerifyOwed,
	"debt-discharge": `run ./le commit create ... attest <commit> "<owner words>" instead`,
}

// noVerifyOwed answers a retired word that once cleared or skipped a local
// verify: no agent runs ./le verify, and nothing replaces it.
const noVerifyOwed = "nothing replaces it: no commit or push owes a local verify, and GitHub CI verifies the pushed commit"

// messageResult is a validated message preview.
type messageResult struct {
	Message string `json:"text"`
}

// sessionResult is the reusable commit session identity.
type sessionResult struct {
	Session string `json:"session"`
}

// Answer delegates approval lines to their registered sub-area's table.
// Other commit-workflow lines use the parent table. A removed verb is refused
// with its replacement before the table answers that it has no such action.
func Answer(args []string) (any, int) {
	if len(args) != 0 {
		if args[0] == actionApprovalCheck {
			return ApprovalAnswer(args[1:])
		}
		if replacement, retired := retiredVerbs[args[0]]; retired {
			leaction.ReportError(errors.New("commit verb " + strconv.Quote(args[0]) +
				" was removed: " + replacement))
			return nil, 2
		}
	}
	return table().Answer(args)
}

// Actions answers the commit table's listing, which help, the manifest and
// completion render.
func Actions() leaction.List { return table().Actions() }

// Subs answers the verbs the table holds, for the registry's help line.
func Subs() string { return table().Subs() }

// table is commit's whole command surface. Each action's keywords are declared
// here and parsed by the table; the bodies read what the table parsed.
func table() leaction.Area {
	return leaction.New(area,
		leaction.Action{
			Verb: keywordSession, Writes: true,
			Does:       "ensure",
			Summary:    "create or reuse this session's commit namespace",
			Why:        "create or reuse this harness session's eight-hex commit namespace",
			Parameters: []leaction.Parameter{sessionParameter},
			AnswerArgs: withRoot(answerSession),
		},
		leaction.Action{
			Verb: "create", Writes: true,
			Summary:     "validate a file list and write its commit script",
			Why:         "validate an explicit file/remove population and generate its message and executable commit script",
			Parameters:  createParameters,
			PrepareArgs: prepareWithRoot(prepareCreate),
		},
		leaction.Action{
			Verb:       "message",
			Does:       "preview",
			Summary:    "render and validate a commit message only",
			Why:        "render and validate a commit message without preparing a script",
			Parameters: []leaction.Parameter{subjectParameter, bodyParameter},
			AnswerArgs: withRoot(answerMessage),
		},
		leaction.Action{
			Verb:    actionReviewCheck,
			Summary: "re-check a pinned review just before staging",
			Why:     "re-check a hash-pinned independent review immediately before staging",
			Parameters: []leaction.Parameter{
				{Keyword: keywordSpec, Kind: leaction.KindLabel, Value: "stem", Requirement: leaction.Required,
					Help: "the stem of the spec whose recorded review is checked"},
				{Keyword: keywordFile, Kind: leaction.KindPath, Value: valuePath, Requirement: leaction.Optional, Repeat: true,
					Help: "one file the review must cover, as the commit will stage it"},
				{Keyword: keywordArtifact, Kind: leaction.KindPath, Value: valuePath, Requirement: leaction.Optional,
					Help: "the originating review artifact, required with tree"},
				{Keyword: keywordTree, Kind: leaction.KindString, Value: "object", Requirement: leaction.Optional,
					Help: "the actual proposed tree object, required with artifact"},
			},
			AnswerArgs: withRoot(answerReviewCheck),
		},
		leaction.Action{
			Verb: keywordPush, Writes: true,
			Summary: "prepare the script that pushes a verified commit",
			Why: "derive what the verified commit P owes and prepare a script that re-derives against P and pushes P " +
				"to the upstream branch; preparation requires the owner's terminal",
			// The owner's words are the whole line, as typed: an argv, so words
			// that begin with a dash or read like a keyword are still his.
			// answerPush takes exactly one, the quoted form.
			Parameters: []leaction.Parameter{{Kind: leaction.KindArgv, Value: valueAuthorisation,
				Requirement: leaction.Required, Help: "the owner's push instruction; terminal-only issuance"}},
			PrepareArgs: prepareWithRoot(answerPush),
		},
		leaction.Action{
			Verb:    keywordDebtStatus,
			Does:    "report",
			Summary: "report what a push of a verified commit still owes",
			Why: "derive what a push of the verified commit P, or of commit <rev>, would still owe: " +
				"exit 0 when nothing, 1 when anything, 2 when it cannot answer",
			Parameters: []leaction.Parameter{{Keyword: keywordCommit, Kind: leaction.KindRevision, Value: "rev",
				Requirement: leaction.Optional, Help: "the commit to judge a push of; default: verified commit P"}},
			AnswerArgs: withRoot(answerDebtStatusArgs),
		},
	)
}

// withRoot resolves the checkout before an action's body runs, so every body
// reads the same root and a line outside a checkout is refused before any work.
func withRoot(body func(root string, args leaction.Arguments) (any, int)) func(leaction.Arguments) (any, int) {
	return func(args leaction.Arguments) (any, int) {
		root, err := lepath.Root()
		if err != nil {
			leaction.ReportError(err)
			return nil, 3
		}
		return body(root, args)
	}
}

// prepareWithRoot resolves the checkout once before read-only admission.
// Commit's root failures remain could-not-run (3), not usage refusals (2).
func prepareWithRoot(body func(string, leaction.Arguments) (leaction.Prepared, int)) func(leaction.Arguments) (leaction.Prepared, int) {
	return func(args leaction.Arguments) (leaction.Prepared, int) {
		root, err := lepath.Root()
		if err != nil {
			leaction.ReportError(err)
			return leaction.Prepared{}, 3
		}
		return body(root, args)
	}
}

func answerSession(root string, args leaction.Arguments) (any, int) {
	session, err := lepath.CommitSession(root, args.One(keywordSession))
	if errors.Is(err, lepath.ErrCommitSessionSpelling) {
		leaction.ReportError(err)
		return nil, 2
	}
	if err != nil {
		leaction.ReportError(err)
		return nil, 3
	}
	return sessionResult{Session: session}, 0
}

// prepareCreate expands population lists and captures typed options once.
// Direct execution and root admission execute this same request.
func prepareCreate(root string, args leaction.Arguments) (leaction.Prepared, int) {
	options, err := optionsOf(args)
	if err != nil {
		leaction.ReportError(err)
		return leaction.Prepared{}, 2
	}
	// ClaimedSpec resolves a session directory even when it writes no claim.
	// Owner keywords (attest, decision-change) MUST be admitted before that lookup.
	if err := requireOwnerTerminal(root, &options); err != nil {
		leaction.ReportError(err)
		return leaction.Prepared{}, exitCodeOf(refusedKeywords(err))
	}
	return leaction.PreparedAnswer(func() (any, int) {
		return createAdmitted(root, &options)
	}), 0
}

// createAdmitted resumes with the options admitted before startup.
func createAdmitted(root string, options *Options) (any, int) {
	// The claim is keyed by the harness session and agent, which only the spec
	// package resolves; Create's own session is the commit namespace and finds
	// no marker (R-3). An unreadable claim refuses rather than attributing
	// nothing, which would leave this commit out of its spec's closure review.
	claimed, err := spec.ClaimedSpec(root)
	if err != nil {
		leaction.ReportError(fmt.Errorf("cannot read this session's spec claim, so the commit cannot be attributed "+
			"to its spec: %w; see the claim with ./le spec current, and release a malformed one with ./le spec release", err))
		return nil, 3
	}
	if claimed != "" {
		options.SpecWork = specpath.Stem(claimed)
	}
	prepared, err := Create(root, options)
	if err != nil {
		leaction.ReportError(err)
		return nil, exitCodeOf(err)
	}
	return &prepared, 0
}

// answerMessage renders a message alone. It reads no file of the checkout, and
// resolves the root anyway, as every commit verb does. Every refusal it makes
// is of the subject or body the line gave, so it answers 2.
func answerMessage(_ string, args leaction.Arguments) (any, int) {
	message, err := Message(args.One(keywordSubject), args.Values(keywordBody), nil)
	if err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	return messageResult{Message: message}, 0
}

func answerReviewCheck(root string, args leaction.Arguments) (any, int) {
	if args.One(keywordSpec) == "" {
		return nil, table().Refuse(actionReviewCheck, errors.New(actionReviewCheck+" requires spec <stem>"))
	}
	stem, paths := args.One(keywordSpec), args.Values(keywordFile)
	var review ReviewResult
	if args.Has(keywordTree) || args.Has(keywordArtifact) {
		if !args.Has(keywordTree) {
			return nil, table().Refuse(actionReviewCheck, errors.New("artifact requires the actual proposed tree"))
		}
		if !args.Has(keywordArtifact) {
			return nil, table().Refuse(actionReviewCheck, errors.New("tree requires the originating artifact"))
		}
		tree := args.One(keywordTree)
		if len(tree) != 40 && len(tree) != 64 {
			return nil, table().Refuse(actionReviewCheck, errors.New("tree must name one full Git object ID"))
		}
		if strings.Trim(tree, "0123456789abcdef") != "" {
			return nil, table().Refuse(actionReviewCheck, errors.New("tree must name one full lowercase Git object ID"))
		}
		kind, err := gitOutput(root, "cat-file", "-t", tree)
		if err != nil {
			return nil, couldNotReview(err)
		}
		if strings.TrimSpace(kind) != "tree" {
			return nil, table().Refuse(actionReviewCheck, errors.New("tree does not name a Git tree object"))
		}
		artifact, err := normalizePath(root, args.One(keywordArtifact))
		if err != nil {
			return nil, table().Refuse(actionReviewCheck, err)
		}
		if !strings.HasPrefix(artifact, "tmp/review/") {
			return nil, table().Refuse(actionReviewCheck, errors.New("artifact must name the originating review under tmp/review"))
		}
		selection, err := treeSelection(root, tree, paths)
		if err != nil {
			return nil, couldNotReview(err)
		}
		review = checkReviewArtifact(root, stem, artifact, paths, selection)
	} else {
		review = CheckReview(root, stem, paths)
	}
	if !review.Clean {
		return review, 1
	}
	return review, 0
}

func couldNotReview(err error) int {
	leaction.ReportError(err)
	return 3
}

func answerApprovalCheck(root string, args leaction.Arguments) (any, int) {
	if err := rfc.CheckOrdinaryApprovalPublication(root, args.One(keywordParent), args.Values(keywordVerdict)); err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	return nil, 0
}

// ordinaryApprovalCheckCommand uses the same native read-only checker lifecycle
// as reviewCheckCommand, with the parent expanded only by the actual CAS loop.
func ordinaryApprovalCheckCommand(verdicts []string) string {
	var command strings.Builder
	command.WriteString(quotePaths([]string{leLauncherPath, area, actionApprovalCheck, keywordParent}))
	command.WriteString(` "$_ze_parent"`)
	for _, verdict := range verdicts {
		command.WriteByte(' ')
		command.WriteString(quotePaths([]string{keywordVerdict, verdict}))
	}
	return command.String()
}

func answerPush(root string, args leaction.Arguments) (leaction.Prepared, int) {
	// The authorisation is one quoted word, so `push yes go` is refused as it
	// always was rather than joined into words the owner may not have typed.
	if len(args.Values(valueAuthorisation)) != 1 {
		return leaction.Prepared{}, table().Refuse(keywordPush,
			errors.New(`push takes the owner's authorisation, as in: ./le commit push "<owner authorisation>"`))
	}
	authorisation := args.One(valueAuthorisation)
	if _, err := pushAuthorisation(authorisation); err != nil {
		leaction.ReportError(err)
		return leaction.Prepared{}, 2
	}
	if err := requirePushTerminal(root, authorisation); err != nil {
		leaction.ReportError(err)
		return leaction.Prepared{}, 2
	}
	return leaction.PreparedAnswer(func() (any, int) {
		return pushAdmitted(root, authorisation)
	}), 0
}

// pushAdmitted resumes after process startup; preparePush independently keeps
// the lower writer's authorization guard.
func pushAdmitted(root, authorisation string) (any, int) {
	prepared, code, err := preparePush(root, authorisation)
	if err != nil {
		leaction.ReportError(err)
		return nil, code
	}
	return &prepared, 0
}

// answerDebtStatusArgs answers the derived debt. The derivation answers or
// errors; an error is "cannot answer", exit 3, and never reads as nothing owed.
func answerDebtStatusArgs(root string, args leaction.Arguments) (any, int) {
	status, code, err := answerDebtStatus(root, args.One(keywordCommit))
	if err != nil {
		leaction.ReportError(err)
		return nil, code
	}
	return &status, code
}

// The parameters two actions share are declared once.
var (
	sessionParameter = leaction.Parameter{Keyword: keywordSession, Kind: leaction.KindLabel, Value: "id",
		Requirement: leaction.Optional,
		Help:        "the eight-hex commit namespace from ./le commit session"}
	subjectParameter = leaction.Parameter{Keyword: keywordSubject, Kind: leaction.KindString, Value: keywordSubject,
		Requirement: leaction.Required,
		Help:        "the one-line commit subject, at most 72 characters"}
	bodyParameter = leaction.Parameter{Keyword: keywordBody, Kind: leaction.KindString, Value: "text",
		Requirement: leaction.Optional, Repeat: true,
		Help: "one body chunk, wrapped at 72; empty means a new paragraph"}
)

// reasonParameter declares one admission keyword: a reason the operator gives
// for a commit a gate would otherwise refuse.
func reasonParameter(keyword, help string) leaction.Parameter {
	return leaction.Parameter{Keyword: keyword, Kind: leaction.KindString, Value: "reason",
		Requirement: leaction.Optional, Help: help}
}

// createParameters is the closed keyword grammar of `le commit create`. What
// each keyword means to an attestation is createPolicy, keyed by the same
// keywords.
var createParameters = []leaction.Parameter{
	subjectParameter,
	bodyParameter,
	{Keyword: keywordBodyFile, Kind: leaction.KindPath, Value: valuePath, Requirement: leaction.Optional,
		Help: "a file whose text is the body, wrapped as body is"},
	{Keyword: keywordFile, Kind: leaction.KindPath, Value: valuePath, Requirement: leaction.Optional, Repeat: true,
		Help: "one explicit file to stage, never a directory"},
	{Keyword: keywordFileList, Kind: leaction.KindPath, Value: "list", Requirement: leaction.Optional, Repeat: true,
		Help: "a file of paths to stage, one per line, # comments allowed"},
	{Keyword: keywordHunks, Kind: leaction.KindPath, Value: valuePath, Pair: "patch-file",
		Requirement: leaction.Optional, Repeat: true,
		Help: "commit HEAD's blob plus only the patch file's hunks"},
	{Keyword: keywordRemove, Kind: leaction.KindPath, Value: valuePath, Requirement: leaction.Optional, Repeat: true,
		Help: "one tracked file to delete; leave it in place for the script"},
	{Keyword: keywordRemoveList, Kind: leaction.KindPath, Value: "list", Requirement: leaction.Optional, Repeat: true,
		Help: "a file holding one tracked path to delete per line"},
	{Keyword: keywordRFCApproval, Kind: leaction.KindRevision, Value: "revision", Pair: "unit",
		Requirement: leaction.Optional, Repeat: true,
		Help: "publish a pending judge verdict for this revision and unit"},
	{Keyword: keywordReplace, Kind: leaction.KindSwitch, Help: "start a fresh script"},
	{Keyword: keywordAppend, Kind: leaction.KindSwitch, Help: "add another commit block to a script that already exists"},
	{Keyword: keywordScript, Kind: leaction.KindPath, Value: keywordScript, Requirement: leaction.Optional,
		Help: "the script to append to; else create picks a new path"},
	sessionParameter,
	{Keyword: keywordTag, Kind: leaction.KindLabel, Value: keywordTag, Requirement: leaction.Optional,
		Help: "the block tag inside the script"},
	{Keyword: keywordAttest, Kind: leaction.KindRevision, Value: keywordCommit, Pair: "owner words",
		Requirement: leaction.Optional,
		Help:        "prepare an empty attestation from the owner's terminal"},
	{Keyword: keywordLedgerCarried, Kind: leaction.KindString, Value: "row", Requirement: leaction.Optional, Repeat: true,
		Help: "a \"<sha> <gate key>: <reason>\" Ledger-carried: row"},
	reasonParameter(keywordNoTest, "the reason the commit carries no test evidence"),
	reasonParameter(keywordReviewOverride, "why a closure commits with no clean review (Review-owed:)"),
	reasonParameter(keywordRFCChangeOK, "why the commit changes an unapproved RFC-tagged test unit"),
	reasonParameter(keywordNoNews, "why a spec closure carries no news fragment (No-news:)"),
	reasonParameter(keywordNoCompile, "why the commit skips the compile of the packages it reaches"),
	{Keyword: keywordDecisionChange, Kind: leaction.KindString, Value: "owner words", Requirement: leaction.Optional,
		Help: "Thomas's words for a changed decision row"},
	{Keyword: keywordDryRun, Kind: leaction.KindSwitch, Help: "print the message and the script and write neither"},
	{Keyword: keywordPush, Retired: `./le commit push "<owner authorisation>"`},
	{Keyword: "unverified", Retired: noVerifyOwed},
	{Keyword: "missing-full-verify-ok", Retired: noVerifyOwed},
	// A red prevents a release, never a commit (ai/META-DECISIONS.md, "Ze is
	// pre-release"), so no gate is left for these two to admit a commit past.
	{Keyword: "structural-red-ok", Retired: redsInTheBody},
	{Keyword: "broken-head-fix", Retired: redsInTheBody},
}

// redsInTheBody is what replaced the two admissions the structural red check
// took: the commit names each red its author knows of in its body.
const redsInTheBody = `body "<each red you know of and its cause>"`

// keywordPolicy is what one live create keyword means to an attestation.
type keywordPolicy struct {
	// Given reports whether Options carries the keyword, for a refusal that
	// judges Options rather than argv: Create is callable as Go. Every live
	// create keyword carries one (TestEveryCreateKeywordReadsOptions), and
	// refuseUndeclaredWithAttest refuses an attestation outright while a live
	// keyword lacks it.
	Given func(*Options) bool
	// WithAttest declares that an attestation may carry the keyword. Its zero
	// value refuses it, so a keyword added without a decision is refused by
	// refuseAttestAdmission rather than dropped in silence.
	WithAttest bool
}

// createPolicy holds one entry per live keyword of createParameters: how
// Options holds it, and whether an attestation admits it.
var createPolicy = map[string]keywordPolicy{
	keywordSession:        {Given: givenText(func(o *Options) string { return o.Session }), WithAttest: true},
	keywordTag:            {Given: givenText(func(o *Options) string { return o.Tag }), WithAttest: true},
	keywordSubject:        {Given: givenText(func(o *Options) string { return o.Subject }), WithAttest: true},
	keywordBody:           {Given: givenBody, WithAttest: true},
	keywordBodyFile:       {Given: givenBody, WithAttest: true},
	keywordFile:           {Given: givenFiles},
	keywordFileList:       {Given: givenFiles},
	keywordHunks:          {Given: func(o *Options) bool { return len(o.Hunks) != 0 }},
	keywordRFCApproval:    {Given: func(o *Options) bool { return len(o.RFCApprovalSelections) != 0 }},
	keywordRemove:         {Given: givenRemove},
	keywordRemoveList:     {Given: givenRemove},
	keywordScript:         {Given: givenText(func(o *Options) string { return o.Script }), WithAttest: true},
	keywordAppend:         {Given: func(o *Options) bool { return o.Append }, WithAttest: true},
	keywordReplace:        {Given: func(o *Options) bool { return o.Replace }, WithAttest: true},
	keywordNoTest:         {Given: givenText(func(o *Options) string { return o.NoTest })},
	keywordReviewOverride: {Given: givenText(func(o *Options) string { return o.ReviewOverride })},
	keywordRFCChangeOK:    {Given: givenText(func(o *Options) string { return o.RFCChangeOK })},
	keywordNoNews:         {Given: givenText(func(o *Options) string { return o.NoNews })},
	keywordNoCompile:      {Given: givenText(func(o *Options) string { return o.NoCompile })},
	keywordDecisionChange: {Given: givenText(func(o *Options) string { return o.DecisionChange })},
	keywordDryRun:         {Given: func(o *Options) bool { return o.DryRun }, WithAttest: true},
	keywordAttest:         {Given: givenText(func(o *Options) string { return o.Attest }), WithAttest: true},
	keywordLedgerCarried:  {Given: func(o *Options) bool { return len(o.LedgerCarried) != 0 }},
}

// givenText answers a Given for a keyword whose value is one string: blank is
// not given, the reading Create applies to a reason.
func givenText(value func(*Options) string) func(*Options) bool {
	return func(o *Options) bool { return strings.TrimSpace(value(o)) != "" }
}

// givenFiles and givenRemove read the two path keywords; a list expands into
// the same field as the keyword it lists.
func givenFiles(o *Options) bool  { return len(o.Files) != 0 }
func givenRemove(o *Options) bool { return len(o.Remove) != 0 }

// givenBody reads body and body-file, which a file's text expands into the
// same field.
func givenBody(o *Options) bool { return len(o.Body) != 0 }

// parseCreate reads a create line through the table, as Answer does, and
// answers the Options it names. It runs nothing.
func parseCreate(args []string) (Options, error) {
	parsed, err := table().Parse("create", args)
	if err != nil {
		return Options{}, err
	}
	return optionsOf(parsed)
}

// optionsOf answers the Options a parsed create line names. A list expands
// where the keywords are read, so Options stays one contract: an explicit
// population, however the caller wrote it down.
func optionsOf(args leaction.Arguments) (Options, error) {
	files, err := expandLists(args.Values(keywordFile), args.Values(keywordFileList))
	if err != nil {
		return Options{}, err
	}
	removed, err := expandLists(args.Values(keywordRemove), args.Values(keywordRemoveList))
	if err != nil {
		return Options{}, err
	}
	body, err := bodyOf(args.Values(keywordBody), args.One(keywordBodyFile), args.Has(keywordBodyFile))
	if err != nil {
		return Options{}, err
	}
	var attest [2]string
	if pairs := args.Pairs(keywordAttest); len(pairs) != 0 {
		attest = pairs[0]
	}
	var approvals []RFCApprovalSelection
	for _, pair := range args.Pairs(keywordRFCApproval) {
		approvals = append(approvals, RFCApprovalSelection{Revision: pair[0], Unit: pair[1]})
	}
	return Options{
		Session: args.One(keywordSession), Tag: args.One(keywordTag), Subject: args.One(keywordSubject),
		Body: body, Files: files, Hunks: hunkSelections(args.Values(keywordHunks)), Remove: removed,
		Script: args.One(keywordScript), Append: args.Has(keywordAppend), Replace: args.Has(keywordReplace),
		NoTest:         args.One(keywordNoTest),
		ReviewOverride: args.One(keywordReviewOverride),
		RFCChangeOK:    args.One(keywordRFCChangeOK), DryRun: args.Has(keywordDryRun),
		NoNews:         args.One(keywordNoNews),
		NoCompile:      args.One(keywordNoCompile),
		DecisionChange: args.One(keywordDecisionChange),
		Attest:         attest[0], AttestWords: attest[1], LedgerCarried: args.Values(keywordLedgerCarried),
		RFCApprovalSelections: approvals,
	}, nil
}

// Text preserves the helper's copyable key=value output for a bare create.
func (p *Prepared) Text() string {
	var text textbuf.Buffer
	text.Str("session=").Str(p.Session).Str("\nmessage=").Str(p.Message).
		Str("\nscript=").Str(p.Script).Str("\nverify=").Str(p.Verify.label()).Byte('\n')
	if p.Compile.State != "" {
		text.Str("compile=").Str(p.Compile.label()).Byte('\n')
	}
	if p.NoTest != "" {
		text.Str("no-test=").Str(p.NoTest).Byte('\n')
	}
	if p.Debt != "" {
		text.Str("debt=").Str(p.Debt).Byte('\n')
	}
	// The staged paths and their size against HEAD, last so it sits directly
	// above the prompt. A file that reads bigger than the author expects is
	// another session's work riding along; see FileStat for why this prints.
	text.Str(StatText(p.Stats))
	if p.DryRun {
		text.Str("--- message ---\n").Str(p.MessageText).Str("--- script ---\n").Str(p.ScriptText)
	}
	return text.String()
}

func (s sessionResult) Text() string { return s.Session + "\n" }
func (m messageResult) Text() string { return m.Message }
