package thanks

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/credits"
	"github.com/ze-software/ze/internal/core/opererr"
)

// fixtureCredits answers a fixed record, so these tests do not depend on the
// data generated into internal/core/credits. It records the name LicenceOf
// was asked for.
type fixtureCredits struct {
	works    []credits.Work
	document []byte
	texts    map[string][]byte
	err      error
	asked    *string
}

func (f fixtureCredits) Works() ([]credits.Work, error) { return f.works, f.err }

func (f fixtureCredits) LicenceDocument() ([]byte, error) { return f.document, f.err }

func (f fixtureCredits) LicenceOf(name string) ([]byte, error) {
	if f.asked != nil {
		*f.asked = name
	}
	if f.err != nil {
		return nil, f.err
	}
	text, carried := f.texts[name]
	if !carried {
		return nil, fmt.Errorf("%w: %s", credits.ErrUnknownWork, name)
	}
	return text, nil
}

// withLimitName answers args carrying the declared `limit` operations named,
// each with the provided argument slice, as the partition hands them to the handler.
func withLimitName(args ...[]string) command.ValidatedArgs {
	operations := make([]command.PipeOperation, 0, len(args))
	for _, words := range args {
		operations = append(operations, command.PipeOperation{Name: operationLimit, Args: words})
	}
	return command.ValidatedArgs{}.WithPipeOperations(operations)
}

// TestThanksListColumns: the list declares its columns in the order the spec
// names (name, version, licence, copyright, why, category, source) on both of its
// paths, and every row's JSON keys are exactly those columns, kebab-case.
// Method: read the column registry for both paths, then encode one row the
// handler answers and compare its key set to the declared order.
func TestThanksListColumns(t *testing.T) {
	want := []string{"name", "version", "licence", "copyright", "why", "category", "source"}
	for _, path := range []string{"thanks", "show thanks list"} {
		orders := command.ColumnsForCommand(path)
		if len(orders) != 1 || !slices.Equal([]string(orders[0]), want) {
			t.Fatalf("columns of %q = %v, want %v", path, orders, want)
		}
	}
	if orders := command.ColumnsForCommand("thanks licence"); len(orders) != 0 {
		t.Fatalf("the licence document inherited columns %v from the list", orders)
	}

	source := fixtureCredits{works: []credits.Work{{
		Name: "github.com/miekg/dns", Version: "v1.1.73", Group: "DNS", Licence: "BSD-3-Clause",
		Copyright: "Miek Gieben", Why: "DNS messages.", Source: "https://github.com/miekg/dns",
	}}}
	answer := listHandler(source)(command.ValidatedArgs{})
	if answer.Code != 0 {
		t.Fatalf("list refused: %q", answer.Diagnostic)
	}
	encoded, err := json.Marshal(answer.Payload)
	if err != nil {
		t.Fatalf("encode the list: %v", err)
	}
	var decoded map[string][]map[string]string
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("decode the list %s: %v", encoded, err)
	}
	rows := decoded[keyWorks]
	if len(rows) != 1 {
		t.Fatalf("list rows = %s, want one row under %q", encoded, keyWorks)
	}
	keys := make([]string, 0, len(rows[0]))
	for key := range rows[0] {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	sorted := slices.Sorted(slices.Values(want))
	if !slices.Equal(keys, sorted) {
		t.Fatalf("row keys = %v, want exactly the columns %v", keys, sorted)
	}
	if rows[0][keyName] != "github.com/miekg/dns" || rows[0][keyLicence] != "BSD-3-Clause" {
		t.Fatalf("row = %v, want the fixture's work", rows[0])
	}
}

// TestLicenceNameSelectsOneWork: `| limit name <work>` answers that work's
// text and nothing else (with multi-word names passed as one quoted argument);
// with no operation the whole document is answered; an unknown name is refused,
// naming `show thanks list` as the fix; duplicate limits and unquoted
// multi-word values are refused. Method: a fixture record of two texts and a
// document, asked through the handler each way plus partition validation.
func TestLicenceNameSelectsOneWork(t *testing.T) {
	var asked string
	source := fixtureCredits{
		works: []credits.Work{
			{Name: "github.com/miekg/dns"},
			{Name: "Go standard library and runtime"},
		},
		document: []byte("WHOLE DOCUMENT"),
		texts: map[string][]byte{
			"github.com/miekg/dns":            []byte("BSD TEXT"),
			"Go standard library and runtime": []byte("GO TEXT"),
		},
		asked: &asked,
	}
	handler := licenceHandler(source)

	one := handler(withLimitName([]string{keyName, "github.com/miekg/dns"}))
	if blob, isBlob := one.Payload.(command.Blob); one.Code != 0 || !isBlob || string(blob) != "BSD TEXT" {
		t.Fatalf("| limit name github.com/miekg/dns = %#v, want the one work's text", one)
	}
	if asked != "github.com/miekg/dns" {
		t.Fatalf("LicenceOf was asked %q", asked)
	}

	several := handler(withLimitName([]string{keyName, "Go standard library and runtime"}))
	if blob, isBlob := several.Payload.(command.Blob); several.Code != 0 || !isBlob || string(blob) != "GO TEXT" {
		t.Fatalf("| limit name \"Go standard library and runtime\" = %#v, want the work whose name is those words", several)
	}

	unquoted := handler(withLimitName([]string{keyName, "Go", "standard", "library", "and", "runtime"}))
	if unquoted.Code == 0 || unquoted.Payload != nil {
		t.Fatalf("unquoted multi-word value was accepted by handler: %#v", unquoted)
	}
	if !strings.Contains(unquoted.Diagnostic, "quote") {
		t.Fatalf("unquoted multi-word refusal = %q, want quoting guidance", unquoted.Diagnostic)
	}

	whole := handler(command.ValidatedArgs{})
	if blob, isBlob := whole.Payload.(command.Blob); whole.Code != 0 || !isBlob || string(blob) != "WHOLE DOCUMENT" {
		t.Fatalf("no operation = %#v, want the whole document", whole)
	}

	unknown := handler(withLimitName([]string{keyName, "example.com/not-carried"}))
	if unknown.Code == 0 || unknown.Payload != nil {
		t.Fatalf("an unknown name was answered: %#v", unknown)
	}
	if !strings.Contains(unknown.Diagnostic, "example.com/not-carried") ||
		!strings.HasSuffix(strings.TrimSuffix(unknown.Diagnostic, "\n"), commandList) {
		t.Fatalf("unknown-name refusal = %q, want the name and %q as its last line", unknown.Diagnostic, commandList)
	}
	// The owner's name rule (AC-13): an unknown name lists the carried works,
	// sorted, each as it is typed after `| limit name`.
	if !strings.Contains(unknown.Diagnostic, `the works this binary carries are "Go standard library and runtime", github.com/miekg/dns`) {
		t.Fatalf("unknown-name refusal = %q, want the carried works listed", unknown.Diagnostic)
	}

	twice := handler(withLimitName([]string{keyName, "github.com/miekg/dns"}, []string{keyName, "Go"}))
	if twice.Code == 0 || twice.Payload != nil {
		t.Fatalf("two limit operations were answered: %#v", twice)
	}

	// Prove the live pipe partition refuses unquoted multi-word values on both
	// local and daemon paths and accepts the quoted spelling.
	for _, cmdPath := range []string{pathLicence, commandLicence} {
		_, _, errMsg := command.ProcessPipesDefaultFormatChecked(cmdPath+" | limit name Go standard library and runtime", "")
		if errMsg == "" {
			t.Fatalf("%s accepted unquoted multi-word | limit name", cmdPath)
		}
		if !strings.Contains(errMsg, "quote") {
			t.Fatalf("%s unquoted multi-word error = %q, want quoting guidance", cmdPath, errMsg)
		}
		_, _, errMsg = command.ProcessPipesDefaultFormatChecked(cmdPath+` | limit name "Go standard library and runtime"`, "")
		if errMsg != "" {
			t.Fatalf("%s refused quoted multi-word | limit name: %s", cmdPath, errMsg)
		}
	}
}

// TestLicenceLimitRefusesAnUnknownKey: VALIDATES `| limit <key> <work>` with a
// key other than `name` is refused, the message names the key it refused, and
// its last line is the `| limit name <work>` fix. PREVENTS: an unknown key read
// as a work name and answered, or refused with no fix. Method: the handler is
// asked with key `version` and must not reach LicenceOf.
func TestLicenceLimitRefusesAnUnknownKey(t *testing.T) {
	var asked string
	source := fixtureCredits{
		document: []byte("WHOLE DOCUMENT"),
		texts:    map[string][]byte{"github.com/miekg/dns": []byte("BSD TEXT")},
		asked:    &asked,
	}
	answer := licenceHandler(source)(withLimitName([]string{"version", "github.com/miekg/dns"}))
	if answer.Code == 0 || answer.Payload != nil {
		t.Fatalf("an unknown limit key was answered: %#v", answer)
	}
	if asked != "" {
		t.Fatalf("an unknown limit key reached LicenceOf with %q", asked)
	}
	if !strings.Contains(answer.Diagnostic, "limit does not accept key version") {
		t.Fatalf("unknown-key refusal = %q, want it to name the refused key", answer.Diagnostic)
	}
	fix := commandLicence + " | " + operationLimit + " " + keyName + " <work>"
	if !strings.HasSuffix(strings.TrimSuffix(answer.Diagnostic, "\n"), fix) {
		t.Fatalf("unknown-key refusal = %q, want %q as its last line", answer.Diagnostic, fix)
	}
}

// TestLicenceRefusesAnUnknownPipeOperation: VALIDATES a pipe operation other
// than `limit` reaching the licence handler is refused, the message names the
// operation, and its last line is the `| limit name <work>` fix. PREVENTS: the
// retired `| name <work>` operation, or any other, selecting a work or being
// refused with no fix. Method: the handler is asked with operation `name` and
// must not reach LicenceOf.
func TestLicenceRefusesAnUnknownPipeOperation(t *testing.T) {
	var asked string
	source := fixtureCredits{
		document: []byte("WHOLE DOCUMENT"),
		texts:    map[string][]byte{"github.com/miekg/dns": []byte("BSD TEXT")},
		asked:    &asked,
	}
	args := command.ValidatedArgs{}.WithPipeOperations([]command.PipeOperation{
		{Name: keyName, Args: []string{"github.com/miekg/dns"}},
	})
	answer := licenceHandler(source)(args)
	if answer.Code == 0 || answer.Payload != nil {
		t.Fatalf("an unknown pipe operation was answered: %#v", answer)
	}
	if asked != "" {
		t.Fatalf("an unknown pipe operation reached LicenceOf with %q", asked)
	}
	if !strings.Contains(answer.Diagnostic, "unknown pipe operation "+keyName) {
		t.Fatalf("unknown-operation refusal = %q, want it to name the operation", answer.Diagnostic)
	}
	fix := commandLicence + " | " + operationLimit + " " + keyName + " <work>"
	if !strings.HasSuffix(strings.TrimSuffix(answer.Diagnostic, "\n"), fix) {
		t.Fatalf("unknown-operation refusal = %q, want %q as its last line", answer.Diagnostic, fix)
	}
}

// TestLicenceDocumentStaysUnderTheRemoteCap asks whether the whole licence
// document of the REAL embedded record fits the size a daemon surface
// answers (spec R-4), so `show thanks licence` is never cut on SSH, REST or
// MCP. Method: build the document this test binary answers and compare its
// length with command.BlobRemoteOctetsMax.
func TestLicenceDocumentStaysUnderTheRemoteCap(t *testing.T) {
	document, err := credits.LicenceDocument()
	if err != nil {
		t.Fatalf("LicenceDocument() error = %v", err)
	}
	if len(document) == 0 {
		t.Fatal("the licence document is empty")
	}
	if len(document) >= command.BlobRemoteOctetsMax {
		t.Fatalf("the licence document is %d bytes, at or over the remote cap of %d", len(document), command.BlobRemoteOctetsMax)
	}
}

// TestListMarksAModuleWithNoRecordAndExitsNonZero asks whether `ze thanks`
// still lists a linked module the record lacks, with its licence cell
// "not recorded", and exits non-zero naming it (AC-5). Method: a fixture
// whose Works answers the full list beside an *UnrecordedError.
func TestListMarksAModuleWithNoRecordAndExitsNonZero(t *testing.T) {
	const missing = "example.com/missing"
	source := fixtureCredits{
		works: []credits.Work{
			{Name: "github.com/miekg/dns", Version: "v1.1.73", Group: "DNS", Licence: "BSD-3-Clause"},
			{Name: missing, Version: "v9.0.0", Group: credits.NotRecorded, Licence: credits.NotRecorded, Unrecorded: true},
		},
		err: &credits.UnrecordedError{Modules: []string{missing}},
	}
	answer := listHandler(source)(command.ValidatedArgs{})
	if answer.Code == 0 {
		t.Fatalf("the list exited 0 with a module unrecorded: %#v", answer)
	}
	if !strings.Contains(answer.Diagnostic, missing) ||
		!strings.HasSuffix(strings.TrimSuffix(answer.Diagnostic, "\n"), "./le deps credits update") {
		t.Fatalf("diagnostic = %q, want the module and the fix on its last line", answer.Diagnostic)
	}
	payload, isMap := answer.Payload.(map[string]any)
	if !isMap {
		t.Fatalf("payload = %#v, want the rows", answer.Payload)
	}
	rows, isRows := payload[keyWorks].([]workRow)
	if !isRows || len(rows) != 2 {
		t.Fatalf("rows = %#v, want both works", payload[keyWorks])
	}
	if rows[1].Name != missing || rows[1].Version != "v9.0.0" || rows[1].Licence != "not recorded" {
		t.Fatalf("unrecorded row = %+v, want %s v9.0.0 with licence %q", rows[1], missing, "not recorded")
	}
	if rows[1].Copyright != "not recorded" || rows[0].Copyright != "no copyright holder stated" {
		t.Fatalf("copyright cells = %q and %q, want an unrecorded holder told from an unstated one",
			rows[1].Copyright, rows[0].Copyright)
	}
}

// TestThanksRefusesWithoutBuildInformation asks whether a binary with no
// build information refuses both commands, naming the launcher that builds
// it with that information (AC-6). Method: a fixture answering
// credits.ErrNoBuildInfo.
func TestThanksRefusesWithoutBuildInformation(t *testing.T) {
	source := fixtureCredits{err: credits.ErrNoBuildInfo}
	for name, answer := range map[string]command.LocalAnswer{
		"list":     listHandler(source)(command.ValidatedArgs{}),
		"document": licenceHandler(source)(command.ValidatedArgs{}),
	} {
		if answer.Code == 0 || answer.Payload != nil {
			t.Errorf("%s answered without build information: %#v", name, answer)
			continue
		}
		if !strings.Contains(answer.Diagnostic, "no build information") ||
			!strings.HasSuffix(strings.TrimSuffix(answer.Diagnostic, "\n"), "./ze thanks") {
			t.Errorf("%s refusal = %q, want the cause and ./ze thanks on the last line", name, answer.Diagnostic)
		}
	}
}

// TestThanksRefusesWithoutCredits: when the record cannot answer, both
// commands refuse with an operator error and print no list and no document.
// Method: a fixture whose every reader answers credits.ErrNoData.
func TestThanksRefusesWithoutCredits(t *testing.T) {
	source := fixtureCredits{err: credits.ErrNoData}
	for name, answer := range map[string]command.LocalAnswer{
		"list":     listHandler(source)(command.ValidatedArgs{}),
		"document": licenceHandler(source)(command.ValidatedArgs{}),
		"one work": licenceHandler(source)(withLimitName([]string{keyName, "github.com/miekg/dns"})),
	} {
		if answer.Code == 0 || answer.Payload != nil {
			t.Errorf("%s answered without credits: %#v", name, answer)
			continue
		}
		if !strings.Contains(answer.Diagnostic, credits.ErrNoData.Error()) ||
			!strings.HasSuffix(strings.TrimSuffix(answer.Diagnostic, "\n"), "./le deps credits update") {
			t.Errorf("%s refusal = %q, want the cause and the fix on the last line", name, answer.Diagnostic)
		}
	}
}

// TestCreditedWorkKindJudgesTheForm: VALIDATES the credited-work kind accepts
// a work's exact name, a module path or a title holding spaces, unchanged,
// and refuses an empty value, a control character and an over-long value as
// malformed; the `name` key of `| limit` on both licence paths is of that
// kind. PREVENTS: an empty `| limit name ""` reaching the handler, which no
// longer judges the value (no-layering: the kind is the one refusal).
// Method: the check directly, then the registered key kind read back.
func TestCreditedWorkKindJudgesTheForm(t *testing.T) {
	for _, accepted := range []string{"github.com/miekg/dns", "Go standard library and runtime", "golang.org/x/sys"} {
		canonical, verdict, _ := checkCreditedWork(accepted)
		if verdict != command.ValueAccepted || canonical != accepted {
			t.Errorf("checkCreditedWork(%q) = %q, %v, want it accepted unchanged", accepted, canonical, verdict)
		}
	}
	for _, malformed := range []string{"", "a\tb", "a\x7fb", "a\nb", strings.Repeat("x", creditedWorkOctetsMax+1)} {
		if canonical, verdict, _ := checkCreditedWork(malformed); verdict != command.ValueMalformed || canonical != "" {
			t.Errorf("checkCreditedWork(%q) = %q, %v, want malformed", malformed, canonical, verdict)
		}
	}
	kind, found := command.LookupValueKind(kindCreditedWork)
	if !found {
		t.Fatalf("value kind %q is not registered", kindCreditedWork)
	}
	if canonical, verdict, _ := kind.Check(kind.Example); verdict != command.ValueAccepted || canonical != kind.Example {
		t.Fatalf("the kind's example %q is refused by its own check", kind.Example)
	}
}

// TestThanksLicenceWordJudgedByDispatcher: VALIDATES AC-9 on `thanks licence`
// and `show thanks licence`: one word after the command is the value of the
// default `| limit name` key, a quoted multi-word work name stays one word
// and is rewritten quoted, and two unquoted words are refused by the
// dispatcher with the `| limit name` fix. PREVENTS: a positional work name
// reaching the handler, which reads none, or a multi-word name split.
// Method: command.CanonicalLine over each spelling on both paths.
func TestThanksLicenceWordJudgedByDispatcher(t *testing.T) {
	if err := command.RegisterCommandPath(commandLicence); err != nil {
		t.Fatalf("RegisterCommandPath(%q): %v", commandLicence, err)
	}
	for _, path := range []string{pathLicence, commandLicence} {
		for typed, want := range map[string]string{
			path + " golang.org/x/sys":                  path + " | limit name golang.org/x/sys",
			path + ` "Go standard library and runtime"`: path + ` | limit name "Go standard library and runtime"`,
			path + " | limit name golang.org/x/sys":     path + " | limit name golang.org/x/sys",
		} {
			got, err := command.CanonicalLine(typed)
			if err != nil {
				t.Fatalf("CanonicalLine(%q): %v", typed, err)
			}
			if got != want {
				t.Fatalf("CanonicalLine(%q) = %q, want %q", typed, got, want)
			}
		}
		_, err := command.CanonicalLine(path + " Go standard library and runtime")
		refusal, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("%s with an unquoted multi-word name: CanonicalLine = %v, want an operator refusal", path, err)
		}
		if !strings.Contains(refusal.Fix(), "| limit name") {
			t.Fatalf("%s two words: fix = %q, want the `| limit name` form", path, refusal.Fix())
		}
		_, err = command.CanonicalLine(path + ` | limit name ""`)
		if _, ok := errors.AsType[*opererr.Error](err); !ok {
			t.Fatalf(`%s | limit name "": CanonicalLine = %v, want the kind's refusal`, path, err)
		}
	}
}

// TestThanksDaemonPathsMatchTheConstants: each registration's DaemonPath, a
// literal because the YANG/handler contract reads it from source, is the
// daemon path the refusals name and the shape and column declarations key on.
// Method: read both registrations back from the local command registry this
// package's init() filled, and compare each DaemonPath with its constant.
func TestThanksDaemonPathsMatchTheConstants(t *testing.T) {
	want := map[string]string{"thanks": commandList, pathLicence: commandLicence}
	seen := make(map[string]bool, len(want))
	for _, entry := range command.ListLocal() {
		daemonPath, registered := want[entry.Path]
		if !registered {
			continue
		}
		seen[entry.Path] = true
		if entry.Meta.DaemonPath != daemonPath {
			t.Errorf("registration %q names daemon path %q, want %q", entry.Path, entry.Meta.DaemonPath, daemonPath)
		}
	}
	for path := range want {
		if !seen[path] {
			t.Errorf("no local command is registered at %q", path)
		}
	}
}
