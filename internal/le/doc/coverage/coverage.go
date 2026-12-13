// Design: docs/contributing/navigating-the-code.md -- subsystem and file documentation coverage producer
// Related: actions.go -- command action table and CLI dispatch
// Related: baseline.go -- shrink-only coverage baseline writer and check
//
// coverage.go computes documentation coverage across required subsystem
// directories, production Go files under internal/, cmd/, and pkg/, and
// plugins discovered from both plugin/registry.All and command/registry.ListRoot.
package doccoverage

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	cmdregistry "github.com/ze-software/ze/internal/component/command/registry"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // Link product plugins and CLI roots for registry inventory.
	pluginregistry "github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	docindex "github.com/ze-software/ze/internal/le/doc/index"
	"github.com/ze-software/ze/internal/le/doc/readrecord"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	registryKindPlugin         = "plugin"
	registryKindCLIRoot        = "cli-root"
	readStatusYes              = "yes"
	readStatusNo               = "no"
	readStatusUnknown          = "unknown"
	pluginAllRel               = "internal/component/plugin/all/all.go"
	defaultModulePath          = "github.com/ze-software/ze"
	pluginRegistryImportSuffix = "/internal/component/plugin/registry"
	cmdRegistryImportSuffix    = "/internal/component/command/registry"
	goFileSuffix               = ".go"
	testFileSuffix             = "_test.go"
	constResolveDepthMax       = 8
)

var (
	codeWalkRoots        = [...]string{"internal", "cmd", "pkg"}
	pluginRegistryMarker = []byte("internal/component/plugin/registry")
	registerRootMarker   = []byte("RegisterRoot")
)

// RegistrySources supplies the registered plugin and CLI-root names evaluated
// alongside tracked subsystem directories.
type RegistrySources struct {
	Plugins  []string
	CLIRoots []string
}

// RegistryEntry records one plugin or CLI root discovered from the registries
// and its resolved subsystem documentation status.
type RegistryEntry struct {
	Kind         string `json:"kind"`
	Name         string `json:"name"`
	SubsystemDir string `json:"subsystem-dir,omitempty"`
	Covered      bool   `json:"covered"`
}

// SubsystemReport summarizes documentation coverage for one required subsystem
// directory (used both in whole-repo report units and `report unit <dir>`).
type SubsystemReport struct {
	Dir                string                            `json:"dir"`
	ReadmePath         string                            `json:"readme-path"`
	HasReadme          bool                              `json:"has-readme"`
	ReadmeValid        bool                              `json:"readme-valid"`
	PrimaryDesignDoc   string                            `json:"primary-design-doc,omitempty"`
	PrimaryIsCatchAll  bool                              `json:"primary-is-catch-all,omitempty"`
	ReadmeProblems     []docindex.SubsystemReadmeProblem `json:"readme-problems,omitempty"`
	Covered            bool                              `json:"covered"`
	Class              string                            `json:"class"`
	Files              int                               `json:"files"`
	CoveredFiles       int                               `json:"covered-files"`
	NominalFiles       int                               `json:"nominal-files"`
	CoreDesignOnly     int                               `json:"core-design-only"`
	HardUncovered      int                               `json:"hard-uncovered"`
	MissingReadmeFiles int                               `json:"missing-readme-files"`
	FileDetails        []docindex.PathCoverage           `json:"file-details,omitempty"`
}

// Text renders a single subsystem coverage report for a person.
func (r SubsystemReport) Text() string {
	var tb textbuf.Buffer
	tb.Str("subsystem: ").Str(r.Dir).Byte('\n')
	if r.HasReadme {
		tb.Str("readme: ").Str(r.ReadmePath)
		if r.ReadmeValid {
			tb.Str(" (valid)\n")
		} else {
			tb.Str(" (invalid)\n")
		}
	} else {
		tb.Str("readme: missing (expected ").Str(r.ReadmePath).Str(")\n")
	}
	switch {
	case r.PrimaryDesignDoc != "":
		tb.Str("primary-design-doc: ").Str(r.PrimaryDesignDoc).Byte('\n')
	case r.PrimaryIsCatchAll:
		tb.Str("primary-design-doc: invalid (catch-all ").Str(docindex.CoreDesignCatchAll).Str(")\n")
	default:
		tb.Str("primary-design-doc: missing\n")
	}
	for _, prob := range r.ReadmeProblems {
		tb.Str("  problem (line ").Int(int64(prob.Line)).Str("): ").Str(prob.Message).Byte('\n')
	}
	tb.Str("class: ").Str(r.Class).Str(" (covered=").Bool(r.Covered).Str(")\n")
	tb.Str("files: ").Int(int64(r.Files)).
		Str(" (covered=").Int(int64(r.CoveredFiles)).
		Str(" nominal=").Int(int64(r.NominalFiles)).
		Str(" core-design-only=").Int(int64(r.CoreDesignOnly)).
		Str(" missing-readme=").Int(int64(r.MissingReadmeFiles)).
		Str(" hard-uncovered=").Int(int64(r.HardUncovered)).Str(")\n")
	for i := range r.FileDetails {
		fd := &r.FileDetails[i]
		tb.Str("  ").Str(fd.Path).Str(" [").Str(fd.Class).Byte(']')
		if len(fd.DeclaredPages) > 0 {
			tb.Str(" design=").Join(fd.DeclaredPages, ",")
		}
		if len(fd.AnchorPages) > 0 {
			tb.Str(" anchor=").Join(fd.AnchorPages, ",")
		}
		tb.Byte('\n')
	}
	return tb.String()
}

// Report is the structured answer of `./le doc coverage report`.
type Report struct {
	Subsystems          int               `json:"subsystems"`
	CoveredSubsystems   int               `json:"covered-subsystems"`
	UncoveredSubsystems int               `json:"uncovered-subsystems"`
	MissingReadme       int               `json:"missing-readme"`
	MissingPrimaryDoc   int               `json:"missing-primary-doc"`
	CatchAllPrimaryDoc  int               `json:"catch-all-primary-doc"`
	Files               int               `json:"files"`
	CoveredFiles        int               `json:"covered-files"`
	NominalFiles        int               `json:"nominal-files"`
	CoreDesignOnlyFiles int               `json:"core-design-only-files"`
	HardUncoveredFiles  int               `json:"hard-uncovered-files"`
	MissingReadmeFiles  int               `json:"missing-readme-files"`
	RegisteredPlugins   int               `json:"registered-plugins"`
	RegisteredCLIRoots  int               `json:"registered-cli-roots"`
	UncoveredRegistries int               `json:"uncovered-registries"`
	Units               []SubsystemReport `json:"units"`
	Registries          []RegistryEntry   `json:"registries,omitempty"`
	UncoveredFilePaths  []string          `json:"uncovered-file-paths,omitempty"`
}

// Text renders the repository coverage summary for a person.
func (r Report) Text() string {
	var tb textbuf.Buffer
	tb.Str("subsystems: ").Int(int64(r.Subsystems)).
		Str(" (covered=").Int(int64(r.CoveredSubsystems)).
		Str(" uncovered=").Int(int64(r.UncoveredSubsystems)).
		Str(" missing-readme=").Int(int64(r.MissingReadme)).
		Str(" missing-primary=").Int(int64(r.MissingPrimaryDoc)).
		Str(" catch-all-primary=").Int(int64(r.CatchAllPrimaryDoc)).Str(")\n")
	tb.Str("files: ").Int(int64(r.Files)).
		Str(" (covered=").Int(int64(r.CoveredFiles)).
		Str(" nominal=").Int(int64(r.NominalFiles)).
		Str(" core-design-only=").Int(int64(r.CoreDesignOnlyFiles)).
		Str(" missing-readme=").Int(int64(r.MissingReadmeFiles)).
		Str(" hard-uncovered=").Int(int64(r.HardUncoveredFiles)).Str(")\n")
	tb.Str("registries: plugins=").Int(int64(r.RegisteredPlugins)).
		Str(" cli-roots=").Int(int64(r.RegisteredCLIRoots)).
		Str(" uncovered=").Int(int64(r.UncoveredRegistries)).Byte('\n')
	return tb.String()
}

// PageReadStatus pairs one required or advisory page with whether this context
// has recorded a read of it.
type PageReadStatus struct {
	Page string `json:"page"`
	Read string `json:"read"`
}

// PathReport is the structured answer of `./le doc coverage path <path>`.
type PathReport struct {
	Coverage       docindex.PathCoverage `json:"coverage"`
	Required       []PageReadStatus      `json:"required"`
	Advisory       []PageReadStatus      `json:"advisory"`
	ReadStateKnown bool                  `json:"read-state-known"`
}

// Text renders the per-path coverage and read status for a person.
func (r PathReport) Text() string {
	var tb textbuf.Buffer
	tb.Str("path: ").Str(r.Coverage.Path).Byte('\n')
	tb.Str("class: ").Str(r.Coverage.Class).Str(" (covered=").Bool(r.Coverage.Covered).Str(")\n")
	if r.Coverage.SubsystemDir != "" {
		tb.Str("subsystem: ").Str(r.Coverage.SubsystemDir).Byte('\n')
	}
	if r.Coverage.SubsystemReadme != "" {
		tb.Str("readme: ").Str(r.Coverage.SubsystemReadme).Byte('\n')
	} else if r.Coverage.SubsystemDir != "" {
		tb.Str("readme: missing (expected ").Str(r.Coverage.SubsystemDir).Str("/README.md)\n")
	}
	if r.Coverage.PrimaryDesignDoc != "" {
		tb.Str("primary-design-doc: ").Str(r.Coverage.PrimaryDesignDoc).Byte('\n')
	}
	tb.Str("required:\n")
	if len(r.Required) == 0 {
		tb.Str("  (none)\n")
	}
	for _, entry := range r.Required {
		tb.Str("  ").Str(entry.Page).Str("  read: ").Str(entry.Read).Byte('\n')
	}
	if len(r.Advisory) > 0 {
		tb.Str("advisory:\n")
		for _, entry := range r.Advisory {
			tb.Str("  ").Str(entry.Page).Str("  read: ").Str(entry.Read).Byte('\n')
		}
	}
	return tb.String()
}

// LiveRegistries queries plugin/registry.All and command/registry.ListRoot for
// every compiled-in product plugin and top-level CLI root command.
func LiveRegistries() RegistrySources {
	allPlugins := pluginregistry.All()
	plugins := make([]string, 0, len(allPlugins))
	for _, reg := range allPlugins {
		if reg == nil {
			continue
		}
		if reg.Name == "" {
			continue
		}
		plugins = append(plugins, reg.Name)
	}
	slices.Sort(plugins)
	plugins = slices.Compact(plugins)

	allRoots := cmdregistry.ListRoot()
	cliRoots := make([]string, 0, len(allRoots))
	for _, rootCmd := range allRoots {
		if rootCmd.Name == "" {
			continue
		}
		if rootCmd.Name == "le" {
			continue
		}
		cliRoots = append(cliRoots, rootCmd.Name)
	}
	slices.Sort(cliRoots)
	cliRoots = slices.Compact(cliRoots)

	return RegistrySources{Plugins: plugins, CLIRoots: cliRoots}
}

// RegistriesForRoot selects LiveRegistries when root is a full Ze checkout
// carrying internal/component/plugin/all/all.go, and falls back to scanning
// registration calls under root for isolated synthetic test fixtures.
func RegistriesForRoot(root string) (RegistrySources, error) {
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(pluginAllRel))); err == nil {
		return LiveRegistries(), nil
	}
	sites, err := scanRegistrationSites(root)
	if err != nil {
		return RegistrySources{}, err
	}
	plugins := sortedMapKeys(sites.plugins)
	cliRoots := sortedMapKeys(sites.cliRoots)
	return RegistrySources{Plugins: plugins, CLIRoots: cliRoots}, nil
}

// BuildReport computes the repository-wide documentation coverage report for
// root using RegistriesForRoot.
func BuildReport(root string) (Report, error) {
	sources, err := RegistriesForRoot(root)
	if err != nil {
		return Report{}, err
	}
	return BuildReportWithRegistries(root, sources)
}

// BuildReportWithRegistries computes documentation coverage across every
// required subsystem directory, production Go file under internal/, cmd/, and
// pkg/, and every plugin or CLI root named in sources.
func BuildReportWithRegistries(root string, sources RegistrySources) (Report, error) {
	anchored, err := docindex.AnchoredDocumentsByPath(root)
	if err != nil {
		return Report{}, err
	}
	subDirs, err := docindex.RequiredSubsystemDirs(root)
	if err != nil {
		return Report{}, err
	}

	readmeCache := make(map[string]docindex.SubsystemReadme, len(subDirs))
	unitsByDir := make(map[string]*SubsystemReport, len(subDirs))
	report := Report{
		Subsystems:         len(subDirs),
		RegisteredPlugins:  len(sources.Plugins),
		RegisteredCLIRoots: len(sources.CLIRoots),
		Units:              make([]SubsystemReport, 0, len(subDirs)),
	}

	for _, dir := range subDirs {
		unit, err := inspectSubsystemHeader(root, dir, readmeCache)
		if err != nil {
			return Report{}, err
		}
		if unit.Covered {
			report.CoveredSubsystems++
		} else {
			report.UncoveredSubsystems++
		}
		if !unit.HasReadme {
			report.MissingReadme++
		}
		if unit.PrimaryIsCatchAll {
			report.CatchAllPrimaryDoc++
		} else if unit.PrimaryDesignDoc == "" {
			report.MissingPrimaryDoc++
		}
		unitCopy := unit
		unitsByDir[dir] = &unitCopy
	}

	goFiles, err := walkProductionGoFiles(root)
	if err != nil {
		return Report{}, err
	}
	for _, rel := range goFiles {
		cov, err := docindex.CoveringPagesWithCache(root, rel, anchored, readmeCache)
		if err != nil {
			return Report{}, err
		}
		report.Files++
		addFileClassCount(&report, cov.Class)
		if cov.Class == docindex.CoverageClassHardUncovered {
			report.UncoveredFilePaths = append(report.UncoveredFilePaths, rel)
		}
		if unit, ok := unitsByDir[cov.SubsystemDir]; ok {
			unit.Files++
			addUnitFileClassCount(unit, cov.Class)
		}
	}
	slices.Sort(report.UncoveredFilePaths)

	for _, dir := range subDirs {
		report.Units = append(report.Units, *unitsByDir[dir])
	}

	sites, err := scanRegistrationSites(root)
	if err != nil {
		return Report{}, err
	}
	report.Registries, err = evaluateRegistries(root, sources, sites, unitsByDir, anchored, readmeCache)
	if err != nil {
		return Report{}, err
	}
	for _, entry := range report.Registries {
		if !entry.Covered {
			report.UncoveredRegistries++
		}
	}

	return report, nil
}

// BuildUnitReport computes a detailed coverage report for one subsystem
// directory under root.
func BuildUnitReport(root, unitDir string) (SubsystemReport, error) {
	rel, err := normalizeUserPath(root, unitDir)
	if err != nil {
		return SubsystemReport{}, err
	}
	abs := filepath.Join(root, filepath.FromSlash(rel))
	info, statErr := os.Stat(abs)
	if statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return SubsystemReport{}, opererr.New(
				"unit directory "+rel+" does not exist",
				"doc coverage report unit inspects an existing subsystem directory inside the repository",
				"pass a valid directory path to ./le doc coverage report unit <dir>",
			)
		}
		return SubsystemReport{}, fmt.Errorf("inspecting %s: %w", rel, statErr)
	}
	if !info.IsDir() {
		return SubsystemReport{}, opererr.New(
			"unit path "+rel+" is a file, not a directory",
			"doc coverage report unit inspects a subsystem directory; use path for a single file",
			"./le doc coverage path "+rel,
		)
	}

	anchored, err := docindex.AnchoredDocumentsByPath(root)
	if err != nil {
		return SubsystemReport{}, err
	}
	readmeCache := make(map[string]docindex.SubsystemReadme)

	targetDir := rel
	if _, subDir, _ := docindex.FindSubsystemReadme(root, rel); subDir != "" {
		targetDir = subDir
	}
	unit, err := inspectSubsystemHeader(root, targetDir, readmeCache)
	if err != nil {
		return SubsystemReport{}, err
	}
	unit.Dir = rel

	files, err := walkGoFilesUnder(root, rel)
	if err != nil {
		return SubsystemReport{}, err
	}
	for _, fileRel := range files {
		cov, err := docindex.CoveringPagesWithCache(root, fileRel, anchored, readmeCache)
		if err != nil {
			return SubsystemReport{}, err
		}
		unit.Files++
		addUnitFileClassCount(&unit, cov.Class)
		unit.FileDetails = append(unit.FileDetails, cov)
	}
	return unit, nil
}

// InspectPath resolves required and advisory pages for relPath under root and
// reports whether the current agent context has recorded reads of each page.
func InspectPath(root, relPath string) (PathReport, error) {
	rel, err := normalizeUserPath(root, relPath)
	if err != nil {
		return PathReport{}, err
	}
	cov, err := docindex.CoveringPages(root, rel)
	if err != nil {
		return PathReport{}, err
	}

	ctx, known := loadReadContext(root)
	requiredSet := make(map[string]bool, len(cov.RequiredPages))
	required := make([]PageReadStatus, 0, len(cov.RequiredPages))
	for _, page := range cov.RequiredPages {
		requiredSet[page] = true
		required = append(required, PageReadStatus{
			Page: page,
			Read: ctx.status(page, known),
		})
	}
	advisory := make([]PageReadStatus, 0, len(cov.AnchorPages))
	for _, page := range cov.AnchorPages {
		if requiredSet[page] {
			continue
		}
		advisory = append(advisory, PageReadStatus{
			Page: page,
			Read: ctx.status(page, known),
		})
	}
	return PathReport{
		Coverage:       cov,
		Required:       required,
		Advisory:       advisory,
		ReadStateKnown: known,
	}, nil
}

type storeLedger struct {
	store readrecord.Store
	pages map[string]bool
}

type readContext struct {
	ledgers     []storeLedger
	fingerprint string
}

func (c readContext) status(page string, known bool) string {
	if !known {
		return readStatusUnknown
	}
	for _, sl := range c.ledgers {
		key := sl.store.Key(page)
		if sl.pages[key] {
			return readStatusYes
		}
		marker := readrecord.WholeReadMarker(sl.store.Dir, key, c.fingerprint)
		if _, err := os.Stat(marker); err == nil {
			return readStatusYes
		}
	}
	return readStatusNo
}

func loadReadContext(root string) (readContext, bool) {
	// refuse-by-default: guards InspectPath -- when no session identity is
	// active (e.g. a bare human terminal run) or a ledger cannot be read, read
	// status reports "unknown" rather than guessing "no" or minting a session
	// file.
	sessionID, err := lepath.KnownSessionID(root)
	if err != nil {
		return readContext{}, false
	}
	if sessionID == "" {
		return readContext{}, false
	}
	agent, err := lepath.Agent()
	if err != nil {
		return readContext{}, false
	}
	fp, err := lepath.AgentFingerprint(sessionID, agent)
	if err != nil {
		return readContext{}, false
	}

	stores := readrecord.Stores(root)
	ledgers := make([]storeLedger, 0, len(stores))
	for _, store := range stores {
		ledgerPath := readrecord.DocLedgerPath(store.Dir, fp)
		pages, readErr := readrecord.ReadDocLedger(ledgerPath)
		if readErr != nil {
			return readContext{}, false
		}
		ledgers = append(ledgers, storeLedger{
			store: store,
			pages: pages,
		})
	}
	return readContext{
		ledgers:     ledgers,
		fingerprint: fp,
	}, true
}

func inspectSubsystemHeader(
	root, dir string,
	cache map[string]docindex.SubsystemReadme,
) (SubsystemReport, error) {
	readmeRel := dir + "/README.md"
	unit := SubsystemReport{
		Dir:        dir,
		ReadmePath: readmeRel,
		Class:      docindex.CoverageClassMissingReadme,
	}
	abs := filepath.Join(root, filepath.FromSlash(readmeRel))
	info, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return unit, nil
		}
		return SubsystemReport{}, fmt.Errorf("inspecting %s: %w", readmeRel, err)
	}
	if info.IsDir() {
		return unit, nil
	}

	unit.HasReadme = true
	parsed, ok := cache[readmeRel]
	if !ok {
		parsed, err = docindex.ParseSubsystemReadme(root, readmeRel)
		if err != nil {
			return SubsystemReport{}, err
		}
		cache[readmeRel] = parsed
	}

	unit.ReadmeValid = parsed.Valid()
	unit.PrimaryDesignDoc = parsed.PrimaryDesignDoc
	unit.PrimaryIsCatchAll = parsed.PrimaryIsCatchAll
	unit.ReadmeProblems = parsed.Problems
	unit.Covered = parsed.Valid()
	switch {
	case unit.Covered:
		unit.Class = docindex.CoverageClassCovered
	case unit.PrimaryIsCatchAll:
		unit.Class = docindex.CoverageClassCoreDesignOnly
	default:
		unit.Class = docindex.CoverageClassMissingReadme
	}
	return unit, nil
}

func addFileClassCount(report *Report, class string) {
	switch class {
	case docindex.CoverageClassCovered:
		report.CoveredFiles++
	case docindex.CoverageClassNominal:
		report.NominalFiles++
	case docindex.CoverageClassCoreDesignOnly:
		report.CoreDesignOnlyFiles++
	case docindex.CoverageClassHardUncovered:
		report.HardUncoveredFiles++
	case docindex.CoverageClassMissingReadme:
		report.MissingReadmeFiles++
	}
}

func addUnitFileClassCount(unit *SubsystemReport, class string) {
	switch class {
	case docindex.CoverageClassCovered:
		unit.CoveredFiles++
	case docindex.CoverageClassNominal:
		unit.NominalFiles++
	case docindex.CoverageClassCoreDesignOnly:
		unit.CoreDesignOnly++
	case docindex.CoverageClassHardUncovered:
		unit.HardUncovered++
	case docindex.CoverageClassMissingReadme:
		unit.MissingReadmeFiles++
	}
}

type registrationSites struct {
	plugins  map[string]string
	cliRoots map[string]string
}

type fileImportMap struct {
	byAlias        map[string]string
	unnamed        []string
	pluginRegAlias string
	cmdRegAlias    string
}

type constBinding struct {
	expr    ast.Expr
	imports fileImportMap
}

type dirConstIndex struct {
	pkgName  string
	bindings map[string]constBinding
}

type registrationScanner struct {
	root       string
	modulePath string
	fset       *token.FileSet
	dirs       map[string]*dirConstIndex
	sites      registrationSites
}

func scanRegistrationSites(root string) (registrationSites, error) {
	modulePath, err := readModulePath(root)
	if err != nil {
		return registrationSites{}, err
	}
	scanner := &registrationScanner{
		root:       root,
		modulePath: modulePath,
		fset:       token.NewFileSet(),
		dirs:       make(map[string]*dirConstIndex),
		sites: registrationSites{
			plugins:  make(map[string]string),
			cliRoots: make(map[string]string),
		},
	}
	for _, top := range codeWalkRoots {
		base := filepath.Join(root, top)
		if _, statErr := os.Stat(base); errors.Is(statErr, os.ErrNotExist) {
			continue
		}
		walkErr := filepath.WalkDir(base, func(abs string, entry os.DirEntry, dirErr error) error {
			if dirErr != nil {
				return dirErr
			}
			rel, relErr := filepath.Rel(root, abs)
			if relErr != nil {
				return relErr
			}
			relSlash := filepath.ToSlash(rel)
			if entry.IsDir() {
				if isSkippedRegistrationDir(top, relSlash) {
					return filepath.SkipDir
				}
				return nil
			}
			name := entry.Name()
			if !strings.HasSuffix(name, goFileSuffix) {
				return nil
			}
			if strings.HasSuffix(name, testFileSuffix) {
				return nil
			}
			return scanner.parseRegistrationFile(abs, relSlash)
		})
		if walkErr != nil {
			return registrationSites{}, fmt.Errorf("scanning registration sites under %s: %w", top, walkErr)
		}
	}
	return scanner.sites, nil
}

func isSkippedRegistrationDir(top, relSlash string) bool {
	if relSlash != top && docindex.SkipsDir(relSlash) {
		return true
	}
	if relSlash == "internal/test" {
		return true
	}
	return relSlash == "internal/le"
}

func (s *registrationScanner) parseRegistrationFile(abs, rel string) error {
	raw, err := os.ReadFile(abs) //nolint:gosec // repository source file walked under root
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("reading %s: %w", rel, err)
	}
	if !bytes.Contains(raw, pluginRegistryMarker) && !bytes.Contains(raw, registerRootMarker) {
		return nil
	}
	parsed, err := parser.ParseFile(s.fset, abs, raw, 0)
	if err != nil {
		return fmt.Errorf("parsing %s: %w", rel, err)
	}
	imports := collectFileImports(parsed, s.modulePath)
	if imports.pluginRegAlias == "" && imports.cmdRegAlias == "" {
		return nil
	}

	absDir := filepath.Dir(abs)
	fileBindings := collectTopLevelBindings(parsed, imports)
	for _, decl := range parsed.Decls {
		var localBindings map[string]constBinding
		var inspectRoot ast.Node = decl
		if fn, ok := decl.(*ast.FuncDecl); ok {
			if fn.Body == nil {
				continue
			}
			localBindings = collectLocalBindings(fn.Body, imports)
			inspectRoot = fn.Body
		}
		if err := s.inspectRegistrationNode(inspectRoot, rel, absDir, imports, localBindings, fileBindings); err != nil {
			return err
		}
	}
	return nil
}

func (s *registrationScanner) inspectRegistrationNode(
	node ast.Node,
	rel, absDir string,
	imports fileImportMap,
	localBindings, fileBindings map[string]constBinding,
) error {
	var inspectErr error
	ast.Inspect(node, func(n ast.Node) bool {
		if inspectErr != nil {
			return false
		}
		if imports.pluginRegAlias != "" {
			if lit, ok := n.(*ast.CompositeLit); ok {
				if isSelectorType(lit.Type, imports.pluginRegAlias, "Registration") {
					nameExpr := structFieldExpr(lit, "Name")
					if nameExpr != nil {
						name, resolved, err := s.resolveStringExpr(nameExpr, absDir, imports, localBindings, fileBindings, 0)
						if err != nil {
							inspectErr = err
							return false
						}
						if resolved && name != "" {
							s.sites.plugins[name] = rel
						}
					}
				}
			}
		}
		if imports.cmdRegAlias != "" {
			if call, ok := n.(*ast.CallExpr); ok {
				if isRootRegisterCall(call.Fun, imports.cmdRegAlias) && len(call.Args) > 0 {
					name, resolved, err := s.resolveStringExpr(call.Args[0], absDir, imports, localBindings, fileBindings, 0)
					if err != nil {
						inspectErr = err
						return false
					}
					if resolved && name != "" && name != "le" {
						s.sites.cliRoots[name] = rel
					}
				}
			}
		}
		return true
	})
	return inspectErr
}

// resolveStringExpr evaluates a static string expression (literal, string
// concatenation, same-file or sibling-file constant, or imported local-module
// constant). Bounded recursion: depth is capped at constResolveDepthMax.
func (s *registrationScanner) resolveStringExpr(
	expr ast.Expr,
	absDir string,
	imports fileImportMap,
	localBindings, fileBindings map[string]constBinding,
	depth int,
) (string, bool, error) {
	if depth >= constResolveDepthMax {
		return "", false, nil
	}
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false, nil
		}
		val, err := strconv.Unquote(e.Value)
		if err != nil {
			return "", false, fmt.Errorf("unquoting string literal %s: %w", e.Value, err)
		}
		return val, true, nil
	case *ast.ParenExpr:
		return s.resolveStringExpr(e.X, absDir, imports, localBindings, fileBindings, depth+1)
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false, nil
		}
		left, leftOK, err := s.resolveStringExpr(e.X, absDir, imports, localBindings, fileBindings, depth+1)
		if err != nil {
			return "", false, err
		}
		if !leftOK {
			return "", false, nil
		}
		right, rightOK, err := s.resolveStringExpr(e.Y, absDir, imports, localBindings, fileBindings, depth+1)
		if err != nil {
			return "", false, err
		}
		if !rightOK {
			return "", false, nil
		}
		return left + right, true, nil
	case *ast.Ident:
		return s.resolveIdent(e.Name, absDir, localBindings, fileBindings, depth)
	case *ast.SelectorExpr:
		return s.resolveSelector(e, imports, depth)
	// refuse-by-default: guards scanRegistrationSites -- non-static AST expressions do not resolve statically; callers check resolved before recording.
	default:
		return "", false, nil
	}
}

func (s *registrationScanner) resolveIdent(
	name, absDir string,
	localBindings, fileBindings map[string]constBinding,
	depth int,
) (string, bool, error) {
	if binding, ok := localBindings[name]; ok {
		val, resolved, err := s.resolveStringExpr(binding.expr, absDir, binding.imports, localBindings, fileBindings, depth+1)
		if err != nil {
			return "", false, err
		}
		if resolved {
			return val, true, nil
		}
	}
	if binding, ok := fileBindings[name]; ok {
		return s.resolveStringExpr(binding.expr, absDir, binding.imports, nil, fileBindings, depth+1)
	}
	idx, err := s.loadDir(absDir)
	if err != nil {
		return "", false, err
	}
	binding, ok := idx.bindings[name]
	if !ok {
		return "", false, nil
	}
	return s.resolveStringExpr(binding.expr, absDir, binding.imports, nil, nil, depth+1)
}

func (s *registrationScanner) resolveSelector(
	sel *ast.SelectorExpr,
	imports fileImportMap,
	depth int,
) (string, bool, error) {
	pkgIdent, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", false, nil
	}
	targetDir, found, err := s.resolveImportedPkgDir(imports, pkgIdent.Name)
	if err != nil {
		return "", false, err
	}
	if !found {
		return "", false, nil
	}
	idx, err := s.loadDir(targetDir)
	if err != nil {
		return "", false, err
	}
	binding, ok := idx.bindings[sel.Sel.Name]
	if !ok {
		return "", false, nil
	}
	return s.resolveStringExpr(binding.expr, targetDir, binding.imports, nil, nil, depth+1)
}

func (s *registrationScanner) resolveImportedPkgDir(imports fileImportMap, pkgIdent string) (string, bool, error) {
	if impPath, ok := imports.byAlias[pkgIdent]; ok {
		if dir, matched := s.resolveImportDir(impPath); matched {
			return dir, true, nil
		}
	}
	for _, impPath := range imports.unnamed {
		dir, matched := s.resolveImportDir(impPath)
		if !matched {
			continue
		}
		idx, err := s.loadDir(dir)
		if err != nil {
			return "", false, err
		}
		if idx.pkgName == pkgIdent {
			return dir, true, nil
		}
	}
	return "", false, nil
}

func (s *registrationScanner) resolveImportDir(impPath string) (string, bool) {
	rel, ok := strings.CutPrefix(impPath, s.modulePath+"/")
	if !ok {
		return "", false
	}
	if rel == "" {
		return "", false
	}
	clean := path.Clean(rel)
	if clean == "." {
		return "", false
	}
	if clean == ".." {
		return "", false
	}
	if strings.HasPrefix(clean, "../") {
		return "", false
	}
	if path.IsAbs(clean) {
		return "", false
	}
	abs := filepath.Join(s.root, filepath.FromSlash(clean))
	info, err := os.Stat(abs)
	if err != nil {
		return "", false
	}
	if !info.IsDir() {
		return "", false
	}
	return abs, true
}

func (s *registrationScanner) loadDir(absDir string) (*dirConstIndex, error) {
	if cached, ok := s.dirs[absDir]; ok {
		return cached, nil
	}
	idx := &dirConstIndex{
		bindings: make(map[string]constBinding),
	}
	entries, err := os.ReadDir(absDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.dirs[absDir] = idx
			return idx, nil
		}
		return nil, fmt.Errorf("reading package directory %s: %w", absDir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, goFileSuffix) {
			continue
		}
		if strings.HasSuffix(name, testFileSuffix) {
			continue
		}
		filePath := filepath.Join(absDir, name)
		raw, readErr := os.ReadFile(filePath) //nolint:gosec // repository source file under root
		if readErr != nil {
			if errors.Is(readErr, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("reading %s: %w", filePath, readErr)
		}
		parsed, parseErr := parser.ParseFile(s.fset, filePath, raw, 0)
		if parseErr != nil {
			return nil, fmt.Errorf("parsing %s: %w", filePath, parseErr)
		}
		if idx.pkgName == "" {
			idx.pkgName = parsed.Name.Name
		}
		imports := collectFileImports(parsed, s.modulePath)
		addTopLevelBindings(parsed, imports, idx.bindings)
	}
	s.dirs[absDir] = idx
	return idx, nil
}

func readModulePath(root string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(root, "go.mod")) //nolint:gosec // repository go.mod under root
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return defaultModulePath, nil
		}
		return "", fmt.Errorf("reading go.mod: %w", err)
	}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		if fields[0] != "module" {
			continue
		}
		return strings.Trim(fields[1], `"`), nil
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("scanning go.mod: %w", err)
	}
	return defaultModulePath, nil
}

func collectFileImports(file *ast.File, modulePath string) fileImportMap {
	imports := fileImportMap{
		byAlias: make(map[string]string, len(file.Imports)),
	}
	pluginTarget := modulePath + pluginRegistryImportSuffix
	cmdTarget := modulePath + cmdRegistryImportSuffix
	for _, imp := range file.Imports {
		impPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		alias := path.Base(impPath)
		if imp.Name != nil {
			if imp.Name.Name == "_" {
				continue
			}
			if imp.Name.Name == "." {
				continue
			}
			alias = imp.Name.Name
		} else {
			imports.unnamed = append(imports.unnamed, impPath)
		}
		imports.byAlias[alias] = impPath
		if impPath == pluginTarget || strings.HasSuffix(impPath, pluginRegistryImportSuffix) {
			imports.pluginRegAlias = alias
		}
		if impPath == cmdTarget || strings.HasSuffix(impPath, cmdRegistryImportSuffix) {
			imports.cmdRegAlias = alias
		}
	}
	return imports
}

func collectTopLevelBindings(file *ast.File, imports fileImportMap) map[string]constBinding {
	out := make(map[string]constBinding)
	addTopLevelBindings(file, imports, out)
	return out
}

func addTopLevelBindings(file *ast.File, imports fileImportMap, out map[string]constBinding) {
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		if gen.Tok != token.CONST && gen.Tok != token.VAR {
			continue
		}
		addGenDeclBindings(gen, imports, out)
	}
}

func collectLocalBindings(body *ast.BlockStmt, imports fileImportMap) map[string]constBinding {
	out := make(map[string]constBinding)
	ast.Inspect(body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.GenDecl:
			if node.Tok == token.CONST || node.Tok == token.VAR {
				addGenDeclBindings(node, imports, out)
			}
		case *ast.AssignStmt:
			if node.Tok == token.DEFINE && len(node.Lhs) == len(node.Rhs) {
				for i, lhs := range node.Lhs {
					ident, ok := lhs.(*ast.Ident)
					if !ok {
						continue
					}
					if _, exists := out[ident.Name]; !exists {
						out[ident.Name] = constBinding{expr: node.Rhs[i], imports: imports}
					}
				}
			}
		}
		return true
	})
	return out
}

func addGenDeclBindings(gen *ast.GenDecl, imports fileImportMap, out map[string]constBinding) {
	for _, spec := range gen.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for i, name := range vs.Names {
			if i >= len(vs.Values) {
				break
			}
			if name.Name == "_" {
				continue
			}
			out[name.Name] = constBinding{expr: vs.Values[i], imports: imports}
		}
	}
}

func isSelectorType(expr ast.Expr, pkgAlias, typeName string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return ident.Name == pkgAlias && sel.Sel.Name == typeName
}

func isRootRegisterCall(expr ast.Expr, pkgAlias string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	if ident.Name != pkgAlias {
		return false
	}
	switch sel.Sel.Name {
	case "RegisterRoot", "RegisterRootHandler", "MustRegisterRootHandler":
		return true
	default:
		return false
	}
}

func structFieldExpr(lit *ast.CompositeLit, fieldName string) ast.Expr {
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		if key.Name == fieldName {
			return kv.Value
		}
	}
	return nil
}

func evaluateRegistries(
	root string,
	sources RegistrySources,
	sites registrationSites,
	unitsByDir map[string]*SubsystemReport,
	anchored map[string][]string,
	readmeCache map[string]docindex.SubsystemReadme,
) ([]RegistryEntry, error) {
	entries := make([]RegistryEntry, 0, len(sources.Plugins)+len(sources.CLIRoots))

	for _, name := range sources.Plugins {
		entry, err := resolveRegistryEntry(root, registryKindPlugin, name, sites.plugins[name], unitsByDir, anchored, readmeCache)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	for _, name := range sources.CLIRoots {
		entry, err := resolveRegistryEntry(root, registryKindCLIRoot, name, sites.cliRoots[name], unitsByDir, anchored, readmeCache)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func resolveRegistryEntry(
	root, kind, name, sourceFile string,
	unitsByDir map[string]*SubsystemReport,
	anchored map[string][]string,
	readmeCache map[string]docindex.SubsystemReadme,
) (RegistryEntry, error) {
	entry := RegistryEntry{Kind: kind, Name: name}

	if sourceFile != "" {
		if _, subDir, _ := docindex.FindSubsystemReadme(root, sourceFile); subDir != "" {
			entry.SubsystemDir = subDir
			if unit, ok := unitsByDir[subDir]; ok {
				entry.Covered = unit.Covered
			}
			return entry, nil
		}
		dir := path.Dir(sourceFile)
		entry.SubsystemDir = dir
		cov, err := docindex.CoveringPagesWithCache(root, dir, anchored, readmeCache)
		if err != nil {
			return RegistryEntry{}, err
		}
		entry.Covered = cov.Covered
		return entry, nil
	}

	if subDir := matchSubsystemByName(name, unitsByDir); subDir != "" {
		entry.SubsystemDir = subDir
		entry.Covered = unitsByDir[subDir].Covered
		return entry, nil
	}
	return entry, nil
}

func matchSubsystemByName(name string, unitsByDir map[string]*SubsystemReport) string {
	candidates := []string{
		"internal/plugins/" + name,
		"internal/component/" + name,
		"internal/component/bgp/plugins/" + name,
		"internal/plugins/" + name + "-cmd",
	}
	if trimmed, ok := strings.CutPrefix(name, "bgp-"); ok {
		candidates = append(candidates,
			"internal/component/bgp/plugins/"+trimmed,
			"internal/component/bgp/plugins/"+strings.ReplaceAll(trimmed, "-", "_"),
		)
	}
	for _, cand := range candidates {
		if _, ok := unitsByDir[cand]; ok {
			return cand
		}
	}
	return ""
}

func walkProductionGoFiles(root string) ([]string, error) {
	var files []string
	for _, top := range codeWalkRoots {
		topFiles, err := walkGoFilesUnder(root, top)
		if err != nil {
			return nil, err
		}
		files = append(files, topFiles...)
	}
	slices.Sort(files)
	return files, nil
}

func walkGoFilesUnder(root, relRoot string) ([]string, error) {
	base := filepath.Join(root, filepath.FromSlash(relRoot))
	if _, err := os.Stat(base); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var files []string
	err := filepath.WalkDir(base, func(abs string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, relErr := filepath.Rel(root, abs)
		if relErr != nil {
			return relErr
		}
		relSlash := filepath.ToSlash(rel)
		if entry.IsDir() {
			if relSlash != relRoot && docindex.SkipsDir(relSlash) {
				return filepath.SkipDir
			}
			return nil
		}
		name := entry.Name()
		if !strings.HasSuffix(name, goFileSuffix) {
			return nil
		}
		if strings.HasSuffix(name, testFileSuffix) {
			return nil
		}
		if isExemptFile(name) {
			return nil
		}
		gen, genErr := hasCodeGeneratedHeader(abs)
		if genErr != nil {
			return genErr
		}
		if gen {
			return nil
		}
		files = append(files, relSlash)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walking %s: %w", relRoot, err)
	}
	slices.Sort(files)
	return files, nil
}

func isExemptFile(name string) bool {
	switch name {
	case "register.go", "embed.go", "doc.go", "all.go":
		return true
	}
	return strings.HasSuffix(name, "_gen.go")
}

func hasCodeGeneratedHeader(abs string) (bool, error) {
	file, err := os.Open(abs) //nolint:gosec // repository source file walked under root
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	defer file.Close() //nolint:errcheck // read-only header check

	line, err := bufio.NewReader(file).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	return strings.Contains(line, "Code generated"), nil
}

func normalizeUserPath(root, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", opererr.New(
			"path argument is empty",
			"doc coverage requires a repository-relative path",
			"pass a path inside the repository, such as ./le doc coverage path internal/component/firewall/README.md",
		)
	}
	candidate := trimmed
	if filepath.IsAbs(candidate) {
		rel, err := filepath.Rel(root, candidate)
		if err != nil {
			return "", opererr.Wrap(err,
				"path "+trimmed+" lies outside the repository",
				"doc coverage inspects files inside the checkout root",
				"pass a repository-relative path",
			)
		}
		candidate = rel
	}
	cleaned := path.Clean(filepath.ToSlash(candidate))
	outsideErr := opererr.New(
		"path "+trimmed+" lies outside the repository root",
		"doc coverage inspects only files inside the checkout root",
		"pass a repository-relative path inside the checkout",
	)
	if cleaned == "." {
		return "", outsideErr
	}
	if cleaned == ".." {
		return "", outsideErr
	}
	if strings.HasPrefix(cleaned, "../") {
		return "", outsideErr
	}
	if path.IsAbs(cleaned) {
		return "", outsideErr
	}
	return cleaned, nil
}

func sortedMapKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
