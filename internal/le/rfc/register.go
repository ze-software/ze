// Design: docs/architecture/core-design.md -- le's composition, one import per tool
//
// One package, one register.go, one init(). Adding a tool to le is this file
// plus a blank import in internal/le/register.go, and nothing else.

package rfc

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
	"github.com/ze-software/ze/internal/le/derived"
	leroot "github.com/ze-software/ze/internal/le/le/root"
	"github.com/ze-software/ze/internal/le/spec/roadmap"
	"github.com/ze-software/ze/internal/le/weekly"
)

func init() {
	leroot.Register(area, leroot.GroupGate, Answer, registry.Meta{
		Description: "RFC conformance: bind every MUST-level requirement of an enrolled RFC to the tests that enforce it, and bound what the summaries missed.",
		ShortHelp:   "bind RFC requirements to their tests",
		Mode:        "offline",
		// SectionTest is where ze files a tool rather than a product command;
		// internal/perf/cli registers le perf under it for the same reason.
		Section: registry.SectionTest,
		// Derived from the action table, so help cannot disagree with the
		// listing about which action WRITES (actions.go).
		SubsFunc: Subs,
	})
	leroot.RegisterActions(area, Actions)

	// Every answer this command can give carries one row set, so the row
	// operators act on it.
	leroot.RegisterShape(area, command.ShapeMap)

	// `./le commit create` refuses a commit that stales an RFC proof record, or
	// that takes an RFC out of the published count with nothing to say so
	// (change.go).
	changecheck.Register(changecheck.Check{Name: area + " check", Judge: judgeChange})

	// The census counts these gates as ported from here, in the same init()
	// that registers the command. A claim whose command never registered is
	// red, so the count cannot fall for a tool nothing can reach.

	// The six generated files are DERIVED, so none of them is tracked and no
	// gate compares a re-render against a committed copy. A write to a file the
	// render reads deletes them, and a command that names one rebuilds all five
	// through one IndexUpdate. standards/rfc/graph.tsv derives from the RFC texts under
	// standards/rfc/full/ and standards/rfc/drafts/, which feedsRFCLedger already names. Each of
	// the five is one file, published by one
	// rename, so its name on disk already means a finished render.
	//
	// None of the five is built at SESSION START, and that is a budget
	// decision this family owes rather than a detail. The hook has a fixed 5
	// second timeout and spends 2 to 5 of it on its own debt read; rendering
	// 194 shards inside that took one measured run to 5.32s, and a killed hook
	// loses the whole session-start message. Every reader of these five NAMES
	// its path -- a `./le rfc ...` command, a site build -- so
	// preMaterializeDerived builds them on the command that reads them, which
	// is the difference from the three documentation indexes
	// (derived.SessionStartPolicy).
	for _, path := range []string{ledgerRel, enrolledRel, notEnrolledRel, statusRel, graphRel} {
		derived.Register(derived.Artifact{
			Path:         path,
			Feeds:        feedsRFCLedger,
			Rebuild:      rebuildLedger,
			SessionStart: derived.SessionStartDefer,
		})
	}

	// standards/rfc/requirements is registered as the DIRECTORY it is. The set of shards
	// is derived too: a summary that stops declaring requirements leaves a file
	// the generator no longer owns, and a directory invalidated whole cannot
	// keep one.
	//
	// It is also the one artifact here whose presence does not mean it is
	// whole, which is why it answers Complete for itself.
	derived.Register(derived.Artifact{
		Path:         shardRelDir,
		Feeds:        feedsRFCLedger,
		Rebuild:      rebuildLedger,
		Complete:     shardsRendered,
		SessionStart: derived.SessionStartDefer,
	})

	// The roadmap's Profiles column reads one revision's corpus through these
	// parsers. The roadmap cannot import this package (its test binary would
	// link every namespace this package's dependencies register), so the
	// reader registers from here (roadmapcorpus.go).
	roadmap.RegisterCorpusReader(readRoadmapCorpus)

	// `le weekly report` answers a range's RFC movement through these three
	// sources; weekly imports no owner, so they register from here
	// (weekly_source.go).
	weekly.RegisterEventSource(weekly.EventSource{Section: weeklyProvenSection, Answer: answerWeeklyProven})
	weekly.RegisterEventSource(weekly.EventSource{Section: weeklyInteropSection, Answer: answerWeeklyInterop})
	weekly.RegisterEventSource(weekly.EventSource{Section: weeklyExtractionSection, Answer: answerWeeklyExtraction})
}

// shardsRendered reports whether the run that writes the shards finished.
//
// The ledger is the LAST file IndexUpdate writes, for this reason alone, so its
// presence is the marker of a complete run. The directory itself cannot answer:
// the shards are written one at a time, so it exists from the first of 194 and
// a reader cannot tell 100 shards from the whole set.
//
// What this does NOT catch is a member deleted by hand under a ledger that is
// still there. Catching that needs the expected stem set, which is Collect plus
// a render: about two seconds, paid by every grep that names the directory, to
// decide whether to run the thing it just did. `./le rfc update` restores
// the directory in one command, and the directory is wholly derived, so the
// cheaper marker is the trade taken here.
func shardsRendered(root string) bool {
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(ledgerRel)))
	return err == nil
}

// rebuildLedger renders the five files for one checkout, and answers nothing
// for a tree that holds no summaries.
//
// A rebuild runs on the path of an ordinary command, over whatever root that
// command was pointed at, which is not always this session's checkout. A
// scratch tree with no standards/rfc/short/ has no ledger to be absent: IndexUpdate
// REFUSES that tree, correctly, because an explicit run over an empty corpus
// would prune every shard as an orphan -- and as a rebuild that refusal would
// block a grep in a tree the artifacts never lived in.
//
// The same reasoning the materialize hook already applies to the artifact's own
// directory, applied to the generator's input instead.
func rebuildLedger(root string) error {
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(summaryRel))); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	_, err := IndexUpdate(root)
	return err
}

// feedsRFCLedger reports whether writing path can change what the RFC generator
// renders.
//
// One predicate for all five artifacts, because one render produces all five.
// The population is every walk the render performs, and each directory below
// names the chain that reaches it:
//
//   - standards/rfc/short, through Collect, declares every requirement and every Meta row.
//   - standards/rfc/audit and standards/rfc/discrimination carry the verdicts and the recorded
//     breaks, through loadAudits and loadDiscrimination.
//   - standards/rfc/extraction carries the sign-offs, through renderExtractionTable and
//     evaluateExtractions, and decides the backlog table.
//   - standards/rfc/full and standards/rfc/drafts hold each RFC's own text, which the same chain
//     re-derives through Deriver.Inventory and SourceText: absent, the sign-off
//     cannot be re-checked and the table reports it unsigned. ai/rules/rfc-conformance.md
//     tells an agent to fetch a missing text straight into standards/rfc/full/, so this is
//     a path sessions really write.
//   - .github/workflows says which native actions CI runs on a SCHEDULE, through
//     carriers and scheduledWorkflowActions, and that set decides the Nightly-only
//     column and every row's evidence tier.
//   - a spec under plan/, through the same extraction chain: relocationErrors
//     reads the spec a `relocated-to` site names and drops the whole sign-off
//     when the id it reserved is gone from that prose. Editing one moves a stem
//     between the signed table and the unsigned backlog.
//
// The spec clause is the whole of plan/ rather than the three files the
// extractions name today, because the predicate is handed a path and nothing
// else. Narrowing it means reading every standards/rfc/extraction/*.json on each write to
// learn which specs are relocation targets, which is the render's own work done
// to decide whether to do the render. Over-invalidating costs one rebuild that
// announces itself; under-invalidating is the silent stale answer this whole
// mechanism exists to remove, and the review found this class after the first
// four were fixed.
//
// A tag carrier holds the evidence itself. Production Go is in the set because
// RenderInput.Unscanned reports an `RFC requirement:` comment that no carrier
// claims, and such a comment can be written in any Go file.
//
// Broad on purpose. A predicate that misses a source leaves an artifact on disk
// that reads as current, and that silent wrong answer is what the byte
// comparison used to catch. The cost of being broad is a rebuild, which is
// loud, bounded, and correct.
func feedsRFCLedger(_, path string) bool {
	for _, directory := range [...]string{
		summaryRel, auditRel, discriminationRel, extractionRel, fullRel, draftsRel, workflowsRel,
	} {
		if strings.HasPrefix(path, directory+"/") {
			return true
		}
	}
	if strings.HasSuffix(path, ".md") {
		// specDirNames is specpath.Dirs, the one declaration of the release
		// buckets. Spelling "plan" here instead is the mistake rfc.go records
		// this gate already made once, when every relocation to a spec in
		// plan/immediate/ stopped being recognized.
		for _, directory := range specDirNames() {
			if strings.HasPrefix(path, directory+"/") {
				return true
			}
		}
	}
	return strings.HasSuffix(path, ".go") || IsTagCarrier(path)
}
