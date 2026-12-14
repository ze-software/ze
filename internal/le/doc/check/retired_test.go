package doccheck

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	leretired "github.com/ze-software/ze/internal/le/le/retired"
)

// retiredFound reports whether the row whose old form is old lists file:line.
func retiredFound(report retiredReport, old, file string, line int) bool {
	for _, row := range report.Rows {
		if row.Old != old {
			continue
		}
		for _, match := range row.Matches {
			if match.File == file && match.Line == line {
				return true
			}
		}
	}
	return false
}

// retiredLinesOf answers every row that lists a line of file, as "old@line".
func retiredLinesOf(report retiredReport, file string) []string {
	var found []string
	for _, row := range report.Rows {
		for _, match := range row.Matches {
			if match.File == file {
				found = append(found, row.Old+"@"+strconv.Itoa(match.Line))
			}
		}
	}
	return found
}

func TestRetiredCommandSweepFindsAnInjectedName(t *testing.T) {
	// VALIDATES: each form a retired build tag, harness file or harness
	// variable is written in is found, at its file and line, under the row of
	// the name it retires.
	// PREVENTS: a caller the rewrite never sees because the sweep does not
	// recognize how it spells the retired name.
	root := fixtureRepository(t, map[string]string{
		"docs/programs.md": strings.Join([]string{
			"//go:build ze_analyze",
			"go build -tags ze_perf,ze_bgp ./cmd/ze",
			"COPY bin/ze-test-linux-arm64 /usr/local/bin/ze-test",
			"docker cp bin/ze-perf-linux sender:/",
		}, "\n") + "\n",
		"docs/variables.md": strings.Join([]string{
			"ZE_TEST_BIN=bin/ze-test",
			"env.Get(\"ze.qemu.test.bin\")",
			"ze.test.no.build",
			"export ze_perf_bin=x",
		}, "\n") + "\n",
	})

	report, err := sweepRetired(root)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		form string
		old  string
		file string
		line int
	}{
		{"build constraint", "ze_analyze", "docs/programs.md", 1},
		{"tag list", "ze_perf", "docs/programs.md", 2},
		{"harness file prefix", "bin/ze-test-linux-", "docs/programs.md", 3},
		{"image path", "/usr/local/bin/ze-test", "docs/programs.md", 3},
		{"perf file", "bin/ze-perf-linux", "docs/programs.md", 4},
		{"upper-case variable", "ze.test.bin", "docs/variables.md", 1},
		{"harness file", "bin/ze-test", "docs/variables.md", 1},
		{"dotted variable", "ze.qemu.test.bin", "docs/variables.md", 2},
		{"lower-case dotted variable", "ze.test.no.build", "docs/variables.md", 3},
		{"lower-case underscored variable", "ze.perf.bin", "docs/variables.md", 4},
	}
	for _, tc := range cases {
		if !retiredFound(report, tc.old, tc.file, tc.line) {
			t.Errorf("%s: %s:%d is not listed under %q; the file matched %v",
				tc.form, tc.file, tc.line, tc.old, retiredLinesOf(report, tc.file))
		}
	}
	if report.Lines == 0 {
		t.Error("the report counts no line")
	}
}

func TestRetiredCommandSweepSkipsHistoricalRecords(t *testing.T) {
	// VALIDATES: every declared historical record and every declaration file
	// is skipped, while the same retired name in an ordinary file beside them
	// is still found. A file beside the leroot tests is ordinary: the alias
	// that once lived under internal/le/le/root/retired* is gone, and so is
	// the prefix that excused it.
	// PREVENTS: an exclusion that is too wide hiding a live caller, and one
	// that is too narrow making a rewrite falsify history.
	const line = "export ZE_TEST_BIN=bin/x\n"
	files := map[string]string{
		"plan/post-release/engineering/spec-other.md": line,
		"internal/le/le/root/retired_extra.go":        line,
	}
	var skipped []string
	for _, decl := range retiredDeclarations {
		files[decl] = line
		skipped = append(skipped, decl)
	}
	for _, record := range retiredRecords {
		target := record.path
		if strings.HasSuffix(target, "/") {
			target += "nested/record.md"
		}
		files[target] = line
		skipped = append(skipped, target)
	}
	root := fixtureRepository(t, files)

	report, err := sweepRetired(root)
	if err != nil {
		t.Fatal(err)
	}

	for _, target := range []string{
		"plan/post-release/engineering/spec-other.md",
		"internal/le/le/root/retired_extra.go",
	} {
		if !retiredFound(report, "ze.test.bin", target, 1) {
			t.Errorf("%s:1 is not listed; the file matched %v", target, retiredLinesOf(report, target))
		}
	}
	for _, target := range skipped {
		if lines := retiredLinesOf(report, target); len(lines) != 0 {
			t.Errorf("%s is excluded, and the report lists it at %v", target, lines)
		}
	}
}

func TestRetiredCommandSweepSkipsOwnedJournalRows(t *testing.T) {
	// VALIDATES: a spec's owned journal rows section is skipped from its
	// exact heading to the next heading, because its rows copy plan/journal/
	// text verbatim and the journal is a historical record. The same name
	// above the section, after it, and in a non-spec file carrying the same
	// heading is still found.
	// PREVENTS: an exemption that swallows the rest of the spec, and one that
	// reaches a file which owns no journal rows.
	const spec = "plan/release/fixes/spec-sample.md"
	const other = "docs/sample.md"
	text := strings.Join([]string{
		"export ZE_TEST_BIN=bin/x",
		"## Owned journal rows",
		"",
		"| Class file | Date | Surface |",
		"| `x.md` | 2026-10-01 | ran with ZE_TEST_BIN=bin/x |",
		"### Next",
		"export ZE_TEST_BIN=bin/x",
		"",
	}, "\n")
	root := fixtureRepository(t, map[string]string{spec: text, other: text})

	report, err := sweepRetired(root)
	if err != nil {
		t.Fatal(err)
	}

	if got, want := retiredLinesOf(report, spec), []string{"ze.test.bin@1", "ze.test.bin@7"}; !slices.Equal(got, want) {
		t.Errorf("%s matched %v, want %v", spec, got, want)
	}
	if got, want := retiredLinesOf(report, other), []string{"ze.test.bin@1", "ze.test.bin@5", "ze.test.bin@7"}; !slices.Equal(got, want) {
		t.Errorf("%s matched %v, want %v", other, got, want)
	}
}

func TestRetiredCommandSweepSkipsResealNotes(t *testing.T) {
	// VALIDATES: in a Go file, a reseal note is skipped from its
	// "// Re-sealed " line through the comment lines after it, because it
	// records the spelling the source carried at a past re-seal. A live
	// spelling in the same file is still found: a catalog row string, a
	// comment above the note, a comment after the bare "//" that ends it,
	// and the code line after it. A non-Go file carrying the same text is
	// swept whole.
	// PREVENTS: an exemption of the whole sealed file, which would hide its
	// live catalog rows, and a note that swallows the comment after it.
	const sealed = "internal/le/ai/hooks/fixtures.go"
	const other = "docs/sample.md"
	text := strings.Join([]string{
		"var (",
		"	// Export ZE_TEST_BIN=bin/x to refresh the catalog.",
		"	// Re-sealed 2026-10-26 for the retirement of ZE_TEST_BIN:",
		"	// ZE_TEST_BIN=bin/x is gone. Text only.",
		"	//",
		"	// Live: ZE_TEST_BIN=bin/x still names the retired variable.",
		"	row = \"ZE_TEST_BIN=bin/x\"",
		"	// Re-sealed 2026-10-27: one note, ZE_TEST_BIN=bin/x.",
		"	digest = \"ZE_TEST_BIN=bin/x\"",
		")",
		"",
	}, "\n")
	root := fixtureRepository(t, map[string]string{sealed: text, other: text})

	report, err := sweepRetired(root)
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"ze.test.bin@2", "ze.test.bin@6", "ze.test.bin@7", "ze.test.bin@9"}
	if got := retiredLinesOf(report, sealed); !slices.Equal(got, want) {
		t.Errorf("%s matched %v, want %v", sealed, got, want)
	}
	wantOther := []string{"ze.test.bin@2", "ze.test.bin@3", "ze.test.bin@4", "ze.test.bin@6", "ze.test.bin@7", "ze.test.bin@8", "ze.test.bin@9"}
	if got := retiredLinesOf(report, other); !slices.Equal(got, wantOther) {
		t.Errorf("%s matched %v, want %v", other, got, wantOther)
	}
}

func TestRetiredCommandSweepBlanksDeclaredWords(t *testing.T) {
	// VALIDATES: a declared word that contains a retired name (the pkg/ze
	// external test package) is not a match, and the retired build tag beside
	// it on the same line still is.
	// PREVENTS: a declared word hiding a live caller on its line.
	root := fixtureRepository(t, map[string]string{
		"docs/words.md": strings.Join([]string{
			"package ze_test",
			"package ze_test built with -tags ze_test",
		}, "\n") + "\n",
	})

	report, err := sweepRetired(root)
	if err != nil {
		t.Fatal(err)
	}

	for _, found := range retiredLinesOf(report, "docs/words.md") {
		if !strings.HasSuffix(found, "@2") {
			t.Errorf("docs/words.md lists %s, and that line holds only a declared word", found)
		}
	}
	if !retiredFound(report, "ze_test", "docs/words.md", 2) {
		t.Errorf("docs/words.md:2 names the retired tag beside a declared word, and the report misses it")
	}
}

func TestRetiredEveryDeclaredExceptionIsFileScoped(t *testing.T) {
	// VALIDATES: every row of retiredExceptions hides its spelling on its
	// declared lines in its own file and nowhere else. The method writes the
	// declared lines into the declared file, and a sample line of the spelling
	// followed by the same declared lines into a file no exception names:
	// every line there is found.
	// PREVENTS: an exception that hides nothing (a dead row, or a declared line
	// that does not carry its spelling) or that hides the spelling in every
	// file. A new exception with no sample line fails here.
	samples := map[string]string{
		"ze_test":          "//go:build ze_test",
		"le.test.bin":      "LE_TEST_BIN=/stale/harness",
		"ze.test.bin":      "ZE_TEST_BIN=/stale/harness",
		"le.qemu.test.bin": "LE_QEMU_TEST_BIN=/stale/harness",
		"ze.qemu.test.bin": "ZE_QEMU_TEST_BIN=/stale/harness",
		"bin/le-test":      "run bin/le-test ospf",
		"ze_chaos":         "//go:build ze_chaos",
		"ze.test.no.build": "ZE_TEST_NO_BUILD=1",
		"bin/ze-perf":      "run bin/ze-perf track --check",
	}
	for _, exception := range retiredExceptions {
		sample, known := samples[exception.old]
		if !known {
			t.Errorf("exception %s %q has no sample line in this test", exception.file, exception.old)
			continue
		}
		root := fixtureRepository(t, map[string]string{
			exception.file:       strings.Join(exception.lines, "\n") + "\n",
			"docs/unexcepted.md": sample + "\n" + strings.Join(exception.lines, "\n") + "\n",
		})
		report, err := sweepRetired(root)
		if err != nil {
			t.Fatal(err)
		}
		if found := retiredLinesOf(report, exception.file); len(found) != 0 {
			t.Errorf("%s declares %q, and the sweep listed %v", exception.file, exception.old, found)
		}
		if !retiredFound(report, exception.old, "docs/unexcepted.md", 1) {
			t.Errorf("the %q exception of %s hid the line in docs/unexcepted.md, or the sample does not match",
				exception.old, exception.file)
		}
		for i, line := range exception.lines {
			if !retiredFound(report, exception.old, "docs/unexcepted.md", i+2) {
				t.Errorf("%s declares %q on %q, a line the sweep does not match, so the row hides nothing",
					exception.file, exception.old, line)
			}
		}
	}
}

func TestRetiredExceptionCoversOnlyItsLines(t *testing.T) {
	// VALIDATES: an exception is line-scoped. Each row's declared file gets its
	// first declared line, then a sample line of the same spelling that is
	// none of the declared lines, as a live instruction would be: the first is
	// hidden and the second is reported. The first declared line, written into
	// a file no exception names, is reported there, so the hidden line is a
	// real match.
	// PREVENTS: an exception that hides its spelling on every line of its file,
	// so a live `export ZE_TEST_BIN=...` added anywhere in a test that declares
	// one line of it would pass the gate.
	samples := map[string]string{
		"ze_test":          "//go:build ze_test",
		"le.test.bin":      "LE_TEST_BIN=/stale/harness",
		"ze.test.bin":      "ZE_TEST_BIN=/stale/harness",
		"le.qemu.test.bin": "LE_QEMU_TEST_BIN=/stale/harness",
		"ze.qemu.test.bin": "ZE_QEMU_TEST_BIN=/stale/harness",
		"bin/le-test":      "run bin/le-test ospf",
		"ze_chaos":         "//go:build ze_chaos",
		"ze.test.no.build": "ZE_TEST_NO_BUILD=1",
		"bin/ze-perf":      "run bin/ze-perf track --check",
	}
	for _, exception := range retiredExceptions {
		sample, known := samples[exception.old]
		if !known {
			t.Errorf("exception %s %q has no sample line in this test", exception.file, exception.old)
			continue
		}
		root := fixtureRepository(t, map[string]string{
			exception.file:       exception.lines[0] + "\n" + sample + "\n",
			"docs/unexcepted.md": exception.lines[0] + "\n",
		})
		report, err := sweepRetired(root)
		if err != nil {
			t.Fatal(err)
		}
		if retiredFound(report, exception.old, exception.file, 1) {
			t.Errorf("%s declares %q on %q, and the sweep listed that line", exception.file, exception.old, exception.lines[0])
		}
		if !retiredFound(report, exception.old, "docs/unexcepted.md", 1) {
			t.Errorf("%s declares %q on %q, a line the sweep does not match, so hiding it proves nothing",
				exception.file, exception.old, exception.lines[0])
		}
		if !retiredFound(report, exception.old, exception.file, 2) {
			t.Errorf("the %q exception of %s hid %q, a line it does not declare", exception.old, exception.file, sample)
		}
	}
}

func TestRetiredEveryExceptionDeclaresItsLines(t *testing.T) {
	// VALIDATES: every row of retiredExceptions declares at least one line, and
	// no declared line is blank.
	// PREVENTS: a row with no line, which hides nothing and reads as an
	// exception, and a blank line, which every line of the file contains, so
	// the row would hide its spelling in the whole file again.
	for _, exception := range retiredExceptions {
		if len(exception.lines) == 0 {
			t.Errorf("exception %s %q declares no line", exception.file, exception.old)
		}
		for _, line := range exception.lines {
			if strings.TrimSpace(line) == "" {
				t.Errorf("exception %s %q declares a blank line, which covers the whole file", exception.file, exception.old)
			}
		}
	}
}

func TestRetiredResealNoteOnlyInSealedSources(t *testing.T) {
	// VALIDATES: a "// Re-sealed " comment hides the comment after it only in
	// a non-test Go source directly in internal/le/ai/hooks, where the sealed
	// digests live. The same two lines in another package, in a test of the
	// sealed package, and in a package under it are swept whole.
	// PREVENTS: a reseal skip that applies to every Go file, so any comment
	// opening with "// Re-sealed " hides the retired instruction after it.
	const sealed = "internal/le/ai/hooks/fixtures.go"
	text := "// Re-sealed 2026-10-26 for a retirement.\n// Export ZE_TEST_BIN=bin/x to refresh it.\n"
	unsealed := []string{
		"internal/le/doc/check/notes.go",
		"internal/le/ai/hooks/fixtures_test.go",
		"internal/le/ai/hooks/golden/rows.go",
	}
	files := map[string]string{sealed: text}
	for _, rel := range unsealed {
		files[rel] = text
	}
	report, err := sweepRetired(fixtureRepository(t, files))
	if err != nil {
		t.Fatal(err)
	}
	if found := retiredLinesOf(report, sealed); len(found) != 0 {
		t.Errorf("the reseal note in %s was swept: %v", sealed, found)
	}
	for _, rel := range unsealed {
		if !retiredFound(report, "ze.test.bin", rel, 2) {
			t.Errorf("%s: the comment after a \"// Re-sealed \" line was hidden outside the sealed sources", rel)
		}
	}
}

func TestRetiredCommandSweepHonorsDeclaredExceptions(t *testing.T) {
	// VALIDATES: a spelling that names something else is not a match: the
	// nftables table ze_test, the ze_chaos_ metric prefix, the zetest tag and
	// the product key ze_test_bgp_port. An exception covers its own file only.
	// The declaration of the retired names is outside the sweep.
	// PREVENTS: a gate that can never be green, and an exception that silently
	// hides the same word everywhere.
	root := fixtureRepository(t, map[string]string{
		"internal/component/firewall/validate_test.go":  "package firewall\n\t\tName:   \"ze_test\",\n",
		"docs/architecture/testing/qemu-integration.md": "| Firewall table | nftables in netns | `nft add table ip ze_test` in an isolated namespace |\n",
		"docs/metrics.md":                   "ze_chaos_peers_total\n//go:build zetest\nZE_TEST_BGP_PORT=1790 ze_test_bgp_port\n",
		"docs/elsewhere.md":                 "\t\tName:   \"ze_test\",\n",
		"internal/le/le/retired/retired.go": "ze_chaos ze_test ZE_TEST_BIN\n",
		"vendor/example.com/x/ze_test.txt":  "ze_chaos ze_test\n",
	})

	report, err := sweepRetired(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{
		"internal/component/firewall/validate_test.go",
		"docs/architecture/testing/qemu-integration.md",
		"docs/metrics.md",
		"internal/le/le/retired/retired.go",
		"vendor/example.com/x/ze_test.txt",
	} {
		if found := retiredLinesOf(report, file); len(found) != 0 {
			t.Errorf("%s is declared or a different name, and the sweep listed %v", file, found)
		}
	}
	if !retiredFound(report, "ze_test", "docs/elsewhere.md", 1) {
		t.Error("the ze_test exception of internal/component/firewall/validate_test.go hid the tag in another file")
	}
}

// TestRetiredNamesAreDisjoint checks the shape of the retired names the gate
// reads: every name declares a kind and a replacement, and no two rows retire
// one name.
func TestRetiredNamesAreDisjoint(t *testing.T) {
	names := make(map[string]bool, len(leretired.Retirements()))
	for _, retired := range leretired.Retirements() {
		if retired.Kind == leretired.RetiredKindUnspecified {
			t.Errorf("retired name %q declares no kind", retired.Old)
		}
		if retired.Replacement == "" {
			t.Errorf("retired name %q names no replacement", retired.Old)
		}
		if names[retired.Old] {
			t.Errorf("two rows retire %q", retired.Old)
		}
		names[retired.Old] = true
	}
}

func TestRetiredCommandGateGoesRedOnAnInjectedName(t *testing.T) {
	// VALIDATES: AC-16. `le doc check retired-commands` answers 1 when an
	// ordinary file names a retired name, names that file and line, and
	// answers 0 on a tree that names none.
	// PREVENTS: a gate that reports a caller and still passes, which is what
	// the sweep was through Phases 1 and 2.
	dirty := fixtureRepository(t, map[string]string{
		"docs/guide.md": "Read the guide.\nThen build with `-tags ze_chaos`.\n",
	})
	answer, code := runRetiredCheck(dirty)
	if code != 1 {
		t.Fatalf("an injected retired name answered %d, want 1", code)
	}
	report, ok := answer.(retiredReport)
	if !ok {
		t.Fatalf("the gate answered %T, want retiredReport", answer)
	}
	if !retiredFound(report, "ze_chaos", "docs/guide.md", 2) {
		t.Errorf("docs/guide.md:2 is not listed; the file matched %v", retiredLinesOf(report, "docs/guide.md"))
	}
	if !strings.Contains(report.Text(), "  docs/guide.md:2\n") {
		t.Errorf("the rendered report does not name the file and line:\n%s", report.Text())
	}

	clean := fixtureRepository(t, map[string]string{
		"docs/guide.md": "Then build with `-tags ze_bgp`.\n",
	})
	if _, code := runRetiredCheck(clean); code != 0 {
		t.Errorf("a tree naming no retired name answered %d, want 0", code)
	}
}

func TestRetiredCommandGateAnswersTwoOutsideAGitCheckout(t *testing.T) {
	// VALIDATES: `le doc check retired-commands` answers 2 with an errorReport
	// naming the failed listing when git cannot list the tracked files of
	// root, here a directory that is not a git checkout.
	// PREVENTS: a gate that reads a failed listing as an empty tree and
	// answers 0, or reports the failure under the verdict of a finding.
	root := t.TempDir()
	// Stop git's discovery at root, so a temporary directory inside some
	// checkout is still not read as part of it.
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	answer, code := runRetiredCheck(root)
	if code != 2 {
		t.Fatalf("runRetiredCheck outside a git checkout exited %d, want 2 (answer=%v)", code, answer)
	}
	report, ok := answer.(errorReport)
	if !ok {
		t.Fatalf("the gate answered %T, want errorReport", answer)
	}
	if !strings.Contains(report.Error, "listing tracked citation population") {
		t.Errorf("the error does not name the failed listing: %q", report.Error)
	}
}
