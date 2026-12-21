// Design: docs/contributing/feature-maturity.md -- the generic bar and what the check proves
// Related: declaration.go -- the parsed values judged here
// Related: runrecord.go -- the recorded green runs S1 reads
//
// The check resolves every evidence pointer through the producer that owns the
// fact, computes each feature's ceiling, and refuses a declared level above it.
// RFC facts come from internal/le/rfc's own parse; nothing here reads
// standards/rfc/short/*.md.

package feature

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/derived"
	"github.com/ze-software/ze/internal/le/rfc"
	"github.com/ze-software/ze/internal/le/site/components"
	speccitation "github.com/ze-software/ze/internal/le/spec/citation"
	journal "github.com/ze-software/ze/internal/le/spec/journal"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// Verdict is the check's answer for one declaration.
type Verdict struct {
	Declaration Declaration
	// Ceiling is the highest level the evidence supports; LevelUnspecified for
	// a scope with no level.
	Ceiling Level
	// Unmet lists, per level above the ceiling, the criteria that level lacks.
	Unmet map[Level][]string
	// Refusals are the reasons the declaration cannot stand as written.
	Refusals []string
	// Bounds name what the ceiling does not cover (D-3: an unenrolled stem).
	Bounds []string
	// Warnings name the stale recorded runs of a Supported level HEAD already
	// holds: listed, never refused, and never a lowered ceiling (held.go).
	Warnings []string
}

// evidence is everything outside the declarations the check reads, loaded once
// per run.
type evidence struct {
	tree string
	rfc  rfc.Collected
	// figures is every summary's derived proof figure (rfc.StemFiguresOf),
	// which S3 reads. figuresErr is why the corpus did not render one: S3
	// then names it on every enrolled stem a feature lists, rather than
	// reading an absent figure as an unproven or a proven one.
	figures    map[string]rfc.StemFigures
	figuresErr error
	fixes      map[string]fixSpec // spec path -> the change it declares
	journal    []journal.Row
	dates      *changeDates
	// scenarios caches each interop suite's scenarios, name -> directory
	// relative to tree; catalogErrors holds the suites whose catalog could
	// not list them.
	scenarios     map[string]map[string]string
	catalogErrors map[string]string
	// held caches, per declaration id, whether HEAD holds it at Supported.
	held map[string]bool
	// subsystems is website/data/release-components.json when the tree holds
	// it; nil in synthetic unit fixtures without a website directory.
	subsystems    *components.Catalog
	subsystemsErr error
}

// Check judges every declaration of the tree. The error is for a tree that
// cannot be read; a refused declaration is a Verdict with Refusals.
func Check(tree string) ([]Verdict, []error, error) {
	return checkOn(tree, calendarDay(time.Now()))
}

// checkOn is Check judging on today, the one date source of the check: a dirty
// path's change date and a recorded run's age both read it, so a test fixes the
// day by passing it.
func checkOn(tree string, today time.Time) ([]Verdict, []error, error) {
	declarations, problems, err := Load(tree)
	if err != nil {
		return nil, nil, err
	}
	collected, err := rfc.Collect(tree)
	if err != nil {
		return nil, nil, err
	}
	fixes, err := releaseFixSpecs(tree)
	if err != nil {
		return nil, nil, err
	}
	rows, err := journal.HeadRows(tree)
	if err != nil {
		return nil, nil, err
	}
	dates, err := newChangeDates(tree, today)
	if err != nil {
		return nil, nil, err
	}
	figures, figuresErr := stemFigures(tree, collected)
	subsystems, subsystemsErr := loadSubsystems(tree)
	in := &evidence{tree: tree, rfc: collected, figures: figures, figuresErr: figuresErr,
		fixes: fixes, journal: rows, dates: dates,
		scenarios: map[string]map[string]string{}, catalogErrors: map[string]string{}, held: map[string]bool{},
		subsystems: subsystems, subsystemsErr: subsystemsErr}
	byID := make(map[string]*Declaration, len(declarations))
	for i := range declarations {
		byID[declarations[i].ID] = &declarations[i]
	}
	verdicts := make([]Verdict, 0, len(declarations))
	for i := range declarations {
		if declarations[i].Kind == KindUmbrella {
			continue
		}
		verdicts = append(verdicts, in.judge(&declarations[i]))
	}
	// Umbrellas last: their ceiling is the worst of their parts' ceilings.
	for i := range declarations {
		if declarations[i].Kind != KindUmbrella {
			continue
		}
		verdicts = append(verdicts, judgeUmbrella(&declarations[i], byID, verdicts))
	}
	slices.SortFunc(verdicts, func(a, b Verdict) int { //nolint:gocritic // hugeParam: SortFunc fixes the comparator's value signature
		return strings.Compare(a.Declaration.ID, b.Declaration.ID)
	})
	return verdicts, problems, nil
}

// judge computes one non-umbrella declaration's verdict.
func (in *evidence) judge(d *Declaration) Verdict {
	verdict := Verdict{Declaration: *d, Unmet: map[Level][]string{}}
	in.checkPaths(d, &verdict)
	in.checkSubsystem(d, &verdict)
	in.staleDocReview(d, &verdict)
	if !d.Scope.Implemented() {
		return verdict
	}
	in.criterionRealPath(d, &verdict)
	in.criterionInterop(d, &verdict)
	in.criterionRFC(d, &verdict)
	in.criterionDocs(d, &verdict)
	in.criterionDefects(d, &verdict)
	in.staleDefectReview(d, &verdict)
	criterionStub(d, &verdict)
	in.criterionExtra(d, &verdict)
	verdict.Ceiling = ceilingOf(verdict.Unmet)
	refuseAboveCeiling(&verdict)
	return verdict
}

// ceilingOf answers the highest level none of whose criteria are unmet.
func ceilingOf(unmet map[Level][]string) Level {
	for _, entry := range slices.Backward(levelNames) {
		if len(unmet[entry.value]) == 0 {
			return entry.value
		}
	}
	return LevelUnspecified
}

func refuseAboveCeiling(verdict *Verdict) {
	declared := verdict.Declaration.Level
	if declared <= verdict.Ceiling {
		return
	}
	var tb textbuf.Buffer
	tb.Str("Level ").Str(declared.String()).Str(" is above the evidence ceiling ").
		Str(verdict.Ceiling.String()).Str(": ").Str(strings.Join(verdict.Unmet[declared], "; "))
	verdict.Refusals = append(verdict.Refusals, tb.String())
}

// loadSubsystems parses website/data/release-components.json when the tree
// holds it, returning os.ErrNotExist when that file is absent (synthetic unit
// fixtures without a website tree).
func loadSubsystems(tree string) (*components.Catalog, error) {
	content, err := os.ReadFile(filepath.Join(tree, filepath.FromSlash(components.Path))) //nolint:gosec // tree is the repository under check
	if err != nil {
		return nil, err
	}
	catalog, err := components.Parse(components.Path, content)
	if err != nil {
		return nil, err
	}
	return &catalog, nil
}

// checkSubsystem refuses a declaration with a missing or unknown Subsystem id
// when the tree declares homepage components in website/data/release-components.json.
func (in *evidence) checkSubsystem(d *Declaration, verdict *Verdict) {
	if errors.Is(in.subsystemsErr, os.ErrNotExist) {
		return
	}
	if in.subsystemsErr != nil {
		verdict.Refusals = append(verdict.Refusals, fieldSubsystem+" cannot be checked: "+in.subsystemsErr.Error())
		return
	}
	if in.subsystems == nil {
		return
	}
	if d.Subsystem == "" {
		verdict.Refusals = append(verdict.Refusals, fieldSubsystem+" is required: add | Subsystem | <id> | with one of: "+
			strings.Join(in.subsystems.AllIDs(), ", "))
		return
	}
	if in.subsystems.KindOf(d.Subsystem) == components.KindUnspecified {
		verdict.Refusals = append(verdict.Refusals, fieldSubsystem+" '"+d.Subsystem+"' is not a component of "+components.Path+
			"; valid ids: "+strings.Join(in.subsystems.AllIDs(), ", "))
	}
}

// checkPaths refuses a declared path that escapes the tree or does not exist
// (AC-3), whatever the level: a pointer to nothing is a false statement.
func (in *evidence) checkPaths(d *Declaration, verdict *Verdict) {
	fields := []struct {
		name  string
		paths []string
	}{
		{fieldComponents, d.Components},
		{fieldDocs, d.Docs},
	}
	if d.Page != "" {
		fields = append(fields, struct {
			name  string
			paths []string
		}{fieldPage, []string{strings.SplitN(d.Page, "#", 2)[0]}})
	}
	for _, field := range fields {
		for _, rel := range field.paths {
			if problem := in.repoPath(rel); problem != "" {
				verdict.Refusals = append(verdict.Refusals, field.name+" "+problem)
			}
		}
	}
	for _, item := range d.RealPathTests {
		if problem := in.testItem(item); problem != "" {
			verdict.Refusals = append(verdict.Refusals, fieldRealPathTests+" "+problem)
		}
	}
	for _, item := range d.Interop {
		if problem := in.interopItem(item); problem != "" {
			verdict.Refusals = append(verdict.Refusals, fieldInterop+" "+problem)
		}
	}
	for _, stem := range d.RFCs {
		if _, known := in.rfc.Metas[stem]; !known {
			verdict.Refusals = append(verdict.Refusals,
				fieldRFCs+" '"+stem+"' names no standards/rfc/short/"+stem+".md (or its Meta does not parse)")
		}
	}
	evidenceItems := slices.Concat(d.RealPathTests, d.Interop)
	for _, item := range d.StubEvidence {
		if !slices.Contains(evidenceItems, item) {
			verdict.Refusals = append(verdict.Refusals,
				fieldStubEvidence+" '"+item+"' is not one of the listed Real-path tests or Interop items")
		}
	}
}

// repoPath answers why rel is not an existing path inside the tree, or "".
func (in *evidence) repoPath(rel string) string {
	if rel == "" {
		return "is empty"
	}
	if filepath.IsAbs(rel) {
		return "'" + rel + "' is absolute; declarations name repository-relative paths"
	}
	clean := path.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "'" + rel + "' escapes the repository"
	}
	if _, err := os.Stat(filepath.Join(in.tree, filepath.FromSlash(clean))); err != nil {
		if derivedArtifact(clean) {
			return ""
		}
		return "'" + rel + "' does not exist"
	}
	return ""
}

// derivedArtifact reports whether rel is a registered derived artifact. Such a
// page is gitignored and rebuilt by `./le` when a command names it, so a fresh
// checkout that has not rendered it yet is not missing it.
func derivedArtifact(rel string) bool {
	for _, artifact := range derived.All() {
		if artifact.Path == rel {
			return true
		}
	}
	return false
}

// testItem answers why a Real-path tests item does not resolve, or "". A Go
// test is `file.go::TestName` and the named function must be declared there.
func (in *evidence) testItem(item string) string {
	file, function, named := strings.Cut(item, goTestSeparator)
	if problem := in.repoPath(file); problem != "" {
		return problem
	}
	if !named {
		if strings.HasSuffix(file, "_test.go") {
			return "'" + item + "' names a Go test file without '::<TestName>'"
		}
		// A-7: a file no runner discovers runs nowhere, so the runners' own
		// declarations answer, not the file's existence (runner.go).
		_, problem := runnerOf(file)
		return problem
	}
	if !declaresFunction(filepath.Join(in.tree, filepath.FromSlash(file)), function) {
		return "'" + item + "': " + file + " declares no function " + function
	}
	return ""
}

func declaresFunction(file, function string) bool {
	parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
	if err != nil {
		return false
	}
	return fileDeclares(parsed, function)
}

// fileDeclares reports whether parsed declares the package-level function
// named function. A method of that name is not one.
func fileDeclares(parsed *ast.File, function string) bool {
	for _, declaration := range parsed.Decls {
		fn, ok := declaration.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if fn.Recv == nil && fn.Name.Name == function {
			return true
		}
	}
	return false
}

// criterionRealPath is S1 with D-6: Supported needs at least one real-path
// test, and every listed one needs a recorded green run. A promotion needs that
// run current (its present content, no older than runAgeDaysMax days); a
// Supported level HEAD already holds keeps a stale one as a warning (held.go).
func (in *evidence) criterionRealPath(d *Declaration, verdict *Verdict) {
	if len(d.RealPathTests) == 0 {
		verdict.Unmet[LevelSupported] = append(verdict.Unmet[LevelSupported], "S1: no real-path test is listed")
		return
	}
	record, err := loadRunRecord(in.tree, d.ID, in.dates.today)
	if err != nil {
		verdict.Refusals = append(verdict.Refusals, err.Error())
		return
	}
	for _, item := range d.RealPathTests {
		file, _, _ := strings.Cut(item, goTestSeparator)
		blob, err := blobID(in.tree, file)
		if err != nil {
			continue // checkPaths already refused a missing file.
		}
		answer := record.stateOf(item, blob, in.dates.today)
		problem := answer.problem(item, "test", runRecordRel(d.ID))
		if problem == "" {
			continue
		}
		if in.warnStale(d, verdict, answer, "S1: "+problem) {
			continue
		}
		verdict.Unmet[LevelSupported] = append(verdict.Unmet[LevelSupported], "S1: "+problem)
	}
}

// stemFigures answers every summary's proof figure through the rfc package's
// one derivation, NewRenderInput then StemFiguresOf, over the corpus Collect
// already parsed. S3 never counts proof its own way.
func stemFigures(tree string, collected rfc.Collected) (map[string]rfc.StemFigures, error) {
	input, err := rfc.NewRenderInput(tree, collected, nil, nil)
	if err != nil {
		return nil, err
	}
	return rfc.StemFiguresOf(&input)
}

// criterionRFC is S3 under D-3: only enrolled stems count, and a counting stem
// must be walked (a valid extraction sign-off) with every attainable mandatory
// row proven by a verified discrimination record. A row the summary excludes
// from the ceiling, `{linux-limit}` among them, is not attainable, so it does
// not block: Linux cannot provide its primitive (owner rule, ai/META-DECISIONS.md).
func (in *evidence) criterionRFC(d *Declaration, verdict *Verdict) {
	for _, stem := range d.RFCs {
		meta, known := in.rfc.Metas[stem]
		if !known {
			continue // checkPaths refused it.
		}
		if !meta.Enrolled() {
			verdict.Bounds = append(verdict.Bounds, "S3 bounded: "+stem+" not enrolled")
			continue
		}
		if line, unmet := in.rfcProofUnmet(stem); unmet {
			verdict.Unmet[LevelSupported] = append(verdict.Unmet[LevelSupported], line)
		}
	}
}

// rfcProofUnmet answers the S3 line naming stem and its figure, and whether
// the stem falls short of S3. A figure the corpus could not derive is short,
// with the reason: no figure is no proof.
func (in *evidence) rfcProofUnmet(stem string) (string, bool) {
	var tb textbuf.Buffer
	tb.Str("S3: ").Str(stem)
	if in.figuresErr != nil {
		first, _, _ := strings.Cut(in.figuresErr.Error(), "\n")
		return tb.Str(" proof figure not derived (`./le rfc check` names why): ").Str(first).String(), true
	}
	figures, held := in.figures[stem]
	if !held {
		return tb.Str(" has no derived proof figure; `./le rfc check` names why").String(), true
	}
	if !figures.Walked {
		return tb.Str(" not walked; sign its extraction off with `./le rfc extraction create stem ").
			Str(stem).Str("`").String(), true
	}
	mandatory := figures.Mandatory
	if mandatory.Proven == mandatory.Attainable {
		return "", false
	}
	return tb.Str(" mandatory ").Int(int64(mandatory.Proven)).Str(" of ").Int(int64(mandatory.Attainable)).
		Str(" attainable proven; record each unproven row with `./le rfc record`").String(), true
}

// criterionDocs is S4's presence half: a missing page or review lowers the
// ceiling below Supported.
func (in *evidence) criterionDocs(d *Declaration, verdict *Verdict) {
	if len(d.Docs) == 0 {
		verdict.Unmet[LevelSupported] = append(verdict.Unmet[LevelSupported], "S4: no Docs page is listed")
	}
	if !d.DocReview.Present() {
		verdict.Unmet[LevelSupported] = append(verdict.Unmet[LevelSupported], "S4: no Doc review is recorded")
	}
}

// criterionDefects is S5's mechanical half (AC-7): no fixes spec may declare a
// change to a Components path, as a directory under its Subsystems changed or
// a name in an older spec's Files to Modify.
func (in *evidence) criterionDefects(d *Declaration, verdict *Verdict) {
	for _, spec := range sortedKeys(in.fixes) {
		for _, component := range d.Components {
			if where := in.fixes[spec].touches(component); where != "" {
				verdict.Unmet[LevelSupported] = append(verdict.Unmet[LevelSupported],
					"S5: "+spec+" names "+component+" in its "+where)
				break
			}
		}
	}
	if !d.DefectReview.Present() {
		verdict.Unmet[LevelSupported] = append(verdict.Unmet[LevelSupported], "S5: no Defect review is recorded")
	}
}

// criterionStub is S6 (AC-9): Supported needs an S1 or S2 item not marked
// stub, and stub-backed is only for a feature whose evidence is all stub.
func criterionStub(d *Declaration, verdict *Verdict) {
	items := slices.Concat(d.RealPathTests, d.Interop)
	nonStub := 0
	for _, item := range items {
		if !slices.Contains(d.StubEvidence, item) {
			nonStub++
		}
	}
	if len(items) > 0 {
		if nonStub == 0 {
			verdict.Unmet[LevelSupported] = append(verdict.Unmet[LevelSupported], "S6: every S1 and S2 item is a stub")
			verdict.Unmet[LevelExperimental] = append(verdict.Unmet[LevelExperimental], "S6: every S1 and S2 item is a stub")
		}
	}
	if d.Level == LevelStubBacked {
		if len(d.StubEvidence) == 0 {
			verdict.Refusals = append(verdict.Refusals, "Level stub-backed names no Stub evidence item")
		}
	}
}

// judgeUmbrella bounds an umbrella by the worst of its parts (AC-10).
func judgeUmbrella(d *Declaration, byID map[string]*Declaration, verdicts []Verdict) Verdict {
	verdict := Verdict{Declaration: *d, Unmet: map[Level][]string{}, Ceiling: LevelSupported}
	worstScope := ScopeComplete
	for _, id := range d.Parts {
		part, known := byID[id]
		if !known {
			verdict.Refusals = append(verdict.Refusals, fieldParts+" '"+id+"' names no declaration")
			continue
		}
		if part.Kind == KindUmbrella {
			verdict.Refusals = append(verdict.Refusals, fieldParts+" '"+id+"' is itself an umbrella; parts are leaves")
			continue
		}
		if part.Scope != ScopeComplete {
			worstScope = ScopePartial
		}
		ceiling := ceilingOfPart(id, verdicts)
		if ceiling < verdict.Ceiling {
			verdict.Ceiling = ceiling
			verdict.Unmet[LevelSupported] = append(verdict.Unmet[LevelSupported], "part "+id+" bounds it at "+ceiling.String())
		}
	}
	if d.Scope == ScopeComplete {
		if worstScope == ScopePartial {
			verdict.Refusals = append(verdict.Refusals, "Scope complete while a part is not complete")
		}
	}
	refuseAboveCeiling(&verdict)
	return verdict
}

func ceilingOfPart(id string, verdicts []Verdict) Level {
	for i := range verdicts {
		if verdicts[i].Declaration.ID == id {
			return verdicts[i].Ceiling
		}
	}
	return LevelUnspecified
}

// fixSpec is the change one release-fix spec declares: the directories under
// its Subsystems changed, and the Files to Modify section an older spec names
// its files in. A spec carries one form or the other.
type fixSpec struct {
	subsystems []string
	files      string
}

// filesSection and subsystemsSection are the names S5 gives the section a
// match was found in.
const (
	filesSection      = "Files to Modify"
	subsystemsSection = "Subsystems changed"
)

// touches answers the section in which the spec declares a change to
// component, or "". A declared directory matches in either prefix direction,
// at a path boundary: a spec declaring `internal/component` changes code under
// `internal/component/mcp`, and one declaring `internal/component/mcp/yang`
// changes the `internal/component/mcp` component. The older file section is
// matched as it always was, by the component path appearing in it.
func (spec fixSpec) touches(component string) string {
	trimmed := strings.TrimSuffix(component, "/")
	for _, dir := range spec.subsystems {
		if pathWithin(dir, trimmed) {
			return subsystemsSection
		}
		if pathWithin(trimmed, dir) {
			return subsystemsSection
		}
	}
	if spec.files != "" && strings.Contains(spec.files, component) {
		return filesSection
	}
	return ""
}

// pathWithin reports whether path is ancestor itself or lies below it.
func pathWithin(path, ancestor string) bool {
	if path == ancestor {
		return true
	}
	return strings.HasPrefix(path, ancestor+"/")
}

// releaseFixSpecs answers the change each release-fix spec declares. The
// category declaration owns the directory, not this maturity consumer.
func releaseFixSpecs(tree string) (map[string]fixSpec, error) {
	out := map[string]fixSpec{}
	for _, category := range specpath.Categories() {
		if category.Name != specpath.Fixes {
			continue
		}
		directory := filepath.Join(tree, filepath.FromSlash(category.Dir))
		entries, err := os.ReadDir(directory)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			relative := category.Dir + "/" + entry.Name()
			if !specpath.IsSpec(relative) {
				continue
			}
			match := filepath.Join(directory, entry.Name())
			text, err := os.ReadFile(match) //nolint:gosec // match is a spec below the declared category
			if err != nil {
				return nil, err
			}
			declared := fixSpec{subsystems: speccitation.SpecSubsystemDirs(string(text))}
			if section, found := sectionBody(string(text), "## "+filesSection); found {
				declared.files = section
			}
			if len(declared.subsystems) != 0 || declared.files != "" {
				out[relative] = declared
			}
		}
	}
	return out, nil
}

func sortedKeys(set map[string]fixSpec) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
