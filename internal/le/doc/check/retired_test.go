package doccheck

import (
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"

	leretired "github.com/ze-software/ze/internal/le/le/retired"
	leroot "github.com/ze-software/ze/internal/le/le/root"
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
	// VALIDATES: each match form AC-15 names is found, at its file and line,
	// under the rename-map row it retires.
	// PREVENTS: a caller the Phase 2 rewrite never sees because the sweep
	// does not recognize how it spells the old name.
	root := fixtureRepository(t, map[string]string{
		"docs/commands.md": strings.Join([]string{
			"./le test-unit all",
			"run `le verify lint run` first",
			"ze le tier check",
			"\"command\": \"$CLAUDE_PROJECT_DIR/le hook-check pretool-bash\"",
			"./le docs-to-code index-check",
		}, "\n") + "\n",
		"internal/x/argv.go": strings.Join([]string{
			"package x",
			`var one = []string{"le", "functional", "gating"}`,
			`var two = []string{"le", "verify", "lock", "run"}`,
		}, "\n") + "\n",
		"docs/programs.md": strings.Join([]string{
			"ze-chaos --in-process --web",
			"go build ./cmd/ze-gok",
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
		{"./le", "le test-unit", "docs/commands.md", 1},
		{"bare le, two words", "le verify lint", "docs/commands.md", 2},
		{"ze le", "le tier", "docs/commands.md", 3},
		{"$CLAUDE_PROJECT_DIR/le", "le hook-check", "docs/commands.md", 4},
		{"an action row", "le docs-to-code index-check", "docs/commands.md", 5},
		{"Go literal, one word", "le functional", "internal/x/argv.go", 2},
		{"Go literal, two words", "le verify lock", "internal/x/argv.go", 3},
		{"program", "ze-chaos", "docs/programs.md", 1},
		{"program path", "ze-gok", "docs/programs.md", 2},
		{"build constraint", "ze_analyze", "docs/programs.md", 3},
		{"tag list", "ze_perf", "docs/programs.md", 4},
		{"harness file prefix", "bin/ze-test-linux-", "docs/programs.md", 5},
		{"image path", "/usr/local/bin/ze-test", "docs/programs.md", 5},
		{"perf file", "bin/ze-perf-linux", "docs/programs.md", 6},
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
	// is skipped, while the same old name in an ordinary file beside them is
	// still found. A file beside the leroot tests is ordinary: the alias that
	// once lived under internal/le/le/root/retired* is gone, and so is the
	// prefix that excused it.
	// PREVENTS: an exclusion that is too wide hiding a live caller, and one
	// that is too narrow making a rewrite falsify history.
	const line = "./le test-unit all\n"
	files := map[string]string{
		"plan/post-release/engineering/spec-other.md":                                               line,
		"internal/le/le/root/retired_extra.go":                                                      line,
		"plan/post-release/engineering/tooling-one-off-reboot-assets/README.md":                     line,
		"plan/post-release/engineering/tooling-one-off-reboot-assets/base/internal/le/perf/live.go": line,
	}
	var skipped []string
	var sweptManifests []string
	for _, decl := range retiredDeclarations {
		files[decl] = line
		skipped = append(skipped, decl)
	}
	for _, record := range retiredRecords {
		if record.manifest != "" {
			dir := path.Dir(record.manifest)
			basePinned := dir + "/base/pinned.go.txt"
			unfinishedPinned := dir + "/unfinished/pinned.go.txt"
			files[record.manifest] = strings.Join([]string{
				`{`,
				`  "status": "./le test-unit all",`,
				`  "files": [`,
				`    {"asset": "unfinished/pinned.go.txt", "sha256": "aaa", "base_asset": "base/pinned.go.txt", "base_sha256": "bbb"}`,
				`  ]`,
				`}`,
			}, "\n") + "\n"
			files[basePinned] = line
			files[unfinishedPinned] = line
			skipped = append(skipped, basePinned, unfinishedPinned)
			sweptManifests = append(sweptManifests, record.manifest)
			continue
		}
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
		"plan/post-release/engineering/tooling-one-off-reboot-assets/README.md",
		"plan/post-release/engineering/tooling-one-off-reboot-assets/base/internal/le/perf/live.go",
	} {
		if !retiredFound(report, "le test-unit", target, 1) {
			t.Errorf("%s:1 is not listed; the file matched %v", target, retiredLinesOf(report, target))
		}
	}
	for _, manifest := range sweptManifests {
		if !retiredFound(report, "le test-unit", manifest, 2) {
			t.Errorf("%s:2 is the manifest itself and must stay swept; matched %v", manifest, retiredLinesOf(report, manifest))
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
		"./le test-unit all",
		"## Owned journal rows",
		"",
		"| Class file | Date | Surface |",
		"| `x.md` | 2026-10-01 | ran ./le test-unit all |",
		"### Next",
		"./le test-unit all",
		"",
	}, "\n")
	root := fixtureRepository(t, map[string]string{spec: text, other: text})

	report, err := sweepRetired(root)
	if err != nil {
		t.Fatal(err)
	}

	if got, want := retiredLinesOf(report, spec), []string{"le test-unit@1", "le test-unit@7"}; !slices.Equal(got, want) {
		t.Errorf("%s matched %v, want %v", spec, got, want)
	}
	if got, want := retiredLinesOf(report, other), []string{"le test-unit@1", "le test-unit@5", "le test-unit@7"}; !slices.Equal(got, want) {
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
		"	// Run ./le test-unit all to refresh the catalog.",
		"	// Re-sealed 2026-10-26 for the rename of `le test-unit` to",
		"	// `le test unit`: ./le test-unit all is gone. Text only.",
		"	//",
		"	// Live: ./le test-unit all still names the old spelling.",
		"	row = \"./le test-unit all\"",
		"	// Re-sealed 2026-10-27: one note, ./le test-unit all.",
		"	digest = \"./le test-unit all\"",
		")",
		"",
	}, "\n")
	root := fixtureRepository(t, map[string]string{sealed: text, other: text})

	report, err := sweepRetired(root)
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"le test-unit@2", "le test-unit@6", "le test-unit@7", "le test-unit@9"}
	if got := retiredLinesOf(report, sealed); !slices.Equal(got, want) {
		t.Errorf("%s matched %v, want %v", sealed, got, want)
	}
	wantOther := []string{"le test-unit@2", "le test-unit@3", "le test-unit@4", "le test-unit@6", "le test-unit@7", "le test-unit@8", "le test-unit@9"}
	if got := retiredLinesOf(report, other); !slices.Equal(got, wantOther) {
		t.Errorf("%s matched %v, want %v", other, got, wantOther)
	}
}

func TestRetiredCommandSweepBlanksDeclaredWords(t *testing.T) {
	// VALIDATES: a declared word that contains a retired name (the skill,
	// the EAP identity, the two old make targets, the chaos MCP server name, the
	// pkg/ze external test package) is not a match, and the harness
	// name beside it on the same line still is.
	// PREVENTS: a declared word hiding a live caller on its line.
	root := fixtureRepository(t, map[string]string{
		"docs/words.md": strings.Join([]string{
			"run /ze-test first",
			"identity ze-test-client",
			"make ze-test-all",
			"contains=ze-chaos-mcp",
			"package ze_test",
			"make ze-perf-bench PERF_DUT=ze",
			"run /ze-test && ze-test peer",
		}, "\n") + "\n",
	})

	report, err := sweepRetired(root)
	if err != nil {
		t.Fatal(err)
	}

	for _, found := range retiredLinesOf(report, "docs/words.md") {
		if !strings.HasSuffix(found, "@7") {
			t.Errorf("docs/words.md lists %s, and that line holds only a declared word", found)
		}
	}
	if !retiredFound(report, "ze-test", "docs/words.md", 7) {
		t.Errorf("docs/words.md:7 names the harness beside a declared word, and the report misses it")
	}
}

func TestRetiredHarnessMatchesOnlyInProgramPosition(t *testing.T) {
	// VALIDATES: the harness name is matched where it is run or shipped as a
	// program (a command's first word, exec=, cmd/, bin/, the cross-build
	// suffix, a Dockerfile COPY or RUN), and not where the same word is a
	// fixture: a hostname in a config string, a NAS id, a module name.
	// PREVENTS: some 300 fixture strings reported as callers of the harness,
	// and a tightening that also loses the forms which really run it.
	root := fixtureRepository(t, map[string]string{
		"test/plugin/run.ci": strings.Join([]string{
			"exec=ze-test bgp plugin",
			"ze-test peer --port 1790",
			"out=$(bin/ze-test bgp parse 1)",
			"go build -o bin/x ./cmd/ze-test",
			"cp build/ze-test-linux-arm64 guest/",
			"make build; ./bin/ze-test editor",
		}, "\n") + "\n",
		"test/interop/Dockerfile.x": "COPY le-test /usr/bin/\nCOPY ze-test /usr/bin/\n",
		"internal/component/x/fixture_test.go": strings.Join([]string{
			"package x",
			`const config = "system { host-name ze-test; }"`,
			`nas := "ze-test"`,
			`module := "ze-test-module"`,
			`// Connects as the ze-test client.`,
			`cert, err := root.IssueLeaf("ze-test", nil)`,
		}, "\n") + "\n",
		"internal/test/fixture/start.go": strings.Join([]string{
			`p, err := startFixtureProcess(ctx, env, "", "ze-test", "peer")`,
			`	run "ze-test fixture plugin/probe"`,
			`// The ze-test binary serves the peer half.`,
		}, "\n") + "\n",
	})

	report, err := sweepRetired(root)
	if err != nil {
		t.Fatal(err)
	}
	for line := 1; line <= 6; line++ {
		if !retiredFound(report, "ze-test", "test/plugin/run.ci", line) {
			t.Errorf("test/plugin/run.ci:%d runs or builds the harness, and the report misses it", line)
		}
	}
	if retiredFound(report, "ze-test", "test/interop/Dockerfile.x", 1) {
		t.Error("test/interop/Dockerfile.x:1 copies le-test, and the report lists it")
	}
	if !retiredFound(report, "ze-test", "test/interop/Dockerfile.x", 2) {
		t.Error("test/interop/Dockerfile.x:2 copies the harness, and the report misses it")
	}
	for line := 1; line <= 3; line++ {
		if !retiredFound(report, "ze-test", "internal/test/fixture/start.go", line) {
			t.Errorf("internal/test/fixture/start.go:%d starts or names the harness, and the report misses it", line)
		}
	}
	if found := retiredLinesOf(report, "internal/component/x/fixture_test.go"); len(found) != 0 {
		t.Errorf("fixture_test.go names ze-test only as fixture text, and the sweep listed %v", found)
	}
}

func TestRetiredEveryDeclaredExceptionIsFileScoped(t *testing.T) {
	// VALIDATES: every row of retiredExceptions, the per-file ones for the
	// Discord channel among them, hides its spelling on its declared lines in
	// its own file and nowhere else. The method writes the declared lines into
	// the declared file, and a sample line of the spelling followed by the same
	// declared lines into a file no exception names: every line there is found.
	// PREVENTS: an exception that hides nothing (a dead row, or a declared line
	// that does not carry its spelling) or that hides the spelling in every
	// file. A new exception with no sample line fails here.
	samples := map[string]string{
		"le evidence":                 "./le evidence check",
		"le functional":               "./le functional gating",
		"le deployment":               "./le deployment vpp-test",
		"le verify status write":      "./le verify status write",
		"ze-test":                     "exec=ze-test bgp plugin",
		"ze_test":                     "//go:build ze_test",
		"le rules":                    "./le rules index-update",
		"le repository tracked-build": "./le repository tracked-build check",
		"le repository":               "./le repository generate",
		"le qemu":                     "./le qemu run",
		"ze-terminal-pty":             "go build -o bin/ze-terminal-pty ./cmd/ze-terminal-pty",
		"le.test.bin":                 "LE_TEST_BIN=/stale/harness",
		"ze.test.bin":                 "ZE_TEST_BIN=/stale/harness",
		"le.qemu.test.bin":            "LE_QEMU_TEST_BIN=/stale/harness",
		"ze.qemu.test.bin":            "ZE_QEMU_TEST_BIN=/stale/harness",
		"le-test":                     "exec=le-test bgp plugin",
		"bin/le-test":                 "run bin/le-test ospf",
		"ze-perf":                     "ze-perf report results.json",
		"ze-perf-run":                 "go build -o bin/ze-perf-run ./cmd/ze-perf-run",
		"ze-analyze":                  "bin/ze-analyze density",
		"ze-chaos":                    "exec=ze-chaos --quiet",
		"ze_chaos":                    "//go:build ze_chaos",
		"ze.test.no.build":            "ZE_TEST_NO_BUILD=1",
		"ze-peer":                     "exec=ze-peer --mode sink",
		"bin/ze-perf":                 "run bin/ze-perf track --check",
		"le test-health":              "./le test-health update",
		"le tracked":                  `runLE(nil, "tracked", "|", "json")`,
		"le dash-stdio":               `namesLeFinding(result, "dash-stdio")`,
		"le verify lock":              "error: le verify lock was renamed: run le job run",
		"le spec session":             "./le spec session",
		"le spec session claim":       "./le spec session claim spec x",
		"le rollback newest":          "./le rollback newest",
		"le test-unit":                "./le test-unit all",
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
	// so a live `./le verify lock` added anywhere in running-commands.md, the
	// page that quotes the refusal, would pass the gate.
	samples := map[string]string{
		"le evidence":            "./le evidence check",
		"le functional":          "./le functional gating",
		"le deployment":          "./le deployment vpp-test",
		"le verify status write": "./le verify status write",
		"ze-test":                "exec=ze-test bgp plugin",
		"ze_test":                "//go:build ze_test",
		"le rules":               "./le rules index-update",
		"le qemu":                "./le qemu run",
		"ze-terminal-pty":        "go build -o bin/ze-terminal-pty ./cmd/ze-terminal-pty",
		"le.test.bin":            "LE_TEST_BIN=/stale/harness",
		"ze.test.bin":            "ZE_TEST_BIN=/stale/harness",
		"le.qemu.test.bin":       "LE_QEMU_TEST_BIN=/stale/harness",
		"ze.qemu.test.bin":       "ZE_QEMU_TEST_BIN=/stale/harness",
		"le-test":                "exec=le-test bgp plugin",
		"bin/le-test":            "run bin/le-test ospf",
		"ze-perf":                "ze-perf report results.json",
		"ze-perf-run":            "go build -o bin/ze-perf-run ./cmd/ze-perf-run",
		"ze-analyze":             "bin/ze-analyze density",
		"ze-chaos":               "exec=ze-chaos --quiet",
		"ze_chaos":               "//go:build ze_chaos",
		"ze.test.no.build":       "ZE_TEST_NO_BUILD=1",
		"ze-peer":                "exec=ze-peer --mode sink",
		"bin/ze-perf":            "run bin/ze-perf track --check",
		"le tracked":             "./le tracked",
		"le dash-stdio":          "./le dash-stdio",
		"le verify lock":         "./le verify lock",
		"le rollback newest":     "./le rollback newest",
		"le spec session":        "./le spec session",
		"le spec session claim":  "./le spec session claim spec x",
		"le test-unit":           "./le test-unit all",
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
	text := "// Re-sealed 2026-10-26 for a rename.\n// Run ./le test-unit all to refresh it.\n"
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
		if !retiredFound(report, "le test-unit", rel, 2) {
			t.Errorf("%s: the comment after a \"// Re-sealed \" line was hidden outside the sealed sources", rel)
		}
	}
}

func TestRetiredCommandSweepHonorsDeclaredExceptions(t *testing.T) {
	// VALIDATES: a spelling that names something else is not a match: the
	// ze-test publication channel, the nftables table ze_test, the ze_chaos_
	// metric prefix, the zetest tag and the product key ze_test_bgp_port. An
	// exception covers its own file only. The map's declaration is outside the
	// sweep.
	// PREVENTS: a Phase 3 gate that can never be green, and an exception that
	// silently hides the same word everywhere.
	root := fixtureRepository(t, map[string]string{
		"internal/le/weekly/answer.go":                  "package weekly\n\tRequirement: leaction.Optional, Help: \"the channel to post to; ze-test is the rehearsal channel\"},\n",
		"internal/component/firewall/validate_test.go":  "package firewall\n\t\tName:   \"ze_test\",\n",
		"docs/architecture/testing/qemu-integration.md": "| Firewall table | nftables in netns | `nft add table ip ze_test` in an isolated namespace |\n",
		"docs/metrics.md":                               "ze_chaos_peers_total\n//go:build zetest\nZE_TEST_BGP_PORT=1790 ze_test_bgp_port\nwhile tier holds\n./le test-unitx\n",
		"docs/elsewhere.md":                             "exec=ze-test bgp\n",
		"internal/le/le/retired/retired.go":             "{Retired: \"test-unit\"} ze-chaos ze_test\n",
		"vendor/example.com/x/ze_test.txt":              "ze-chaos ze_test\n",
	})

	report, err := sweepRetired(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{
		"internal/le/weekly/answer.go",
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
	if !retiredFound(report, "ze-test", "docs/elsewhere.md", 1) {
		t.Error("the ze-test exception of internal/le/weekly/answer.go hid the harness name in another file")
	}
}

// TestRenameMapRowsAreDisjoint checks the shape of the rename map the gate
// reads: every row names both sides, no two rows retire one word sequence, and
// no old word sequence starts a new invocation.
func TestRenameMapRowsAreDisjoint(t *testing.T) {
	rows := leretired.Renames()
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		old := strings.Join(row.Old(), " ")
		if row.Retired == "" || row.Command == "" {
			t.Errorf("row %+v names no retired command or no new command", row)
			continue
		}
		// A row naming a new command longer than the dispatcher's bound
		// (leroot.CommandWordsMax) names nothing a caller can run.
		if words := len(strings.Fields(row.Command)); words > leroot.CommandWordsMax {
			t.Errorf("row `le %s`: the new command `le %s` has %d words, the dispatcher reads %d", old, row.Command, words, leroot.CommandWordsMax)
		}
		if seen[old] {
			t.Errorf("two rows retire `le %s`", old)
		}
		seen[old] = true

		// An old word sequence that starts a new invocation would make the
		// gate refuse a caller who already typed the new name.
		for _, other := range rows {
			fresh := other.New()
			if len(row.Old()) > len(fresh) {
				continue
			}
			if slices.Equal(fresh[:len(row.Old())], row.Old()) {
				t.Errorf("row `le %s` captures the new name `le %s`", old, strings.Join(fresh, " "))
			}
		}
	}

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
	// ordinary file names an old form, names that file and line, and answers
	// 0 on a tree that names none.
	// PREVENTS: a gate that reports a caller and still passes, which is what
	// the sweep was through Phases 1 and 2.
	dirty := fixtureRepository(t, map[string]string{
		"docs/guide.md": "Read the guide.\nThen run `./le test-unit all`.\n",
	})
	answer, code := runRetiredCheck(dirty)
	if code != 1 {
		t.Fatalf("an injected old name answered %d, want 1", code)
	}
	report, ok := answer.(retiredReport)
	if !ok {
		t.Fatalf("the gate answered %T, want retiredReport", answer)
	}
	if !retiredFound(report, "le test-unit", "docs/guide.md", 2) {
		t.Errorf("docs/guide.md:2 is not listed; the file matched %v", retiredLinesOf(report, "docs/guide.md"))
	}
	if !strings.Contains(report.Text(), "  docs/guide.md:2\n") {
		t.Errorf("the rendered report does not name the file and line:\n%s", report.Text())
	}

	clean := fixtureRepository(t, map[string]string{
		"docs/guide.md": "Then run `./le test unit all`.\n",
	})
	if _, code := runRetiredCheck(clean); code != 0 {
		t.Errorf("a tree naming only new forms answered %d, want 0", code)
	}
}

func TestRetiredCommandSweepFindsArgvWithAVariableProgram(t *testing.T) {
	// VALIDATES: a Go argv whose program is not the literal "le" is still read
	// as an le call when the program is a variable named le or the callee is a
	// helper named for le, the two shapes the ui fixtures run le in.
	// PREVENTS: `helper(ctx, work, nil, le, "docvalid")` and
	// `runLE(nil, "port-defaults", "selftest")` passing the gate while the
	// fixture fails with "unknown command".
	root := fixtureRepository(t, map[string]string{
		"internal/x/fixture.go": strings.Join([]string{
			"package x",
			`	listing, err := uiLeDocvalidAnswersRunCommand(ctx, work, nil, le, "docvalid")`,
			`	portCases, err := runLE(nil, "port-defaults", "selftest", "|", "json")`,
			`	scoped, err := runLE(scopeEnv, "staticcheck-feature-matrix", "rows")`,
			`	got, err := leSTERun(ctx, export, nil, "verify", "lock")`,
			`	reader, err := os.ReadFile(filepath.Join(root, "feature-tags"))`,
			`	area := New("web-assets", nil)`,
			`	listing, err := uiLeDocvalidAnswersRunCommand(ctx, work, nil, le, "doc", "yang-contract")`,
			`	dir := handleRequest(root, "qemu")`,
		}, "\n") + "\n",
	})

	report, err := sweepRetired(root)
	if err != nil {
		t.Fatal(err)
	}

	const file = "internal/x/fixture.go"
	found := []struct {
		form string
		old  string
		line int
	}{
		{"variable program named le", "le docvalid", 2},
		{"helper named for le, env first", "le port-defaults", 3},
		{"helper named for le, named env", "le staticcheck-feature-matrix", 4},
		{"helper whose name starts with le, two words", "le verify lock", 5},
	}
	for _, tc := range found {
		if !retiredFound(report, tc.old, file, tc.line) {
			t.Errorf("%s: %s:%d is not listed under %q; the file matched %v",
				tc.form, file, tc.line, tc.old, retiredLinesOf(report, file))
		}
	}
	lines := retiredLinesOf(report, file)
	for _, line := range []int{6, 7, 8, 9} {
		at := "@" + strconv.Itoa(line)
		for _, match := range lines {
			if strings.HasSuffix(match, at) {
				t.Errorf("%s:%d is not an le call naming a retired form, but the sweep listed it as %s", file, line, match)
			}
		}
	}
}

// VALIDATES: B-4 -- the rename map package's own test is a declaration, so the
// sweep skips the `le test harness` its messages spell on purpose, while the
// same line in a sibling file of that package, and in a live page, is still
// reported.
// PREVENTS: `le doc check retired-commands` reporting the map's own test as a
// caller, and an exemption that excuses the whole package directory.
// Method: a fixture repository holds the line in the map's test, in a sibling
// test file beside it and in a guide page; the sweep must list only the last two.
func TestRetiredCommandSweepSkipsTheRenameMapsOwnTest(t *testing.T) {
	const line = "./le test harness\n"
	const mapTest = "internal/le/le/retired/retired_test.go"
	live := []string{"internal/le/le/retired/other_test.go", "docs/guide/live.md"}
	files := map[string]string{mapTest: line}
	for _, path := range live {
		files[path] = line
	}
	root := fixtureRepository(t, files)

	report, err := sweepRetired(root)
	if err != nil {
		t.Fatal(err)
	}

	if lines := retiredLinesOf(report, mapTest); len(lines) != 0 {
		t.Errorf("%s declares the rename map's rows, and the report lists it at %v", mapTest, lines)
	}
	for _, path := range live {
		if !retiredFound(report, "le test harness", path, 1) {
			t.Errorf("%s:1 is a live caller and is not listed; the file matched %v", path, retiredLinesOf(report, path))
		}
	}
}

func TestRetiredRecordsCoverExactlyTheManifestPins(t *testing.T) {
	// VALIDATES: AC-20, F-1 -- the snapshot manifest record in retiredRecords
	// covers exactly the files pinned by a set sha256 or base_sha256 digest for
	// both retired-commands and retired-selector-values, while an unpinned file
	// beside a null base_sha256, an unlisted file under base/, README.md, and
	// the manifest itself are refused by both sweeps; a malformed, empty-path,
	// or escaping manifest makes both sweeps exit 2 naming the manifest, and an
	// absent manifest pins nothing.
	// PREVENTS: duplicating 202 snapshot paths in retiredRecords, skipping
	// entire snapshot directories and hiding live files, or silently ignoring a
	// broken manifest.
	const (
		manifestDir  = "plan/post-release/engineering/tooling-one-off-reboot-assets"
		manifestPath = manifestDir + "/manifest.json"
		bothBody     = "./le test-unit all\nbackend nft\n"
	)

	t.Run("pins exactly set digests", func(t *testing.T) {
		root := fixtureRepository(t, map[string]string{
			manifestPath: strings.Join([]string{
				`{`,
				`  "status": "./le test-unit all and backend nft",`,
				`  "files": [`,
				`    {"asset": "unfinished/a.go.txt", "sha256": "aaa", "base_asset": "base/a.go.txt", "base_sha256": "bbb"},`,
				`    {"asset": "unfinished/b.go.txt", "sha256": "ccc", "base_asset": "base/b.go.txt", "base_sha256": null}`,
				`  ]`,
				`}`,
			}, "\n") + "\n",
			manifestDir + "/base/a.go.txt":        bothBody,
			manifestDir + "/unfinished/a.go.txt":  bothBody,
			manifestDir + "/base/b.go.txt":        bothBody,
			manifestDir + "/base/unlisted.go.txt": bothBody,
			manifestDir + "/README.md":            bothBody,
		})

		cmdReport, err := sweepRetired(root)
		if err != nil {
			t.Fatal(err)
		}
		selReport, err := sweepRetiredSelectors(root)
		if err != nil {
			t.Fatal(err)
		}

		for _, skipped := range []string{
			manifestDir + "/base/a.go.txt",
			manifestDir + "/unfinished/a.go.txt",
		} {
			if got := retiredLinesOf(cmdReport, skipped); len(got) != 0 {
				t.Errorf("retired-commands did not skip pinned %s: %v", skipped, got)
			}
			if got := selectorMatchesOf(selReport, skipped); len(got) != 0 {
				t.Errorf("retired-selector-values did not skip pinned %s: %v", skipped, got)
			}
		}

		for _, refused := range []string{
			manifestDir + "/base/b.go.txt",
			manifestDir + "/base/unlisted.go.txt",
			manifestDir + "/README.md",
			manifestPath,
		} {
			if got := retiredLinesOf(cmdReport, refused); len(got) == 0 {
				t.Errorf("retired-commands missed unpinned %s", refused)
			}
			if got := selectorMatchesOf(selReport, refused); len(got) == 0 {
				t.Errorf("retired-selector-values missed unpinned %s", refused)
			}
		}
	})

	brokenCases := []struct {
		name string
		body string
	}{
		{"invalid JSON", "{not-json\n"},
		{"set sha256 with empty asset", `{"files":[{"asset":"","sha256":"aaa"}]}` + "\n"},
		{"set base_sha256 with empty base_asset", `{"files":[{"asset":"unfinished/a.go.txt","sha256":"aaa","base_asset":"","base_sha256":"bbb"}]}` + "\n"},
		{"escaping asset path", `{"files":[{"asset":"../escape.go.txt","sha256":"aaa"}]}` + "\n"},
		{"escaping base_asset path", `{"files":[{"asset":"unfinished/a.go.txt","sha256":"aaa","base_asset":"../escape.go.txt","base_sha256":"bbb"}]}` + "\n"},
	}
	for _, tc := range brokenCases {
		t.Run(tc.name, func(t *testing.T) {
			root := fixtureRepository(t, map[string]string{
				manifestPath: tc.body,
			})
			cmdAnswer, cmdCode := runRetiredCheck(root)
			if cmdCode != 2 {
				t.Errorf("runRetiredCheck exited %d, want 2 (answer=%v)", cmdCode, cmdAnswer)
			}
			if cmdErr, ok := cmdAnswer.(errorReport); !ok || !strings.Contains(cmdErr.Error, manifestPath) {
				t.Errorf("runRetiredCheck answer %#v does not name %s", cmdAnswer, manifestPath)
			}

			selAnswer, selCode := runRetiredSelectorCheck(root)
			if selCode != 2 {
				t.Errorf("runRetiredSelectorCheck exited %d, want 2 (answer=%v)", selCode, selAnswer)
			}
			if selErr, ok := selAnswer.(errorReport); !ok || !strings.Contains(selErr.Error, manifestPath) {
				t.Errorf("runRetiredSelectorCheck answer %#v does not name %s", selAnswer, manifestPath)
			}
		})
	}

	t.Run("absent manifest pins nothing", func(t *testing.T) {
		dirty := fixtureRepository(t, map[string]string{
			"docs/live.md": bothBody,
		})
		if _, code := runRetiredCheck(dirty); code != 1 {
			t.Errorf("runRetiredCheck without manifest exited %d, want 1", code)
		}
		if _, code := runRetiredSelectorCheck(dirty); code != 1 {
			t.Errorf("runRetiredSelectorCheck without manifest exited %d, want 1", code)
		}

		clean := fixtureRepository(t, map[string]string{
			"docs/live.md": "backend kernel\n",
		})
		if _, code := runRetiredCheck(clean); code != 0 {
			t.Errorf("runRetiredCheck on clean tree without manifest exited %d, want 0", code)
		}
		if _, code := runRetiredSelectorCheck(clean); code != 0 {
			t.Errorf("runRetiredSelectorCheck on clean tree without manifest exited %d, want 0", code)
		}
	})
}
