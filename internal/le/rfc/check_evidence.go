// Design: docs/contributing/rfc-conformance-gates.md -- the exclusion evidence ratchet
// Related: summary.go -- parseNotApplicable, parseLowerLayer, parseFeatureDeclined: the payloads it judges
// Detail: check_evidence_linked.go -- linkedPackages, what a go: or vendor/ layer path is held to
// Detail: check_evidence_prior.go -- what the checks of a row HEAD^ held judge against
// The kernel config a linux: layer path is held to comes from appliance.RuntimeKernelLayers and appliance.RuntimeKernelOptions.
// Related: check_quote.go -- the row quote rule, whose section matcher it shares
// Related: check_baseline.go -- baselineLevels, the HEAD^ fingerprints it compares
// Related: check_conditional.go -- the conditional quotes featureShapeGap routes there
// Related: keyword_register.go -- a reader of wordIndex, the whole-word matcher
// Related: notapplicable_roles.go -- a reader of containsWords and wordIndex
// Related: quote_sentences.go -- the whole sentence roleQuoteGap holds a quote to
package rfc

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/linuxlimit"
)

// evidenceBacklogRel is the committed count of rows, per counted kind, that
// still lack the evidence their exclusion kind owes. The count may only fall,
// and a kind whose count is zero is refused row by row.
const evidenceBacklogRel = EvidenceBacklogRel

// evidenceKinds are the exclusion kinds whose rows lacking evidence the
// backlog may count, in the order a refusal lists them. {feature-declined} is
// judged ((*evidenceReader).gap) but never counted: parseFeatureDeclined
// refuses a row with no quote, so every such row carries its evidence form,
// and a row whose form fails is refused by id. {linux-limit} is neither:
// checkLinuxLimit already holds its register entry, which is its whole
// evidence.
var evidenceKinds = []string{AnnotationLowerLayer, AnnotationNotApplicable}

// retiredEvidenceKinds are kinds a committed copy of the backlog file once
// counted and the ratchet no longer does. {feature-declined} left the file
// when it became judged row by row and never counted, and every copy committed
// before then still holds its line. A historical copy (committedBacklogAt)
// skips such a line rather than failing to parse: refusing it would leave
// every earlier commit without a copy that parses, and the rise check against
// HEAD^ would compare nothing while it seemed to pass. The working-tree copy
// is still refused for one, because the commit in hand must not write it.
var retiredEvidenceKinds = []string{AnnotationFeatureDeclined}

// evidenceFingerprint is what a row's exclusion evidence depends on in its own
// summary line: the section it cites, its kind and its whole reason. A row
// whose fingerprint differs from HEAD^ is a row the commit changed. Empty for
// a row no evidence kind annotates.
func evidenceFingerprint(req *Requirement) string {
	if req.Annotation == nil {
		return ""
	}
	if !slices.Contains(evidenceKinds, req.Annotation.Kind) {
		return ""
	}
	var tb textbuf.Buffer
	return tb.Str(req.Section).Byte(0).Str(req.Annotation.Kind).Byte(0).Str(req.Annotation.Reason).String()
}

// evidencePrintKind answers the annotation kind evidenceFingerprint wrote into
// fingerprint. An empty fingerprint is a row no evidence kind annotated, so it
// answers "" as well.
func evidencePrintKind(fingerprint string) string {
	fields := strings.SplitN(fingerprint, "\x00", 3)
	if len(fields) != 3 {
		return ""
	}
	return fields[1]
}

// containsWords answers whether phrase occurs in text at word boundaries
// (wordIndex), so "s" is not found in "a speaker" and "speaker" is found in
// "a bgp speaker must".
func containsWords(text, phrase string) bool {
	return wordIndex(text, phrase) >= 0
}

// wordIndex answers the byte offset of the first occurrence of phrase in text
// at word boundaries, -1 when there is none or phrase is empty: every match is
// tried, and one counts only when neither neighbor is a letter or a digit.
func wordIndex(text, phrase string) int {
	if phrase == "" {
		return -1
	}
	for start := 0; start <= len(text)-len(phrase); {
		found := strings.Index(text[start:], phrase)
		if found < 0 {
			return -1
		}
		found += start
		end := found + len(phrase)
		before, _ := utf8.DecodeLastRuneInString(text[:found])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if !isWordRune(before) && !isWordRune(after) {
			return found
		}
		start = found + 1
	}
	return -1
}

// isWordRune answers whether r continues a word. utf8.RuneError, which the
// decoders answer at either end of the text, does not.
func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// quotePlace is where an annotation's quote sits in its RFC, relative to the
// section the row cites.
type quotePlace int

const (
	quoteInSection quotePlace = iota + 1
	quoteOutsideSection
	quoteNotInRFC
	quoteNoText
	quoteSectionUnresolved
)

// loadQuoteSource answers one RFC's text cut into sections under the reading
// its class and summary give it (sourceReadingOf), read at most once per stem
// through sources. Nil and no error when the repository holds no text for it;
// an error, and nothing remembered, when the reading cannot be decided.
func loadQuoteSource(sources map[string]*quoteSource, tree, stem string) (*quoteSource, error) {
	source, loaded := sources[stem]
	if loaded {
		return source, nil
	}
	if text, found := SourceText(tree, stem); found {
		reading, err := sourceReadingOf(tree, stem)
		if err != nil {
			return nil, err
		}
		source = newQuoteSource(text, reading)
	}
	sources[stem] = source
	return source, nil
}

// uncutSourceGap is the evidence refusal for a row whose RFC text cannot be
// cut into sections, because the reading its summary declares cannot be read.
func uncutSourceGap(err error) string {
	var tb textbuf.Buffer
	return tb.Str("its RFC's text cannot be cut into sections, so its evidence can be checked against nothing: ").
		Err(err).String()
}

// placeQuote answers where quote sits against the section cited, and the
// section it names: the resolved cited section, or for a quote outside it the
// section that does carry it. The match is the row quote rule's own
// (quoteSource.inSection), so the cited section and its subsections count. A
// quote no section carries is quoteNotInRFC whether or not the cited section
// resolves, so the refusal names the absent sentence first.
func placeQuote(source *quoteSource, cited, quote string) (quotePlace, string) {
	if source == nil {
		return quoteNoText, ""
	}
	resolved, ok := source.resolve(cited)
	if ok && source.inSection(resolved, quote) {
		return quoteInSection, resolved
	}
	found, elsewhere := source.sectionOf(quote)
	if !elsewhere {
		return quoteNotInRFC, resolved
	}
	if !ok {
		return quoteSectionUnresolved, cited
	}
	return quoteOutsideSection, found
}

// featureQuoteGap judges a {feature-declined} quote: first where it lies
// (featureQuoteSection), then what it says of the section it is held to
// (featureShapeGap), reading a conditional's never-clause producer through
// code. A heading form, which carries feature words instead of a quote, is
// featureHeadingGap's.
func featureQuoteGap(req *Requirement, source *quoteSource, code *sourceReader, register KeywordRegister) (string, bool) {
	if req.Annotation.Heading != "" {
		return featureHeadingGap(req, source, code)
	}
	held, missing, lacks := featureQuoteSection(req, source)
	if lacks {
		return missing, true
	}
	return featureShapeGap(req, source, code, held, register)
}

// featureQuoteSection answers the section a {feature-declined} quote is held
// to, or the refusal of where it lies. With no section named it is the row's
// cited section, resolved as every row quote's is (quoteGap). With one named
// (Annotation.QuoteSection) it is that section exactly: the named section
// must be a heading of the RFC (quoteSource.has), never an ancestor reached
// by resolve's fallback, so `§2.99` cannot stand for §2. A named section is
// redundant whenever the quote lies in the row's own section, whatever section
// it names, so a quote from the row's own section has one spelling.
func featureQuoteSection(req *Requirement, source *quoteSource) (string, string, bool) {
	named := req.Annotation.QuoteSection
	if named == "" {
		if missing, lacks := quoteGap(req, source, "optionality quote"); lacks {
			return "", missing, true
		}
		// quoteGap answered in-section, so the source is present and the
		// cited section resolved.
		held, _ := source.resolve(req.Section)
		return held, "", false
	}
	if source == nil {
		missing, _ := quoteGap(req, source, "optionality quote")
		return "", missing, true
	}
	var tb textbuf.Buffer
	if !source.has(named) {
		return "", tb.Str("its optionality quote names section ").Str(named).
			Str(", which names no heading of the RFC, so no section holds the quote ").
			Str(pyRepr(req.Annotation.Quote)).Str(". Name the exact heading the sentence is under").String(), true
	}
	if own, cited := source.resolve(req.Section); cited && source.inSection(own, req.Annotation.Quote) {
		return "", tb.Str("its optionality quote names section ").Str(named).
			Str(", but the quote is in section ").Str(own).
			Str(", the section the row cites, so naming a section is redundant: drop the §").
			Str(named).Str(", since a quote from the row's own section needs no section named").String(), true
	}
	place, section := placeQuote(source, named, req.Annotation.Quote)
	switch place {
	case quoteInSection:
		return named, "", false
	case quoteOutsideSection:
		return "", tb.Str("its optionality quote ").Str(pyRepr(req.Annotation.Quote)).
			Str(" is not in section ").Str(named).Str(", the section the annotation names: it is in section ").
			Str(section).Str(". Quote the sentence from section ").Str(named).
			Str(", or name section ").Str(section).String(), true
	case quoteNotInRFC:
		return "", tb.Str("its optionality quote ").Str(pyRepr(req.Annotation.Quote)).
			Str(", named as from section ").Str(named).Str(", is in no section of ").Str(fullRel).Byte('/').
			Str(req.RFC).Str(".txt; quote the RFC's sentence verbatim, from section ").Str(named).String(), true
	case quoteNoText, quoteSectionUnresolved:
		// Unreachable: the source is present and the named section is a
		// heading. Refused rather than passed, because a guard that skips a
		// state it cannot place is no guard.
		return "", tb.Str("its optionality quote, named as from section ").Str(named).
			Str(", could not be placed in ").Str(fullRel).Byte('/').Str(req.RFC).Str(".txt").String(), true
	default:
		panic("BUG: unexpected quote place")
	}
}

// optionalityWords are the lower-case words that state a feature optional
// without a BCP 14 keyword: an `optional` or `optionally`, or a conditional
// opened by `if` that turns on an implementation's `support` or `supports`.
// The upper-case markers are rfc.go's advisory levels (advisoryLevelNames),
// never a copy of them. Matched as whole words, case folded, so a sentence
// opening "Optionally," or "If" counts.
var optionalityWords = struct {
	plain     []string
	condition string
	supported []string
}{plain: []string{"optional", "optionally"}, condition: "if", supported: []string{"support", "supports"}}

// featureDeclinedShapes names the three evidence shapes a {feature-declined}
// quote takes, so the refusal of a quote that fits none names every one.
const featureDeclinedShapes = "A {feature-declined} quote takes one of three shapes: " +
	"the RFC's sentence making the feature optional (an advisory keyword, optional, optionally, or if ... supports); " +
	"that sentence from another section, named as §<section>; " +
	"or a conditional, a sentence whose obligation is guarded by a clause on the feature's use " +
	"(a leading If, When, Where, Once or Unless clause, or a subject held by a relative clause, " +
	"as in \"a client that previously received ... MUST\"), whose reason carries " + neverClauseForm

// neverClauseForm is the evidence a conditional's reason carries: the
// condition Ze never meets, and the producer that shows it.
const neverClauseForm = "`ze never <condition>: <path>.go::<Symbol> <how>`"

// featureShapeGap judges what a {feature-declined} quote says, held to
// section held. It must be a whole sentence of that section
// (quoteSource.wholeSentence), so a fragment cannot cut the optionality, or the
// condition, away from the words that scope it. It then takes one of two
// shapes (featureDeclinedShapes; the third, a named section, is where it lies).
//
// The optionality shape carries an advisory BCP 14 level, or no mandatory one
// and a lower-case marker (optionalityMarked), and is not the row's own
// sentence (Requirement.Quote): the obligation the row declines is no evidence
// that it is optional.
//
// The conditional shape holds a mandatory level guarded by a clause on the
// feature's use (conditionalGuard), and is the row's own sentence in the
// row's own section: the condition must guard the obligation the row
// declines, since any other sentence's condition says nothing of it. Its
// reason owes the evidence that Ze never meets the condition (neverClauseGap).
// A sentence from elsewhere is judged as the optionality shape only, and an
// optionality sentence whose mandatory level is guarded owes the never clause
// too, so an advisory keyword beside a conditional MUST does not skip it. A
// mandatory sentence with no such clause states an obligation, and is refused
// by name.
func featureShapeGap(req *Requirement, source *quoteSource, code *sourceReader, held string, register KeywordRegister) (string, bool) {
	quote := req.Annotation.Quote
	var tb textbuf.Buffer
	if !source.wholeSentence(held, quote) {
		return tb.Str("its quote ").Str(pyRepr(quote)).
			Str(" is not a whole sentence of section ").Str(held).
			Str(": quote the sentence that makes the feature optional, or the conditional obligation, from its first word to its full stop").String(), true
	}
	advisory, mandatory := register.levelsIn(quote)
	optional := len(advisory) > 0 || (len(mandatory) == 0 && optionalityMarked(quote))
	own := req.Quote()
	ownSentence := own != "" && strings.Contains(quoteNeedle(quote), quoteNeedle(own))
	guard, conditional := conditionalGuard(quote, register)
	if optional && !ownSentence {
		if conditional {
			return neverClauseGap(req, code, conditionalScope(quote, guard))
		}
		return "", false
	}
	if conditional {
		if !ownSentence {
			return tb.Str("its quote ").Str(pyRepr(quote)).
				Str(" is a conditional obligation, but not the row's own sentence: the conditional must be the row's own sentence, ").
				Str("since another obligation's condition says nothing of the one the row declines. ").
				Str("Quote the row's sentence if its obligation is conditional, or the RFC's sentence that makes the feature optional").String(), true
		}
		if req.Annotation.QuoteSection != "" {
			return tb.Str("its quote ").Str(pyRepr(quote)).Str(" is a conditional obligation from section ").Str(held).
				Str(", which the annotation names: the conditional must be the row's own sentence, in the section the row cites. ").
				Str("Drop the §").Str(held).Str(" and cite the row's own section").String(), true
		}
		return neverClauseGap(req, code, conditionalScope(quote, guard))
	}
	if optional {
		return tb.Str("its optionality quote ").Str(pyRepr(quote)).
			Str(" holds the row's own sentence, the obligation the row declines, which is no evidence that it is optional. ").
			Str("Quote the RFC's sentence that makes the feature optional").String(), true
	}
	if len(mandatory) > 0 {
		return tb.Str("its quote ").Str(pyRepr(quote)).
			Str(" states an obligation: its only BCP 14 keywords are mandatory (").
			Str(strings.Join(mandatory, ", ")).
			Str(") and no clause on the feature's use guards them, so it makes nothing optional or conditional. ").
			Str(featureDeclinedShapes).String(), true
	}
	tb.Str("its quote ").Str(pyRepr(quote)).
		Str(" carries no optionality marker and no conditional obligation. Quote a sentence holding one of ")
	for _, level := range advisoryLevelNames() {
		tb.Str(level).Str(", ")
	}
	for _, word := range optionalityWords.plain {
		tb.Str(word).Str(", ")
	}
	tb.Str("or a condition opened by ").Str(optionalityWords.condition).Str(" on ").
		Str(strings.Join(optionalityWords.supported, " or ")).Str(". ").Str(featureDeclinedShapes)
	return tb.String(), true
}

// conditionalScope is the neverScope of a conditional quote: its never
// clause's condition shares a word with the quote's guard clause.
func conditionalScope(quote, guard string) neverScope {
	return neverScope{opening: "its quote " + pyRepr(quote) + " is a conditional obligation",
		evidence: guard, against: "the quote's guard clause"}
}

// optionalityMarked answers whether quote states a feature optional in lower
// case (optionalityWords): a plain word, or the condition word followed by a
// word of support.
func optionalityMarked(quote string) bool {
	folded := strings.ToLower(quote)
	for _, word := range optionalityWords.plain {
		if containsWords(folded, word) {
			return true
		}
	}
	at := wordIndex(folded, optionalityWords.condition)
	if at < 0 {
		return false
	}
	for _, word := range optionalityWords.supported {
		if containsWords(folded[at:], word) {
			return true
		}
	}
	return false
}

// quoteGap phrases a quote that is not in the row's cited section as the
// evidence the row lacks. False when the quote is in the section.
func quoteGap(req *Requirement, source *quoteSource, what string) (string, bool) {
	place, section := placeQuote(source, req.Section, req.Annotation.Quote)
	var tb textbuf.Buffer
	switch place {
	case quoteInSection:
		return "", false
	case quoteOutsideSection:
		return tb.Str("its ").Str(what).Str(" is in section ").Str(section).
			Str(", and the row cites section ").Str(req.Section).
			Str(". The quote must come from the section the row cites or its subsections").String(), true
	case quoteNotInRFC:
		return tb.Str("its ").Str(what).Str(" is in no section of ").Str(fullRel).Byte('/').Str(req.RFC).
			Str(".txt; quote the RFC's sentence verbatim, from section ").Str(req.Section).String(), true
	case quoteNoText:
		return tb.Str("the RFC's own text is not in this repository, so its ").Str(what).
			Str(" can be checked against nothing; fetch it to ").Str(fullRel).Byte('/').
			Str(req.RFC).Str(".txt").String(), true
	case quoteSectionUnresolved:
		return tb.Str("the section it cites, ").Str(section).
			Str(", names no heading of the RFC, so no section holds its ").Str(what).String(), true
	default:
		panic("BUG: unexpected quote place")
	}
}

// evidenceReader judges the evidence of one corpus's exclusion rows. It reads
// each RFC text, this checkout's vendor/modules.txt, the package set the
// shipped ze links (one `go list -deps` per shipped flavor, linkedPackages)
// and Ze's runtime kernel config with its require manifests at most once, so
// a corpus of a thousand rows pays for each source once. Not safe for
// concurrent use.
type evidenceReader struct {
	tree    string
	sources map[string]*quoteSource
	// code reads the producer a {feature-declined} never clause names
	// (neverClauseGap), through the resolver every producer check shares.
	code *sourceReader

	// listLinked answers what the shipped ze links; goListLinked, except in
	// a test that judges a fixture checkout holding no Go module.
	listLinked    func(tree string) (linkedPackages, string)
	linkedRead    bool
	linked        linkedPackages
	linkedRefusal string

	kernelRead      bool
	kernelOptions   map[string]bool // options the kernel config builds in (=y)
	kernelRequired  map[string]bool // options a .require manifest lists
	kernelManifests []string        // the manifests read, in build order
	kernelRefusal   string

	vendorRead    bool
	vendorModules map[string]bool // module paths vendor/modules.txt names
	vendorRefusal string

	// The linux-limit register, read once for notOwedGap
	// (readLinuxLimitRegister).
	limitsRead    bool
	limitEntries  []linuxlimit.Entry
	limitKernel   string
	limitsProblem string

	// registers holds each stem's keyword register, read once
	// (keywordRegisterOf).
	registers map[string]KeywordRegister
}

func newEvidenceReader(tree string) *evidenceReader {
	return &evidenceReader{tree: tree, sources: map[string]*quoteSource{}, code: newSourceReader(tree),
		listLinked: goListLinked, registers: map[string]KeywordRegister{}}
}

// keywordRegisterOf answers the keyword register stem's document is read in
// (KeywordRegisterOf), the one the parse of its summary read it in, or the
// refusal naming why the register cannot be read.
func (reader *evidenceReader) keywordRegisterOf(stem string) (KeywordRegister, string, bool) {
	if register, read := reader.registers[stem]; read {
		return register, "", false
	}
	register, err := KeywordRegisterOf(reader.tree, stem)
	if err != nil {
		return registerUnspecified, err.Error(), true
	}
	if reader.registers == nil {
		reader.registers = map[string]KeywordRegister{}
	}
	reader.registers[stem] = register
	return register, "", false
}

// vendorDir is the directory a vendored module path opens under, in this
// checkout and in the Go source tree alike, where it holds modules the
// standard library vendors rather than standard library packages.
const vendorDir = "vendor"

// vendorModulesRel is the list `go mod vendor` writes, one `# <module>
// <version>` line per vendored module.
const vendorModulesRel = vendorDir + "/modules.txt"

// kernelOptionRE is the CONFIG_ option a `linux:` layer path names.
var kernelOptionRE = regexp.MustCompile(`^CONFIG_[A-Z0-9_]+$`)

// layerPathGap answers what is wrong with a {lower-layer} layer path, false
// when a reader can check it. A vendored module is held to this tree's
// vendor/modules.txt and to the modules the shipped ze links, a kernel
// option to Ze's runtime kernel config and its require manifests, and a Go
// package to the standard library packages the shipped ze links.
func (reader *evidenceReader) layerPathGap(layerPath string) (string, bool) {
	var tb textbuf.Buffer
	if layerPath == "" {
		return "its layer names no component a reader can check: add linux:CONFIG_<option>, go:<standard library package> or vendor/<module path> to the layer", true
	}
	kind, rel, found := strings.Cut(layerPath, ":")
	if !found {
		kind, rel = vendorDir, layerPath
	}
	segments := strings.Split(rel, "/")
	if slices.Contains(segments, "..") {
		return tb.Str("its layer path ").Str(layerPath).Str(" climbs out of its source tree with `..`; name the component itself").String(), true
	}
	if slices.Contains(segments, ".") {
		return tb.Str("its layer path ").Str(layerPath).Str(" holds a `.` segment, which names the directory around it; name the component itself").String(), true
	}
	switch kind {
	case vendorDir:
		return reader.vendorModuleGap(layerPath, strings.TrimPrefix(rel, vendorDir+"/"))
	case "linux":
		return reader.kernelOptionGap(layerPath, rel)
	case "go":
		return reader.goPackageGap(layerPath, rel)
	default:
		panic("BUG: layerPathRE admitted an unknown layer path form")
	}
}

// vendorModuleGap answers what is wrong with a `vendor/` layer path: it must
// name a module exactly as vendor/modules.txt lists it, the module's
// directory must be in this checkout, and some shipped flavor of ze must
// link a package of it. A package inside a module, the vendor directory
// itself or a file under it is no module, and a module only the tooling uses
// (most of vendor/ serves golangci-lint) performs nothing for Ze.
func (reader *evidenceReader) vendorModuleGap(layerPath, module string) (string, bool) {
	modules, refusal := reader.vendoredModules()
	if refusal != "" {
		return refusal, true
	}
	var tb textbuf.Buffer
	if !modules[module] {
		return tb.Str("its layer path ").Str(layerPath).Str(" names no module ").Str(vendorModulesRel).
			Str(" lists (no `# ").Str(module).Str(" <version>` line); name the vendored module as vendor/<module path>, exactly as that file spells it").String(), true
	}
	if _, err := os.Stat(filepath.Join(reader.tree, vendorDir, filepath.FromSlash(module))); err != nil {
		return tb.Str("its layer path ").Str(layerPath).
			Str(" cannot be opened in this checkout (").Str(err.Error()).
			Str("); run `go mod vendor`, or name a module whose code is vendored").String(), true
	}
	linked, refusal := reader.linkedPackages()
	if refusal != "" {
		return refusal, true
	}
	if !linked.modules[module] {
		return tb.Str("its layer path ").Str(layerPath).Str(" names a module ").Str(vendorModulesRel).
			Str(" lists that no shipped flavor of ze links (no package of it is in `go list -deps` over ").Str(shippedMain).
			Str("), so it performs nothing for Ze; name the vendored module whose code the shipped ze runs").String(), true
	}
	return "", false
}

// vendoredModules answers every module vendor/modules.txt names, reading it
// once. An unreadable list refuses every vendor/ path: a module cannot be
// told absent from a list nobody read.
func (reader *evidenceReader) vendoredModules() (map[string]bool, string) {
	if reader.vendorRead {
		return reader.vendorModules, reader.vendorRefusal
	}
	reader.vendorRead = true
	raw, err := os.ReadFile(filepath.Join(reader.tree, filepath.FromSlash(vendorModulesRel))) //nolint:gosec // the path is the checkout's own vendor list, not input
	if err != nil {
		reader.vendorRefusal = "cannot read " + vendorModulesRel + " (" + err.Error() +
			"), so no vendor/ layer path can be checked; run `go mod vendor`"
		return nil, reader.vendorRefusal
	}
	modules := map[string]bool{}
	for line := range strings.SplitSeq(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "#" {
			continue
		}
		modules[fields[1]] = true
	}
	reader.vendorModules = modules
	return modules, ""
}

// linkedPackages answers what the shipped ze links, asking listLinked once.
func (reader *evidenceReader) linkedPackages() (linkedPackages, string) {
	if !reader.linkedRead {
		reader.linkedRead = true
		reader.linked, reader.linkedRefusal = reader.listLinked(reader.tree)
	}
	return reader.linked, reader.linkedRefusal
}

// kernelOptionGap answers what is wrong with a `linux:` layer path: it must
// name a CONFIG_ option that Ze's kernel config builds in (=y) and that a
// require manifest lists, so the build has verified the final .config
// carries it. enforceRequiredSymbols accepts only =y for a listed option, so
// a listed option at =m fails the build and no shipped kernel carries it.
func (reader *evidenceReader) kernelOptionGap(layerPath, option string) (string, bool) {
	var tb textbuf.Buffer
	if !kernelOptionRE.MatchString(option) {
		return tb.Str("its layer path ").Str(layerPath).
			Str(" names no CONFIG_ option; write linux:CONFIG_<option>, as linux:CONFIG_IPV6, naming the option of Ze's runtime kernel config (deploy/kernel/runtime) that builds the layer").String(), true
	}
	options, refusal := reader.enabledKernelOptions()
	if refusal != "" {
		return refusal, true
	}
	if !options[option] {
		return tb.Str("its layer path ").Str(layerPath).Str(" is not enabled in Ze's kernel (").
			Str(strings.Join(reader.kernelFragments(), ", ")).
			Str(" do not set it to y, the only value the build verifies a required option at), so no kernel Ze ships performs it; name the option that builds the layer, or build it in with =y").String(), true
	}
	if !reader.kernelRequired[option] {
		return tb.Str("its layer path ").Str(layerPath).Str(" is asked for in Ze's kernel config but listed in none of ").
			Str(strings.Join(reader.kernelManifests, ", ")).
			Str(", and a fragment line is a request kconfig may answer otherwise; list ").Str(option).
			Str(" in the manifest beside the fragment that sets it, so the build verifies the final .config carries it").String(), true
	}
	return "", false
}

// kernelFragments names the fragments a refusal cites: the manifests read,
// each with its .config name.
func (reader *evidenceReader) kernelFragments() []string {
	fragments := make([]string, 0, len(reader.kernelManifests))
	for _, manifest := range reader.kernelManifests {
		fragments = append(fragments, strings.TrimSuffix(manifest, ".require")+".config")
	}
	return fragments
}

// goPackageGap answers what is wrong with a `go:` layer path: it must name a
// standard library package some shipped flavor of ze links. cmd/ and vendor/
// hold the toolchain's own programs and modules, not the standard library,
// and the go tool ignores a directory named testdata or opening with `_` or
// `.`, so no package lives under one. A package the binary does not link
// performs nothing for Ze, however real it is.
func (reader *evidenceReader) goPackageGap(layerPath, pkg string) (string, bool) {
	var tb textbuf.Buffer
	for segment := range strings.SplitSeq(pkg, "/") {
		if goToolIgnores(segment) {
			return tb.Str("its layer path ").Str(layerPath).Str(" holds the segment ").Str(segment).
				Str(", which the go tool ignores (testdata, or a name opening with `_` or `.`), so it names no package; name the standard library package itself as go:<import path>").String(), true
		}
	}
	linked, refusal := reader.linkedPackages()
	if refusal != "" {
		return refusal, true
	}
	top, _, _ := strings.Cut(pkg, "/")
	if top != "cmd" && top != vendorDir && linked.standard[pkg] {
		return "", false
	}
	return tb.Str("its layer path ").Str(layerPath).
		Str(" is not a package of the Go standard library that the shipped ze links (`go list -deps` over ").Str(shippedMain).
		Str(" in every shipped flavor lists no such standard package); name a package the binary links as go:<import path>, and a module from outside the standard library as vendor/<module path>").String(), true
}

// goTestdataDir is the directory name the go tool never reads a package from.
const goTestdataDir = "testdata"

// goToolIgnores answers whether the go tool skips a directory of this name
// when it looks for packages (`go help packages`).
func goToolIgnores(segment string) bool {
	return segment == goTestdataDir || strings.HasPrefix(segment, "_") || strings.HasPrefix(segment, ".")
}

// enabledKernelOptions answers the options Ze's runtime kernel config builds in
// (=y), and records the options the require manifests list. The fragments and
// manifests, and their order, are the builder's own
// (appliance.RuntimeKernelLayers): a later fragment overrides an earlier one,
// an include overrides both, and a `# ze-base:` profile is read where the
// builder reads it. A fragment or manifest that cannot be read is a refusal:
// the option cannot be told absent from unreadable.
func (reader *evidenceReader) enabledKernelOptions() (map[string]bool, string) {
	if reader.kernelRead {
		return reader.kernelOptions, reader.kernelRefusal
	}
	reader.kernelRead = true
	fragments, manifests, err := appliance.RuntimeKernelLayers(reader.tree)
	if err != nil {
		reader.kernelRefusal = "cannot resolve Ze's runtime kernel config (" + err.Error() +
			"), so no linux: layer path can be checked against it; restore the fragments under deploy/kernel/runtime from git"
		return nil, reader.kernelRefusal
	}
	options, refusal := builtInKernelOptions(reader.tree, fragments)
	if refusal != "" {
		reader.kernelRefusal = refusal
		return nil, refusal
	}
	required := map[string]bool{}
	for _, manifest := range manifests {
		rel := relTo(reader.tree, manifest)
		if refusal := readKernelRequire(manifest, rel, required); refusal != "" {
			reader.kernelRefusal = refusal
			return nil, refusal
		}
		reader.kernelManifests = append(reader.kernelManifests, rel)
	}
	reader.kernelOptions = options
	reader.kernelRequired = required
	return options, ""
}

// builtInKernelOptions answers the options fragments build in (=y) once every
// fragment is read, or a refusal naming the file, relative to tree, that cannot
// be read. RuntimeKernelLayers reads each fragment before it answers the list,
// so the refusal is for a file that changed since.
func builtInKernelOptions(tree string, fragments []string) (map[string]bool, string) {
	options, err := appliance.RuntimeKernelOptions(fragments)
	if err != nil {
		unread, cause := "a fragment of Ze's runtime kernel config", err
		if failed, ok := errors.AsType[*fs.PathError](err); ok {
			unread, cause = relTo(tree, failed.Path), failed
		}
		return nil, "cannot read " + unread + " (" + cause.Error() +
			"), so no linux: layer path can be checked against Ze's kernel config; restore the file from git"
	}
	builtIn := map[string]bool{}
	for name, option := range options {
		if option.BuiltIn() {
			builtIn[name] = true
		}
	}
	return builtIn, ""
}

// readKernelRequire records each option one require manifest lists, written
// `CONFIG_<name>` or `CONFIG_<name>=y` as enforceRequiredSymbols reads it.
// A line of any other shape is a refusal naming the file and line, as the
// build refuses it.
func readKernelRequire(path, rel string, required map[string]bool) string {
	raw, err := os.ReadFile(path) //nolint:gosec // the path is the builder's resolution of the checkout's own kernel require manifest, not input
	if err != nil {
		return "cannot read " + rel + " (" + err.Error() +
			"), so no linux: layer path can be checked against the options the kernel build verifies; restore the file from git"
	}
	for number, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name := strings.TrimSuffix(line, "=y")
		if !kernelOptionRE.MatchString(name) {
			return rel + ":" + strconv.Itoa(number+1) + ": " + pyRepr(line) +
				" is not `CONFIG_<name>` or `CONFIG_<name>=y`, so the manifest cannot be read; correct the line as the kernel build requires"
		}
		required[name] = true
	}
	return ""
}

// gap answers the evidence one row's exclusion kind owes and does not carry,
// and true; "" and false when the row carries it or no evidence kind
// annotates it.
//
// The row's own text is already the RFC's sentence (checkRowQuotes); what each
// kind adds is the fact that removes the row from Ze's count (owner ruling,
// 2026-10-29): for {not-applicable} a role-condition quote from the cited
// section and the specific role it binds, which checkNotApplicableRoles holds
// against the roles the summary's Meta table declares Ze fills, for {feature-declined}
// its quote, a whole sentence within the cited section or the section its
// payload names that makes the feature optional or guards the obligation by a
// clause on the feature's use, the latter with its never clause
// (featureQuoteGap),
// for {lower-layer} a layer
// path a reader can check beside the producer checkLowerLayerProducer already
// holds.
func (reader *evidenceReader) gap(req *Requirement) (string, bool) {
	if req.Annotation == nil {
		return "", false
	}
	switch req.Annotation.Kind {
	case AnnotationNotApplicable:
		if req.Annotation.Heading != "" {
			if req.Annotation.BoundRole == "" {
				return "it names no role the section heading binds", true
			}
			msg := reader.roleHeadingGap(req)
			return msg, msg != ""
		}
		if req.Annotation.Quote == "" {
			var tb textbuf.Buffer
			return tb.Str("it carries no role-condition quote from section ").Str(req.Section).
				Str(" and names no role that quote binds").String(), true
		}
		if req.Annotation.BoundRole == "" {
			// Unreachable through the parser, which refuses a quote with no
			// bound role. The check still refuses it: the role is half the fact.
			return "it names no role the quote binds", true
		}
		return reader.roleQuoteGap(req)
	case AnnotationFeatureDeclined:
		register, refusal, refused := reader.keywordRegisterOf(req.RFC)
		if refused {
			return refusal, true
		}
		source, err := loadQuoteSource(reader.sources, reader.tree, req.RFC)
		if err != nil {
			return uncutSourceGap(err), true
		}
		return featureQuoteGap(req, source, reader.code, register)
	case AnnotationLowerLayer:
		return reader.layerPathGap(req.Annotation.LayerPath)
	default:
		return "", false
	}
}

// notOwedGap answers what a row an annotation takes out of the rows the stack
// owes ({not-applicable}, {feature-declined}, {linux-limit}: CeilingExcluded
// and not OSMet) lacks of the evidence its kind owes, through the same check
// a new row must pass: gap for the first two, linuxLimitIssue for the third.
// The figures keep a row it refuses among the rows Ze owes
// (figureEvidence.excluded): exclusion unchecked for the first two, not built
// for a {linux-limit} row, whose traits say unmet (openSectionOf), so a row the backlog shelters
// from the ratchet never raises a published figure (owner ruling, 2026-10-29:
// leaving Ze's section raises the headline only with checked evidence).
func (reader *evidenceReader) notOwedGap(req *Requirement) (string, bool) {
	if req.Annotation.Kind != AnnotationLinuxLimit {
		return reader.gap(req)
	}
	if !reader.limitsRead {
		reader.limitsRead = true
		reader.limitEntries, reader.limitKernel, reader.limitsProblem = readLinuxLimitRegister(reader.tree)
	}
	issue := linuxLimitIssue(req, reader.limitEntries, reader.limitKernel, reader.limitsProblem)
	return issue, issue != ""
}

// roleHeadingGap judges a {not-applicable} heading form: the heading words must
// appear as whole words in the title of the row's cited section or one of its
// ancestors (quoteSource.headingTitles), proving the RFC scopes this section
// to the bound role. Empty string means no gap.
func (reader *evidenceReader) roleHeadingGap(req *Requirement) string {
	words := req.Annotation.Heading
	source, err := loadQuoteSource(reader.sources, reader.tree, req.RFC)
	if err != nil {
		return uncutSourceGap(err)
	}
	var tb textbuf.Buffer
	if source == nil {
		return tb.Str("the RFC's own text is not in this repository, so its heading ").Str(pyRepr(words)).
			Str(" can be checked against nothing; fetch it to ").Str(fullRel).Byte('/').
			Str(req.RFC).Str(".txt").String()
	}
	own, cited := source.resolve(req.Section)
	if !cited {
		return tb.Str("the section it cites, ").Str(req.Section).
			Str(", names no heading of the RFC, so no heading can scope the row to ").Str(pyRepr(req.Annotation.BoundRole)).String()
	}
	titles := source.headingTitles(own)
	for _, title := range titles {
		if phraseIn(title, words) {
			return ""
		}
	}
	tb.Str("its heading ").Str(pyRepr(words)).Str(" is in no title of section ").Str(own).
		Str(" or of a section above it (")
	for at, title := range titles {
		if at > 0 {
			tb.Str(", ")
		}
		tb.Str(pyRepr(title))
	}
	return tb.Str("), so no heading scopes the row to ").Str(pyRepr(req.Annotation.BoundRole)).String()
}

// roleQuoteGap judges a {not-applicable} row's quote against its RFC and its
// row: it must be in the cited section or its subsections (quoteGap), a whole
// sentence there (wholeSentence), and, when it holds a BCP 14 keyword, the
// row's own obligation (ownObligationRefusal), so a row cannot borrow another
// obligation's subject to exclude Ze from its own. The row side is the row's
// quote, its text without the trailing (§N) (Requirement.Quote). Keywords are
// read in the register of the row's document (KeywordRegisterOf), so a
// lowercase-register row's lowercase "must" is its MUST, and the role
// sentence such a row may name is held to its own section (roleSentenceGap).
// A quote with no keyword is a scoping sentence, judged for its marker and
// role by the parser (scopingRefusal).
func (reader *evidenceReader) roleQuoteGap(req *Requirement) (string, bool) {
	source, err := loadQuoteSource(reader.sources, reader.tree, req.RFC)
	if err != nil {
		return uncutSourceGap(err), true
	}
	if missing, lacks := quoteGap(req, source, "role-condition quote"); lacks {
		return missing, true
	}
	var tb textbuf.Buffer
	section, _ := source.resolve(req.Section)
	if !source.wholeSentence(section, req.Annotation.Quote) {
		return tb.Str("its role-condition quote is not a whole sentence of section ").Str(section).
			Str(": quote it from the word that opens the sentence to the full stop that ends it, so no condition of the sentence is cut away").String(), true
	}
	register, refusal, refused := reader.keywordRegisterOf(req.RFC)
	if refused {
		return refusal, true
	}
	if at, _ := register.firstKeyword(req.Annotation.Quote); at < 0 {
		return "", false
	}
	if refusal, refused := ownObligationRefusal(req.Quote(), req.Level, req.Annotation.Quote, register); refused {
		return refusal, true
	}
	return roleSentenceGap(req, source)
}

// roleSentenceGap judges the role sentence a lowercase-register {not-applicable}
// row names its bound role from (Annotation.RoleSentence), answering false
// for a row that names none. The section named must be a heading of the RFC
// exactly (quoteSource.has), never an ancestor reached by resolve's fallback,
// and the sentence must be a whole sentence of it or of a subsection, as
// every quote an annotation carries is; the parser already held the bound
// role to the sentence's words (roleSentenceRefusal).
func roleSentenceGap(req *Requirement, source *quoteSource) (string, bool) {
	named, sentence := req.Annotation.RoleSection, req.Annotation.RoleSentence
	if sentence == "" {
		return "", false
	}
	var tb textbuf.Buffer
	if !source.has(named) {
		return tb.Str("its role sentence names section ").Str(named).
			Str(", which names no heading of the RFC, so no section holds ").Str(pyRepr(sentence)).
			Str(". Name the exact heading the sentence is under").String(), true
	}
	if !source.inSection(named, sentence) {
		tb.Str("its role sentence ").Str(pyRepr(sentence)).Str(" is not in section ").Str(named)
		if found, elsewhere := source.sectionOf(sentence); elsewhere {
			return tb.Str(": it is in section ").Str(found).Str(". Name section ").Str(found).String(), true
		}
		return tb.Str(" nor in any section of ").Str(fullRel).Byte('/').Str(req.RFC).
			Str(".txt; quote the RFC's sentence verbatim").String(), true
	}
	if !source.wholeSentence(named, sentence) {
		return tb.Str("its role sentence is not a whole sentence of section ").Str(named).
			Str(": quote it from the word that opens the sentence to the full stop that ends it").String(), true
	}
	return "", false
}

// ownObligationRefusal judges a role-condition quote holding a BCP 14 keyword
// against the row's quote, both in quoteNeedle's form as a row quote is
// matched. One must hold the other; the span the row's quote occupies in the
// quoted sentence (all of it, when the row holds the quote) must hold the
// quote's first keyword, whose subject the parser held to the bound role
// (subjectRefusal); that keyword must be the row's level; and, when the row
// holds the quote, the row's first keyword of its level must lie inside the
// span the quote occupies in the row, so a row of several sentences cannot
// bind its own obligation through another sentence's subject. Otherwise the
// subject binds another obligation than the row's, and the refusal names
// which of the four failed.
func ownObligationRefusal(rowQuote, level, quote string, register KeywordRegister) (string, bool) {
	var tb textbuf.Buffer
	row, held := quoteNeedle(strings.TrimSpace(rowQuote)), quoteNeedle(strings.TrimSpace(quote))
	start, end := 0, len(held)
	rowHolds := strings.Contains(row, held)
	if !rowHolds {
		start = strings.Index(held, row)
		if row == "" || start < 0 {
			return tb.Str("its role-condition quote holds a BCP 14 keyword and is not the row's own obligation sentence: the row's quote, its text without the (§N), is ").
				Str(pyRepr(row)).Str(", and neither holds the other, so the role the quote binds may not be the row's. ").
				Str(strings.TrimSpace(notApplicableShapes)).String(), true
		}
		end = start + len(row)
	}
	at, keyword := register.firstKeyword(held)
	if at < start || at >= end {
		return tb.Str("its role-condition quote's first BCP 14 keyword ").Str(keyword).
			Str(" lies outside the row's clause ").Str(pyRepr(row)).
			Str(", so the subject held to the bound role is another clause's, and it binds that clause's obligation, not the row's. Quote a sentence whose first keyword is the row's own, or one with no keyword that scopes the section to the role, or annotate the row {gap: ...}").String(), true
	}
	if keyword != level {
		return tb.Str("its role-condition quote's first BCP 14 keyword ").Str(keyword).
			Str(" is not the row's: the row's level is ").Str(level).
			Str(", so the subject held to the bound role binds an obligation other than the row's. Quote the sentence whose first keyword is the row's ").Str(level).
			Str(", or annotate the row {gap: ...}").String(), true
	}
	if !rowHolds {
		return "", false
	}
	from := strings.Index(row, held)
	if own := levelKeywordAt(row, level, register); own < from || own >= from+len(held) {
		return tb.Str("the row's first ").Str(level).Str(" lies outside its role-condition quote ").Str(pyRepr(held)).
			Str(": the row's own obligation sits in another sentence than the one quoted, so the subject held to the bound role is not the row's. Quote the sentence of the row that holds its first ").Str(level).
			Str(", or annotate the row {gap: ...}").String(), true
	}
	return "", false
}

// levelKeywordAt answers the byte offset of the first BCP 14 keyword in text
// that is spelled level, -1 when none is. Keywords are read in order as
// firstKeyword reads them, so a MUST NOT is not taken for a MUST. The loop is
// bounded by len(text): each pass moves offset past one keyword.
func levelKeywordAt(text, level string, register KeywordRegister) int {
	offset := 0
	for {
		at, keyword := register.firstKeyword(text[offset:])
		if at < 0 {
			return -1
		}
		if keyword == level {
			return offset + at
		}
		offset += at + len(keyword)
	}
}

// evidenceFormat answers the format sentence a refusal for this kind ends with.
func evidenceFormat(kind string) string {
	switch kind {
	case AnnotationNotApplicable:
		return notApplicableFormat
	case AnnotationFeatureDeclined:
		return featureDeclinedFormat
	case AnnotationLowerLayer:
		return lowerLayerFormat
	default:
		panic("BUG: evidenceFormat asked for a kind that owes no evidence")
	}
}

// countedRowsNamedMax bounds how many rows a count refusal names in full.
const countedRowsNamedMax = 10

// checkExclusionEvidence is the exclusion evidence ratchet. It answers the
// refusals, and a notice for the report when HEAD^ is absent.
//
// A row added or changed since HEAD^ or the pushed branch (evidenceRowIsNew)
// that lacks its evidence is refused by its id and is not counted: it is the
// commit's to fix, and counting it too would bill the backlog for it. So is
// an untouched row whose evidence form no longer passes its check. Every other
// row lacking evidence is counted per kind, and that count must equal the
// committed count in evidenceBacklogRel: below it, the committed count is
// lowered in the same commit; above it, the line was set below the rows it
// counts. The committed count itself may rise neither above HEAD^'s nor above
// the pushed branch's. A kind whose committed count is zero is refused row by
// row, which is full refusal, and a judged kind the backlog never counts
// ({feature-declined}) is refused row by row too. A committed copy that does
// not parse is not refused here: the commit that wrote it was refused by
// readEvidenceBacklog, and the commit repairing it must be able to pass, so
// the counts compare with the newest copy that parses. A HEAD^ git cannot
// read is refused; only an absent HEAD^ judges every row as untouched, and
// the notice says so, as it says when the pushed branch is absent.
func checkExclusionEvidence(reader *evidenceReader, requirements []Requirement, base evidenceBaseline) ([]string, string) {
	backlog, refusal := readEvidenceBacklog(reader.tree)
	if refusal != "" {
		return []string{refusal}, ""
	}
	var notice string
	switch base.state {
	case priorRead:
		notice = joinNotices(base.historyNotice, base.pushedNotice)
	case priorAbsent:
		notice = "exclusion evidence: no HEAD^ (" + base.reason + "), so no row is known to be new: every row lacking evidence is counted against " +
			evidenceBacklogRel + " and no committed count is compared with HEAD^"
	case priorUnreadable:
		// The reason ends with its own fix: a shallow clone, a lost object
		// and a failing command each repair differently.
		return []string{evidenceBacklogRel + ": cannot read HEAD^, so no row can be told new from untouched and the committed counts cannot be compared with HEAD^: " +
			base.reason}, ""
	case priorUnspecified:
		panic("BUG: checkExclusionEvidence was given no HEAD^ state")
	default:
		panic("BUG: unknown HEAD^ state")
	}
	var errs []string
	counted := map[string][]string{}
	for i := range requirements {
		req := &requirements[i]
		// A not-ever quote is held against the RFC on every row, new or not:
		// no backlog counts it, so a quote the RFC does not hold is refused.
		if refusal, refused := reader.intentQuoteGap(req); refused {
			errs = append(errs, refusal)
		}
		missing, lacks := reader.gap(req)
		if !lacks {
			continue
		}
		kind := req.Annotation.Kind
		var tb textbuf.Buffer
		tb.Str(requirementWhere(*req)).Str(": ").Str(req.RID).Str(" is annotated {").Str(kind).Str("} and ")
		if !slices.Contains(evidenceKinds, kind) {
			errs = append(errs, tb.Str("lacks the evidence that kind owes: ").
				Str(missing).Str(". Rewrite the annotation on that line to carry it. ").Str(evidenceFormat(kind)).String())
			continue
		}
		touched := evidenceRowIsNew(req, base)
		// An untouched row that carries an evidence form and fails its check
		// is never backlog: counting it would let a commit break one row's
		// evidence while it backfills another and keep the count level.
		if !touched && carriesEvidenceForm(req.Annotation) {
			errs = append(errs, tb.Str("carries evidence that no longer passes its check: ").Str(missing).
				Str(". The RFC text or the component it names changed under it: restore what it names, or rewrite the annotation on that line. ").
				Str(evidenceFormat(kind)).String())
			continue
		}
		if !touched {
			counted[kind] = append(counted[kind], requirementWhere(*req)+" "+req.RID)
		}
		if !touched && backlog[kind] > 0 {
			continue
		}
		errs = append(errs, tb.Str("lacks the evidence that kind owes: ").
			Str(missing).Str(". Rewrite the annotation on that line to carry it. ").Str(evidenceFormat(kind)).String())
	}
	for _, kind := range evidenceKinds {
		if message, refused := evidenceCountRefusal(kind, backlog[kind], counted[kind]); refused {
			errs = append(errs, message)
		}
		if message, refused := evidencePriorRefusal(kind, backlog[kind], base.backlog, base.backlogAt); refused {
			errs = append(errs, message)
		}
		if message, refused := evidencePriorRefusal(kind, backlog[kind], base.pushed, base.pushedAt); refused {
			errs = append(errs, message)
		}
	}
	return errs, notice
}

// joinNotices joins the non-empty notices into the one report line the check
// prints, each ending where the report adds its full stop.
func joinNotices(notices ...string) string {
	var held []string
	for _, notice := range notices {
		if notice != "" {
			held = append(held, notice)
		}
	}
	return strings.Join(held, ".\n")
}

// checkZeRolesInText refuses a role a summary's `Ze roles` row declares when
// its RFC text never names it as whole words after roleKey, read through the
// loaded quote source (loadQuoteSource). A declared role the RFC never uses
// ("observer" for an RFC about speakers) is held by no bound role, so every
// row would pass against it. Only a summary holding a quoted {not-applicable}
// row is judged, since no other row is held against the declaration; and a
// summary whose RFC text is absent is refused, because the roles cannot be
// found in a text nobody has.
func checkZeRolesInText(reader *evidenceReader, metas map[string]Meta, requirements []Requirement) []string {
	judged := map[string]bool{}
	var errs []string
	for i := range requirements {
		req := &requirements[i]
		if req.Annotation == nil || req.Annotation.Kind != AnnotationNotApplicable || req.Annotation.BoundRole == "" {
			continue
		}
		if judged[req.RFC] {
			continue
		}
		judged[req.RFC] = true
		source, err := loadQuoteSource(reader.sources, reader.tree, req.RFC)
		var tb textbuf.Buffer
		if err != nil {
			errs = append(errs, tb.Str(req.Source).Str(": the Meta `").Str(metaZeRoles).
				Str("` row cannot be checked: ").Str(uncutSourceGap(err)).String())
			continue
		}
		if source == nil {
			errs = append(errs, tb.Str(req.Source).Str(": the Meta `").Str(metaZeRoles).Str("` row cannot be checked, because standards/rfc/full/").
				Str(req.RFC).Str(".txt is absent; fetch it with `curl -o standards/rfc/full/").Str(req.RFC).
				Str(".txt https://www.rfc-editor.org/rfc/").Str(req.RFC).Str(".txt`").String())
			continue
		}
		for _, role := range metas[req.RFC].ZeRoles {
			if source.holdsWords(roleKey(role)) {
				continue
			}
			var line textbuf.Buffer
			errs = append(errs, line.Str(req.Source).Str(": the Meta `").Str(metaZeRoles).Str("` row declares ").Str(pyRepr(role)).
				Str(", which standards/rfc/full/").Str(req.RFC).Str(".txt never names; name each role ze fills in the RFC's own words, so a bound role can be told from it").String())
		}
	}
	return errs
}

// holdsWords answers whether any section of the RFC holds key as whole words
// once the section passes through roleKey, as a declared role is compared.
func (q *quoteSource) holdsWords(key string) bool {
	for i := range q.sections {
		if containsWords(roleKey(q.sections[i].body), key) {
			return true
		}
	}
	return false
}

// evidenceRowIsNew answers whether this row's evidence was added or changed
// since HEAD^ or since the pushed branch. A row is untouched only when both
// record it unchanged, so a row one red commit added while it backfilled
// another, keeping the count level, is still new in the next commit. A clone
// with no pushed branch judges against HEAD^ alone. A row of a summary HEAD^
// could not parse is judged against the pushed branch only, and is new
// without one: a summary nobody could read never shelters a row. No row is
// new when HEAD^ is absent.
func evidenceRowIsNew(req *Requirement, base evidenceBaseline) bool {
	if base.state != priorRead {
		return false
	}
	fingerprint := evidenceFingerprint(req)
	if base.unreadable[req.RFC] {
		return !base.pushedRead || !heldUnchanged(base.pushedPrints, req.RID, fingerprint)
	}
	if !heldUnchanged(base.prints, req.RID, fingerprint) {
		return true
	}
	return base.pushedRead && !heldUnchanged(base.pushedPrints, req.RID, fingerprint)
}

// carriesEvidenceForm answers whether an annotation is written in its kind's
// evidence form (a quote, a heading, or a layer path), as against a row
// written before the kind carried evidence.
func carriesEvidenceForm(annotation *Annotation) bool {
	return annotation.Quote != "" || annotation.Heading != "" || annotation.LayerPath != ""
}

// heldUnchanged answers whether prints records rid with this fingerprint. An
// id it never held is a row added since, so it answers false.
func heldUnchanged(prints map[string]string, rid, fingerprint string) bool {
	held, existed := prints[rid]
	return existed && held == fingerprint
}

// evidenceCountRefusal compares one kind's count of untouched rows lacking
// evidence, the rows counted, with its committed count. No counted row
// carries an evidence form: checkExclusionEvidence refuses such a row by id.
func evidenceCountRefusal(kind string, committed int, counted []string) (string, bool) {
	count := len(counted)
	if count == committed {
		return "", false
	}
	if committed == 0 {
		// Full refusal: checkExclusionEvidence already refused each row by id.
		return "", false
	}
	var tb textbuf.Buffer
	if count < committed {
		tb.Str(evidenceBacklogRel).Str(": ").Int(int64(count)).Str(" {").Str(kind).
			Str("} rows lack their evidence, and the committed count is ").Int(int64(committed)).Str(". ")
		return tb.Str("The count may only fall, so the file records the fall: set the line to `").
			Str(kind).Byte(' ').Int(int64(count)).Str("` in this commit").String(), true
	}
	// Never advise raising the line: a higher line is refused as a rise.
	tb.Str(evidenceBacklogRel).Str(": ").Int(int64(count)).Str(" {").Str(kind).
		Str("} rows the commit left alone lack their evidence, and the committed count is ").Int(int64(committed)).
		Str(". None of them carries an evidence form, so the line stands below the rows it counts, and the line never rises: give ").
		Int(int64(count - committed)).Str(" of these rows the evidence their kind owes: ")
	writeRowsNamed(&tb, counted)
	return tb.Str(". ").Str(evidenceFormat(kind)).String(), true
}

// writeRowsNamed writes rows comma-separated, at most countedRowsNamedMax of
// them, then how many more there are.
func writeRowsNamed(tb *textbuf.Buffer, rows []string) {
	for i, row := range rows {
		if i == countedRowsNamedMax {
			tb.Str(", and ").Int(int64(len(rows) - countedRowsNamedMax)).Str(" more")
			return
		}
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(row)
	}
}

// evidencePriorRefusal refuses a committed count above the one an earlier
// commit holds for the same kind: HEAD^'s, or the pushed branch's. prior is
// nil when no such commit held the file, and then nothing is compared; at
// names where prior was read.
func evidencePriorRefusal(kind string, committed int, prior map[string]int, at string) (string, bool) {
	held, counted := prior[kind]
	if !counted {
		return "", false
	}
	if committed <= held {
		return "", false
	}
	var tb textbuf.Buffer
	return tb.Str(evidenceBacklogRel).Str(": the {").Str(kind).Str("} count rose from ").Int(int64(held)).
		Str(" at ").Str(at).Str(" to ").Int(int64(committed)).
		Str("; the committed count never rises above HEAD^'s or the pushed ").Str(backlogRevision).
		Str("'s. Set the line back to `").Str(kind).Byte(' ').Int(int64(held)).
		Str("`, and give each row added or changed since then the evidence its kind owes rather than counting it").String(), true
}

// readEvidenceBacklog reads the committed count of each evidence kind from
// the working tree. An unreadable file is a refusal: a ratchet with no
// committed count judges nothing, and passing it silently is how a guard
// stops guarding.
func readEvidenceBacklog(tree string) (map[string]int, string) {
	raw, err := os.ReadFile(filepath.Join(tree, evidenceBacklogRel)) //nolint:gosec // the path is the checkout's own committed backlog file, not input
	if err != nil {
		return nil, evidenceBacklogRel + ": cannot read the committed evidence counts (" + err.Error() +
			"). Restore the file from git: it holds one `<kind> <count>` line for each of " +
			strings.Join(evidenceKinds, ", ")
	}
	return parseEvidenceBacklog(string(raw), evidenceBacklogRel)
}

// parseHistoricalBacklog is parseEvidenceBacklog over a committed copy of the
// file, with each line of a retired kind (retiredEvidenceKinds) skipped.
func parseHistoricalBacklog(text, source string) (map[string]int, string) {
	var kept strings.Builder
	for line := range strings.SplitSeq(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && slices.Contains(retiredEvidenceKinds, fields[0]) {
			// Keep the line count, so a refusal names the line it read.
			kept.WriteString("\n")
			continue
		}
		kept.WriteString(line)
		kept.WriteString("\n")
	}
	return parseEvidenceBacklog(kept.String(), source)
}

// parseEvidenceBacklog reads one `<kind> <count>` line per kind from text,
// naming source in each refusal. An unknown kind, a malformed count or a
// missing kind is a refusal.
func parseEvidenceBacklog(text, source string) (map[string]int, string) {
	backlog := map[string]int{}
	for number, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		where := source + ":" + strconv.Itoa(number+1)
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return nil, where + ": expected `<kind> <count>`, got " + pyRepr(line) + "; write one kind and its count"
		}
		if !slices.Contains(evidenceKinds, fields[0]) {
			return nil, where + ": " + pyRepr(fields[0]) + " is not a kind this ratchet counts; use one of " +
				strings.Join(evidenceKinds, ", ")
		}
		count, err := strconv.Atoi(fields[1])
		if err != nil {
			return nil, where + ": the count " + pyRepr(fields[1]) + " is not a whole number; write the number of rows lacking evidence"
		}
		if count < 0 {
			return nil, where + ": the count " + fields[1] + " is negative; write the number of rows lacking evidence"
		}
		if _, twice := backlog[fields[0]]; twice {
			return nil, where + ": a second line counts {" + fields[0] + "}; keep one line per kind"
		}
		backlog[fields[0]] = count
	}
	for _, kind := range evidenceKinds {
		if _, held := backlog[kind]; !held {
			return nil, source + ": no line counts {" + kind + "}; add `" + kind + " <count>`"
		}
	}
	return backlog, ""
}
