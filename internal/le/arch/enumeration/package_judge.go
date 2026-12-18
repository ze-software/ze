// Design: docs/architecture/core-design.md -- one worker for each CPU, one answer for each package
// Related: enumeration.go -- the walk that collects the packages and reads the merged verdicts
// Related: registration_credit.go -- what the registrations of one package declare

package archenumeration

import (
	"bytes"
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	pathpkg "path"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
)

// verdicts is what judging packages answers, for one package or for a walk.
type verdicts struct {
	candidates []candidate
	// markers maps each marker's key to where it stands and why. A marker with
	// no reason never reaches this map: it is reported where it was read.
	markers map[string]markerSite
	// handed holds every constant a package reads from another and registers.
	handed map[handedConstant]bool
	// walkFound is what the walk itself reports, apart from the copies: a
	// marker that states no reason is a finding wherever it stands.
	walkFound Findings
}

func newVerdicts() verdicts {
	return verdicts{markers: map[string]markerSite{}, handed: map[handedConstant]bool{}}
}

// merge adds what one more package answered.
func (v *verdicts) merge(answered verdicts) {
	v.candidates = append(v.candidates, answered.candidates...)
	maps.Copy(v.markers, answered.markers)
	maps.Copy(v.handed, answered.handed)
	v.walkFound = append(v.walkFound, answered.walkFound...)
}

// packageJudge judges one package. It writes its own verdicts and only reads
// the scan, which every worker shares.
type packageJudge struct {
	scan *scan
	verdicts
}

// judge reads every package the walk collected and records what each one holds.
//
// Each package is parsed once, into a file set of its own that is freed with
// it: the walk covers ten thousand files, and holding every tree at once is not
// worth the memory. The answers are merged in path order once every worker is
// done, so neither the schedule nor the number of CPUs shows in the result, and
// two packages that cannot be read are always refused for the first of them.
func (s *scan) judge(tree string) error {
	if err := s.readTests(tree); err != nil {
		return err
	}
	pkgDirs := slices.Sorted(maps.Keys(s.files))
	// The largest package goes first. Left to its place in path order, one that
	// is read late keeps a single worker busy after the others have finished.
	schedule := make([]int, len(pkgDirs))
	for i := range schedule {
		schedule[i] = i
	}
	slices.SortStableFunc(schedule, func(a, b int) int {
		return cmp.Compare(len(s.files[pkgDirs[b]]), len(s.files[pkgDirs[a]]))
	})

	answers := make([]verdicts, len(pkgDirs))
	refusals := make([]error, len(pkgDirs))
	onEveryCPU(len(schedule), func(i int) {
		place := schedule[i]
		judged := packageJudge{scan: s, verdicts: newVerdicts()}
		refusals[place] = judged.judgePackage(tree, pkgDirs[place], s.files[pkgDirs[place]])
		answers[place] = judged.verdicts
	})
	for place, answered := range answers {
		if refusals[place] != nil {
			return refusals[place]
		}
		s.merge(answered)
	}
	s.creditHanded()
	for i := range s.candidates {
		unit := &s.candidates[i]
		s.inFile[unit.file] = append(s.inFile[unit.file], unit)
	}
	return nil
}

// onEveryCPU calls work once for each index below count, and returns when every
// call has.
//
// A fixed pool of workers, one for each CPU the runtime may use, reads indices
// from a channel that is closed once every index is queued. work MUST write
// only what belongs to its own index; wg.Wait then orders every write before
// the caller reads.
func onEveryCPU(count int, work func(int)) {
	indices := make(chan int)
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), count) {
		wg.Go(func() {
			for i := range indices {
				work(i)
			}
		})
	}
	for i := range count {
		indices <- i
	}
	close(indices)
	wg.Wait()
}

// readTests records the test functions every _test.go of the walk declares,
// under the package directory it sits in. It MUST finish before a package is
// judged, because a gated marker can name a test of another package.
func (s *scan) readTests(tree string) error {
	names := make([][]string, len(s.testFiles))
	refusals := make([]error, len(s.testFiles))
	onEveryCPU(len(s.testFiles), func(i int) {
		path := filepath.Join(tree, filepath.FromSlash(s.testFiles[i]))
		text, err := os.ReadFile(path) //nolint:gosec // G304: the walk names the _test.go it found under the product roots; reading it is the gate
		if err != nil {
			refusals[i] = fmt.Errorf("reading %s: %w", path, err)
			return
		}
		names[i] = testDeclarations(text)
	})
	for i, rel := range s.testFiles {
		if refusals[i] != nil {
			return refusals[i]
		}
		for _, name := range names[i] {
			s.tests[testKey(pathpkg.Dir(rel), name)] = true
		}
	}
	return nil
}

// testOpening is how a test function's declaration line begins.
const testOpening = "func Test"

// testDeclarations answers the test functions one _test.go declares. The file
// is read as text rather than parsed, because the walk covers thousands of test
// files and a declaration line is all a gated marker is checked against.
func testDeclarations(text []byte) []string {
	var names []string
	offset := 0
	for {
		found := bytes.Index(text[offset:], []byte(testOpening))
		if found < 0 {
			return names
		}
		start := offset + found
		offset = start + len(testOpening)
		if start > 0 && text[start-1] != '\n' {
			// A comment or a string that quotes a declaration is not one.
			continue
		}
		end := offset
		for end < len(text) && testNameByte(text[end]) {
			end++
		}
		if end < len(text) && text[end] == '(' {
			names = append(names, string(text[start+len("func "):end]))
		}
	}
}

// testNameByte reports whether b can stand in the name of a test.
func testNameByte(b byte) bool {
	switch {
	case 'a' <= b && b <= 'z', 'A' <= b && b <= 'Z', '0' <= b && b <= '9', b == '_':
		return true
	}
	return false
}

// judgePackage records one package's candidates and its markers.
//
// The graph of the package's bindings costs as much as parsing it. It is built
// on the first question, which a package that registers nothing and carries no
// YANG directive never asks.
func (p *packageJudge) judgePackage(tree, pkgDir string, rels []string) error {
	fset := token.NewFileSet()
	parsed := make([]*ast.File, 0, len(rels))
	for _, rel := range rels {
		file, err := parseJudged(fset, filepath.Join(tree, filepath.FromSlash(rel)))
		if err != nil {
			return fmt.Errorf("parse %s: %w", rel, err)
		}
		parsed = append(parsed, file)
	}

	values := sync.OnceValue(func() *registrationValueGraph { return newRegistrationValues(parsed) })
	credit := packageCredit(parsed, p.scan.declaringSymbols(pkgDir), values)
	maps.Copy(p.handed, credit.handed)
	var constants *enumConstants
	for i, file := range parsed {
		directives := p.readMarkers(fset, file, rels[i])
		if len(directives) > 0 && constants == nil {
			constants = newEnumConstants(fset, parsed, values().bindings)
		}
		mapped := p.checkMappings(fset, file, rels[i], directives, constants)
		for _, decl := range file.Decls {
			p.scanDecl(fset, rels[i], decl, mapped, credit)
		}
	}
	return nil
}

// parseJudged parses one file. Its comments are kept only when its text holds
// the word every marker opens with, because the markers are all they are read
// for.
func parseJudged(fset *token.FileSet, path string) (*ast.File, error) {
	text, err := os.ReadFile(path) //nolint:gosec // G304: the walk names the Go file it found under the product roots; reading it is the gate
	if err != nil {
		return nil, err
	}
	mode := parser.SkipObjectResolution
	if bytes.Contains(text, []byte(markerWord)) {
		mode |= parser.ParseComments
	}
	return parser.ParseFile(fset, path, text, mode)
}
