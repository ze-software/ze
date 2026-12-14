// Design: docs/contributing/spec-workflow.md -- governing standard derivation and lineage expansion
// Related: standards.go -- path validation, stem extraction, and disk path resolution
//
// derive.go derives governing standards for a set of repository files and
// subsystem README references by scanning eligible test carriers for
// `RFC requirement:` tags, merging normative standards/ paths from READMEs,
// and expanding RFC stems transitively through internal/le/rfc/graph.
package standards

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/rfc/graph"
)

// Relation values describing how a governing standard entered the derived set.
const (
	RelationDirect    = "direct"
	RelationUpdates   = "updates"
	RelationObsoletes = "obsoletes"
)

const (
	tagMarker          = "RFC requirement:"
	tagPunct           = ".,;:"
	rfcNumberDigitsMax = 5
	draftPrefix        = "test/draft/"
	devToolsPrefix     = "internal/le/"
	interoplabPrefix   = "internal/le/interoplab/"
)

var (
	goTagRE      = regexp.MustCompile(`^\s*//\s*RFC requirement:\s*(.*)$`)
	ciTagRE      = regexp.MustCompile(`^#\s*RFC requirement:\s*(.*)$`)
	terminatorRE = regexp.MustCompile(`terminator=([A-Za-z0-9_]+)`)
	rfcRIDRE     = regexp.MustCompile(`^RFC(\d+)-`)
)

// GoverningStandard is one normative standard derived for a subsystem or set
// of files, with its resolved summary/full-text paths and provenance.
type GoverningStandard struct {
	Publisher   string   `json:"publisher"`
	Stem        string   `json:"stem"`
	Summary     string   `json:"summary,omitempty"`
	FullText    string   `json:"full-text,omitempty"`
	Relation    string   `json:"relation"`
	DerivedFrom []string `json:"derived-from"`
}

type carrierKind uint8

const (
	carrierNone carrierKind = iota
	carrierGo
	carrierCI
)

type standardKey struct {
	publisher string
	stem      string
}

type knownStem struct {
	publisher string
	stem      string
	prefix    string
}

// DeriveForFiles derives every governing standard for files and readmePaths
// under root, expanding RFC-publisher stems transitively through g when g is
// non-nil. Only eligible test carriers (*_test.go, .ci, .et, and
// internal/le/interoplab/*.go outside test/draft/, non-interoplab
// internal/le/, testdata/, vendor/, and .git/) are scanned for
// `RFC requirement:` tags. Results are deduplicated (direct beating lineage
// for Relation while merging DerivedFrom) and sorted deterministically.
func DeriveForFiles(root string, files, readmePaths []string, g *graph.Graph) ([]GoverningStandard, error) {
	catalog, err := loadKnownStems(root, g)
	if err != nil {
		return nil, err
	}
	collected := map[standardKey]*GoverningStandard{}
	addStandard := func(publisher, stem, relation, provenance string) {
		key := standardKey{publisher: publisher, stem: stem}
		existing, exists := collected[key]
		if !exists {
			collected[key] = &GoverningStandard{
				Publisher:   publisher,
				Stem:        stem,
				Relation:    relation,
				DerivedFrom: []string{provenance},
			}
			return
		}
		if relationRank(relation) < relationRank(existing.Relation) {
			existing.Relation = relation
		}
		if !slices.Contains(existing.DerivedFrom, provenance) {
			existing.DerivedFrom = append(existing.DerivedFrom, provenance)
		}
	}

	var tb textbuf.Buffer
	for _, file := range files {
		rel := filepath.ToSlash(file)
		kind := carrierKindFor(rel)
		if kind == carrierNone {
			continue
		}
		if !isCleanRelPath(rel) {
			return nil, fmt.Errorf("standards: invalid carrier path %q", file)
		}
		rids, err := scanCarrierRIDs(root, rel, kind)
		if err != nil {
			return nil, err
		}
		provenance := tb.Reset().Str("RFC requirement: tag in ").Str(rel).String()
		for _, rid := range rids {
			pub, stem, matched := resolveRIDStem(rid, catalog)
			if !matched {
				continue
			}
			addStandard(pub, stem, RelationDirect, provenance)
		}
	}

	for _, readmePath := range readmePaths {
		rel := filepath.ToSlash(readmePath)
		if pub, stem, ok := ContractStem(rel); ok {
			provenance := tb.Reset().Str("README reference ").Str(rel).String()
			addStandard(pub, stem, RelationDirect, provenance)
			continue
		}
		if pub, stem, ok := FullTextStem(rel); ok {
			provenance := tb.Reset().Str("README reference ").Str(rel).String()
			addStandard(pub, stem, RelationDirect, provenance)
		}
	}

	if g != nil {
		var directRFCs []string
		for key := range collected {
			if key.publisher == publisherRFC {
				directRFCs = append(directRFCs, key.stem)
			}
		}
		slices.Sort(directRFCs)
		for _, stem := range directRFCs {
			for _, edge := range g.Lineage(stem) {
				relKind, isLineage := edgeRelation(edge.Kind)
				if !isLineage {
					continue
				}
				provenance := tb.Reset().Str(edge.Kind.String()).Byte(' ').Str(edge.To).String()
				addStandard(publisherRFC, edge.From, relKind, provenance)
			}
		}
	}

	out := make([]GoverningStandard, 0, len(collected))
	for _, item := range collected {
		summary, fullText := ResolvePaths(root, item.Publisher, item.Stem)
		item.Summary = summary
		item.FullText = fullText
		slices.Sort(item.DerivedFrom)
		out = append(out, *item)
	}
	slices.SortFunc(out, compareGoverningStandards)
	return out, nil
}

func edgeRelation(kind graph.Kind) (string, bool) {
	switch kind {
	case graph.KindUpdates:
		return RelationUpdates, true
	case graph.KindObsoletes:
		return RelationObsoletes, true
	case graph.KindUnspecified, graph.KindBuildsOn:
		return "", false
	}
	return "", false
}

func relationRank(relation string) int {
	switch relation {
	case RelationDirect:
		return 0
	case RelationObsoletes:
		return 1
	case RelationUpdates:
		return 2
	default:
		return 3
	}
}

func compareGoverningStandards(a, b GoverningStandard) int {
	if ra, rb := relationRank(a.Relation), relationRank(b.Relation); ra != rb {
		return ra - rb
	}
	if c := strings.Compare(a.Publisher, b.Publisher); c != 0 {
		return c
	}
	return strings.Compare(a.Stem, b.Stem)
}

func carrierKindFor(rel string) carrierKind {
	if hasExcludedSegment(rel) {
		return carrierNone
	}
	if strings.HasPrefix(rel, draftPrefix) {
		return carrierNone
	}
	if strings.HasPrefix(rel, devToolsPrefix) {
		if !strings.HasPrefix(rel, interoplabPrefix) {
			return carrierNone
		}
		if strings.HasSuffix(rel, ".go") {
			return carrierGo
		}
		return carrierNone
	}
	if strings.HasSuffix(rel, "_test.go") {
		return carrierGo
	}
	if strings.HasSuffix(rel, ".ci") {
		return carrierCI
	}
	if strings.HasSuffix(rel, ".et") {
		return carrierCI
	}
	return carrierNone
}

func hasExcludedSegment(rel string) bool {
	for segment := range strings.SplitSeq(rel, "/") {
		switch segment {
		case ".git", "vendor", "testdata":
			return true
		}
	}
	return false
}

func scanCarrierRIDs(root, rel string, kind carrierKind) ([]string, error) {
	fullPath := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Stat(fullPath)
	// refuse-by-default: guards DeriveForFiles -- planned files not yet created on disk carry no tags
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("standards: stat %s: %w", rel, err)
	}
	if !info.Mode().IsRegular() {
		return nil, nil
	}
	inside, err := pathInsideRoot(root, fullPath)
	if err != nil {
		return nil, fmt.Errorf("standards: resolve %s: %w", rel, err)
	}
	if !inside {
		return nil, fmt.Errorf("standards: %s resolves outside checkout root", rel)
	}
	raw, err := os.ReadFile(fullPath) //nolint:gosec // clean checkout-relative carrier confined inside root
	if err != nil {
		return nil, fmt.Errorf("standards: read %s: %w", rel, err)
	}
	src := string(raw)
	if !strings.Contains(src, tagMarker) {
		return nil, nil
	}
	switch kind {
	case carrierGo:
		return extractGoRIDs(src), nil
	case carrierCI:
		return extractCIRIDs(src), nil
	case carrierNone:
		return nil, nil
	default:
		panic("BUG: standards: unexpected carrier kind")
	}
}

func extractGoRIDs(src string) []string {
	var rids []string
	for line := range strings.SplitSeq(src, "\n") {
		found := goTagRE.FindStringSubmatch(line)
		if found == nil {
			continue
		}
		if rid, ok := firstRIDToken(found[1]); ok {
			rids = append(rids, rid)
		}
	}
	return rids
}

func extractCIRIDs(src string) []string {
	var rids []string
	terminator := ""
	for line := range strings.SplitSeq(src, "\n") {
		if terminator != "" {
			if strings.TrimSpace(line) == terminator {
				terminator = ""
			}
			continue
		}
		stripped := strings.TrimSpace(line)
		if found := ciTagRE.FindStringSubmatch(stripped); found != nil {
			if rid, ok := firstRIDToken(found[1]); ok {
				rids = append(rids, rid)
			}
			continue
		}
		if strings.HasPrefix(stripped, "#") {
			continue
		}
		if found := terminatorRE.FindStringSubmatch(stripped); found != nil {
			terminator = found[1]
		}
	}
	return rids
}

func firstRIDToken(rest string) (string, bool) {
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return "", false
	}
	rid := strings.TrimRight(fields[0], tagPunct)
	if rid == "" {
		return "", false
	}
	return rid, true
}

func loadKnownStems(root string, g *graph.Graph) ([]knownStem, error) {
	seen := map[standardKey]bool{}
	var out []knownStem
	add := func(publisher, stem string) {
		if stem == "" {
			return
		}
		key := standardKey{publisher: publisher, stem: stem}
		if seen[key] {
			return
		}
		seen[key] = true
		var tb textbuf.Buffer
		prefix := tb.Str(RequirementPrefix(stem)).Byte('-').String()
		out = append(out, knownStem{publisher: publisher, stem: stem, prefix: prefix})
	}

	if g != nil {
		for _, stem := range g.Nodes() {
			add(publisherRFC, stem)
		}
	}
	if root == "" {
		sortKnownStems(out)
		return out, nil
	}

	rfcDirs := []struct {
		dir    string
		suffix string
	}{
		{filepath.Join(root, standardsDir, publisherRFC, dirShort), markdownSuffix},
		{filepath.Join(root, standardsDir, publisherRFC, dirFull), textSuffix},
		{filepath.Join(root, standardsDir, publisherRFC, dirDrafts), textSuffix},
	}
	for _, spec := range rfcDirs {
		stems, err := readDirStems(spec.dir, spec.suffix)
		if err != nil {
			return nil, err
		}
		for _, stem := range stems {
			add(publisherRFC, stem)
		}
	}

	publishersDir := filepath.Join(root, standardsDir)
	pubEntries, err := os.ReadDir(publishersDir)
	// refuse-by-default: guards DeriveForFiles -- an absent standards/ directory contributes no publisher stems
	if errors.Is(err, fs.ErrNotExist) {
		sortKnownStems(out)
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("standards: read %s: %w", standardsDir, err)
	}
	for _, entry := range pubEntries {
		if !entry.IsDir() {
			continue
		}
		pub := entry.Name()
		if pub == publisherRFC {
			continue
		}
		if pub == publisherReference {
			continue
		}
		shortStems, err := readDirStems(filepath.Join(publishersDir, pub, dirShort), markdownSuffix)
		if err != nil {
			return nil, err
		}
		for _, stem := range shortStems {
			add(pub, stem)
		}
		fullStems, err := readDirStems(filepath.Join(publishersDir, pub, dirFull), textSuffix)
		if err != nil {
			return nil, err
		}
		for _, stem := range fullStems {
			add(pub, stem)
		}
	}

	sortKnownStems(out)
	return out, nil
}

func readDirStems(dir, suffix string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	// refuse-by-default: guards loadKnownStems -- an absent publisher or short/full directory contributes no stems
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("standards: read %s: %w", dir, err)
	}
	var stems []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		stem, matched := strings.CutSuffix(entry.Name(), suffix)
		if !matched {
			continue
		}
		if stem == "" {
			continue
		}
		stems = append(stems, stem)
	}
	return stems, nil
}

func sortKnownStems(stems []knownStem) {
	slices.SortFunc(stems, func(a, b knownStem) int {
		if len(a.prefix) != len(b.prefix) {
			return len(b.prefix) - len(a.prefix)
		}
		if a.publisher != b.publisher {
			if a.publisher == publisherRFC {
				return -1
			}
			if b.publisher == publisherRFC {
				return 1
			}
			return strings.Compare(a.publisher, b.publisher)
		}
		return strings.Compare(a.stem, b.stem)
	})
}

func resolveRIDStem(rid string, catalog []knownStem) (publisher, stem string, ok bool) {
	upper := strings.ToUpper(rid)
	for _, known := range catalog {
		if strings.HasPrefix(upper, known.prefix) {
			return known.publisher, known.stem, true
		}
	}
	return fallbackRIDStem(upper)
}

func fallbackRIDStem(upperRID string) (publisher, stem string, ok bool) {
	if found := rfcRIDRE.FindStringSubmatch(upperRID); found != nil {
		if len(found[1]) <= rfcNumberDigitsMax {
			number, err := strconv.Atoi(found[1])
			if err == nil && number >= 1 {
				var tb textbuf.Buffer
				return publisherRFC, tb.Str(publisherRFC).Int(int64(number)).String(), true
			}
		}
	}
	if !strings.HasPrefix(upperRID, "DRAFT-") {
		return "", "", false
	}
	head, ord, hasOrd := lastCut(upperRID, '-')
	if !hasOrd {
		return "", "", false
	}
	if !allDigits(ord) {
		return "", "", false
	}
	prefix, section, hasSection := lastCut(head, '-')
	if !hasSection {
		return "", "", false
	}
	if section == "" {
		return "", "", false
	}
	if !strings.HasPrefix(prefix, "DRAFT-") {
		return "", "", false
	}
	if len(prefix) <= len("DRAFT-") {
		return "", "", false
	}
	return publisherRFC, strings.ToLower(prefix), true
}

func lastCut(text string, sep byte) (before, after string, ok bool) {
	idx := strings.LastIndexByte(text, sep)
	if idx < 0 {
		return "", "", false
	}
	return text[:idx], text[idx+1:], true
}

func allDigits(text string) bool {
	if text == "" {
		return false
	}
	for index := range len(text) {
		ch := text[index]
		if ch < '0' {
			return false
		}
		if ch > '9' {
			return false
		}
	}
	return true
}
