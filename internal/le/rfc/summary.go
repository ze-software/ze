// Design: docs/architecture/core-design.md -- the registry of RFC obligations
// Overview: rfc.go -- the types, the paths and the closed sets every reader here shares
//
// summary.go reads standards/rfc/short/*.md. Every checklist id is permanent. Its form,
// stem and ordinal are checked here; agreement with the cited section is
// checked at allocation by checkIDAllocation, so correcting a citation keeps
// the id that tests and evidence already reference.
package rfc

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The section-citation readers. Three styles are in the wild: "(§5.3)",
// "(Section 6)" and "(S4.1)".
//
// Python writes the third as `\bS(?=\d)` and RE2 has no lookahead, so each
// branch captures its own section here and the first non-empty group wins. The
// bare-S branch demands the digit the lookahead demanded, which is what stops
// SHOULD and SHALL matching and what keeps the S of "AS4" out.
var (
	sectionRE     = regexp.MustCompile(reSection())
	crossRFCSecRE = regexp.MustCompile(reCrossRFCSec())
	idSectionRE   = regexp.MustCompile(reIDSection())
)

const (
	secBody  = `[0-9A-Za-z]+(?:\.[0-9A-Za-z]+)*`
	secDigit = `\d[0-9A-Za-z]*(?:\.[0-9A-Za-z]+)*`
)

func reSection() string {
	var tb textbuf.Buffer
	return tb.Str(`(?:§\s*(`).Str(secBody).Str(`)|\bSection\s+(`).Str(secBody).
		Str(`)|\bS(`).Str(secDigit).Str(`))`).String()
}

func reIDSection() string {
	var tb textbuf.Buffer
	return tb.Byte('^').Str(secBody).Byte('$').String()
}

func reCrossRFCSec() string {
	var tb textbuf.Buffer
	return tb.Str(`RFC\s*\d+\s*(?:§\s*[0-9A-Za-z.]+|\bSection\s+[0-9A-Za-z.]+|\bS\d[0-9A-Za-z.]*)`).String()
}

// firstSection answers the first section cited in text, or "" when none is.
func firstSection(text string) string {
	found := sectionRE.FindStringSubmatch(text)
	if found == nil {
		return ""
	}
	for _, group := range found[1:] {
		if group != "" {
			return strings.TrimSpace(group)
		}
	}
	return ""
}

// extractSection answers the section an id anchors to: the FIRST section of
// THIS RFC that the line cites, or noSection when the line cites none of its
// own.
//
// The citation is the TRAILING parenthetical by convention, and that
// distinction is load-bearing: a requirement whose prose mentions another
// section first must anchor to the section it is FROM, not the one it refers
// TO. A cite naming another document is scrubbed first, because anchoring an
// RFC 1071 requirement to RFC 2328's §A.3.1 would name the wrong document.
func extractSection(text string) string {
	scrubbed := crossRFCSecRE.ReplaceAllString(text, "")

	if tail := trailingParenRE.FindStringSubmatch(scrubbed); tail != nil {
		if sec := firstSection(tail[1]); sec != "" {
			return sec
		}
	}
	if sec := firstSection(scrubbed); sec != "" {
		return sec
	}
	return noSection
}

// Quote answers the part of the row's text that states the RFC's own sentence:
// everything before the trailing section parenthetical. Text keeps the
// parenthetical, because extractSection and RequirementSHA read it there.
//
// Only the LAST parenthetical is cut, and only when it cites a section, so a
// quote carrying "(in octets)" keeps it. Markers are already gone: stripMarkers
// peels only trailing `{...}` groups, so a brace inside the quote stays in it.
// A row whose trailing parenthetical cites no section answers its whole text,
// and the check then refuses it for the missing anchor.
func (r *Requirement) Quote() string {
	loc := trailingParenRE.FindStringSubmatchIndex(r.Text)
	if len(loc) < 4 {
		return r.Text
	}
	if firstSection(r.Text[loc[2]:loc[3]]) == "" {
		return r.Text
	}
	return strings.TrimSpace(r.Text[:loc[0]])
}

// parseAnnotation reads one `{kind: reason}` body.
func parseAnnotation(body, where string, register KeywordRegister) (*Annotation, error) {
	var tb textbuf.Buffer
	kind, rest, separated := strings.Cut(body, ":")
	kind = strings.TrimSpace(kind)
	rest = strings.TrimSpace(rest)
	declaration, known := annotationKinds[kind]
	if !separated {
		if known && declaration.format != "" {
			return nil, parseErr(tb.Str(where).Str(": annotation needs a register id and a reason. ").Str(declaration.format))
		}
		return nil, parseErr(tb.Str(where).Str(": annotation {").Str(body).
			Str("} has no reason. Every annotation must justify itself: {kind: why}"))
	}
	if !known {
		known := append(AnnotationKinds(), SupersededKind, UpdatedByKind, IntentKind)
		slices.Sort(known)
		return nil, parseErr(tb.Str(where).Str(": unknown annotation kind ").Str(pyRepr(kind)).
			Str("; expected one of ").Str(pyRepr(known)))
	}
	if rest == "" {
		if declaration.format != "" {
			return nil, parseErr(tb.Str(where).Str(": annotation needs a register id and a reason. ").Str(declaration.format))
		}
		return nil, parseErr(tb.Str(where).Str(": annotation {").Str(kind).
			Str("} has an empty reason. A bare annotation is an escape hatch; say why."))
	}
	if declaration.parse == nil {
		return &Annotation{Kind: kind, Reason: rest}, nil
	}
	annotation, err := declaration.parse(rest, where, register)
	if err != nil {
		return nil, &ParseError{msg: err.Error()}
	}
	return annotation, nil
}

// parseSinglePolarity reads the one required polarity and why the other has
// no input to drive it.
func parseSinglePolarity(rest, where string, _ KeywordRegister) (*Annotation, error) {
	var tb textbuf.Buffer
	polarity, why, _ := strings.Cut(rest, ";")
	polarity = strings.TrimSpace(polarity)
	why = strings.TrimSpace(why)
	if !polarities[polarity] {
		return nil, parseErr(tb.Str(where).Str(": single-polarity needs a polarity from ").
			Str(pyRepr(Polarities())).Str(", got ").Str(pyRepr(polarity)).
			Str(". Format: {single-polarity: negative; why}"))
	}
	if why == "" {
		return nil, parseErr(tb.Str(where).
			Str(": single-polarity needs a reason explaining why the other ").
			Str("polarity cannot be tested. Format: {single-polarity: negative; why}"))
	}
	return &Annotation{Kind: AnnotationSinglePolarity, Polarity: polarity, Reason: why}, nil
}

var partialRE = regexp.MustCompile(`^tested\s+("(?:[^"\\]|\\.)*")\s*;\s*gap\s+("(?:[^"\\]|\\.)*")\s*;\s*(\S.*)$`)

// parsePartial keeps the entire declaration for publication and audit binding.
func parsePartial(rest, where string, _ KeywordRegister) (*Annotation, error) {
	parts := partialRE.FindStringSubmatch(rest)
	if parts == nil {
		return nil, fmt.Errorf("%s: {partial} needs tested \"<span>\"; gap \"<span>\"; <reason with path.go::Symbol>", where)
	}
	a := &Annotation{Kind: AnnotationPartial, Reason: rest}
	if err := json.Unmarshal([]byte(parts[1]), &a.Tested); err != nil {
		return nil, fmt.Errorf("%s: {partial} tested selector: %w", where, err)
	}
	if err := json.Unmarshal([]byte(parts[2]), &a.Gap); err != nil {
		return nil, fmt.Errorf("%s: {partial} gap selector: %w", where, err)
	}
	a.Producer = producerRE.FindString(parts[3])
	if a.Producer == "" {
		return nil, fmt.Errorf("%s: {partial} explanation needs a production path.go::Symbol", where)
	}
	if strings.TrimSpace(strings.Replace(parts[3], a.Producer, "", 1)) == "" {
		return nil, fmt.Errorf("%s: {partial} needs an explanation of missing behavior, not a producer alone", where)
	}
	path := producerFile(a.Producer)
	if filepath.IsAbs(path) {
		return nil, fmt.Errorf("%s: {partial} producer must be repo-relative", where)
	}
	if slices.Contains(strings.Split(path, "/"), "..") {
		return nil, fmt.Errorf("%s: {partial} producer must remain inside the repository", where)
	}
	if strings.HasSuffix(path, "_test.go") {
		return nil, fmt.Errorf("%s: {partial} producer names a test, not production code", where)
	}
	return a, nil
}

// The two selectors a {partial} annotation names, as its refusals spell them.
const (
	partialSelectorTested = "tested"
	partialSelectorGap    = "gap"
)

// partialScopeRefusal checks locators, not new requirements. The parent still
// owes the unchanged source, section and minimum-length checks.
func partialScopeRefusal(req *Requirement) string {
	if req.Annotation == nil {
		return ""
	}
	if req.Annotation.Kind != AnnotationPartial {
		return ""
	}
	parent := quoteNeedle(req.Quote())
	tested := quoteNeedle(req.Annotation.Tested)
	gap := quoteNeedle(req.Annotation.Gap)
	for _, selector := range []struct{ name, text string }{{partialSelectorTested, tested}, {partialSelectorGap, gap}} {
		if selector.text == "" {
			return selector.name + " selector is empty"
		}
		start := strings.Index(parent, selector.text)
		if start < 0 {
			return selector.name + " selector is absent from the parent quote"
		}
		if strings.Contains(parent[start+1:], selector.text) {
			return selector.name + " selector must match exactly once in the parent quote"
		}
		if !partialWordBoundary(parent, start) {
			return selector.name + " selector starts inside a word"
		}
		if !partialWordBoundary(parent, start+len(selector.text)) {
			return selector.name + " selector ends inside a word"
		}
	}
	if tested == parent {
		return "tested selector must not be the whole parent quote"
	}
	startTested, startGap := strings.Index(parent, tested), strings.Index(parent, gap)
	if startTested < startGap+len(gap) && startGap < startTested+len(tested) {
		return "tested and gap selectors overlap"
	}
	return ""
}

func partialWordBoundary(text string, offset int) bool {
	if offset == 0 {
		return true
	}
	if offset == len(text) {
		return true
	}
	left, _ := utf8.DecodeLastRuneInString(text[:offset])
	right, _ := utf8.DecodeRuneInString(text[offset:])
	return !partialWordRune(left) || !partialWordRune(right)
}

func partialWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

// producerRE reads the `<path>.go::<Symbol>` a {lower-layer} reason must name.
// The symbol half takes a method's receiver too, because the producer that
// installs into a layer is as often a method as a plain function. A method is
// `installer.apply`, the fingerprint key's spelling for a pointer and a value
// receiver alike; the method expression `(*installer).apply` is read too, so
// resolveProducer can refuse it naming that spelling rather than the reason
// reading as if it named no producer at all.
var producerRE = regexp.MustCompile(`([\w./-]+\.go)::(\(\*?[A-Za-z_]\w*\)\.|[A-Za-z_]\w*\.)?([A-Za-z_]\w*)`)

// lowerLayerFormat is the one format sentence every {lower-layer} refusal ends
// with, so an author reading any of them is shown the same shape.
const lowerLayerFormat = "Format: {lower-layer: <layer>; <path>.go::<Symbol> installs <what>, and <layer> performs the behavior}"

// parseLowerLayer reads `{lower-layer: <layer>; why}` and demands both facts
// the kind rests on.
//
// The layer says WHO performs the behavior and the producer says what Ze puts
// there for it, as `<path>.go::<Symbol>`. Neither is decoration: a kind that
// says "something under us does this" with nothing named is assertable rather
// than checkable, which is how {not-applicable} became a set of 915 judgements
// no reader can check (owner ruling, 2026-08-31). checkLowerLayerProducer then
// holds the producer against the tree, so the claim can go stale and be found.
func parseLowerLayer(rest, where string, _ KeywordRegister) (*Annotation, error) {
	var tb textbuf.Buffer
	layer, why, found := strings.Cut(rest, ";")
	layer = strings.TrimSpace(layer)
	why = strings.TrimSpace(why)
	if !found || layer == "" || why == "" {
		return nil, parseErr(tb.Str(where).
			Str(": {lower-layer} needs the layer that performs the behavior, then a reason. ").
			Str(lowerLayerFormat))
	}
	producer := producerRE.FindString(why)
	if producer == "" {
		return nil, parseErr(tb.Str(where).
			Str(": {lower-layer} names no producer, so nothing in this tree can falsify it. ").
			Str("Name the function that installs into ").Str(layer).
			Str(", as <path>.go::<Symbol>. ").Str(lowerLayerFormat))
	}
	// A test names no producer. It is the one shape that would satisfy the
	// demand above while installing nothing into any layer, and the kind rests
	// on what Ze PUTS THERE.
	if strings.HasSuffix(producerFile(producer), "_test.go") {
		return nil, parseErr(tb.Str(where).
			Str(": {lower-layer} names the test ").Str(producer).
			Str(" as its producer. A test installs nothing into ").Str(layer).
			Str("; name the code that does. ").Str(lowerLayerFormat))
	}
	// Reason keeps the WHOLE body, layer included. Layer and Producer are views
	// of it rather than fields carved out of it, so every renderer that prints
	// `{kind} reason` publishes both facts with no knowledge of this kind, and
	// the site cannot lose the layer on its way to a page. LayerPath is read
	// from the layer and may be empty: a row written before the kind carried
	// it still parses, and the evidence ratchet ((*evidenceReader).gap) owes it.
	var layerPath string
	if found := layerPathRE.FindStringSubmatch(layer); found != nil {
		layerPath = found[1]
	}
	return &Annotation{Kind: AnnotationLowerLayer, Layer: layer, Producer: producer,
		LayerPath: layerPath, Reason: strings.TrimSpace(rest)}, nil
}

// layerPathRE reads the path a {lower-layer} layer names for its component:
// `linux:CONFIG_<option>`, `go:<standard library package>` or
// `vendor/<vendored module path>`, as a token of its own inside the layer.
var layerPathRE = regexp.MustCompile(`(?:^|[\s(,])((?:linux|go):[\w./+-]+|vendor/[\w./+-]+)`)

// notApplicableFormat is the one format sentence every {not-applicable}
// evidence refusal ends with, so an author reading any of them is shown the
// same shape. The quote comes first, as in {feature-declined}. The roles Ze
// fills are declared once per summary, in its Meta table (metaZeRoles).
const notApplicableFormat = `Format: {not-applicable: "<the RFC's own sentence, from the row's cited section, scoping the obligation to a role>"; binds <the specific role that sentence names>; <why that role is not one ze fills>}, with the roles ze fills declared once in the summary's Meta table as ` + "`| Ze roles | <role>, <role> |`"

// notApplicableBoundPrefix opens the bound-role segment of a {not-applicable}
// evidence payload.
const notApplicableBoundPrefix = "binds "

// parseNotApplicable reads `{not-applicable: "<quote>"; binds <bound role>; why}`.
//
// The QUOTE is the RFC's own sentence, in the section the row cites, that
// scopes the obligation to a role; the BOUND ROLE is that role, named in the
// quote. Together with the roles Ze fills, which the summary declares once in
// its Meta table and checkNotApplicableRoles holds every bound role against,
// they are the fact that the obligation does not bind Ze, where a bare reason
// is a judgement nobody can check (owner ruling, 2026-10-29). The section the
// quote sits in is the evidence reader's to judge, because only it reads the
// RFC text.
//
// A reason that does not open with a double quote is a row written before the
// kind carried evidence. It still parses, with Quote empty, because refusing
// it here would fail every summary that holds one; the evidence ratchet
// (checkExclusionEvidence) owes it instead. A reason that opens with a quote
// has chosen the evidence form and is held to it.
//
// In a lowercase-register document (registerLowercase) the quote's lowercase
// "must" is its keyword, and the reason may open with the sentence of another
// section that names the bound role, `§<section> "<sentence>"; <why>`, when
// the obligation's own subject is no role (roleSentenceRefusal).
func parseNotApplicable(body, where string, register KeywordRegister) (*Annotation, error) {
	if keyword := featureHeadingRE.FindString(body); keyword != "" {
		return parseNotApplicableHeading(body, body[len(keyword):], where)
	}
	if !strings.HasPrefix(body, `"`) {
		return &Annotation{Kind: AnnotationNotApplicable, Reason: body}, nil
	}
	var tb textbuf.Buffer
	parts := featureDeclinedRE.FindStringSubmatch(body)
	if parts == nil {
		return nil, parseErr(tb.Str(where).
			Str(": {not-applicable} opens with a quote but does not close it before a `;`. ").
			Str(notApplicableFormat))
	}
	quote := strings.TrimSpace(parts[1])
	if len(quote) < minFeatureQuote {
		return nil, parseErr(tb.Str(where).
			Str(": {not-applicable} quotes ").Str(pyRepr(quote)).
			Str(", which is under ").Int(int64(minFeatureQuote)).
			Str(" characters and identifies no sentence. Quote the words that scope the obligation to a role. ").
			Str(notApplicableFormat))
	}
	boundSegment, why, _ := strings.Cut(parts[2], ";")
	bound, binds := strings.CutPrefix(strings.TrimSpace(boundSegment), notApplicableBoundPrefix)
	if !binds {
		// No `binds` prefix names no role, the same as `binds` with none after it.
		bound = ""
	}
	bound = strings.TrimSpace(bound)
	why = strings.TrimSpace(why)
	if bound == "" {
		return nil, parseErr(tb.Str(where).
			Str(": {not-applicable} names no role the quoted sentence binds; write `binds <role>` after the quote, naming the role the sentence names. ").
			Str(notApplicableFormat))
	}
	// A generic role is refused first: whatever the quote, it names no party
	// a reader could tell from ze.
	if genericRole(bound) {
		return nil, parseErr(tb.Str(where).
			Str(": {not-applicable} binds ").Str(pyRepr(bound)).
			Str(", a word for any party to a protocol, so nothing shows the sentence leaves ze out. Name the specific role the RFC defines (a route reflector, a DHCP relay agent), or quote the sentence that names one. ").
			Str(notApplicableFormat))
	}
	if roleNamesNoParty(bound) {
		return nil, parseErr(tb.Str(where).
			Str(": {not-applicable} binds ").Str(pyRepr(bound)).
			Str(", which names no party: its words are pronouns, determiners, scoping words or negations, so it stands for a party named elsewhere or for none. Name the specific role the quoted sentence names (a route reflector, a DHCP relay agent). ").
			Str(notApplicableFormat))
	}
	role, why, err := parseRoleSentence(why, where)
	if err != nil {
		return nil, err
	}
	// The bound role is the subject the quoted obligation binds, the role a
	// scoping sentence with no keyword names, or in a lowercase-register RFC the
	// role a sentence of another section names (boundRoleRefusal). Whether
	// the obligation is the row's own sentence, and whether each quote is a
	// whole sentence of its section, needs the row and the RFC text, and is
	// judged by (*evidenceReader).gap.
	if refusal, refused := boundRoleRefusal(quote, bound, role, register); refused {
		return nil, parseErr(tb.Str(where).Str(refusal).Str(notApplicableFormat))
	}
	if why == "" {
		return nil, parseErr(tb.Str(where).
			Str(": {not-applicable} gives no reason after the role. Say why ").Str(bound).
			Str(" is not a role ze fills. ").Str(notApplicableFormat))
	}
	// Reason keeps the WHOLE body, as {feature-declined}'s does, so every
	// renderer that prints `{kind} reason` publishes the quote and the role.
	return &Annotation{Kind: AnnotationNotApplicable, Quote: quote, BoundRole: bound,
		RoleSection: role.section, RoleSentence: role.sentence, Reason: strings.TrimSpace(body)}, nil
}

// parseNotApplicableHeading reads `{not-applicable: heading "<heading words>";
// binds <role>; <why>}` for an RFC section whose heading scopes every
// obligation under it to a role Ze does not fill (such as Zone Signing or IANA
// Considerations). The heading words are checked against the titles of the
// row's cited section and its ancestors in (*evidenceReader).roleHeadingGap,
// and the bound role is held to the same non-generic and Meta.ZeRoles checks
// as a quoted {not-applicable} row.
func parseNotApplicableHeading(rest, body, where string) (*Annotation, error) {
	var tb textbuf.Buffer
	parts := featureDeclinedRE.FindStringSubmatch(body)
	if parts == nil {
		return nil, parseErr(tb.Str(where).
			Str(": {not-applicable} heading needs the section heading words in double quotes, then `binds <role>; <why>`. ").
			Str(notApplicableFormat))
	}
	words := strings.TrimSpace(parts[1])
	if len(words) < minHeadingWords {
		return nil, parseErr(tb.Str(where).
			Str(": {not-applicable} heading names ").Str(pyRepr(words)).
			Str(", which is under ").Int(int64(minHeadingWords)).
			Str(" characters and identifies no section heading. ").
			Str(notApplicableFormat))
	}
	boundSegment, why, _ := strings.Cut(parts[2], ";")
	bound, binds := strings.CutPrefix(strings.TrimSpace(boundSegment), notApplicableBoundPrefix)
	if !binds {
		bound = ""
	}
	bound = strings.TrimSpace(bound)
	why = strings.TrimSpace(why)
	if bound == "" {
		return nil, parseErr(tb.Str(where).
			Str(": {not-applicable} heading names no role the section binds; write `binds <role>` after the heading words. ").
			Str(notApplicableFormat))
	}
	if genericRole(bound) {
		return nil, parseErr(tb.Str(where).
			Str(": {not-applicable} binds ").Str(pyRepr(bound)).
			Str(", a word for any party to a protocol, so nothing shows the section leaves ze out. Name the specific role the RFC defines. ").
			Str(notApplicableFormat))
	}
	if roleNamesNoParty(bound) {
		return nil, parseErr(tb.Str(where).
			Str(": {not-applicable} binds ").Str(pyRepr(bound)).
			Str(", which names no party: its words are pronouns, determiners, scoping words or negations. Name the specific role the section binds. ").
			Str(notApplicableFormat))
	}
	if why == "" {
		return nil, parseErr(tb.Str(where).
			Str(": {not-applicable} heading gives no reason after the role. Say why ").Str(bound).
			Str(" is not a role ze fills. ").Str(notApplicableFormat))
	}
	return &Annotation{Kind: AnnotationNotApplicable, Heading: words, BoundRole: bound,
		Reason: strings.TrimSpace(rest)}, nil
}

// parseRoleSentence reads the role sentence a {not-applicable} reason may
// open with, `§<section> "<sentence>"; <why>`, answering it and the why after
// it. A reason that does not open with `§` names none and is answered whole.
// The section is held to featureSectionIDRE, as {feature-declined}'s is, and
// the sentence to minFeatureQuote; whether the RFC may name a role this way,
// and whether the sentence names the bound role, is boundRoleRefusal's.
func parseRoleSentence(why, where string) (roleSentence, string, error) {
	var tb textbuf.Buffer
	found := featureSectionRE.FindStringSubmatch(why)
	if found == nil {
		if strings.HasPrefix(why, "§") {
			return roleSentence{}, "", parseErr(tb.Str(where).
				Str(": {not-applicable} opens its reason with a § but names no section before a quoted sentence. ").
				Str(notApplicableFormat))
		}
		return roleSentence{}, why, nil
	}
	section := found[1]
	if !featureSectionIDRE.MatchString(section) {
		return roleSentence{}, "", parseErr(tb.Str(where).
			Str(": {not-applicable} names its role sentence from §").Str(section).
			Str(", which is no section id an RFC heading carries (2, 2.2, A.1). ").Str(notApplicableFormat))
	}
	parts := featureDeclinedRE.FindStringSubmatch(why[len(found[0]):])
	if parts == nil {
		return roleSentence{}, "", parseErr(tb.Str(where).
			Str(": {not-applicable} names §").Str(section).
			Str(" for its role sentence, but no double-quoted sentence closed by a `;` and a reason follows it. ").
			Str(notApplicableFormat))
	}
	sentence := strings.TrimSpace(parts[1])
	if len(sentence) < minFeatureQuote {
		return roleSentence{}, "", parseErr(tb.Str(where).
			Str(": {not-applicable} quotes the role sentence ").Str(pyRepr(sentence)).
			Str(", which is under ").Int(int64(minFeatureQuote)).
			Str(" characters and identifies no sentence. ").Str(notApplicableFormat))
	}
	return roleSentence{section: section, sentence: sentence}, strings.TrimSpace(parts[2]), nil
}

// featureDeclinedRE splits `"<quote>"; <why>`: a double-quoted span, then the
// reason. {not-applicable}'s evidence form opens the same way, so
// parseNotApplicable reads it with this expression too. The quote is read by
// its own quotation marks rather than by the `;` {lower-layer} cuts on,
// because an RFC sentence carries semicolons of its own and cutting on the
// first one would truncate the quote the gate goes and checks.
var featureDeclinedRE = regexp.MustCompile(`^"([^"]+)"\s*;\s*(\S.*)$`)

// featureDeclinedFormat is the one format sentence every {feature-declined}
// refusal ends with, so an author reading any of them is shown the same shape.
const featureDeclinedFormat = `Format: {feature-declined: "<the RFC's own sentence making the feature optional>"; <path>.go::<Symbol> does <the narrower thing ze chose>}, or {feature-declined: §<section> "<that sentence>"; ...} when the sentence is in another section than the row's, or {feature-declined: "<the RFC's sentence making the obligation conditional on the feature's use>"; ze never <condition>: <path>.go::<Symbol> <how>}, or {feature-declined: heading "<the feature words the title of the row's section or of an ancestor names>"; ze never <uses the feature>: <path>.go::<Symbol> <how>}`

// featureSectionRE reads the section a {feature-declined} payload may name for
// its quote, `§<section>` and a blank, ahead of the quote. The section is a
// token holding neither a blank nor a quotation mark, so `§ "..."` and
// `§3"..."` leave the payload unmatched and featureDeclinedRE refuses it with
// the format. The token is then held to featureSectionIDRE.
var featureSectionRE = regexp.MustCompile(`^§([^\s"]+)\s+`)

// featureSectionIDRE is the shape of a section id an RFC heading carries, as
// sectionHeadingRE reads one: a number or an appendix letter, then dot-joined
// numbers (2, 2.2, 4.1.3, A, A.1). A token of any other shape (`2.2;`,
// `2.foo`, `2.`) is refused at parse time, because no heading carries it and
// featureQuoteGap holds the quote to the exact heading named.
var featureSectionIDRE = regexp.MustCompile(`^(?:\d+|[A-Z]\d*)(?:\.\d+)*$`)

// featureHeadingRE reads the keyword of a {feature-declined} heading form,
// `heading` and a blank, ahead of the quoted feature words. It takes the
// place `§<section>` takes in the sectioned form: a token before the quote
// that says what the quote is held to.
var featureHeadingRE = regexp.MustCompile(`^heading\s+`)

// minHeadingWords is the fewest characters a heading form's feature word, a
// content word no generic heading uses (featureWords), holds unless the owner
// named it. Two letters ("ID", "IP") name no feature a heading can be told
// apart by, while RFC 8907's "CHAP" is four; a two-letter word passes only as
// the whole words of a `Declined features` entry, as RFC 4577's "PE" does
// (checkDeclinedFeatureHeadings).
const minHeadingWords = 3

// minFeatureQuote is the shortest quoted span that identifies a sentence.
//
// It is minCorrectionQuote, and deliberately the same number: both are a quote
// held against the RFC's own text to authorize doing less than the checklist
// line says, so two thresholds would be one rule two files could disagree
// about.
const minFeatureQuote = minCorrectionQuote

// parseFeatureDeclined reads `{feature-declined: "<quote>"; why}`, or
// `{feature-declined: §<section> "<quote>"; why}` naming the section the quote
// comes from, or the heading form `{feature-declined: heading "<feature
// words>"; why}` (parseFeatureHeading), and demands both facts the kind rests
// on.
//
// The QUOTE is the RFC's own sentence that makes the feature optional or
// conditional, and checkFeatureDeclined finds it in standards/rfc/full/<stem>.txt. The
// PRODUCER is the function that does the narrower thing Ze chose, as
// `<path>.go::<Symbol>`, and the same check finds it in this tree. Neither is
// decoration: a kind that says "Ze does not do that" with nothing named is
// assertable rather than checkable, which is how {not-applicable} became a set
// of 915 judgements no reader can check (owner ruling, 2026-08-31).
func parseFeatureDeclined(rest, where string, _ KeywordRegister) (*Annotation, error) {
	var tb textbuf.Buffer
	if keyword := featureHeadingRE.FindString(rest); keyword != "" {
		return parseFeatureHeading(rest, rest[len(keyword):], where)
	}
	body, section := rest, ""
	if named := featureSectionRE.FindStringSubmatch(rest); named != nil {
		body, section = rest[len(named[0]):], named[1]
	}
	if section != "" && !featureSectionIDRE.MatchString(section) {
		return nil, parseErr(tb.Str(where).
			Str(": {feature-declined} names section ").Str(pyRepr(section)).
			Str(", which is not a section id. Write the RFC heading's own number: digits joined by dots ").
			Str("(2, 2.2, 4.1.3), or an appendix letter and its numbers (A, A.1), with a blank before the quote. ").
			Str(featureDeclinedFormat))
	}
	parts := featureDeclinedRE.FindStringSubmatch(body)
	if parts == nil {
		return nil, parseErr(tb.Str(where).
			Str(": {feature-declined} needs the RFC's own sentence in double quotes, then a reason. ").
			Str(featureDeclinedFormat))
	}
	quote, why := strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
	if len(quote) < minFeatureQuote {
		return nil, parseErr(tb.Str(where).
			Str(": {feature-declined} quotes ").Str(pyRepr(quote)).
			Str(", which is under ").Int(int64(minFeatureQuote)).
			Str(" characters and identifies no sentence. Quote the sentence that makes the feature optional, or the obligation conditional. ").
			Str(featureDeclinedFormat))
	}
	producer := producerRE.FindString(why)
	if producer == "" {
		return nil, parseErr(tb.Str(where).
			Str(": {feature-declined} names no producer, so nothing in this tree can falsify it. ").
			Str("Name the function that does the narrower thing ze chose, as <path>.go::<Symbol>. ").
			Str(featureDeclinedFormat))
	}
	// A test names no producer. It is the one shape that would satisfy the
	// demand above while deciding nothing about what Ze offers, and the kind
	// rests on what Ze BUILDS.
	if strings.HasSuffix(producerFile(producer), "_test.go") {
		return nil, parseErr(tb.Str(where).
			Str(": {feature-declined} names the test ").Str(producer).
			Str(" as its producer. A test decides nothing about what ze offers; name the code that does. ").
			Str(featureDeclinedFormat))
	}
	// Reason keeps the WHOLE body, quote included, for the same reason
	// {lower-layer} does: every renderer that prints `{kind} reason` publishes
	// both facts with no knowledge of this kind.
	return &Annotation{Kind: AnnotationFeatureDeclined, Quote: quote, QuoteSection: section,
		Producer: producer, Reason: strings.TrimSpace(rest)}, nil
}

// parseFeatureHeading reads the heading form's body, `"<feature words>";
// why`, after its `heading` keyword. The feature words must hold a word no
// heading of any RFC is named by (headingWordsGeneric), and the reason must
// name a producer outside a test, as every {feature-declined} reason does.
// Whether the summary's Meta table declares the feature and the word is long
// enough need the summary (checkDeclinedFeatureHeadings); whether a heading of
// the row's section names the words, and whether the reason carries the never
// clause, need the RFC and the tree, so the evidence ratchet judges them
// (featureHeadingGap).
func parseFeatureHeading(rest, body, where string) (*Annotation, error) {
	var tb textbuf.Buffer
	parts := featureDeclinedRE.FindStringSubmatch(body)
	if parts == nil {
		return nil, parseErr(tb.Str(where).
			Str(": {feature-declined} heading needs the feature words in double quotes, then a reason. ").
			Str(featureDeclinedFormat))
	}
	words, why := strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
	if headingWordsGeneric(words) {
		return nil, parseErr(tb.Str(where).
			Str(": {feature-declined} heading names ").Str(pyRepr(words)).
			Str(", whose words are only stopwords or words any heading uses (").Str(genericHeadingWords).
			Str("), so they name no feature. Write the feature's own name as the heading spells it, such as \"CHAP\" or \"DUID-LLT\". ").
			Str(featureDeclinedFormat))
	}
	producer := producerRE.FindString(why)
	if producer == "" {
		return nil, parseErr(tb.Str(where).
			Str(": {feature-declined} heading names no producer, so nothing in this tree can falsify it. ").
			Str("Name the function that shows ze never uses the feature, as <path>.go::<Symbol>. ").
			Str(featureDeclinedFormat))
	}
	if strings.HasSuffix(producerFile(producer), "_test.go") {
		return nil, parseErr(tb.Str(where).
			Str(": {feature-declined} heading names the test ").Str(producer).
			Str(" as its producer. A test decides nothing about what ze offers; name the code that does. ").
			Str(featureDeclinedFormat))
	}
	return &Annotation{Kind: AnnotationFeatureDeclined, Heading: words,
		Producer: producer, Reason: strings.TrimSpace(rest)}, nil
}

// rollupFormat is the one format sentence every {rollup} refusal ends with, so
// an author reading any of them is shown the same shape.
const rollupFormat = "Format: {rollup: <target>, <target>; why}, where a target is a requirement id (RFC4302-2.4-2) or a summary stem (rfc4301)"

// parseRollup reads `{rollup: <target>, <target>; why}` and demands the one
// fact the kind rests on: the rows it derives from.
//
// A target is a requirement id, held to idRE, or a summary stem, held to
// stemRE, and it is the FORM that is checked here: whether the corpus holds the
// row is checkRollupTargets's question, asked once every summary is loaded. A
// rollup with no target would assert a status nothing derives, which is the
// judgement this kind exists not to be; a target written twice is an author's
// slip that would otherwise count one row's state twice in the derivation.
//
// Reason keeps the WHOLE body, targets included, for the same reason
// {lower-layer} does: every renderer that prints `{kind} reason` publishes the
// target list with no knowledge of this kind, so a reader of any page can check
// the rows a rollup rests on.
func parseRollup(rest, where string, _ KeywordRegister) (*Annotation, error) {
	var tb textbuf.Buffer
	head, why, found := strings.Cut(rest, ";")
	head = strings.TrimSpace(head)
	why = strings.TrimSpace(why)
	if !found || head == "" || why == "" {
		return nil, parseErr(tb.Str(where).
			Str(": {rollup} needs at least one target, then a reason. ").Str(rollupFormat))
	}
	targets := strings.Split(head, ",")
	seen := make(map[string]bool, len(targets))
	for index, target := range targets {
		target = strings.TrimSpace(target)
		if !isRollupTargetForm(target) {
			return nil, parseErr(tb.Str(where).Str(": {rollup} target ").Str(pyRepr(target)).
				Str(" is neither a requirement id nor a summary stem. ").Str(rollupFormat))
		}
		if seen[target] {
			return nil, parseErr(tb.Str(where).Str(": {rollup} names ").Str(pyRepr(target)).
				Str(" twice. Each target derives once. ").Str(rollupFormat))
		}
		seen[target] = true
		targets[index] = target
	}
	return &Annotation{Kind: AnnotationRollup, Targets: targets,
		Reason: strings.TrimSpace(rest)}, nil
}

// isRollupTargetForm answers whether one target is shaped like a requirement
// id or like a summary stem. Neither form carries whitespace, so two ids an
// author forgot the comma between are refused as one malformed target rather
// than read as an id whose section contains a space.
func isRollupTargetForm(target string) bool {
	if target == "" || strings.ContainsAny(target, " \t") {
		return false
	}
	if idRE.MatchString(target) {
		return true
	}
	return stemRE.MatchString(target)
}

// producerFile answers the path half of a `<path>.go::<Symbol>` key, and the
// whole string when it carries no separator.
func producerFile(producer string) string {
	path, _, _ := strings.Cut(producer, "::")
	return path
}

// parseSuccessor reads `{superseded: restated RFC9568-5.2.3-2; why}` and its
// three sibling forms. The reason is mandatory on all four.
func parseSuccessor(body, where string) (*Successor, error) {
	var tb textbuf.Buffer
	_, rest, _ := strings.Cut(body, ":")
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return nil, parseErr(tb.Str(where).Str(": {").Str(SupersededKind).
			Str("} has an empty body. Say where the obligation went: {").
			Str(SupersededKind).Str(": ").Str(successorRestated).Str(" <ID>; why}, {").
			Str(SupersededKind).Str(": ").Str(successorDropped).Str("; why}, {").
			Str(SupersededKind).Str(": ").Str(successorUnextracted).Str(" <§section>; why} or {").
			Str(SupersededKind).Str(": ").Str(successorUnresolved).Str("; why}"))
	}
	head, reason, found := strings.Cut(rest, ";")
	reason = strings.TrimSpace(reason)
	if !found || reason == "" {
		return nil, parseErr(tb.Str(where).Str(": {").Str(SupersededKind).Str(": ").
			Str(strings.TrimSpace(head)).Str("} has no reason. A forward pointer nobody ").
			Str("explained is a pointer nobody checked; say what the successor does with ").
			Str("this obligation. Format: {").Str(SupersededKind).
			Str(": <disposition> [<ID>]; why}"))
	}
	parts := strings.Fields(head)
	disposition := ""
	if len(parts) > 0 {
		disposition = parts[0]
	}
	if !successorDispositions[disposition] {
		return nil, parseErr(tb.Str(where).Str(": unknown {").Str(SupersededKind).
			Str("} disposition ").Str(pyRepr(disposition)).Str("; expected one of ").
			Str(pyRepr(successorDispositionNames())))
	}
	if successorTargeted[disposition] {
		names := "successor section"
		// textbuf rather than `+`: Ze builds strings with textbuf by house style.
		var tb textbuf.Buffer
		example := tb.Str(successorUnextracted).Str(" §8.2.3").String()
		if disposition == successorRestated {
			names = "successor requirement id"
			var rb textbuf.Buffer
			example = rb.Str(successorRestated).Str(" RFC9568-5.2.3-2").String()
		}
		if len(parts) != 2 {
			return nil, parseErr(tb.Str(where).Str(": {").Str(SupersededKind).Str(": ").
				Str(disposition).Str("} needs exactly one ").Str(names).Str(", got ").
				Str(pyRepr(strings.TrimSpace(head))).Str(". Format: {").Str(SupersededKind).
				Str(": ").Str(example).Str("; why}"))
		}
		return &Successor{Disposition: disposition, Target: parts[1], Reason: reason}, nil
	}
	if len(parts) != 1 {
		return nil, parseErr(tb.Str(where).Str(": {").Str(SupersededKind).Str(": ").
			Str(disposition).Str("} names nothing, got ").
			Str(pyRepr(strings.TrimSpace(head))).Str(". Only ").Str(successorRestated).
			Str(" and ").Str(successorUnextracted).Str(" name a target"))
	}
	return &Successor{Disposition: disposition, Reason: reason}, nil
}

// parseUpdatedBy reads `{updated-by: RFC7606-3.d-1; why}`: exactly one
// requirement id of the updating RFC, and a reason. The reason is mandatory for
// the same cause as on {superseded}: a pointer nobody explained is a pointer
// nobody checked.
func parseUpdatedBy(body, where string) (*UpdatedBy, error) {
	var tb textbuf.Buffer
	_, rest, _ := strings.Cut(body, ":")
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return nil, parseErr(tb.Str(where).Str(": {").Str(UpdatedByKind).
			Str("} has an empty body. Name the requirement of the updating RFC that rewrites ").
			Str("this row: {").Str(UpdatedByKind).Str(": <ID>; why}, e.g. {").Str(UpdatedByKind).
			Str(": RFC7606-3.d-1; RFC 7606 Section 3.d replaces the session reset}"))
	}
	head, reason, found := strings.Cut(rest, ";")
	reason = strings.TrimSpace(reason)
	noReason := func() error {
		return parseErr(tb.Str(where).Str(": {").Str(UpdatedByKind).Str(": ").
			Str(strings.TrimSpace(head)).Str("} has no reason. A pointer nobody explained is a ").
			Str("pointer nobody checked; say what the updater does to this row (replaces, ").
			Str("narrows, relaxes or strengthens it). Format: {").Str(UpdatedByKind).Str(": <ID>; why}"))
	}
	if !found {
		return nil, noReason()
	}
	if reason == "" {
		return nil, noReason()
	}
	ids := strings.Fields(head)
	if len(ids) != 1 {
		return nil, parseErr(tb.Str(where).Str(": {").Str(UpdatedByKind).
			Str("} needs exactly one requirement id, got ").Str(pyRepr(strings.TrimSpace(head))).
			Str(". Where several rows of the updater rewrite this one, name the governing row; ").
			Str("the others stay reachable through the updater's own summary. Format: {").
			Str(UpdatedByKind).Str(": <ID>; why}"))
	}
	if _, ok := ridStem(ids[0]); !ok {
		return nil, parseErr(tb.Str(where).Str(": {").Str(UpdatedByKind).Str(": ").Str(ids[0]).
			Str("} is not a requirement id. Name a row of the updating RFC's summary, ").
			Str("<PREFIX>-<section>-<n>, e.g. RFC7606-3.d-1"))
	}
	return &UpdatedBy{Target: ids[0], Reason: reason}, nil
}

// ridStem answers the summary stem a requirement id belongs to, the inverse of
// Prefix, and false when the id is not shaped `<PREFIX>-<section>-<n>`.
func ridStem(rid string) (string, bool) {
	found := idRE.FindStringSubmatch(rid)
	if found == nil {
		return "", false
	}
	head := found[1]
	split := strings.LastIndexByte(head, '-')
	if split < 1 {
		return "", false
	}
	if !idSectionRE.MatchString(head[split+1:]) {
		return "", false
	}
	return strings.ToLower(head[:split]), true
}

// rowMarkers are the trailing `{...}` groups one requirement line carries, one
// of each kind at most.
type rowMarkers struct {
	annotation *Annotation
	successor  *Successor
	updatedBy  *UpdatedBy
	intent     *Intent
}

// stripMarkers peels every trailing `{...}` group off a requirement line.
//
// A line carries at most one coverage annotation, at most one {superseded}
// marker, at most one {updated-by} marker AND at most one {intent} marker, in
// any order, and they COMPOSE: a row can be un-testable here, restated by a
// successor, rewritten by an updater and not yet supported at once, and each
// says a different thing. The loop is what makes that
// possible: the pattern anchors at end of line and matches ONE group, so a
// single search would leave the second group inside the requirement TEXT,
// unparsed and dragged into extractSection as if it were prose.
func stripMarkers(rest, where string, register KeywordRegister) (rowMarkers, string, error) {
	var markers rowMarkers
	for {
		loc := annotationRE.FindStringSubmatchIndex(rest)
		if loc == nil {
			if hasPartialMarker(rest) {
				return rowMarkers{}, "", &ParseError{msg: where + ": malformed {partial} marker; literal braces are unsupported"}
			}
			return markers, rest, nil
		}
		body := strings.TrimSpace(rest[loc[2]:loc[3]])
		kind := strings.TrimSpace(strings.SplitN(body, ":", 2)[0])
		if err := markers.add(kind, body, where, register); err != nil {
			return rowMarkers{}, "", err
		}
		rest = strings.TrimSpace(rest[:loc[0]])
	}
}

// add parses one marker body into its slot, refusing a second of a kind.
func (m *rowMarkers) add(kind, body, where string, register KeywordRegister) error {
	var tb textbuf.Buffer
	if kind == SupersededKind {
		if m.successor != nil {
			return parseErr(tb.Str(where).Str(": two {").Str(SupersededKind).
				Str("} markers on one line. An obligation has one destination"))
		}
		parsed, err := parseSuccessor(body, where)
		m.successor = parsed
		return err
	}
	if kind == UpdatedByKind {
		if m.updatedBy != nil {
			return parseErr(tb.Str(where).Str(": two {").Str(UpdatedByKind).
				Str("} markers on one line. Name the governing row of the updater once; ").
				Str("its other rows stay reachable through its own summary"))
		}
		parsed, err := parseUpdatedBy(body, where)
		m.updatedBy = parsed
		return err
	}
	if kind == IntentKind {
		if m.intent != nil {
			return parseErr(tb.Str(where).Str(": two {").Str(IntentKind).
				Str("} markers on one line. A row has one intent: ").Str(intentFormat))
		}
		parsed, err := parseIntent(body, where, register)
		m.intent = parsed
		return err
	}
	if m.annotation != nil {
		return parseErr(tb.Str(where).
			Str(": two coverage annotations on one line ({").Str(m.annotation.Kind).
			Str("} and {").Str(kind).
			Str("}). A requirement has one coverage disposition"))
	}
	parsed, err := parseAnnotation(body, where, register)
	m.annotation = parsed
	return err
}

// hasPartialMarker recognizes the same whitespace-trimmed kind that
// parseAnnotation accepts, even when nested braces prevent marker extraction.
func hasPartialMarker(text string) bool {
	for {
		_, rest, found := strings.Cut(text, "{")
		if !found {
			return false
		}
		kind, _, _ := strings.Cut(rest, ":")
		if strings.TrimSpace(kind) == AnnotationPartial {
			return true
		}
		text = rest
	}
}

// validateID checks the permanent id's form, stem and positive ordinal.
// Citation agreement belongs to checkIDAllocation, where HEAD distinguishes
// a new allocation from a correction to an existing requirement.
func validateID(rid, stem, where string) error {
	var tb textbuf.Buffer
	found := idRE.FindStringSubmatch(rid)
	if found == nil {
		return parseErr(tb.Str(where).Str(": malformed requirement id ").Str(pyRepr(rid)).
			Str("; expected ").Str(Prefix(stem)).Str("-<section>-<n>, e.g. ").
			Str(Prefix(stem)).Str("-5.3-4"))
	}
	head := found[1]
	split := strings.LastIndexByte(head, '-')
	if split < 0 || !idSectionRE.MatchString(head[split+1:]) {
		return parseErr(tb.Str(where).Str(": malformed requirement id ").Str(pyRepr(rid)).
			Str("; expected ").Str(Prefix(stem)).Str("-<section>-<n>"))
	}
	if head[:split] != Prefix(stem) {
		return parseErr(tb.Str(where).Str(": id ").Str(pyRepr(rid)).
			Str(" belongs to a different summary; expected ").Str(Prefix(stem)).
			Str("-<section>-<n>"))
	}
	ordinal, err := strconv.Atoi(found[2])
	if err != nil || ordinal < 1 {
		return parseErr(tb.Str(where).Str(": id ").Str(pyRepr(rid)).Str(" ordinal starts at 1"))
	}
	return nil
}

// parseChecklistLine parses one Compliance Checklist line. It answers nil for a
// line that is not a checklist entry.
//
// It raises for a line that is TRYING to be a requirement and is malformed,
// including a legacy line with no id. It never answers nil for those: skipping
// a MUST is how a gate goes green while an obligation is unenforced.
func parseChecklistLine(line, stem, source string, lineno int32, register KeywordRegister) (*Requirement, error) {
	where := "line"
	if source != "" {
		var tb textbuf.Buffer
		where = tb.Str(source).Byte(':').Int(int64(lineno)).String()
	}

	found := checklistRE.FindStringSubmatch(line)
	if found == nil {
		if firstTagRE.MatchString(line) && levelBracketRE.MatchString(line) {
			// A line CARRYING an RFC 2119 keyword bracket is a compliance
			// line, full stop. Deciding this from the FIRST bracket alone was
			// a fail-open: the retired counter form has an unrecognized first
			// bracket, so it was dismissed as an ad-hoc category line and
			// silently dropped, taking a live MUST out of the ledger with it.
			var tb textbuf.Buffer
			return nil, parseErr(tb.Str(where).
				Str(": checklist line carries an RFC 2119 keyword but does not parse: ").
				Str(pyRepr(strings.TrimSpace(line))).Str(". Expected: - [ ] [").
				Str(Prefix(stem)).Str("-<section>-<n>] [MUST] text (§N). (The old ").
				Str(Prefix(stem)).Str("-RNNN counter form is retired -- new ids are anchored ").
				Str("to the section they cite.)"))
		}
		// An ad-hoc category tag ([FORMAT], [IPSEC]) with no 2119 keyword is
		// an implementation-task checklist: not a requirement, not an error.
		// The caller skips it, which is why no sentinel is owed: prose is the
		// ordinary content of a summary rather than a condition to report.
		return nil, nil //nolint:nilnil // a line that is not a requirement
	}

	ticked := strings.TrimSpace(found[1]) != ""
	rid := found[2]
	if rid == "" {
		var tb textbuf.Buffer
		return nil, parseErr(tb.Str(where).Str(": checklist line has no requirement id: ").
			Str(pyRepr(strings.TrimSpace(line))).
			Str(". Every line needs one so tests can reference it: - [ ] [").
			Str(Prefix(stem)).Str("-<section>-<n>] [").Str(found[3]).Str("] ..."))
	}

	rest := strings.TrimSpace(found[4])
	markers, rest, err := stripMarkers(rest, where, register)
	if err != nil {
		return nil, err
	}
	section := extractSection(rest)
	if err := validateID(rid, stem, where); err != nil {
		return nil, err
	}
	req := &Requirement{
		RFC: stem, RID: rid, Level: found[3], Text: rest, Section: section,
		Annotation: markers.annotation, Source: source, Line: lineno,
		Ticked: ticked, Superseded: markers.successor, UpdatedBy: markers.updatedBy,
		Intent: markers.intent,
	}
	if err := intentOnGatedRow(req, where); err != nil {
		return nil, err
	}
	if refusal := partialScopeRefusal(req); refusal != "" {
		return nil, &ParseError{msg: where + ": {partial} " + refusal}
	}
	return req, nil
}

// ParseSummaryText parses every checklist line in a summary. It raises on a
// duplicate id: ids are permanent and unique. Source names the input in errors.
// Register is the keyword register the stem's document is read in
// (KeywordRegisterOf), which every row's annotation is parsed under.
func ParseSummaryText(text, stem, source string, register KeywordRegister) ([]Requirement, error) {
	lines := strings.Split(text, "\n")
	// Requirement.Line is an int32, which keeps Requirement under gocritic's
	// rangeValCopy threshold, so a summary past that many lines is refused
	// rather than numbered wrong.
	if len(lines) > math.MaxInt32 {
		var tb textbuf.Buffer
		return nil, parseErr(tb.Str(source).Str(": the summary has ").Int(int64(len(lines))).
			Str(" lines, more than a requirement's line number can hold (").Int(math.MaxInt32).
			Str("). Split the summary"))
	}
	var out []Requirement
	seen := map[string]int32{}
	for i, line := range lines {
		lineno := int32(i + 1)
		req, err := parseChecklistLine(line, stem, source, lineno, register)
		if err != nil {
			return nil, err
		}
		if req == nil {
			continue
		}
		if first, ok := seen[req.RID]; ok {
			where := source
			if where == "" {
				where = stem
			}
			var tb textbuf.Buffer
			return nil, parseErr(tb.Str(where).Str(": duplicate requirement id ").Str(req.RID).
				Str(" (lines ").Int(int64(first)).Str(" and ").Int(int64(lineno)).
				Str("). IDs are permanent and unique."))
		}
		seen[req.RID] = lineno
		out = append(out, *req)
	}
	if err := checkNotApplicableRoles(text, stem, source, out); err != nil {
		return nil, err
	}
	if err := checkDeclinedFeatureHeadings(text, stem, source, out); err != nil {
		return nil, err
	}
	return out, nil
}

// parseSummaryFile parses one standards/rfc/short/<stem>.md.
func parseSummaryFile(tree, path string) ([]Requirement, error) {
	stem := strings.TrimSuffix(filepath.Base(path), ".md")
	rel := relTo(tree, path)
	text, err := readFile(path, rel)
	if err != nil {
		return nil, err
	}
	register, err := KeywordRegisterOf(tree, stem)
	if err != nil {
		return nil, err
	}
	return ParseSummaryText(text, stem, rel, register)
}

// summaryStems answers every stem under standards/rfc/short/.
func summaryStems(tree string) (map[string]bool, error) {
	dir := treePath(tree, summaryRel)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]bool{}, nil
		}
		var tb textbuf.Buffer
		return nil, parseErr(tb.Str(relTo(tree, dir)).Str(": cannot read: ").Err(err))
	}
	out := map[string]bool{}
	for _, entry := range entries {
		if name := entry.Name(); strings.HasSuffix(name, ".md") {
			out[strings.TrimSuffix(name, ".md")] = true
		}
	}
	return out, nil
}

// gatedCounts answers the number of MUST-level requirements each summary
// declares.
func gatedCounts(requirements []Requirement) map[string]int {
	out := map[string]int{}
	for _, req := range requirements {
		if req.Gated() {
			out[req.RFC]++
		}
	}
	return out
}

// sourcedGatedCounts answers, per stem, the gated requirements a keyword site
// must back: every gated row less the ones its own extraction lists in a
// section's `unsourced-ids`. This is the count DeriveRegister compares with the
// keyword sites.
//
// A sanctioned unsourced id is the walk's admission that no capitalised
// sentence states the row, and `./le rfc check` accepts it on that basis.
// Billing it against the keyword budget as well is one exemption granted and
// charged for: at the boundary it flips the register to prose and refuses the
// sign-off that accepted it. An id the artifact names that is not a gated row
// of the same stem subtracts nothing.
func sourcedGatedCounts(requirements []Requirement, extractions map[string]Extraction) map[string]int {
	out := map[string]int{}
	for _, req := range requirements {
		if req.Gated() && !extractionUnsources(extractions[req.RFC], req.RID) {
			out[req.RFC]++
		}
	}
	return out
}

// extractionUnsources reports whether one of the artifact's sections lists id
// in its `unsourced-ids`.
func extractionUnsources(extraction Extraction, id string) bool {
	for _, section := range extraction.Sections {
		if slices.Contains(section.UnsourcedIDs, id) {
			return true
		}
	}
	return false
}

// sortedSet answers a set's members sorted, for a message or an envelope.
func sortedSet(set map[string]bool) []string { return sortedKeys(set) }
