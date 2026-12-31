// Design: docs/architecture/core-design.md -- recording a proof that was observed
// Overview: discriminate.go -- the record this mode writes and check re-verifies
// Detail: discriminate_propose.go -- the candidate breaks this mode records one of
// Related: carriers.go -- the carrier table that says what runs a tagged unit
//
// discriminate_action.go is the only writer of a discrimination record, and it
// writes one only after it has SEEN the red. Apply the break, run the tagged
// unit, require the failure to NAME that unit, and only then seal and store.
// A record nobody observed publishes a red nobody observed, which is the single
// failure the artifact exists to prevent (AC-11).
//
// The break is applied through a Go overlay for every carrier, so no source
// file on disk is modified: several sessions share this checkout, and a producer
// disabled in the tree while a suite runs would red every one of them.
package rfc

import (
	"bytes"
	"encoding/json"
	"errors"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/setup"
	testoverlay "github.com/ze-software/ze/internal/le/test/overlay"
)

// The keywords `discriminate` and `record` take their values
// under. Keyword before value, and every value is compared against something
// the tree declares before it reaches an argv (ai/rules/cli.md).
const (
	keyReport   = "report"
	keyMutant   = "mutant"
	keyPolarity = "polarity"
	keyUnit     = "unit"
	keyRoute    = "route"
	keyProducer = "producer"
	keyCitation = "citation"
	// keyKernel names the runtime kernel a guest observation boots.
	keyKernel = "kernel"
	// keyImage names an existing own-system image paired with that kernel.
	keyImage = "image"
	// keyKernelFunction names one Linux function a kernel-producer escape
	// rests on, repeated for each, and keyLaterRoute the route that could
	// still prove it.
	keyKernelFunction = "kernel-function"
	keyLaterRoute     = "later-route"
	// keyZeStateExcluded names one Ze producer a kernel-producer unit reaches
	// and why its state does not decide the outcome, as "<producer> <reason>".
	keyZeStateExcluded = "ze-state-excluded"
	// keyPath is the value word for a filesystem path, shared by every action
	// that takes one.
	keyPath = "path"
	// keyRemove and keyRemoveList match `./le commit create`: tracked files left
	// on disk while pending removal are masked out of the observation overlay.
	keyRemove     = "remove"
	keyRemoveList = "remove-list"
	// keyRecordFile, keyRecordFileList, and keyRecordHunks match `./le commit create`
	// so an observation can isolate itself from unrelated dirty Go files on a shared
	// checkout.
	keyRecordFile     = "file"
	keyRecordFileList = "file-list"
	keyRecordHunks    = "hunks"
)

// How long one observation may take.
//
// Everything here is bounded, in the shape of the git-list deadline in
// testsensitivity: a `go test` that hangs must end the run rather than the day.
// The carrier deadline is the larger of the two because a functional suite
// builds its own isolated binaries first, and an interop scenario costs 21 to
// 150 seconds warm and 353 cold before a single assertion runs.
const (
	unitRunDeadline    = 15 * time.Minute
	carrierRunDeadline = 60 * time.Minute
)

// revertBody is what a revert break puts in the producer's place.
//
// A halt rather than a zero return, for two reasons. It compiles for every
// signature, including named results and generics, so one mechanism serves
// every producer. And a zero return is the silently-wrong value
// ai/rules/principles.md forbids: a test that passed because the producer
// answered zero would record a red for a reason nobody stated.
const revertBody = `panic("BUG: ./le rfc record disabled this producer to observe the red")`

// revertMarker is the fragment of that halt which identifies it in a RUN'S
// OUTPUT. A producer reached only from a goroutine the test does not own kills
// the binary rather than failing it, and this is what says the break is why
// (observationRunner.killedByTheBreak). It is a slice of the statement above
// rather than a second copy of it, and TestRevertMarkerIsInsideTheHalt refuses
// the two drifting apart.
const revertMarker = "disabled this producer to observe the red"

// interopScenarioRE reads the scenario a checker drives from its own body.
//
// The interop checkers declare it as `const name = "<scenario>"`, and the
// scenario is then confirmed against the scenario directory the checker's suite
// declares in its interoplab catalog, so the value that reaches the runner's
// environment comes from the tree rather than from a record's free text.
var interopScenarioRE = regexp.MustCompile(`(?m)^\s*(?:const\s+)?name\s*=\s*"([a-z0-9][a-z0-9-]*)"`)

// discriminationRecordReport is what `./le rfc record` answers.
//
// The observed run is part of the answer rather than a log line, because the
// red is the whole product: a reader who cannot see it has to take the record
// on trust, which is the position this artifact exists to end.
type discriminationRecordReport struct {
	Artifact string               `json:"artifact"`
	Record   DiscriminationRecord `json:"record"`
	Observed ObservedRed          `json:"observed"`
	Notice   string               `json:"notice,omitempty"`
}

// Text renders the record and the red it rests on.
func (r *discriminationRecordReport) Text() string {
	var tb textbuf.Buffer
	tb.Str(r.Artifact).Str(": recorded ").Str(r.Record.RID).Byte(' ').Str(r.Record.Polarity).
		Str(" at ").Str(r.Record.Unit).Str(" by ").Str(r.Record.Route).Byte('\n')
	tb.Str("Evidence unit: tag claim; a partial annotation scopes this record, never the whole requirement.\n")
	if r.Notice != "" {
		tb.Str("note: ").Str(r.Notice).Byte('\n')
	}
	if r.Record.Proves() {
		tb.Str("break: ").Str(r.Record.Break).Str(" in ").Str(r.Record.Producer).Byte('\n')
		for _, paired := range r.Record.Paired {
			tb.Str("paired break: ").Str(paired.Break).Str(" in ").Str(paired.Producer).Byte('\n')
		}
		tb.Str("command: ").Str(r.Observed.Command).Byte('\n').
			Str("observed red in ").Int(int64(r.Observed.Seconds)).Str("s:\n").
			Str(r.Observed.Red).Byte('\n')
	}
	return tb.String()
}

// ObservedRed is the run that made the tagged unit fail.
type ObservedRed struct {
	Command string `json:"command"`
	Seconds int    `json:"seconds"`
	Red     string `json:"red"`
}

// recordRequest is one authored record before anything is checked.
type recordRequest struct {
	rid, polarity, unit, route string
	producer, citation, reason string
	report                     string
	// mutants are the selectors the mutant route applies, all in the one broken
	// run: the first is the record's producer and every further one is paired.
	mutants []string
	// kernel selects and boots a compatible Linux guest, empty for a host
	// observation.
	kernel string
	// image optionally selects an existing own-system image for that kernel.
	image string
	// kernelFunctions, zeStateExcluded and laterRoute are the fields only a
	// kernel-producer escape carries (validateKernelEscape).
	kernelFunctions []string
	zeStateExcluded []ZeStateExclusion
	laterRoute      string
	// removeDirect and removeLists hold tracked files pending commit deletion
	// that must be masked as absent in the observation's Go -overlay without
	// touching the working tree.
	removeDirect []string
	removeLists  []string
	// fileDirect, fileLists, and hunkSpecs optionally isolate the observation
	// overlay to HEAD plus the caller's commit selection on a shared checkout.
	fileDirect []string
	fileLists  []string
	hunkSpecs  []string
	// scopeOverlay holds the resolved commit-isolation overlay once built.
	scopeOverlay commitScopeOverlay
}

// discriminateRecordAnswer records one proof or one escape in this checkout.
//
// It answers 2 for anything that stopped it, and a refusal to write is one of
// those things: a break that left the tagged unit green is the state this mode
// exists to catch, and reporting it as success would publish a proof nobody
// observed.
func discriminateRecordAnswer(args leaction.Arguments) (any, int) {
	tree, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	report, err := recordDiscrimination(tree, &recordRequest{
		rid: args.One(keyID), polarity: args.One(keyPolarity), unit: args.One(keyUnit),
		route: args.One(keyRoute), producer: args.One(keyProducer),
		citation: args.One(keyCitation), reason: args.One(keyReason),
		report: args.One(keyReport), mutants: args.Values(keyMutant),
		kernel: args.One(keyKernel), image: args.One(keyImage),
		kernelFunctions: args.Values(keyKernelFunction), laterRoute: args.One(keyLaterRoute),
		zeStateExcluded: zeStateExclusionsOf(args.Values(keyZeStateExcluded)),
		removeDirect:    args.Values(keyRemove),
		removeLists:     args.Values(keyRemoveList),
		fileDirect:      args.Values(keyRecordFile),
		fileLists:       args.Values(keyRecordFileList),
		hunkSpecs:       args.Values(keyRecordHunks),
	})
	if err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	return &report, 0
}

// zeStateExclusionsOf reads each "<producer> <reason>" argument. A producer
// key holds no space, so the first space ends it; an argument with none is an
// exclusion with no reason, which validateZeStateExcluded refuses by name.
func zeStateExclusionsOf(values []string) []ZeStateExclusion {
	out := make([]ZeStateExclusion, 0, len(values))
	for _, value := range values {
		producer, reason, _ := strings.Cut(strings.TrimSpace(value), " ")
		out = append(out, ZeStateExclusion{Producer: producer, Reason: strings.TrimSpace(reason)})
	}
	return out
}

// loadRemovedOverlayPaths collects paths from `remove` and `remove-list`
// arguments, skipping blank lines and `#` comments in list files.
func loadRemovedOverlayPaths(tree string, direct, lists []string) ([]string, error) {
	out := make([]string, 0, len(direct))
	seen := make(map[string]bool, len(direct))
	add := func(raw string) error {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return nil
		}
		rel, err := normalizeOverlayRemovePath(tree, trimmed)
		if err != nil {
			return err
		}
		if !seen[rel] {
			seen[rel] = true
			out = append(out, rel)
		}
		return nil
	}
	for _, path := range direct {
		if err := add(path); err != nil {
			return nil, err
		}
	}
	for _, listPath := range lists {
		full := listPath
		if !filepath.IsAbs(full) {
			full = filepath.Join(tree, filepath.FromSlash(listPath))
		}
		raw, err := os.ReadFile(full) // #nosec G304 -- user-supplied remove-list file path
		if err != nil {
			var tb textbuf.Buffer
			return nil, parseErr(tb.Str("cannot read remove-list ").Str(listPath).Str(": ").Err(err))
		}
		for line := range strings.Lines(string(raw)) {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			if strings.HasPrefix(trimmed, "#") {
				continue
			}
			if err := add(trimmed); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// normalizeOverlayRemovePath resolves raw relative to tree and rejects paths
// that escape the checkout or name a directory.
func normalizeOverlayRemovePath(tree, raw string) (string, error) {
	var tb textbuf.Buffer
	full := raw
	if !filepath.IsAbs(full) {
		full = filepath.Join(tree, filepath.FromSlash(raw))
	}
	rel, err := filepath.Rel(tree, filepath.Clean(full))
	if err != nil {
		return "", parseErr(tb.Str("remove path ").Quoted(raw).Str(" escapes the repository tree"))
	}
	if rel == "." {
		return "", parseErr(tb.Str("remove path ").Quoted(raw).Str(" escapes the repository tree"))
	}
	if rel == ".." {
		return "", parseErr(tb.Str("remove path ").Quoted(raw).Str(" escapes the repository tree"))
	}
	if strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", parseErr(tb.Str("remove path ").Quoted(raw).Str(" escapes the repository tree"))
	}
	info, err := os.Stat(filepath.Join(tree, rel))
	if err != nil {
		return "", parseErr(tb.Str("remove path ").Quoted(raw).Str(" cannot be read: ").Err(err))
	}
	if info.IsDir() {
		return "", parseErr(tb.Str("remove path ").Quoted(raw).Str(" is a directory; name individual files"))
	}
	return filepath.ToSlash(rel), nil
}

// absentOverlayFiles builds Go -overlay deletion entries for pending removed
// paths while refusing to hide the tagged unit or broken producer itself.
func absentOverlayFiles(tree string, removed []string, unitFile, producer string) ([]testoverlay.File, error) {
	if len(removed) == 0 {
		return nil, nil
	}
	producerFile := keyFile(producer)
	files := make([]testoverlay.File, 0, len(removed))
	for _, raw := range removed {
		rel, err := normalizeOverlayRemovePath(tree, raw)
		if err != nil {
			return nil, err
		}
		if rel == unitFile {
			var tb textbuf.Buffer
			return nil, parseErr(tb.Str("remove path ").Quoted(rel).
				Str(" cannot hide the tagged unit or broken producer being recorded"))
		}
		if producerFile != "" && rel == producerFile {
			var tb textbuf.Buffer
			return nil, parseErr(tb.Str("remove path ").Quoted(rel).
				Str(" cannot hide the tagged unit or broken producer being recorded"))
		}
		files = append(files, testoverlay.File{Rel: rel, Absent: true})
	}
	return files, nil
}

// recordDiscrimination is the whole record mode: check, observe, seal, write.
func recordDiscrimination(tree string, request *recordRequest) (discriminationRecordReport, error) {
	collected, err := Collect(tree)
	if err != nil {
		return discriminationRecordReport{}, err
	}
	stem, err := stemOfRID(collected.Requirements, request.rid)
	if err != nil {
		return discriminationRecordReport{}, err
	}
	table, err := carriers(tree)
	if err != nil {
		return discriminationRecordReport{}, err
	}
	scopeOverlay, err := buildCommitScopeOverlay(tree, request)
	if err != nil {
		return discriminationRecordReport{}, err
	}
	reader := scopeOverlay.sourceReader(tree)
	tags := scopeOverlay.filterTags(collected.Tags)
	index := newScopeIndex()
	covers, err := tagCovers(reader, index, tags)
	if err != nil {
		return discriminationRecordReport{}, err
	}

	tag, unitKey, err := taggedUnitOf(reader, index, tags, request)
	if err != nil {
		return discriminationRecordReport{}, err
	}
	carrier, carried := CarrierFor(tag.File, table)
	if !carried {
		var tb textbuf.Buffer
		return discriminationRecordReport{}, parseErr(tb.Str(tag.File).
			Str(" sits on no carrier, so nothing runs it and no red can be observed there"))
	}

	record := DiscriminationRecord{
		RID: request.rid, Polarity: request.polarity, Unit: unitKey, Route: request.route,
		Producer: request.producer, Citation: request.citation, Reason: request.reason,
		KernelFunctions: request.kernelFunctions, LaterRoute: request.laterRoute,
		ZeStateExcluded: request.zeStateExcluded,
		Source:          discriminationRecordRel(stem, request.rid),
	}
	if err := scopeOverlay.validateUnitAndProducer(tag.File, record.Producer); err != nil {
		return discriminationRecordReport{}, err
	}
	if err := refuseMutatableUnitRevert(reader, index, carrier, &record); err != nil {
		return discriminationRecordReport{}, err
	}
	request.scopeOverlay = scopeOverlay
	observed, err := observeFor(tree, reader, index, carrier, tag, &record, request,
		setup.FunctionalHostPreflight)
	if err != nil {
		return discriminationRecordReport{}, err
	}
	report, err := sealAndStore(tree, stem, reader, index, table, covers, &record, observed)
	if err != nil {
		return discriminationRecordReport{}, err
	}
	return report, nil
}

// refuseMutatableUnitRevert refuses recording a new route: revert proof on a Go
// unit carrier whose producer gomu can mutate (or cannot be read to judge).
// Uses the shared judgeProducerMutability predicate so the recorder and the
// check gate enforce the same boundary.
func refuseMutatableUnitRevert(reader *sourceReader, index *scopeIndex,
	carrier Carrier, record *DiscriminationRecord) error {
	if record.Route != RouteRevert {
		return nil
	}
	if carrier.Kind != kindUnit {
		return nil
	}
	if record.Producer == "" {
		return nil
	}
	state, detail := judgeProducerMutability(reader, index, carrier, record.Producer)
	var tb textbuf.Buffer
	switch state {
	case producerMutatable:
		return parseErr(tb.Str(discriminationMutatableRevertError(record)))
	case producerUnreadable:
		return parseErr(tb.Str(discriminationUnreadableProducerError(record, detail)))
	case producerNotMutatable:
		return nil
	case producerMutabilityUnspecified:
		panic("BUG: refuseMutatableUnitRevert: judgeProducerMutability answered unspecified")
	default:
		panic("BUG: refuseMutatableUnitRevert: unexpected producerMutability")
	}
}

// sealAndStore mints the fingerprints, re-checks the record the way the gate
// will, and writes it.
//
// The record is put through validateDiscrimination and verifyOneDiscrimination
// before it lands, so a row `./le rfc check` would refuse never reaches the
// tree. The author who ran the observation is the one who should see that
// refusal, not the next session's gate.
func sealAndStore(tree, stem string, reader *sourceReader, index *scopeIndex, table []Carrier,
	covers map[Cover][]Tag, record *DiscriminationRecord,
	observed ObservedRed) (discriminationRecordReport, error) {
	sealed, err := sealDiscriminationWithReader(reader, covers, record)
	if err != nil {
		return discriminationRecordReport{}, err
	}
	if err := validateDiscrimination(&sealed, sealed.Source, 1); err != nil {
		return discriminationRecordReport{}, err
	}
	verdict, err := verifyOneDiscrimination(reader, index, table, covers, &sealed)
	if err != nil {
		return discriminationRecordReport{}, err
	}
	if !verdict.Verified() {
		var tb textbuf.Buffer
		return discriminationRecordReport{}, parseErr(tb.Str("the record just made does not verify (").
			Str(verdict.State).Str("): ").Str(verdict.Detail).
			Str(". Nothing was written: a record `./le rfc check` would refuse must not reach the tree"))
	}
	if err := mergeDiscrimination(tree, stem, &sealed); err != nil {
		return discriminationRecordReport{}, err
	}
	return discriminationRecordReport{Artifact: sealed.Source, Record: sealed, Observed: observed}, nil
}

// stemOfRID answers which RFC declares a requirement.
//
// A requirement no summary declares is refused HERE rather than at the ratchet,
// because the record's file name is derived from the answer: an undeclared id
// has no file to be written into.
func stemOfRID(requirements []Requirement, rid string) (string, error) {
	if rid == "" {
		return "", errors.New("rfc record requires id <ID>")
	}
	for _, req := range requirements {
		if req.RID == rid {
			return req.RFC, nil
		}
	}
	var tb textbuf.Buffer
	return "", parseErr(tb.Str(rid).Str(" is declared by no summary in standards/rfc/short/. A proof of an ").
		Str("obligation nobody wrote down proves nothing"))
}

// taggedUnitOf answers the tag this record proves and the unit key it is
// recorded under.
//
// The key is DERIVED from the scanned tag through UnitAt, never taken from the
// request: it reaches a `go test -run` argv and a coverage lookup, so it comes
// from the tree's own scan. The authored value is compared against the derived
// one and named in the refusal, which is what makes a typo readable.
func taggedUnitOf(reader *sourceReader, index *scopeIndex, tags []Tag,
	request *recordRequest) (Tag, string, error) {
	if !polarities[request.polarity] {
		var tb textbuf.Buffer
		return Tag{}, "", parseErr(tb.Str("rfc record has polarity ").
			Quoted(request.polarity).Str(", want one of: ").Join(Polarities(), ", "))
	}
	var keys []string
	for _, tag := range tags {
		if tag.RID != request.rid || tag.Polarity != request.polarity {
			continue
		}
		key, err := tagUnitKey(reader, index, tag)
		if err != nil {
			return Tag{}, "", err
		}
		if key == request.unit {
			return tag, key, nil
		}
		keys = append(keys, key)
	}
	slices.Sort(keys)
	var tb textbuf.Buffer
	tb.Str("no tag for ").Str(request.rid).Byte(' ').Str(request.polarity).
		Str(" resolves to the unit ").Quoted(request.unit).Str(". ")
	if len(keys) == 0 {
		return Tag{}, "", parseErr(tb.Str("No tag in the tree carries that requirement and ").
			Str("polarity at all, so there is nothing to prove"))
	}
	return Tag{}, "", parseErr(tb.Str("The tagged unit(s) that do are: ").Join(compactSorted(keys), ", "))
}

// compactSorted drops the repeats one unit's several tags produce.
func compactSorted(sorted []string) []string {
	out := sorted[:0]
	for index, one := range sorted {
		if index == 0 || sorted[index-1] != one {
			out = append(out, one)
		}
	}
	return out
}

// tagUnitKey answers the fingerprint key of the unit one tag sits in.
//
// A reader for the file and unitKeyAt for the key, so this adds no second
// answer to "which unit does this tag sit in": that question has one producer,
// and both the obligation and the record's own key read it.
func tagUnitKey(reader *sourceReader, index *scopeIndex, tag Tag) (string, error) {
	content := reader.read(tag.File)
	if content == nil {
		var tb textbuf.Buffer
		return "", parseErr(tb.Str(tag.File).Str(": cannot read the file a tag was scanned from"))
	}
	return unitKeyAt(index, tag.File, *content, tag.Line), nil
}

// observeFor produces the evidence one route owes and fills the record's
// derived halves.
//
// The escape observes nothing, because it claims there is nothing to observe.
// Its cost is the preconditions, and every one of them is paid on the GATE's own
// path: sealAndStore runs verifyOneDiscrimination before the record lands, which
// reaches escapeCheck. A guard that ran only here would be invisible to a record
// authored by hand, and the gate is what has to hold.
//
// hostReady is the functional host preflight (setup.FunctionalHostPreflight),
// asked before the break is built when the carrier is a .ci: the observation
// builds the isolated binaries and runs that .ci clean first, and a host
// without the loopback addresses the fixtures bind would fail that clean run,
// after the build, for a reason no break caused. A parameter so a test can name
// a host without them.
func observeFor(tree string, reader *sourceReader, index *scopeIndex, carrier Carrier,
	tag Tag, record *DiscriminationRecord, request *recordRequest,
	hostReady func() error) (ObservedRed, error) {
	if record.Route == RouteNoBreak {
		if request.image != "" {
			var tb textbuf.Buffer
			return ObservedRed{}, parseErr(tb.Str("route no-break observes no guest, so no image ").
				Str("would be read: remove `image`, or use an observing route with ").
				Str("`kernel <vmlinuz> image <docker-host.img>`"))
		}
		return ObservedRed{}, nil
	}
	if carrier.Kind == kindFunctional {
		if err := hostReady(); err != nil {
			return ObservedRed{}, err
		}
	}
	if record.Route == RouteRevert && carrier.Kind == kindUnit {
		if err := revertUnitRequiresTestingUse(reader, record.Unit, record.Source); err != nil {
			return ObservedRed{}, err
		}
	}
	broken, solos, err := brokenSource(tree, reader, index, record, request)
	if err != nil {
		return ObservedRed{}, err
	}
	runner, err := newObservationRunner(tree, reader, index, carrier, tag, record, request.kernel)
	if err != nil {
		return ObservedRed{}, err
	}
	runner.reader = reader
	runner.absent = request.scopeOverlay.files
	if err := runner.selectGuestImage(request.image); err != nil {
		return ObservedRed{}, err
	}
	// Before the first observation: the guest's kernel and image are read
	// from the cache and never built inside the observation's deadline.
	if err := runner.requireCachedGuest(); err != nil {
		return ObservedRed{}, err
	}
	red, solo, err := runner.observeBreaks(broken, solos)
	if err != nil {
		return ObservedRed{}, err
	}
	record.Solo = solo
	return red, nil
}

// brokenSource answers the file contents the breaks produce, one per touched
// file, and fills the record's producer, paired breaks and break text from what
// was actually applied. For a pair it also answers each break's files ALONE,
// Producer's first, so each can be run by itself; for one break, none.
func brokenSource(tree string, reader *sourceReader, index *scopeIndex,
	record *DiscriminationRecord, request *recordRequest) ([]testoverlay.File, [][]testoverlay.File, error) {
	if record.Route == RouteMutant {
		return mutantBreak(tree, reader, index, record, request)
	}
	broken, err := revertBreak(reader, index, record)
	if err != nil {
		return nil, nil, err
	}
	return []testoverlay.File{broken}, nil, nil
}

// mutantBreak answers the source the named gomu mutants produce together.
//
// A mutant is selected by position rather than by gomu's id, because that id
// is not unique: one report carries `config.go_2` twice, at two columns. File,
// line and column name exactly one operator, and an ambiguous selector is
// refused with the count named rather than resolved by order.
//
// More than one selector applies every mutant to the ONE broken run, for a
// property two checks guard on the same path. The first names the record's
// producer and every further one is recorded as paired. Two mutants of one file
// land in that file's single replacement, applied in the order named, so the
// overlay never selects a copy holding only one of them. Each mutant of a set
// is also answered ALONE, applied to the tree's own copy of its file, for the
// solo runs that show the set needs it.
func mutantBreak(tree string, reader *sourceReader, index *scopeIndex,
	record *DiscriminationRecord, request *recordRequest) ([]testoverlay.File, [][]testoverlay.File, error) {
	var tb textbuf.Buffer
	if request.report == "" || len(request.mutants) == 0 {
		return nil, nil, parseErr(tb.Str("the ").Str(RouteMutant).
			Str(" route needs report <path> and mutant <file:line:column#n>, which name the ").
			Str("generated break to apply. `./le rfc discriminate ... report <path>` proposes them"))
	}
	mutants, err := loadGomuReport(tree, request.report)
	if err != nil {
		return nil, nil, err
	}
	var files []testoverlay.File
	var solos [][]testoverlay.File
	named := map[string]bool{}
	for position, selector := range request.mutants {
		if named[selector] {
			return nil, nil, parseErr(tb.Str("mutant ").Str(selector).Str(" is named twice. ").
				Str("Each break of a set is applied once, so a repeat names nothing new"))
		}
		named[selector] = true
		mutant, err := selectMutant(mutants, request.report, selector)
		if err != nil {
			return nil, nil, err
		}
		slot := slices.IndexFunc(files, func(file testoverlay.File) bool { return file.Rel == mutant.FilePath })
		if slot < 0 {
			content := reader.read(mutant.FilePath)
			if content == nil {
				return nil, nil, parseErr(tb.Str(mutant.FilePath).
					Str(": the report names a file this tree does not hold"))
			}
			files = append(files, testoverlay.File{Rel: mutant.FilePath, Content: *content})
			slot = len(files) - 1
		}
		broken, err := replaceOnLine(files[slot].Content, mutant)
		if err != nil {
			return nil, nil, err
		}
		files[slot].Content = broken
		alone, err := replaceOnLine(*reader.read(mutant.FilePath), mutant)
		if err != nil {
			return nil, nil, err
		}
		solos = append(solos, []testoverlay.File{{Rel: mutant.FilePath, Content: alone}})
		// The producer is read from the tree, never from the copy being broken,
		// so an earlier mutant of the same file cannot move the function lookup.
		producer := functionAtLine(index, *reader.read(mutant.FilePath), mutant.Line)
		if producer == "" {
			return nil, nil, parseErr(tb.Str(selector).
				Str(" sits in no function, and a record names the FUNCTION a break was applied to"))
		}
		key := tb.Reset().Str(mutant.FilePath).Str("::").Str(producer).String()
		if position == 0 {
			record.Producer, record.Break = key, mutant.text()
			continue
		}
		record.Paired = append(record.Paired, PairedBreak{Producer: key, Break: mutant.text()})
	}
	if len(solos) == 1 {
		return files, nil, nil
	}
	return files, solos, nil
}

// selectMutant answers the one mutant a selector names in a report.
func selectMutant(mutants []reportMutant, report, selector string) (reportMutant, error) {
	var found []reportMutant
	for position := range mutants {
		if mutants[position].selector() == selector {
			found = append(found, mutants[position])
		}
	}
	if len(found) == 1 {
		return found[0], nil
	}
	var tb textbuf.Buffer
	return reportMutant{}, parseErr(tb.Str(report).Str(" holds ").Int(int64(len(found))).
		Str(" mutant(s) at ").Str(selector).
		Str(", and a selector names exactly one. `./le rfc discriminate ... report <path>` ").
		Str("prints the selector of every candidate, ordinal included"))
}

// replaceOnLine answers the file with one mutant's text substituted.
//
// The substitution is bounded to the mutant's own line, so the same original
// text elsewhere in the file is untouched, and a line that no longer carries
// that text is a refusal rather than a silent no-op: a break that changed
// nothing would run green and be read as a test that does not discriminate.
func replaceOnLine(content string, mutant reportMutant) (string, error) {
	lines := strings.Split(content, "\n")
	var tb textbuf.Buffer
	if mutant.Line < 1 || mutant.Line > len(lines) {
		return "", parseErr(tb.Str(mutant.FilePath).Str(" has ").Int(int64(len(lines))).
			Str(" line(s), and the report names line ").Int(int64(mutant.Line)).
			Str(". The report was taken over a different tree; regenerate it"))
	}
	line := lines[mutant.Line-1]
	// Exactly once, never "at least once". gomu reports the enclosing
	// STATEMENT's column rather than the expression's, so the original text is
	// the only thing that locates what to replace. Two occurrences and a
	// substitution would pick the wrong one, which compiles into a build failure
	// -- a red for the wrong reason, and the shape this gate must never record.
	switch strings.Count(line, mutant.Original) {
	case 1:
	case 0:
		return "", parseErr(tb.Str(mutant.FilePath).Byte(':').Int(int64(mutant.Line)).
			Str(" does not carry ").Quoted(mutant.Original).
			Str(" any more, so this break would change nothing and the run would stay green ").
			Str("for the wrong reason. Regenerate the report"))
	default:
		return "", parseErr(tb.Str(mutant.FilePath).Byte(':').Int(int64(mutant.Line)).
			Str(" carries ").Quoted(mutant.Original).
			Str(" more than once, and gomu reports the enclosing statement's column rather ").
			Str("than the expression's, so which occurrence to break cannot be told. Take ").
			Str("another candidate: `./le rfc discriminate ... report <path>` offers only ").
			Str("the mutants a substitution applies exactly"))
	}
	lines[mutant.Line-1] = strings.Replace(line, mutant.Original, mutant.Mutated, 1)
	return strings.Join(lines, "\n"), nil
}

// revertBreak answers the source one disabled producer produces.
//
// This is the house method `docs/contributing/testing.md` already prescribes --
// disable the producing function and confirm the test flips to red -- with the
// disabling done mechanically and the red recorded instead of forgotten.
func revertBreak(reader *sourceReader, index *scopeIndex,
	record *DiscriminationRecord) (testoverlay.File, error) {
	var tb textbuf.Buffer
	rel, symbol, err := fingerprintKey(record.Producer, record.Source)
	if err != nil {
		return testoverlay.File{}, err
	}
	if symbol == "" {
		return testoverlay.File{}, parseErr(tb.Str(record.Producer).
			Str(" names a whole file, and a revert disables one FUNCTION"))
	}
	content := reader.read(rel)
	if content == nil {
		return testoverlay.File{}, parseErr(tb.Str(rel).
			Str(": the producer names a file this tree does not hold"))
	}
	text, refusal := index.keyText(rel, *content, symbol)
	if refusal != "" {
		return testoverlay.File{}, parseErr(tb.Str(refusal).
			Str(". A revert disables exactly one function, and an unresolved producer is the ").
			Str("defect, never a proof of one"))
	}
	disabled, ok := disableBody(text)
	if !ok {
		return testoverlay.File{}, parseErr(tb.Str(record.Producer).
			Str(": cannot find the body to disable. The declaration's opening brace is ").
			Str("expected to end its line, which is what gofmt writes"))
	}
	record.Break = tb.Reset().Str("body of ").Str(symbol).Str(" replaced by ").Str(revertBody).String()
	broken := strings.Replace(*content, text, disabled, 1)
	return testoverlay.File{Rel: rel, Content: dropOrphanedImports(rel, broken)}, nil
}

// revertUnitRequiresTestingUse refuses `route: revert` on a Go unit test
// function whose body never references its testing handle (*testing.T,
// *testing.B, *testing.F, or testing.TB). Because revert replaces the producer
// body with a panic, an assertionless test that merely calls the producer
// would fail by panic reachability without asserting any requirement.
func revertUnitRequiresTestingUse(reader *sourceReader, unitKey, where string) error {
	rel, symbol, err := fingerprintKey(unitKey, where)
	if err != nil {
		return err
	}
	if symbol == "" {
		return nil
	}
	content := reader.read(rel)
	if content == nil {
		return nil
	}
	file, err := parser.ParseFile(token.NewFileSet(), rel, *content, 0)
	if err != nil {
		var tb textbuf.Buffer
		return parseErr(tb.Str(rel).Str(": cannot parse tagged unit to verify testing handle use: ").Err(err))
	}
	decl := findTopLevelFunc(file, symbol)
	if decl == nil {
		return nil
	}
	if decl.Body == nil {
		return nil
	}
	paramName, hasTestingParam := testingParamName(decl.Type.Params)
	// refuse-by-default: guards observeFor -- functions without a testing handle (such as Example tests) do not assert through *testing.T.
	if !hasTestingParam {
		return nil
	}
	if paramName != "" && paramName != "_" && testingHandleCanFailInBlock(decl.Body, paramName) {
		return nil
	}
	var tb textbuf.Buffer
	return parseErr(tb.Str(unitKey).Str(" never asserts through its testing parameter (or only calls non-failing methods such as t.Log/t.Parallel), so route ").
		Str(RouteRevert).Str(" would only observe a panic in the disabled producer without any assertion. ").
		Str("Add real assertions on the testing handle (or take route ").Str(RouteMutant).
		Str(") before recording a discrimination proof"))
}

func findTopLevelFunc(file *ast.File, name string) *ast.FuncDecl {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if fn.Recv != nil {
			continue
		}
		if fn.Name.Name == name {
			return fn
		}
	}
	return nil
}

func testingParamName(params *ast.FieldList) (string, bool) {
	if params == nil {
		return "", false
	}
	for _, field := range params.List {
		if !isTestingHandleType(field.Type) {
			continue
		}
		if len(field.Names) == 0 {
			return "", true
		}
		return field.Names[0].Name, true
	}
	return "", false
}

func isTestingHandleType(expr ast.Expr) bool {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	if pkg.Name != "testing" {
		return false
	}
	switch sel.Sel.Name {
	case "T", "B", "F", "TB":
		return true
	default:
		return false
	}
}

// nonAssertingTestingMethods lists *testing.T / testing.TB methods that never
// fail a test on their own. Calling only these on the testing handle (such as
// t.Parallel() or t.Log(...)) does not satisfy revertUnitRequiresTestingUse;
// passing t to any helper function or calling any failing/subtest method still
// counts.
var nonAssertingTestingMethods = map[string]bool{
	"ArtifactDir": true,
	"Chdir":       true,
	"Cleanup":     true,
	"Context":     true,
	"Deadline":    true,
	"Helper":      true,
	"Log":         true,
	"Logf":        true,
	"Name":        true,
	"Output":      true,
	"Parallel":    true,
	"Setenv":      true,
	"TempDir":     true,
}

func testingHandleCanFailInBlock(body *ast.BlockStmt, name string) bool {
	return testingHandleCanFailInNode(body, name)
}

func testingHandleCanFailInNode(root ast.Node, name string) bool {
	found := false
	ast.Inspect(root, func(node ast.Node) bool {
		if found {
			return false
		}
		if sel, ok := node.(*ast.SelectorExpr); ok {
			if recv, isIdent := sel.X.(*ast.Ident); isIdent && recv.Name == name && nonAssertingTestingMethods[sel.Sel.Name] {
				// Ignore only the non-asserting receiver.Method selector itself;
				// sibling call arguments and closures are still visited by ast.Inspect.
				return false
			}
			if testingHandleCanFailInNode(sel.X, name) {
				found = true
			}
			return false
		}
		if kv, ok := node.(*ast.KeyValueExpr); ok {
			if _, keyIsIdent := kv.Key.(*ast.Ident); keyIsIdent {
				if testingHandleCanFailInNode(kv.Value, name) {
					found = true
				}
				return false
			}
		}
		if ident, ok := node.(*ast.Ident); ok && ident.Name == name {
			found = true
			return false
		}
		return true
	})
	return found
}

// dropOrphanedImports answers the source with the imports the disabled body
// left behind removed.
//
// Replacing a body with a halt orphans every import that only that body used.
// An unused import does not compile, so the overlay fails to BUILD and the run
// reports a build failure where a red was owed: the proof is refused for a
// reason that says nothing about whether the test discriminates. Eleven RFC
// 2865 records were unobtainable for that reason alone, every one of them
// naming a producer whose file imported "context" or "fmt" nowhere else.
//
// An import is dropped only when the name it is reached by appears NOWHERE in
// the file outside the import block, which is the same test the compiler
// applies. A blank and a dot import are always kept, because neither is reached
// by a name and both carry an effect the compiler cannot see.
//
// The one assumption is that an import whose package name differs from the last
// element of its path carries that name explicitly, which is what goimports
// writes. A major-version suffix is the exception the language itself makes, so
// importName reads "math/rand/v2" as rand. Where it does not, the prune drops an import still in use and the
// build fails exactly as it failed before, so the assumption costs nothing it
// did not already cost.
func dropOrphanedImports(rel, broken string) string {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, broken, parser.ParseComments)
	if err != nil {
		return broken
	}
	used := fileNames(file)

	pruned := false
	for _, decl := range file.Decls {
		group, isDecl := decl.(*ast.GenDecl)
		if !isDecl || group.Tok != token.IMPORT {
			continue
		}
		kept := group.Specs[:0]
		for _, spec := range group.Specs {
			imported, isImport := spec.(*ast.ImportSpec)
			if !isImport {
				kept = append(kept, spec)
				continue
			}
			name := importName(imported)
			if name == "_" || name == "." || used[name] {
				kept = append(kept, spec)
				continue
			}
			pruned = true
		}
		group.Specs = kept
	}
	if !pruned {
		return broken
	}

	var out bytes.Buffer
	if err := format.Node(&out, fset, file); err != nil {
		return broken
	}
	return out.String()
}

// fileNames answers every identifier the file reaches a package through outside
// its import block: the left side of a selector, `bytes` in `bytes.Compare`.
//
// Only that position can name a package, which is the test the compiler applies.
// A field, a method or a local named like a package (`pkt.bytes`) is not a use of
// the import, and counting it kept `bytes` alive in a file whose only call through
// it sat in the disabled body, so the overlay failed to build (measured 2026-09-21
// on internal/component/l2tp/reactor.go::resolveTieBreakerLocked).
//
// The import block is skipped so an import does not keep itself alive: the name
// in `import "fmt"` is the path, but an explicitly named one declares an
// identifier that would otherwise count as its own use.
func fileNames(file *ast.File) map[string]bool {
	used := map[string]bool{}
	for _, decl := range file.Decls {
		if group, isDecl := decl.(*ast.GenDecl); isDecl && group.Tok == token.IMPORT {
			continue
		}
		ast.Inspect(decl, func(node ast.Node) bool {
			selector, isSelector := node.(*ast.SelectorExpr)
			if !isSelector {
				return true
			}
			if ident, isIdent := selector.X.(*ast.Ident); isIdent {
				used[ident.Name] = true
			}
			return true
		})
	}
	return used
}

// importName answers the name an import is reached by: the one it declares, or
// the last element of its path when it declares none.
func importName(spec *ast.ImportSpec) string {
	if spec.Name != nil {
		return spec.Name.Name
	}
	path := strings.Trim(spec.Path.Value, `"`)
	parent, last, found := strings.CutLast(path, "/")
	if !found {
		return path
	}
	// A major-version suffix is not the package name: "math/rand/v2" is
	// reached as rand, so the element before the suffix names it.
	if !isMajorVersion(last) {
		return last
	}
	return importName(&ast.ImportSpec{Path: &ast.BasicLit{Value: `"` + parent + `"`}})
}

// isMajorVersion reports whether a path element is a module major-version
// suffix: "v" followed by digits only, as in "math/rand/v2".
func isMajorVersion(element string) bool {
	digits, found := strings.CutPrefix(element, "v")
	if !found {
		return false
	}
	if digits == "" {
		return false
	}
	return strings.Trim(digits, "0123456789") == ""
}

// disableBody answers the function with its body replaced by a halt.
//
// The opening brace is the first one that ENDS its line, which is what gofmt
// writes for a declaration and what keeps a generic constraint's own brace --
// `func F[T interface{ ~int }](x T) {` -- from being mistaken for it. A line
// comment after the brace (`{ //nolint:... // reason`) still ends the line, so
// the halt goes after that comment rather than one line into the body.
func disableBody(text string) (string, bool) {
	lineEnd := -1
	for index := range len(text) {
		if text[index] != '{' {
			continue
		}
		rest := strings.TrimLeft(text[index+1:], " \t")
		if strings.HasPrefix(rest, "\n") || strings.HasPrefix(rest, "//") {
			lineEnd = strings.IndexByte(text[index:], '\n')
			if lineEnd >= 0 {
				lineEnd += index
			}
			break
		}
	}
	closing := strings.LastIndex(text, "}")
	if lineEnd < 0 {
		return "", false
	}
	if closing <= lineEnd {
		return "", false
	}
	var tb textbuf.Buffer
	return tb.Str(text[:lineEnd]).Str("\n\t").Str(revertBody).Byte('\n').Str(text[closing:]).String(), true
}

// mergeDiscrimination writes one record into its requirement's file.
//
// Only that requirement's file is re-read and rewritten: the record replaces
// any row with the same cover, and the rows are sorted by unit key. A session
// proving another requirement of the same RFC writes another file, so neither
// session's uncommitted record ever sits in a file the other must commit.
func mergeDiscrimination(tree, stem string, record *DiscriminationRecord) error {
	file := evidenceFile{Stem: stem, RID: record.RID, Rel: discriminationRecordRel(stem, record.RID)}
	kept := []DiscriminationRecord{}
	if _, err := os.Stat(treePath(tree, file.Rel)); err == nil {
		raw, readErr := readFile(treePath(tree, file.Rel), file.Rel)
		if readErr != nil {
			return readErr
		}
		// The records are judged after the one being replaced is dropped: a
		// re-take is how a record the gate now refuses is repaired, so that
		// record's refusal must not block its own replacement.
		existing, loadErr := readDiscriminationRecords(raw, file)
		if loadErr != nil {
			return loadErr
		}
		for position := range existing {
			if existing[position].Cover() != record.Cover() {
				kept = append(kept, existing[position])
			}
		}
		if err := validateDiscriminationFile(kept, file); err != nil {
			return err
		}
	}
	kept = append(kept, *record)
	sort.SliceStable(kept, func(left, right int) bool {
		return kept[left].Unit < kept[right].Unit
	})
	body, err := renderDiscriminationRecords(kept)
	if err != nil {
		var tb textbuf.Buffer
		return parseErr(tb.Str(file.Rel).Str(": cannot render: ").Err(err))
	}
	return writePage(tree, file.Rel, body)
}

// renderDiscriminationRecords is one requirement's records as the file holds them,
// without the closing newline writePage adds. The writer and the conversion
// from the retired layout share it, so both produce the same bytes.
func renderDiscriminationRecords(records []DiscriminationRecord) (string, error) {
	raw, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
