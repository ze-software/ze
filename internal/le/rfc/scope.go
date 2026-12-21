// Design: docs/contributing/rfc-conformance-gates.md -- the scope record, Thomas's decision on one RFC
// Related: account.go -- the accounted-for answer the record settles for an RFC with no summary
// Related: scope_commit.go -- the commit judges of the record
// Related: check_scope.go -- the whole-tree stage of the record
// Related: approve.go -- the other action behind the owner terminal gate
//
// scope.go holds the record itself: its five fields, the one reader and the one
// writer of it, and `./le rfc scope`, the action Thomas runs from his terminal.
// The record is no summary. It holds no requirement row, enrolls nothing and
// enters no figure.
package rfc

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/derived"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	"github.com/ze-software/ze/internal/le/le/human"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// The keywords of `./le rfc scope`, beside keyStem and keyProfile.
const (
	keyUse   = "use"
	keyWords = "words"
)

// scopeNone is the profile of an RFC Thomas keeps out of scope.
const scopeNone = "none"

// scopeReceiptDir holds the receipts of the records his terminal wrote. It lies
// in the directory the edit hook and the Bash hook keep every agent out of
// (internal/le/hookruntime/ownerrecord.go), and git never tracks it.
const scopeReceiptDir = "tmp/spec-design/scope"

// The five fields of a scope record.
const (
	scopeFieldRFC      = "RFC"
	scopeFieldProfile  = "Profile"
	scopeFieldUse      = "Use"
	scopeFieldDecision = "Decision"
	scopeFieldDate     = "Date"
)

// scopeFields are the fields in the order the record lists them.
var scopeFields = []string{scopeFieldRFC, scopeFieldProfile, scopeFieldUse, scopeFieldDecision, scopeFieldDate}

// scopeRecord is one record: the RFC, the profile Thomas put it in or
// scopeNone, what Ze's code does under it, his words, and the day he decided.
type scopeRecord struct {
	Stem     string `json:"stem"`
	Profile  string `json:"profile"`
	Use      string `json:"use"`
	Decision string `json:"decision"`
	Date     string `json:"date"`
}

// scopeRelOf answers where the scope record of stem is kept.
func scopeRelOf(stem string) string { return scopeRel + "/" + stem + ".md" }

// scopeReceiptRelOf answers where the receipt of stem's record is kept.
func scopeReceiptRelOf(stem string) string { return scopeReceiptDir + "/" + stem + ".md" }

// scopedStem reports whether stem is a numbered RFC in its one spelling. The
// decision is about RFCs, so a draft and a contract take no record, and
// `rfc0791` is refused because no reader would match its record with rfc791.
func scopedStem(stem string) bool {
	if !IsRFC(stem) {
		return false
	}
	return !strings.HasPrefix(stem, "rfc0")
}

// scopeCommandLine is the line Thomas runs to decide on stem.
func scopeCommandLine(stem string) string {
	return "./le " + area + " scope " + keyStem + " " + stem + " " + keyProfile + " <name or none> " +
		keyUse + " \"<what Ze's code does under the RFC>\" " + keyWords + " \"<his decision>\""
}

// render answers the record as its file holds it.
func (r *scopeRecord) render() string {
	var tb textbuf.Buffer
	tb.Str("# Scope: ").Str(r.Stem).Str("\n\n").
		Str("Thomas's decision on the scope of this RFC, written by `./le rfc scope` from his\n").
		Str("terminal. It is no summary: it holds no requirement and enters no figure\n").
		Str("(`").Str(scopeReadmeRel).Str("`).\n\n").
		Str("| Field | Value |\n|-------|-------|\n")
	values := map[string]string{
		scopeFieldRFC: r.Stem, scopeFieldProfile: r.Profile, scopeFieldUse: r.Use,
		scopeFieldDecision: r.Decision, scopeFieldDate: r.Date,
	}
	for _, field := range scopeFields {
		tb.Str("| ").Str(field).Str(" | ").Str(values[field]).Str(" |\n")
	}
	return tb.String()
}

// scopeReceipt answers the receipt of one record's text: the record it is for
// and the SHA-256 of that text. The commit judge renders it again and compares
// the whole file, so nothing parses a receipt.
func scopeReceipt(stem, text string) string {
	sum := sha256.Sum256([]byte(text))
	var tb textbuf.Buffer
	return tb.Str("Record: ").Str(scopeRelOf(stem)).
		Str("\nDigest: ").Str(hex.EncodeToString(sum[:])).Byte('\n').String()
}

// scopeRewriteFix is the fix of every record that has to be written again.
func scopeRewriteFix(stem string) string {
	return "give Thomas this line to run from his own terminal, which writes the record and its receipt:\n" +
		scopeCommandLine(stem)
}

// scopeFormWhy is why a record that does not read as one decides nothing.
const scopeFormWhy = "a scope record is Thomas's decision on one RFC, and one that is incomplete decides nothing"

// parseScopeRecord reads the record of stem from text already read, rel being
// the path a refusal names. It is the ONE reader of the format.
func parseScopeRecord(text, stem, rel string) (scopeRecord, *opererr.Error) {
	refuse := func(problem string) (scopeRecord, *opererr.Error) {
		return scopeRecord{}, opererr.New(rel+" "+problem, scopeFormWhy, scopeRewriteFix(stem))
	}
	first, _, _ := strings.Cut(text, "\n")
	if strings.TrimSpace(first) != "# Scope: "+stem {
		return refuse("does not open with the heading `# Scope: " + stem + "`")
	}
	values, err := profileFields(text, rel)
	if err != nil {
		return scopeRecord{}, opererr.Wrap(err, rel+" holds a table that does not parse", scopeFormWhy, scopeRewriteFix(stem))
	}
	var missing []string
	for _, field := range scopeFields {
		if values[field] == "" {
			missing = append(missing, "`"+field+"`")
		}
	}
	if len(missing) > 0 {
		return refuse("has no value for " + strings.Join(missing, ", "))
	}
	for _, label := range sortedKeysOf(values) {
		if !slices.Contains(scopeFields, label) {
			return refuse("carries `" + label + "`, which is no field of a scope record")
		}
	}
	if values[scopeFieldRFC] != stem {
		return refuse("names `" + values[scopeFieldRFC] + "` in its `" + scopeFieldRFC + "` field, and its file is for " + stem)
	}
	if !profileNameRE.MatchString(values[scopeFieldProfile]) {
		return refuse("names `" + values[scopeFieldProfile] + "` in its `" + scopeFieldProfile + "` field, which is not a profile's name or `" + scopeNone + "`")
	}
	if _, err := time.Parse(time.DateOnly, values[scopeFieldDate]); err != nil {
		return refuse("has `" + values[scopeFieldDate] + "` as its `" + scopeFieldDate + "`, which is not a day written YYYY-MM-DD")
	}
	return scopeRecord{
		Stem: stem, Profile: values[scopeFieldProfile], Use: values[scopeFieldUse],
		Decision: values[scopeFieldDecision], Date: values[scopeFieldDate],
	}, nil
}

// joins reports whether the summary meta belongs to names the profile, as its
// aggregate or in either use-case row: the three ways a summary joins one.
func joins(meta *Meta, profile string) bool {
	if meta.Aggregate == profile {
		return true
	}
	if slices.Contains(meta.UseCases, profile) {
		return true
	}
	return slices.Contains(meta.OptionalUseCases, profile)
}

// scopeContradiction refuses a record the tree leaves reads contradicts: one
// that names a profile no file declares, `none` beside an enrolled summary, or
// a profile the summary does not name. nil means the record and the tree agree.
// The caller MUST ask leaves.failed before it uses the answer.
func scopeContradiction(leaves *trackedLeaves, record *scopeRecord) *opererr.Error {
	named := "the scope record of " + record.Stem + " names the profile " + record.Profile
	if record.Profile != scopeNone {
		profile := profileRel + "/" + record.Profile + ".md"
		if _, held := leaves.text(profile); !held {
			return opererr.New(named+", and "+profile+" does not exist",
				"an RFC in scope counts in the profile that owes it, and no such profile does",
				"name a file of "+profileRel+"/ without its .md, or "+scopeNone+"; Thomas runs this from his own terminal:\n"+
					scopeCommandLine(record.Stem))
		}
	}
	summary := summaryRelOf(record.Stem)
	text, held := leaves.text(summary)
	// refuse-by-default: guards scopeRecordProblem -- a record waits for the summary it calls for, so none contradicts nothing
	if !held {
		return nil
	}
	meta, err := ParseMeta(text, record.Stem, summary)
	if err != nil {
		return opererr.Wrap(err, "the scope record of "+record.Stem+" cannot be compared with "+summary,
			"that summary does not parse, so nothing says which profile it is in",
			"repair the summary, then run the same command again")
	}
	if record.Profile == scopeNone {
		if !meta.Enrolled() {
			return nil
		}
		return opererr.New("the scope record of "+record.Stem+" says "+scopeNone+", and "+summary+" is enrolled",
			"an RFC out of scope owes nothing, and an enrolled summary counts in the published share",
			"ask Thomas which one holds. When the RFC is in scope, he names its profile from his own terminal:\n"+
				scopeCommandLine(record.Stem))
	}
	if joins(&meta, record.Profile) {
		return nil
	}
	return opererr.New(named+", and "+summary+" does not",
		"the summary would count in other figures than those of the profile Thomas put the RFC in",
		"name "+record.Profile+" in the summary's `"+metaSupport+"` or `"+metaAggregate+"` row when it is a technology aggregate, or in its `"+
			metaUseCases+"` row when it is a use case")
}

// scopeProfileCandidates answers the values `profile` takes in `./le rfc scope`:
// every profile file, and none.
func scopeProfileCandidates() []leaction.Candidate {
	return append(profileCandidates(), leaction.Candidate{Value: scopeNone, Summary: "keep the RFC out of scope"})
}

// ScopeReport is what one `./le rfc scope` wrote.
type ScopeReport struct {
	Record   scopeRecord `json:"record"`
	Path     string      `json:"path"`
	Receipt  string      `json:"receipt"`
	Replaced bool        `json:"replaced"`
}

// admitScope refuses values the record cannot hold and a decision the checkout
// contradicts, and then every caller that is not Thomas at his own terminal. It
// writes nothing. The terminal is asked last, so the line the refusal prints for
// him is one that works when he runs it.
func admitScope(root string, record *scopeRecord) *opererr.Error {
	if !scopedStem(record.Stem) {
		return opererr.New("`"+record.Stem+"` is not the stem of a numbered RFC",
			"a scope decision is about one RFC; a draft and another publisher's contract take none",
			"write "+keyStem+" as rfc and the number, such as rfc7600")
	}
	for _, value := range []struct{ keyword, text string }{
		{keyProfile, record.Profile}, {keyUse, record.Use}, {keyWords, record.Decision},
	} {
		if value.text == "" {
			return opererr.New(value.keyword+" is empty",
				"the record holds every field, and an empty one decides nothing",
				scopeCommandLine(record.Stem))
		}
		if strings.ContainsAny(value.text, "\r\n|") {
			return opererr.New(value.keyword+" holds a line break or a '|'",
				"each value is one cell of the record's table",
				"write the value on one line, with no '|', and run the command again")
		}
		// scopeCommandLine prints each text to fill in as `<...>`.
		if strings.HasPrefix(value.text, "<") && strings.HasSuffix(value.text, ">") {
			return opererr.New(value.keyword+" is still the placeholder `"+value.text+"`",
				"the printed line is a form, and a form nobody filled in decides nothing",
				"write the text itself in place of the placeholder, with no '<' and '>' around it, and run the command again")
		}
	}
	if !profileNameRE.MatchString(record.Profile) {
		return opererr.New("`"+record.Profile+"` is not a profile's name",
			"the record names the profile the RFC counts in, or "+scopeNone,
			"name a file of "+profileRel+"/ without its .md, or "+scopeNone)
	}
	leaves := &trackedLeaves{source: treeLeaves(root)}
	contradiction := scopeContradiction(leaves, record)
	if leaves.failed != nil {
		return opererr.Wrap(leaves.failed, "the scope of "+record.Stem+" cannot be compared with its summary",
			"a decision that contradicts the summary is refused, and nobody could tell",
			"make the file named above readable, then run the same command again")
	}
	if contradiction != nil {
		return contradiction
	}
	err := human.RequireAuthorization(root, "", area+" scope", []string{
		keyStem, record.Stem, keyProfile, record.Profile, keyUse, record.Use, keyWords, record.Decision,
	})
	if err != nil {
		// The refusal ends with the exact line Thomas runs, so it is the fix.
		return opererr.New("the scope of "+record.Stem+" was not recorded",
			"the decision is Thomas's, so only his own terminal records it", err.Error())
	}
	return nil
}

// writeScope admits record and publishes it with its receipt, replacing both.
// Each file is replaced by an atomic rename. The receipt goes last, so a run cut
// between the two leaves a record the commit judge refuses.
func writeScope(root string, record *scopeRecord) (ScopeReport, *opererr.Error) {
	if err := admitScope(root, record); err != nil {
		return ScopeReport{}, err
	}
	report := ScopeReport{Record: *record, Path: scopeRelOf(record.Stem), Receipt: scopeReceiptRelOf(record.Stem)}
	_, replaced, err := treeLeaves(root)(report.Path)
	if err != nil {
		return ScopeReport{}, opererr.Wrap(err, report.Path+" cannot be read",
			"the record it holds is about to be replaced", "make "+report.Path+" readable, then run the same command again")
	}
	report.Replaced = replaced
	text := record.render()
	err = publishBatch([]derived.File{
		{Path: treePath(root, report.Path), Content: []byte(text)},
		{Path: treePath(root, report.Receipt), Content: []byte(scopeReceipt(record.Stem, text))},
	})
	if err != nil {
		return ScopeReport{}, opererr.Wrap(err, "the scope record of "+record.Stem+" was not written",
			"the decision holds only once the record and its receipt are both on disk",
			"make "+scopeRel+"/ and "+scopeReceiptDir+"/ writable, then run the same command again")
	}
	return report, nil
}

// scopeAnswer is `./le rfc scope`. It admits the call before process startup can
// write, as approveAnswer does, and writeScope admits it again for a caller that
// does not come through here.
func scopeAnswer(args leaction.Arguments) (leaction.Prepared, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "the Ze checkout cannot be found",
			"the scope record is written under it", "run the command from inside the checkout"))
		return leaction.Prepared{}, 2
	}
	record := scopeRecord{
		Stem: args.One(keyStem), Profile: args.One(keyProfile),
		Use: strings.TrimSpace(args.One(keyUse)), Decision: strings.TrimSpace(args.One(keyWords)),
		Date: time.Now().Format(time.DateOnly),
	}
	if refusal := admitScope(root, &record); refusal != nil {
		leaction.ReportError(refusal)
		return leaction.Prepared{}, 2
	}
	return leaction.PreparedAnswer(func() (any, int) {
		report, refusal := writeScope(root, &record)
		if refusal != nil {
			leaction.ReportError(refusal)
			return nil, 2
		}
		return report, 0
	}), 0
}
