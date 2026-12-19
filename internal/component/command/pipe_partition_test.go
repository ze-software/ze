package command

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
)

// partitionOf partitions input the way every route does: the chain parsed,
// aliases expanded and address fields bound, then split for the command.
func partitionOf(input string) pipePartition {
	return partitionPipeChain(parsePipeChain(input))
}

func residualKinds(ops []pipeOp) []pipeKind {
	kinds := make([]pipeKind, 0, len(ops))
	for _, op := range ops {
		kinds = append(kinds, op.kind)
	}
	return kinds
}

func samePipeOperations(a, b []PipeOperation) bool {
	return slices.EqualFunc(a, b, func(x, y PipeOperation) bool {
		return x.Name == y.Name && slices.Equal(x.Args, y.Args)
	})
}

// TestPartitionTakesDeclaredOnlyAsAPrefix asks whether a declared operation is
// taken from the chain only while no residual operation precedes it (AC-25).
// Method: one command declares an own name (peer) and an override (count);
// each line is partitioned and its declared list and residual chain read.
// VALIDATES: spec-pipe-chain-honored-on-every-command-surface AC-25, D-2.
// PREVENTS: an operation jumping ahead of one the operator typed before it, so
// `| resolve | count` counted before it resolved.
func TestPartitionTakesDeclaredOnlyAsAPrefix(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)
	RegisterPipeFilters([]string{"show prefix rows"},
		PipeFilter{Name: "peer", Description: "rows of one peer", Argument: ArgText},
		PipeFilter{Name: "count", Description: "count rows at the source"},
	)

	t.Run("an override after a residual operation runs as the generic", func(t *testing.T) {
		part := partitionOf("show prefix rows | resolve | count")
		if len(part.declared) != 0 {
			t.Errorf("declared = %+v, want none: count follows resolve", part.declared)
		}
		if got := residualKinds(part.residual); !slices.Equal(got, []pipeKind{pipeResolve, pipeCount}) {
			t.Errorf("residual = %v, want [resolve count] in the order typed", got)
		}
	})

	t.Run("an own name after a residual operation is refused with the reordered line", func(t *testing.T) {
		part := partitionOf("show prefix rows | table | peer 10.0.0.1")
		if len(part.declared) != 0 {
			t.Errorf("declared = %+v, want none", part.declared)
		}
		if len(part.residual) != 1 || part.residual[0].kind != pipeInvalid {
			t.Fatalf("residual = %+v, want one refusal", part.residual)
		}
		refusal := partitionRefusal(t, part)
		for _, want := range []string{"peer", "before table"} {
			if !strings.Contains(refusal.Error(), want) {
				t.Errorf("refusal %q does not hold %q", refusal.Error(), want)
			}
		}
		if refusal.Fix() != "show prefix rows | peer 10.0.0.1 | table" {
			t.Errorf("fix = %q, want the line with peer before table", refusal.Fix())
		}
	})

	t.Run("operations before the first residual one are taken in order", func(t *testing.T) {
		part := partitionOf("show prefix rows | peer 10.0.0.1 | count | table")
		want := []PipeOperation{{Name: "peer", Args: []string{"10.0.0.1"}}, {Name: "count"}}
		if !samePipeOperations(part.declared, want) {
			t.Errorf("declared = %+v, want %+v", part.declared, want)
		}
		if got := residualKinds(part.residual); !slices.Equal(got, []pipeKind{pipeTable}) {
			t.Errorf("residual = %v, want [table]", got)
		}
		if part.command != "show prefix rows" {
			t.Errorf("command = %q, want the command part unchanged", part.command)
		}
	})
}

// partitionRefusal answers the operator error a partition carries as its one
// residual operation, failing the test when the partition refused nothing or
// refused with text that is not an operator error.
func partitionRefusal(t *testing.T, part pipePartition) *opererr.Error {
	t.Helper()
	if len(part.residual) != 1 || part.residual[0].kind != pipeInvalid {
		t.Fatalf("declared %+v residual %+v, want one refusal", part.declared, part.residual)
	}
	refusal, err := opererr.FromRendered(part.residual[0].arg)
	if err != nil {
		t.Fatalf("refusal %q is not an operator error: %v", part.residual[0].arg, err)
	}
	return refusal
}

// TestPartitionStopsClaimingAfterAView asks whether a view that replaces the
// command's answer ends what the command is handed: an operation of the
// command's own name typed after it is refused with the reordered line, a
// second own-named view is refused with the later view alone, and a catalog
// operation after it runs as the generic over the view's answer.
// Method: one command declares a keyed limit, a scope (received), the status
// and summary overrides, and two own-named views carrying ReplacesAnswer; each
// line is partitioned and its declared list, residual chain and refusal read.
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view" steps 1 to 4; docs/architecture/api/commands.md Design decisions, the
// row on `| limit` as pre-processing.
// PREVENTS: `show rib bgp | status | limit peer edge1` handed to the command
// whole, which then folds the limit into the narrowing as if typed first, and
// `| status | summary` reaching the command instead of the generic.
func TestPartitionStopsClaimingAfterAView(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)
	RegisterPipeFilters([]string{"show view rows"},
		PipeFilter{Name: "limit", Description: "rows of one peer", Argument: ArgText, Keys: []string{"peer"}},
		PipeFilter{Name: "received", Description: "received rows only"},
		PipeFilter{Name: "status", Description: "status of the rows"},
		PipeFilter{Name: "summary", Description: "totals of the rows"},
		PipeFilter{Name: "statistics", Description: "counters of the rows", ReplacesAnswer: true},
		PipeFilter{Name: "totals", Description: "totals by kind", ReplacesAnswer: true},
	)

	for _, tc := range []struct {
		name string
		line string
		fix  string
	}{
		{name: "a limit after a catalog view", line: "show view rows | status | limit peer edge1",
			fix: "show view rows | limit peer edge1 | status"},
		{name: "a scope after a catalog view", line: "show view rows | summary | received",
			fix: "show view rows | received | summary"},
		{name: "a limit after an own-named view", line: "show view rows | statistics | limit peer edge1",
			fix: "show view rows | limit peer edge1 | statistics"},
		{name: "a limit after a view and a generic", line: "show view rows | status | where peer == edge1 | limit peer edge1",
			fix: "show view rows | limit peer edge1 | status | where peer == edge1"},
		{name: "a second own-named view after a catalog view", line: "show view rows | status | statistics",
			fix: "show view rows | statistics"},
		{name: "a second own-named view after an own-named view", line: "show view rows | statistics | totals",
			fix: "show view rows | totals"},
		{name: "a second view with a limit after it", line: "show view rows | status | statistics | limit peer edge1",
			fix: "show view rows | limit peer edge1 | statistics"},
	} {
		t.Run(tc.name+" is refused with the fixed line", func(t *testing.T) {
			refusal := partitionRefusal(t, partitionOf(tc.line))
			if refusal.Fix() != tc.fix {
				t.Errorf("%s: fix = %q, want %q", tc.line, refusal.Fix(), tc.fix)
			}
			if refusal.Problem() == "" || refusal.Why() == "" {
				t.Errorf("%s: refusal %q lacks a problem or a why", tc.line, refusal.Error())
			}
		})
	}

	for _, tc := range []struct {
		name     string
		line     string
		declared []PipeOperation
		residual []pipeKind
	}{
		{name: "a catalog view after a catalog view runs as the generic", line: "show view rows | status | summary",
			declared: []PipeOperation{{Name: "status"}}, residual: []pipeKind{pipeSummary}},
		{name: "a catalog view after an own-named view runs as the generic", line: "show view rows | statistics | status",
			declared: []PipeOperation{{Name: "statistics"}}, residual: []pipeKind{pipeStatus}},
		{name: "where after a view filters the view's answer", line: "show view rows | status | where peer == edge1",
			declared: []PipeOperation{{Name: "status"}}, residual: []pipeKind{pipeWhere}},
		{name: "every narrowing typed before the view is the command's", line: "show view rows | limit peer edge1 | received | status",
			declared: []PipeOperation{{Name: "limit", Args: []string{"peer", "edge1"}}, {Name: "received"}, {Name: "status"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			part := partitionOf(tc.line)
			if !samePipeOperations(part.declared, tc.declared) {
				t.Errorf("%s: declared = %+v, want %+v", tc.line, part.declared, tc.declared)
			}
			if got := residualKinds(part.residual); !slices.Equal(got, tc.residual) {
				t.Errorf("%s: residual = %v, want %v", tc.line, got, tc.residual)
			}
			if !part.answerReplaced {
				t.Errorf("%s: answerReplaced = false, want true: the declared view replaced the answer", tc.line)
			}
		})
	}

	t.Run("a narrowing operation alone leaves the answer shape", func(t *testing.T) {
		part := partitionOf("show view rows | limit peer edge1 | received")
		if part.answerReplaced {
			t.Errorf("answerReplaced = true, want false: no view replaced the answer")
		}
	})
}

// TestReplacesAnswerRefusedOutsideAnOwnView asks whether a declaration that
// marks an operation as replacing the answer is refused where the mark cannot
// hold: on a generic operator's override, whose answer shape the catalog
// decides, and on `| limit`, which narrows the command's data and never
// replaces its answer.
// Method: each declaration is registered on a fresh path and must panic with
// a BUG naming the operation; an own-named view carrying the mark registers.
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view" step 5, for a compiled-in owner.
// PREVENTS: a `| limit` read as the end of the command's data, so every
// operation after it is refused.
func TestReplacesAnswerRefusedOutsideAnOwnView(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)

	for _, tc := range []struct {
		path   string
		filter PipeFilter
	}{
		{path: "show replaces override", filter: PipeFilter{Name: "status", ReplacesAnswer: true}},
		{path: "show replaces where", filter: PipeFilter{Name: "where", Argument: ArgText, ReplacesAnswer: true}},
		{path: "show replaces limit", filter: PipeFilter{Name: "limit", Argument: ArgText, Keys: []string{"peer"}, ReplacesAnswer: true}},
	} {
		text := recordPanic(func() { RegisterPipeFilters([]string{tc.path}, tc.filter) })
		if !strings.HasPrefix(text, "BUG: ") || !strings.Contains(text, tc.filter.Name) {
			t.Errorf("%s: panic %q, want a BUG naming %s", tc.path, text, tc.filter.Name)
		}
	}
	if text := recordPanic(func() {
		RegisterPipeFilters([]string{"show replaces own"}, PipeFilter{Name: "statistics", ReplacesAnswer: true})
	}); text != "" {
		t.Errorf("an own-named view carrying ReplacesAnswer panicked: %q", text)
	}
}

// TestPartitionTakesParsedOverridesAndAliases asks whether the partition
// takes an override from text the operator typed: an alias expanding to a
// declared name, and a parsed override carrying its argument words.
// Method: a command declares count and match; an alias `tally` expands to
// count. Each line is parsed from text through partitionOf, so the ops carry
// the words the parser decoded (declaredOperation's words branch), and the
// alias goes through expandAliases before the partition.
// VALIDATES: the two facts TestFoldPipeChain held: an alias of a declared
// operation, and a parsed generic-named operation, both reach the command.
// PREVENTS: an alias expansion or a parsed argument escaping the declared list.
func TestPartitionTakesParsedOverridesAndAliases(t *testing.T) {
	resetAliasTables(t)
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)
	RegisterPipeFilters([]string{"show parsed rows"},
		PipeFilter{Name: "count", Description: "count rows at the source"},
		PipeFilter{Name: "match", Description: "match rows at the source", Argument: ArgText},
	)
	RegisterAliases([]string{"show parsed rows"}, Alias{Name: "tally", Expansion: "count"})

	for _, tc := range []struct {
		input string
		want  []PipeOperation
	}{
		{input: "show parsed rows | tally", want: []PipeOperation{{Name: "count"}}},
		{input: "show parsed rows | match established", want: []PipeOperation{{Name: "match", Args: []string{"established"}}}},
	} {
		part := partitionOf(tc.input)
		if part.command != "show parsed rows" {
			t.Errorf("%s: command = %q, want the command part unchanged", tc.input, part.command)
		}
		if !samePipeOperations(part.declared, tc.want) {
			t.Errorf("%s: declared = %+v, want %+v", tc.input, part.declared, tc.want)
		}
		if len(part.residual) != 0 {
			t.Errorf("%s: residual = %v, want none", tc.input, residualKinds(part.residual))
		}
	}
}

// TestPartitionValidatesBeforeTaking asks whether the catalog argument check
// and count's document-follower check run over the whole chain before any
// declared operation leaves it.
// Method: a command declares count; a surplus count argument and a match after
// count are partitioned, and nothing may be declared.
// VALIDATES: the validation the fold ran first is kept by the partition.
// PREVENTS: a declared count hiding a follower it makes invalid.
func TestPartitionValidatesBeforeTaking(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)
	RegisterPipeFilters([]string{"show validated rows"},
		PipeFilter{Name: "count", Description: "count rows at the source"},
	)
	for _, tc := range []struct {
		input string
		want  string
	}{
		{input: "show validated rows | count extra", want: "count does not accept an argument"},
		{input: "show validated rows | count | match x", want: "match cannot apply after count"},
	} {
		part := partitionOf(tc.input)
		if len(part.declared) != 0 {
			t.Errorf("%s: declared = %+v, want none before validation passed", tc.input, part.declared)
		}
		if len(part.residual) != 1 || part.residual[0].kind != pipeInvalid || !strings.Contains(part.residual[0].arg, tc.want) {
			t.Errorf("%s: residual = %+v, want one refusal holding %q", tc.input, part.residual, tc.want)
		}
	}
}

// TestDeclaredArgumentContractValidatedByPartition asks whether each argument
// kind of the closed vocabulary is enforced on a declared operation before its
// handler would run.
// Method: one operation per kind; a missing, surplus or ill-typed argument
// must leave a refusal and nothing declared, a valid one must be declared.
func TestDeclaredArgumentContractValidatedByPartition(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)
	RegisterPipeFilters([]string{"show kinds"},
		PipeFilter{Name: "flag", Description: "none", Argument: ArgNone},
		PipeFilter{Name: "maybe", Description: "optional", Argument: ArgOptional},
		PipeFilter{Name: "words", Description: "text", Argument: ArgText},
		PipeFilter{Name: "top", Description: "count", Argument: ArgCount},
		PipeFilter{Name: "columns", Description: "fields", Argument: ArgFields},
		PipeFilter{Name: "file", Description: "path", Argument: ArgPath},
	)
	for _, tc := range []struct {
		chain string
		ok    bool
	}{
		{chain: "flag", ok: true}, {chain: "flag x", ok: false},
		{chain: "maybe", ok: true}, {chain: "maybe x", ok: true}, {chain: "maybe x y", ok: false},
		{chain: "words a b", ok: true}, {chain: "words", ok: false},
		{chain: "top 3", ok: true}, {chain: "top", ok: false}, {chain: "top 0", ok: false},
		{chain: "top x", ok: false}, {chain: "top 1 2", ok: false},
		{chain: "columns a b", ok: true}, {chain: "columns", ok: false},
		{chain: "file /tmp/x", ok: true}, {chain: "file", ok: false}, {chain: "file a b", ok: false},
	} {
		part := partitionOf("show kinds | " + tc.chain)
		declared := len(part.declared) == 1 && len(part.residual) == 0
		refused := len(part.declared) == 0 && len(part.residual) == 1 && part.residual[0].kind == pipeInvalid
		if tc.ok && !declared {
			t.Errorf("%s: declared %+v residual %+v, want it declared", tc.chain, part.declared, part.residual)
		}
		if !tc.ok && !refused {
			t.Errorf("%s: declared %+v residual %+v, want it refused", tc.chain, part.declared, part.residual)
		}
	}
}

// recordPanic answers the panic text of register, or "" when it returned.
func recordPanic(register func()) (text string) {
	defer func() {
		if r := recover(); r != nil {
			text, _ = r.(string)
			if text == "" {
				text = "non-string panic"
			}
		}
	}()
	register()
	return ""
}

// TestOverridableComesFromTheCatalog asks whether the catalog alone decides
// which generic names a command may declare: every data operator, and no
// format, paging, `save` or `log` (D-5 as Thomas decided it on 2026-11-20,
// AC-30 in-tree).
// Method: every catalog operator is declared, with its own argument kind, on
// a fresh path; the registration must panic exactly for the operators the
// catalog does not let a command override, and the overridable set is pinned.
func TestOverridableComesFromTheCatalog(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)
	var overridable []string
	for _, op := range PipeOperatorCatalog() {
		text := recordPanic(func() {
			RegisterPipeFilters([]string{"show overridable " + op.Name}, PipeFilter{Name: op.Name, Description: "own", Argument: op.Arg})
		})
		if op.Overridable() {
			overridable = append(overridable, op.Name)
			if text != "" {
				t.Errorf("declaring overridable %s panicked: %s", op.Name, text)
			}
			continue
		}
		if !strings.Contains(text, "cannot override") {
			t.Errorf("declaring %s: panic %q, want a BUG naming that a command cannot override it", op.Name, text)
		}
	}
	slices.Sort(overridable)
	want := []string{
		"count", "depth", "exclude", "fill", "first", "get", "hide", "last",
		"match", "origin", "recursive", "resolve", "select", "sort", "status",
		"summary", "where",
	}
	if !slices.Equal(overridable, want) {
		t.Errorf("overridable generics = %v, want %v", overridable, want)
	}
}

// TestOverrideArgContractRefusedAtRegistration asks whether an override that
// states another argument contract than its generic, or a kind outside the
// vocabulary, is refused when it is recorded (AC-17).
func TestOverrideArgContractRefusedAtRegistration(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)
	text := recordPanic(func() {
		RegisterPipeFilters([]string{"show contract a"}, PipeFilter{Name: "first", Description: "first rows"})
	})
	if !strings.Contains(text, "overrides the generic first with argument none, but the generic takes count") {
		t.Errorf("first declared with no argument: panic %q", text)
	}
	if text := recordPanic(func() {
		RegisterPipeFilters([]string{"show contract b"}, PipeFilter{Name: "first", Description: "first rows", Argument: ArgCount})
	}); text != "" {
		t.Errorf("first declared with the generic's contract panicked: %s", text)
	}
	if text := recordPanic(func() {
		RegisterPipeFilters([]string{"show contract c"}, PipeFilter{Name: "odd", Description: "odd", Argument: PipeArgKind(99)})
	}); !strings.Contains(text, "outside none, optional, text, count, fields and path") {
		t.Errorf("an argument kind outside the vocabulary: panic %q", text)
	}
}

// TestOverrideAnswerShapeRefused asks whether the last declared override's
// done answer is held to the generic's shape (AC-17).
func TestOverrideAnswerShapeRefused(t *testing.T) {
	count := []PipeOperation{{Name: "count"}}
	firstTwo := []PipeOperation{{Name: "first", Args: []string{"2"}}}
	lastOne := []PipeOperation{{Name: "last", Args: []string{"1"}}}
	for _, tc := range []struct {
		name       string
		operations []PipeOperation
		document   string
		refused    bool
	}{
		{name: "count answering a count", operations: count, document: `{"count":5}`},
		{name: "count answering a route list", operations: count, document: `{"routes":[{"prefix":"10.0.0.0/8"}]}`, refused: true},
		{name: "count answering total", operations: count, document: `{"total":5}`, refused: true},
		{name: "count answering a fraction", operations: count, document: `{"count":1.5}`, refused: true},
		{name: "first 2 answering two rows", operations: firstTwo, document: `{"routes":[{"a":1},{"a":2}]}`},
		{name: "first 2 answering three rows", operations: firstTwo, document: `{"routes":[{"a":1},{"a":2},{"a":3}]}`, refused: true},
		{name: "last 1 answering no rows", operations: lastOne, document: `"a sentence"`, refused: true},
	} {
		err := CheckOverrideAnswer("show shape rows", tc.operations, AnswerDone, tc.document)
		if tc.refused && err == nil {
			t.Errorf("%s: accepted", tc.name)
		}
		if !tc.refused && err != nil {
			t.Errorf("%s: refused: %v", tc.name, err)
		}
		if tc.refused && err != nil && !strings.Contains(err.Error(), "show shape rows") {
			t.Errorf("%s: refusal %q does not name the command", tc.name, err)
		}
	}
}

// TestOverrideShapeCheckScope asks which answers the check leaves alone and
// which it judges without reading: an error answer, an override followed by
// another declared operation and no declared operation are not checked,
// whatever the outcome; an answer delivered as a generator of rows
// (AnswerStreamed) is rows, so it is refused for a `count` override, by name,
// and accepted for a rows override with no row counted and no document read.
// The events of a monitor are judged one by one on the stream route
// (TestStreamLineHoldsOverrideEventsToShape).
func TestOverrideShapeCheckScope(t *testing.T) {
	const wrong = `{"total":5}`
	count := []PipeOperation{{Name: "count"}}
	if err := CheckOverrideAnswer("show scope rows", count, AnswerFailed, wrong); err != nil {
		t.Errorf("an error answer was checked: %v", err)
	}
	followed := []PipeOperation{{Name: "count"}, {Name: "histogram"}}
	for _, outcome := range []AnswerOutcome{AnswerDone, AnswerStreamed} {
		if err := CheckOverrideAnswer("show scope rows", followed, outcome, wrong); err != nil {
			t.Errorf("outcome %d: an override followed by another declared operation was checked: %v", outcome, err)
		}
		if err := CheckOverrideAnswer("show scope rows", nil, outcome, wrong); err != nil {
			t.Errorf("outcome %d: an answer with no declared operation was checked: %v", outcome, err)
		}
	}

	// The document of a generated answer is never read: a `count` override
	// is refused even beside a document of the right shape, because what the
	// handler delivered is rows.
	err := CheckOverrideAnswer("show scope rows", count, AnswerStreamed, `{"count":5}`)
	if err == nil {
		t.Fatal("a count override that answered a generator of rows was accepted")
	}
	if !strings.Contains(err.Error(), "show scope rows") || !strings.Contains(err.Error(), "count") {
		t.Errorf("refusal %q does not name the command and the operator", err)
	}
	// A rows override keeps its shape by delivering rows, and `first N` is
	// not counted: three rows beside `first 1`, and a document that is not
	// JSON, are both left unread.
	for _, operation := range []PipeOperation{
		{Name: "first", Args: []string{"1"}},
		{Name: "last", Args: []string{"1"}},
		{Name: "match", Args: []string{"up"}},
		{Name: "select", Args: []string{"prefix"}},
	} {
		declared := []PipeOperation{operation}
		for _, document := range []string{`{"routes":[{"a":1},{"a":2},{"a":3}]}`, `not json`} {
			if err := CheckOverrideAnswer("show scope rows", declared, AnswerStreamed, document); err != nil {
				t.Errorf("%s answering a generator of rows beside %s: refused: %v", operation.Name, document, err)
			}
		}
	}
}

// TestEveryDataOperatorIsOverridable asks whether the catalog states an
// override shape for every operator that acts on a command's data, and for no
// operator that is the data format or the display of a stream (Thomas,
// 2026-11-20: a command may override an operation "as long as their data
// format is not changed").
// Method: every catalog entry's Overridable is compared with its class; a
// presentation operator that answered Overridable would let a command change
// the data format.
func TestEveryDataOperatorIsOverridable(t *testing.T) {
	for _, op := range PipeOperatorCatalog() {
		want := op.Class == ClassData
		if op.Overridable() != want {
			t.Errorf("%s (class %s): Overridable = %v, want %v", op.Name, op.Class, op.Overridable(), want)
		}
		if op.Presentation && op.Overridable() {
			t.Errorf("%s is presentation and overridable: a command could change the data format", op.Name)
		}
	}
}

// TestDataOperatorOverrideAnswerShapeChecked asks whether an override of a
// data operator beyond count, first and last is held to the rows envelope its
// generic answers: select, fill, resolve and origin each keep the command's
// rows, so a done answer with rows is accepted and one with none, or with two
// row sets to choose between, is refused naming the command and the operator.
func TestDataOperatorOverrideAnswerShapeChecked(t *testing.T) {
	for _, operation := range []PipeOperation{
		{Name: "select", Args: []string{"prefix"}},
		{Name: "fill"},
		{Name: "resolve"},
		{Name: "origin"},
	} {
		declared := []PipeOperation{operation}
		if err := CheckOverrideAnswer("show shape rows", declared, AnswerDone, `{"routes":[{"prefix":"10.0.0.0/8"}]}`); err != nil {
			t.Errorf("%s answering the command's rows: refused: %v", operation.Name, err)
		}
		if err := CheckOverrideAnswer("show shape rows", declared, AnswerDone, `{"routes":[]}`); err != nil {
			t.Errorf("%s answering no rows: refused: %v", operation.Name, err)
		}
		for _, wrong := range []string{`"a sentence"`, `{"a":[{"x":1}],"b":[{"y":2}]}`, `not json`} {
			err := CheckOverrideAnswer("show shape rows", declared, AnswerDone, wrong)
			if err == nil {
				t.Errorf("%s answering %s: accepted", operation.Name, wrong)
				continue
			}
			if !strings.Contains(err.Error(), "show shape rows") || !strings.Contains(err.Error(), operation.Name) {
				t.Errorf("%s answering %s: refusal %q does not name the command and the operator", operation.Name, wrong, err)
			}
		}
	}
}

// TestDisplayOverrideRecordedWithItsArgumentContract asks whether a command
// may declare `select` now that every data operator is overridable, held to
// the generic's argument kind, while a format of the same chain stays refused.
func TestDisplayOverrideRecordedWithItsArgumentContract(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)
	if text := recordPanic(func() {
		RegisterPipeFilters([]string{"show select own"}, PipeFilter{Name: "select", Description: "Select route fields", Argument: ArgFields})
	}); text != "" {
		t.Errorf("select declared with the generic's contract panicked: %s", text)
	}
	if got := PipeFiltersForCommand("show select own"); len(got) != 1 || got[0].Name != "select" {
		t.Errorf("show select own holds %+v, want its select override", got)
	}
	text := recordPanic(func() {
		RegisterPipeFilters([]string{"show select text"}, PipeFilter{Name: "select", Description: "Select route fields", Argument: ArgText})
	})
	if !strings.Contains(text, "overrides the generic select with argument text, but the generic takes fields") {
		t.Errorf("select declared with another argument kind: panic %q", text)
	}
	text = recordPanic(func() {
		RegisterPipeFilters([]string{"show select table"}, PipeFilter{Name: "table", Description: "own table"})
	})
	if !strings.Contains(text, "table") || !strings.Contains(text, "cannot override") {
		t.Errorf("table declared by a command: panic %q, want a BUG naming that a command cannot override it", text)
	}
}

// TestCatalogStatesPresentationOperators asks whether the presentation fact
// holds for the formats, orientation modifiers, no-more and save, and for no
// operator that selects or reduces.
func TestCatalogStatesPresentationOperators(t *testing.T) {
	want := []string{"json", "ndjson", "no-more", "raw", "save", "table", "text", "transpose", "vertical", "wide", "yaml"}
	var got []string
	for _, op := range PipeOperatorCatalog() {
		if op.Presentation {
			got = append(got, op.Name)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("presentation operators = %v, want %v", got, want)
	}
}

// TestHasFormatPipeReadsThePartition asks whether HasFormatPipe reads the
// residual chain: a format after a declared operation is found, and a
// declared operation's argument is never read as a format.
func TestHasFormatPipeReadsThePartition(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)
	RegisterPipeFilters([]string{"show format rows"},
		PipeFilter{Name: "peer", Description: "rows of one peer", Argument: ArgText},
	)
	if !HasFormatPipe("show format rows | peer a | table") {
		t.Error("a format after a declared operation was not found")
	}
	if HasFormatPipe("show format rows | peer table") {
		t.Error("a declared operation's argument was read as a format")
	}
}

// TestValidateArgsRefusesPipeOperationWord asks whether a word the command
// declares as a pipe operation, typed inside a longer line, is refused as an
// argument, with the pipe form of the line as its fix, before any argument is
// bound (AC-8, AC-34), and whether the same word typed alone runs as its view
// (spec-cli-command-rationalization-families AC-9, Choice B).
// Method: a command declares received, count and peer; the model route is
// handed the argument form with a definition still open and with its
// definition filled, then the lone word with none declared. A word that is no
// operation, typed after a command that declares no leaf, is refused as a
// word left over (AC-10).
func TestValidateArgsRefusesPipeOperationWord(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)
	const path = "show operation words"
	RegisterPipeFilters([]string{path},
		PipeFilter{Name: "received", Description: "received rows"},
		PipeFilter{Name: "count", Description: "count rows at the source"},
		PipeFilter{Name: "peer", Description: "rows of one peer", Argument: ArgText},
	)
	open, err := NewStringArg("selector", nil, nil, ArgOptions{})
	if err != nil {
		t.Fatalf("build a definition: %v", err)
	}
	for _, tc := range []struct {
		name string
		defs []ArgDef
		args []string
		fix  string
	}{
		{name: "a definition still open", defs: []ArgDef{open}, args: []string{"received", "count"}, fix: path + " | received | count"},
		{name: "its definition filled", defs: []ArgDef{open}, args: []string{"selector", "x", "peer", "10.0.0.1", "count"}, fix: path + " selector x | peer 10.0.0.1 | count"},
		{name: "no definition declared", defs: nil, args: []string{"alpha", "count"}, fix: path + " alpha | count"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withArgDefSource(t, func(string) ([]ArgDef, error) { return tc.defs, nil })
			_, err := ValidateModelArgs(path, tc.args, nil)
			if err == nil {
				t.Fatalf("%q was accepted as arguments", tc.args)
			}
			if !strings.Contains(err.Error(), "is a pipe operation of "+path) || !strings.Contains(err.Error(), tc.fix) {
				t.Errorf("refusal %q, want it to name the pipe operation and the fix %q", err, tc.fix)
			}
		})
	}
	t.Run("a lone operation word runs its view", func(t *testing.T) {
		withArgDefSource(t, func(string) ([]ArgDef, error) { return nil, nil })
		validated, err := ValidateModelArgs(path, []string{"count"}, nil)
		if err != nil {
			t.Fatalf("the lone view word was refused: %v", err)
		}
		if len(validated.Tokens()) != 0 {
			t.Errorf("tokens = %q, want none: the view word is no argument", validated.Tokens())
		}
		want := []PipeOperation{{Name: "count"}}
		if got := validated.PipeOperations(); !slices.EqualFunc(got, want, func(a, b PipeOperation) bool {
			return a.Name == b.Name && slices.Equal(a.Args, b.Args)
		}) {
			t.Errorf("pipe operations = %+v, want %+v", got, want)
		}
	})
	// A command that declares no leaf and no default selector takes no word,
	// so a word that is no operation is left over and refused (AC-10), never
	// passed through to a handler that would ignore it or read it itself. Its
	// fix names a view, the pipe form of the command, never the refused word.
	t.Run("a word that is no operation is refused as left over", func(t *testing.T) {
		withArgDefSource(t, func(string) ([]ArgDef, error) { return nil, nil })
		_, err := ValidateModelArgs(path, []string{"alpha"}, nil)
		if err == nil {
			t.Fatal("a word the command does not take was accepted")
		}
		const problem = `"` + path + ` alpha" holds the word alpha, which ` + path + ` does not take`
		if !strings.Contains(err.Error(), problem) {
			t.Errorf("refusal %q, want the problem %q", err, problem)
		}
		lines := strings.Split(err.Error(), "\n")
		if fix, want := lines[len(lines)-1], "fix: "+path+" | count"; fix != want {
			t.Errorf("refusal ends %q, want %q: the fix is the pipe form, without the refused word", fix, want)
		}
	})
}

// TestLimitKeyedValidationAndPartition proves keyed pipe operations (`| limit
// <key> <val>`) validate exact arity, registered keys, quoted values carrying
// spaces or pipes, non-empty values, the maxArgLength byte cap, and prefix
// ordering before any handler runs.
//
// VALIDATES: spec-fixit-selector-narrows-through-a-pipe Phase 1 (R-5, security
// input validation, boundary lengths 0/1024/1025, arity 0/1/2/3).
// PREVENTS: re-splitting quoted values on whitespace, accepting unknown keys
// or oversized values, mutating typed accounting tokens on key normalization,
// or echoing long secret values in refusals.
func TestLimitKeyedValidationAndPartition(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)

	const (
		itemsCmd = "show keyed items"
		peerCmd  = "show keyed peer"
	)
	RegisterPipeFilters([]string{itemsCmd},
		PipeFilter{Name: "limit", Description: "Narrow items by key", Argument: ArgText, Keys: []string{"name", "type"}},
	)
	RegisterPipeFilters([]string{peerCmd},
		PipeFilter{Name: "limit", Description: "Narrow peers by selector", Argument: ArgText, Keys: []string{"peer"}},
	)

	t.Run("valid keyed limit and quoted spaces or pipes", func(t *testing.T) {
		exactMax := strings.Repeat("a", maxArgLength)
		for _, tc := range []struct {
			name  string
			input string
			want  []PipeOperation
		}{
			{
				name:  "simple key and value",
				input: peerCmd + " | limit peer edge1",
				want:  []PipeOperation{{Name: "limit", Args: []string{"peer", "edge1"}}},
			},
			{
				name:  "quoted value with spaces and pipe",
				input: itemsCmd + ` | limit name "my | key"`,
				want:  []PipeOperation{{Name: "limit", Args: []string{"name", "my | key"}}},
			},
			{
				name:  "exact 1024-byte boundary value",
				input: itemsCmd + " | limit name " + exactMax,
				want:  []PipeOperation{{Name: "limit", Args: []string{"name", exactMax}}},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				part := partitionOf(tc.input)
				if len(part.residual) != 0 {
					t.Fatalf("residual = %+v, want none", part.residual)
				}
				if !samePipeOperations(part.declared, tc.want) {
					t.Errorf("declared = %+v, want %+v", part.declared, tc.want)
				}
			})
		}
	})

	t.Run("uppercase key normalizes in declared without mutating typed tokens", func(t *testing.T) {
		line, err := ReadDispatchLine(peerCmd + " | limit PEER edge1")
		if err != nil {
			t.Fatalf("ReadDispatchLine: %v", err)
		}
		if err := line.ResidualRefusal(); err != nil {
			t.Fatalf("ResidualRefusal: %v", err)
		}
		wantDeclared := []PipeOperation{{Name: "limit", Args: []string{"peer", "edge1"}}}
		if got := line.DeclaredOperations(); !samePipeOperations(got, wantDeclared) {
			t.Errorf("DeclaredOperations = %+v, want %+v", got, wantDeclared)
		}
		if !slices.Contains(line.TypedTokens(), "PEER") {
			t.Errorf("TypedTokens = %v, want original typed token PEER preserved", line.TypedTokens())
		}
		if vals := PipeKeyValues(line.DeclaredOperations(), "limit", "peer"); !slices.Equal(vals, []string{"edge1"}) {
			t.Errorf("PipeKeyValues = %v, want [edge1]", vals)
		}
		if !HasPipeOperation(line.DeclaredOperations(), "limit") {
			t.Error("HasPipeOperation(limit) = false, want true")
		}
	})

	t.Run("refusals cover arity, unknown key, empty value, and 1025-byte overflow", func(t *testing.T) {
		tooLong := strings.Repeat("s", maxArgLength+1)
		for _, tc := range []struct {
			name     string
			input    string
			want     []string
			mustHide string
			fix      string
		}{
			{
				name:  "missing key and value (0 args)",
				input: itemsCmd + " | limit",
				want:  []string{"<key> <value>", "name, type", "| limit name <value>"},
			},
			{
				name:  "missing value for valid key (1 arg)",
				input: itemsCmd + " | limit name",
				want:  []string{"requires a value after key name", "| limit name <value>"},
			},
			{
				name:  "unknown key with missing value (1 arg)",
				input: itemsCmd + " | limit bogus",
				want:  []string{"bogus", "name, type", "| limit name <value>"},
			},
			{
				name:  "unknown key with value",
				input: itemsCmd + " | limit bogus edge1",
				want:  []string{"bogus", "name, type", "| limit name <value>"},
			},
			{
				name:  "empty quoted value",
				input: itemsCmd + ` | limit name ""`,
				want:  []string{"non-empty value", "name", "| limit name <value>"},
			},
			{
				name:  "extra unquoted word (3 args)",
				input: itemsCmd + " | limit name foo bar",
				want:  []string{"extra unquoted words", `"value with spaces"`},
			},
			{
				name:     "value over 1024 bytes",
				input:    itemsCmd + " | limit name " + tooLong,
				want:     []string{"too long", "1025", "1024"},
				mustHide: tooLong,
			},
			{
				name:  "limit after residual operator",
				input: peerCmd + " | json | limit peer edge1",
				want:  []string{"limit", "before json"},
				fix:   peerCmd + " | limit peer edge1 | json",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				part := partitionOf(tc.input)
				if len(part.declared) != 0 {
					t.Errorf("declared = %+v, want none", part.declared)
				}
				if len(part.residual) != 1 || part.residual[0].kind != pipeInvalid {
					t.Fatalf("residual = %+v, want one refusal", part.residual)
				}
				msg := part.residual[0].arg
				for _, fragment := range tc.want {
					if !strings.Contains(msg, fragment) {
						t.Errorf("refusal %q missing %q", msg, fragment)
					}
				}
				if tc.mustHide != "" && strings.Contains(msg, tc.mustHide) {
					t.Errorf("refusal leaked oversized value")
				}
				if tc.fix != "" {
					if refusal := partitionRefusal(t, part); refusal.Fix() != tc.fix {
						t.Errorf("fix = %q, want %q", refusal.Fix(), tc.fix)
					}
				}
			})
		}
	})
}

// TestLimitAndExtensivePartitionWithResidualFormat proves chained declared
// operations (`| limit name edge1 | extensive`) arrive in order in declared
// while trailing formatting (`| json`) stays in residual with the command
// string never rewritten.
//
// VALIDATES: spec-fixit-selector-narrows-through-a-pipe AC-4, A-2.
// PREVENTS: command-line rewriting or dropping a chained declared operation
// when composed with a residual formatter.
func TestLimitAndExtensivePartitionWithResidualFormat(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)

	const path = "show bgp peer"
	RegisterPipeFilters([]string{path},
		PipeFilter{Name: "limit", Description: "Narrow peers by selector", Argument: ArgText, Keys: []string{"name"}},
		PipeFilter{Name: "extensive", Description: "Include full peer detail", Argument: ArgNone},
	)

	input := path + " | limit name edge1 | extensive | json"
	part := partitionOf(input)
	if part.command != path {
		t.Errorf("command = %q, want %q unchanged", part.command, path)
	}
	wantDeclared := []PipeOperation{
		{Name: "limit", Args: []string{"name", "edge1"}},
		{Name: "extensive"},
	}
	if !samePipeOperations(part.declared, wantDeclared) {
		t.Errorf("declared = %+v, want %+v", part.declared, wantDeclared)
	}
	if got := residualKinds(part.residual); !slices.Equal(got, []pipeKind{pipeJSON}) {
		t.Errorf("residual = %v, want [json]", got)
	}

	line, err := ReadDispatchLine(input)
	if err != nil {
		t.Fatalf("ReadDispatchLine: %v", err)
	}
	if err := line.ResidualRefusal(); err != nil {
		t.Fatalf("ResidualRefusal: %v", err)
	}
	if line.Command() != path {
		t.Errorf("line.Command() = %q, want %q", line.Command(), path)
	}
	if got := line.DeclaredOperations(); !samePipeOperations(got, wantDeclared) {
		t.Errorf("line.DeclaredOperations() = %+v, want %+v", got, wantDeclared)
	}
	if !HasPipeOperation(line.DeclaredOperations(), "extensive") {
		t.Error("HasPipeOperation(extensive) = false, want true")
	}
}

// readPipeRefusal reads text as the operator error a pipe refusal is, and
// fails the test when it is a bare string with no why or no fix.
func readPipeRefusal(t *testing.T, text string) *opererr.Error {
	t.Helper()
	if text == "" {
		t.Fatal("the chain was accepted, want a refusal")
	}
	refusal, err := opererr.FromRendered(text)
	if err != nil {
		t.Fatalf("refusal %q is no operator error: %v", text, err)
	}
	return refusal
}

// requirePipeRefusal checks the three parts of a pipe refusal word for word.
func requirePipeRefusal(t *testing.T, text, problem, why, fix string) {
	t.Helper()
	refusal := readPipeRefusal(t, text)
	if refusal.Problem() != problem {
		t.Errorf("problem = %q, want %q", refusal.Problem(), problem)
	}
	if refusal.Why() != why {
		t.Errorf("why = %q, want %q", refusal.Why(), why)
	}
	if refusal.Fix() != fix {
		t.Errorf("fix = %q, want %q", refusal.Fix(), fix)
	}
}

// VALIDATES: an operation a command that declares pipe filters does not take,
// and that no generic operator answers, is refused as an operator error: the
// problem keeps its words and the declared list, the why names the command and
// the generic catalog, and the fix is the command's help (unknownFilterError).
// PREVENTS: a bare "unknown pipe filter" string with no why and no fix.
func TestUnknownOperationOnDeclaringCommandIsAnOperatorError(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)
	RegisterPipeFilters([]string{"show pipetest declaring"},
		PipeFilter{Name: "path", Description: "AS path", Argument: ArgText},
	)

	cmd, ops := ParsePipe("show pipetest declaring | extensive")
	residual := partitionPipeChain(cmd, ops).residual
	requirePipeRefusal(t, ValidatePipes(residual),
		"unknown pipe filter for show pipetest declaring: extensive (valid: path)",
		"show pipetest declaring declares no pipe operation named extensive, and no generic pipe operation has that name",
		`show command help "show pipetest declaring"`)
}

// VALIDATES: on a command that declares no pipe operation, an operation no
// generic operator answers is refused as an operator error whose problem keeps
// "unknown pipe operator: <words>", whose why names the command and the
// operation, and whose fix is the command's help (unknownOperatorError).
// PREVENTS: a bare "unknown pipe operator" string with no why and no fix.
func TestUnknownOperationOnCommandDeclaringNoneIsAnOperatorError(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)

	_, format, errMsg := processPipesChecked("show pipetest plain | totals now")
	if format != nil {
		t.Fatal("format should be nil on a refused chain")
	}
	requirePipeRefusal(t, errMsg,
		"unknown pipe operator: totals now",
		"show pipetest plain declares no pipe operation named totals, and no generic pipe operation has that name",
		`show command help "show pipetest plain"`)
}

// VALIDATES: the why and the fix name the command path the line resolves to,
// the longest recorded path leading its words, so a selector typed after the
// command is not handed to `show command help`, which looks up exact paths.
// PREVENTS: a fix line naming `show command help "<command> <selector>"`,
// which answers no help page.
func TestUnknownOperationNamesTheRecordedCommandPath(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)
	const path = "show pipetest recorded"
	if err := RegisterCommandPath(path); err != nil {
		t.Fatalf("record %s: %v", path, err)
	}

	_, _, errMsg := processPipesChecked("show pipetest recorded edge1 | extensive")
	requirePipeRefusal(t, errMsg,
		"unknown pipe operator: extensive",
		"show pipetest recorded declares no pipe operation named extensive, and no generic pipe operation has that name",
		`show command help "show pipetest recorded"`)
}

// VALIDATES: a command part holding a secret is echoed masked (redact.Command)
// in every part of the refusal, on a command that declares pipe filters and on
// one that declares none.
// PREVENTS: a pipe refusal printing a password the operator typed on the line.
func TestUnknownOperationEchoesTheCommandMasked(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)
	RegisterPipeFilters([]string{"show pipetest vault"},
		PipeFilter{Name: "path", Description: "AS path", Argument: ArgText},
	)

	const secret = "hunter2-pipe-secret" // secret-scan: allow
	masked := "password " + redact.Placeholder
	for _, line := range []string{
		"show pipetest vault password " + secret + " | bogus",
		"show pipetest open password " + secret + " | bogus",
	} {
		_, _, errMsg := processPipesChecked(line)
		refusal := readPipeRefusal(t, errMsg)
		if strings.Contains(errMsg, secret) {
			t.Errorf("refusal of %q echoes the secret:\n%s", line, errMsg)
		}
		if !strings.Contains(refusal.Why(), masked) {
			t.Errorf("why of %q = %q, want the command masked (%q)", line, refusal.Why(), masked)
		}
		if !strings.HasSuffix(refusal.Fix(), masked+`"`) {
			t.Errorf("fix of %q = %q, want the command masked (%q)", line, refusal.Fix(), masked)
		}
	}
}

// VALIDATES: on the standalone `ze pipe` chain, which no command owns, an
// operation the pipe language does not have is refused as an operator error:
// the problem keeps "unknown pipe operator: <name>", the why says the pipe
// language has no such operation, and the fix is `ze pipe help`.
// PREVENTS: a bare "unknown pipe operator" string with no why and no fix.
func TestStandaloneUnknownOperationIsAnOperatorError(t *testing.T) {
	format, errMsg := ProcessStandalonePipesChecked("nosuchop")
	if format != nil {
		t.Fatal("format should be nil on a refused chain")
	}
	requirePipeRefusal(t, errMsg,
		"unknown pipe operator: nosuchop",
		"the pipe language has no operation named nosuchop",
		"ze pipe help")
}
