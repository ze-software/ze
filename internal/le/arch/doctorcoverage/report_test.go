// VALIDATES: AC-5, the report form of le arch doctor-coverage: every
// uncovered site in the tree, grouped by subsystem directory and owner
// package, with counts, and the health rows the audit maps by hand counted
// apart; and that the real checkout scans above the site floor with a
// subsystem for every file.
// It also validates spec-doctor-coverage-12-plugin-infra AC-46's report form:
// a plugin's rpc.DoctorCheckDiagnostic findings are listed under their owner.
// PREVENTS: an inventory the audit cannot split by area, and a scan of the
// real tree that matched too little to judge it.
package archdoctorcoverage

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	docindex "github.com/ze-software/ze/internal/le/doc/index"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// TestDoctorCoverageReportGroupsByOwner is AC-5: the fixture's uncovered
// sites land under their subsystem and owner package with the right counts,
// the covered ones are counted and not listed, and the text names each group.
func TestDoctorCoverageReportGroupsByOwner(t *testing.T) {
	report := treeReport(scanFixture(t))
	if report.Sites != 18 {
		t.Errorf("sites %d, want 18", report.Sites)
	}
	if report.Covered != 8 {
		t.Errorf("covered %d, want 8", report.Covered)
	}
	if report.Uncovered != 9 {
		t.Errorf("uncovered %d, want 9", report.Uncovered)
	}
	if report.HealthRows != 1 {
		t.Errorf("health rows %d, want 1", report.HealthRows)
	}
	if len(report.Subsystems) != 2 {
		t.Fatalf("subsystem groups %d, want 2: %+v", len(report.Subsystems), report.Subsystems)
	}
	want := []struct {
		subsystem, pkg  string
		uncovered, rows int
	}{
		{"internal/component/other", "internal/component/other", 1, 0},
		{"internal/plugins/fixture", "internal/plugins/fixture", 8, 1},
	}
	for i, group := range report.Subsystems {
		if group.Subsystem != want[i].subsystem {
			t.Errorf("subsystem group %d is %s, want %s", i, group.Subsystem, want[i].subsystem)
			continue
		}
		if len(group.Packages) != 1 {
			t.Fatalf("%s: packages %d, want 1", group.Subsystem, len(group.Packages))
		}
		owner := group.Packages[0]
		if owner.Package != want[i].pkg {
			t.Errorf("%s: package %s, want %s", group.Subsystem, owner.Package, want[i].pkg)
		}
		if owner.Uncovered != want[i].uncovered {
			t.Errorf("%s: uncovered %d, want %d", owner.Package, owner.Uncovered, want[i].uncovered)
		}
		if owner.HealthRows != want[i].rows {
			t.Errorf("%s: health rows %d, want %d", owner.Package, owner.HealthRows, want[i].rows)
		}
		if group.Uncovered != want[i].uncovered {
			t.Errorf("%s: subsystem uncovered %d, want %d", group.Subsystem, group.Uncovered, want[i].uncovered)
		}
		for _, site := range owner.Sites {
			if site.Status == StatusCovered {
				t.Errorf("%s: a covered site is listed: %+v", owner.Package, site)
			}
		}
	}
	text := report.Text()
	for _, line := range []string{
		"internal/plugins/fixture: 8 uncovered, 1 health row(s)",
		"  internal/plugins/fixture: 8 uncovered, 1 health row(s)",
		"internal/component/other: 1 uncovered",
		"  internal/component/other: 1 uncovered",
	} {
		if !strings.Contains(text, line) {
			t.Errorf("report text has no line %q:\n%s", line, text)
		}
	}
}

// TestDoctorCoverageReportGroupsBySubsystem validates AC-3: sites in nested
// sub-packages roll up to their enclosing subsystem directory in both text and
// JSON (`subsystems` / `subsystem`), never collapsing into a single coarse door
// bucket, and an empty subsystem falls back to docindex.NoSubsystem.
func TestDoctorCoverageReportGroupsBySubsystem(t *testing.T) {
	tree := t.TempDir()
	writeTreeFile(t, tree, "internal/component/api/grpc/server.go", "package grpc\n\nimport \"log/slog\"\n\nfunc serve(log *slog.Logger) {\n\tlog.Warn(\"grpc: uncovered\")\n}\n")
	writeTreeFile(t, tree, "internal/component/api/rest/server.go", "package rest\n\nimport \"log/slog\"\n\nfunc serve(log *slog.Logger) {\n\tlog.Error(\"rest: uncovered\")\n}\n")
	writeTreeFile(t, tree, "internal/plugins/alpha/worker.go", "package alpha\n\nimport \"log/slog\"\n\nfunc work(log *slog.Logger) {\n\tlog.Warn(\"alpha: uncovered\")\n}\n")
	writeTreeFile(t, tree, "cmd/ze/main.go", "package main\n\nimport \"log/slog\"\n\nfunc run(log *slog.Logger) {\n\tlog.Warn(\"cli: uncovered\")\n}\n")
	writeTreeFile(t, tree, "internal/core/diagnostic/check.go", "package diagnostic\n\ntype Diagnostic struct{ Message, Fix string }\n\nfunc check() Diagnostic {\n\treturn Diagnostic{Message: \"core: no fix\"}\n}\n")

	inventory, err := Scan(tree, 0, subsystemIn(tree))
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	report := treeReport(inventory)
	if len(report.Subsystems) != 4 {
		t.Fatalf("subsystem groups %d, want 4: %+v", len(report.Subsystems), report.Subsystems)
	}

	wantGroups := []struct {
		subsystem string
		packages  []string
		uncovered int
	}{
		{"cmd/ze", []string{"cmd/ze"}, 1},
		{"internal/component/api", []string{"internal/component/api/grpc", "internal/component/api/rest"}, 2},
		{"internal/core", []string{"internal/core/diagnostic"}, 1},
		{"internal/plugins/alpha", []string{"internal/plugins/alpha"}, 1},
	}
	for i, want := range wantGroups {
		got := report.Subsystems[i]
		if got.Subsystem != want.subsystem {
			t.Errorf("group %d subsystem = %q, want %q", i, got.Subsystem, want.subsystem)
			continue
		}
		if got.Uncovered != want.uncovered {
			t.Errorf("%s uncovered = %d, want %d", got.Subsystem, got.Uncovered, want.uncovered)
		}
		gotPkgs := make([]string, 0, len(got.Packages))
		for _, pkg := range got.Packages {
			gotPkgs = append(gotPkgs, pkg.Package)
		}
		if !slices.Equal(gotPkgs, want.packages) {
			t.Errorf("%s packages = %v, want %v", got.Subsystem, gotPkgs, want.packages)
		}
	}

	text := report.Text()
	for _, line := range []string{
		"cmd/ze: 1 uncovered",
		"internal/component/api: 2 uncovered",
		"  internal/component/api/grpc: 1 uncovered",
		"  internal/component/api/rest: 1 uncovered",
		"internal/core: 1 uncovered",
		"  internal/core/diagnostic: 1 uncovered",
		"internal/plugins/alpha: 1 uncovered",
	} {
		if !strings.Contains(text, line) {
			t.Errorf("report text missing %q:\n%s", line, text)
		}
	}

	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var decoded struct {
		Subsystems []struct {
			Subsystem string `json:"subsystem"`
			Uncovered int    `json:"uncovered"`
			Packages  []struct {
				Package string `json:"package"`
				Sites   []struct {
					File      string `json:"file"`
					Subsystem string `json:"subsystem"`
				} `json:"sites"`
			} `json:"packages"`
		} `json:"subsystems"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal: %v\n%s", err, raw)
	}
	if len(decoded.Subsystems) != 4 {
		t.Fatalf("JSON subsystems = %d, want 4:\n%s", len(decoded.Subsystems), raw)
	}
	if decoded.Subsystems[1].Subsystem != "internal/component/api" {
		t.Errorf("JSON group 1 subsystem = %q, want internal/component/api", decoded.Subsystems[1].Subsystem)
	}
	for _, pkg := range decoded.Subsystems[1].Packages {
		for _, site := range pkg.Sites {
			if site.Subsystem != "internal/component/api" {
				t.Errorf("JSON site %s subsystem = %q, want internal/component/api", site.File, site.Subsystem)
			}
		}
	}
	if strings.Contains(string(raw), `"doors"`) {
		t.Errorf("JSON unexpectedly contains doors key:\n%s", raw)
	}

	fallback := treeReport(Inventory{Sites: []Site{{
		File:    "root.go",
		Line:    1,
		Kind:    KindLogWarn,
		Call:    "log.Warn",
		Message: "root: uncovered",
		Status:  StatusNoCode,
		Package: ".",
	}}})
	if len(fallback.Subsystems) != 1 || fallback.Subsystems[0].Subsystem != docindex.NoSubsystem {
		t.Errorf("empty subsystem fallback = %+v, want %q", fallback.Subsystems, docindex.NoSubsystem)
	}
	if !strings.Contains(fallback.Text(), docindex.NoSubsystem+": 1 uncovered") {
		t.Errorf("fallback text missing %q:\n%s", docindex.NoSubsystem, fallback.Text())
	}
}

// TestDoctorCoverageReportListsPluginFindings is AC-46's report form. Goal:
// every rpc.DoctorCheckDiagnostic literal, written through rpc, through the
// SDK alias, as an elided element, address taken or unqualified in rpc
// itself, is a doctor finding judged on its Fix, and report lists the ones
// with no Fix under their owner package. Method: scan pluginFindingTree
// (judge_test.go) and read the inventory and the report.
func TestDoctorCoverageReportListsPluginFindings(t *testing.T) {
	tree := pluginFindingTree(t)
	inventory, err := Scan(tree, 0, subsystemIn(tree))
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	cases := []struct {
		message string
		file    string
		call    string
		status  Status
	}{
		{"copp: no fix", pluginFindingCopp, "rpc.DoctorCheckDiagnostic", StatusNoFix},
		{"copp: fix set", pluginFindingCopp, "rpc.DoctorCheckDiagnostic", StatusFixSet},
		{"static: no fix", "internal/plugins/static/doctor.go", "sdk.DoctorCheckDiagnostic", StatusNoFix},
		{"static: fix empty", "internal/plugins/static/doctor.go", "sdk.DoctorCheckDiagnostic", StatusNoFix},
		{"rpc: own finding", "pkg/plugin/rpc/types.go", "DoctorCheckDiagnostic", StatusFixSet},
	}
	for _, tc := range cases {
		site := siteWith(t, inventory.Sites, tc.message)
		if site.File != tc.file {
			t.Errorf("%q: file %s, want %s", tc.message, site.File, tc.file)
		}
		if site.Kind != KindDoctorFinding {
			t.Errorf("%q: kind %s, want %s", tc.message, site.Kind, KindDoctorFinding)
		}
		if site.Call != tc.call {
			t.Errorf("%q: call %q, want %q", tc.message, site.Call, tc.call)
		}
		if site.Status != tc.status {
			t.Errorf("%q: status %s, want %s", tc.message, site.Status, tc.status)
		}
	}
	if len(inventory.Sites) != len(cases) {
		t.Errorf("scan found %d sites, want %d (an empty literal is no finding): %+v", len(inventory.Sites), len(cases), inventory.Sites)
	}

	report := treeReport(inventory)
	if report.Findings != 5 {
		t.Errorf("report findings %d, want 5", report.Findings)
	}
	if report.FindingsFixed != 2 {
		t.Errorf("report findings with a Fix %d, want 2", report.FindingsFixed)
	}
	owners := map[string]int{}
	for _, group := range report.Subsystems {
		for _, owner := range group.Packages {
			owners[owner.Package] = owner.Uncovered
		}
	}
	for pkg, want := range map[string]int{"internal/plugins/copp": 1, "internal/plugins/static": 2} {
		if owners[pkg] != want {
			t.Errorf("owner %s lists %d uncovered finding(s), want %d: %+v", pkg, owners[pkg], want, report.Subsystems)
		}
	}
	text := report.Text()
	for _, want := range []string{
		"5 doctor finding(s), 2 with a Fix",
		"internal/plugins/copp: 1 uncovered",
		"internal/plugins/static: 2 uncovered",
		"doctor-finding no-fix rpc.DoctorCheckDiagnostic",
		"doctor-finding no-fix sdk.DoctorCheckDiagnostic",
		`"copp: no fix"`, `"static: no fix"`, `"static: fix empty"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("report does not list %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "copp: fix set") {
		t.Errorf("report lists a finding with its Fix:\n%s", text)
	}
}

// TestDoctorCoverageScansTheCheckout scans the real checkout with the real
// covered set and subsystem directories: the scan clears its floors, every file
// maps to a subsystem, and the report's counts add up.
func TestDoctorCoverageScansTheCheckout(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("checkout root: %v", err)
	}
	inventory, err := Scan(root, coveredCodesFloor, subsystemIn(root))
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if err := checkSitesFloor(inventory, siteFloor); err != nil {
		t.Fatal(err)
	}
	for _, site := range inventory.Sites {
		if site.Subsystem == "" {
			t.Errorf("%s:%d has no subsystem", site.File, site.Line)
		}
		if site.Subsystem == docindex.NoSubsystem {
			t.Errorf("%s:%d fell back to %s", site.File, site.Line, docindex.NoSubsystem)
		}
	}
	report := treeReport(inventory)
	if report.Covered+report.Uncovered+report.HealthRows != report.Sites {
		t.Errorf("covered %d + uncovered %d + health rows %d != sites %d",
			report.Covered, report.Uncovered, report.HealthRows, report.Sites)
	}
	if len(report.Subsystems) < 2 {
		t.Fatalf("checkout subsystem groups = %d, want multiple subsystem groups", len(report.Subsystems))
	}
	t.Logf("checkout: %d sites, %d covered, %d uncovered, %d health rows, %d subsystem groups",
		report.Sites, report.Covered, report.Uncovered, report.HealthRows, len(report.Subsystems))
}

// notProblemPackages are the plugin infrastructure packages whose every problem
// site spec-doctor-coverage-12-plugin-infra AC-44 makes covered.
var notProblemPackages = []string{
	"internal/component/plugin",
	"internal/component/plugin/ipc",
	"internal/component/plugin/process",
	"internal/component/plugin/server",
}

// notProblemSurvivor is the one file whose uncovered sites AC-44 permits: the
// five-stage startup-failure lines stay uncovered through the first release,
// because the ruling in ai/META-DECISIONS.md, "Goal and scope", makes the
// doctor's report of a failed plugin post-release work. The AC-44 row and those
// lines are owned by
// plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md.
const notProblemSurvivor = "internal/component/plugin/server/startup.go"

// pluginsHealthCode is the code the `plugins` health row's probe reads
// (process/register.go, report.HealthProbeDown).
const pluginsHealthCode = "doctor-plugin-stopped"

// TestNotProblemLinesCarryCodes scans the real checkout and proves that every
// problem site in the plugin infrastructure packages, the not-problem lines
// included, names a code a doctor check declares, apart from the startup
// lines another spec owns; and that the `plugins` health row's code is
// declared. Method: Scan the checkout, keep the sites whose package is one of
// the four, list each uncovered one; read the covered set from the same tree.
//
// VALIDATES: AC-36 to AC-42 and AC-44 of spec-doctor-coverage-12-plugin-infra.
// PREVENTS: a Warn or Error line in the plugin infrastructure that `ze doctor`
// cannot name, or a code on a line that no check declares.
func TestNotProblemLinesCarryCodes(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("checkout root: %v", err)
	}
	inventory, err := Scan(root, coveredCodesFloor, subsystemIn(root))
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	var judged, healthRows int
	for i := range inventory.Sites {
		site := &inventory.Sites[i]
		if !slices.Contains(notProblemPackages, site.Package) {
			continue
		}
		if site.Subsystem != "internal/component/plugin" {
			t.Fatalf("%s:%d: subsystem = %q, want internal/component/plugin", site.File, site.Line, site.Subsystem)
		}
		judged++
		if site.Kind == KindHealthRow {
			healthRows++
			if site.Message != "plugins" {
				t.Errorf("%s:%d: health row %s is not the plugins row this test maps", site.File, site.Line, site.Message)
			}
			continue
		}
		if site.Status.Covered() {
			continue
		}
		if site.File == notProblemSurvivor {
			continue
		}
		t.Errorf("%s:%d: %s %q is %s (code %q)", site.File, site.Line, site.Call, site.Message, site.Status, site.CodeExpr)
	}
	if judged == 0 {
		t.Fatal("no site in the plugin infrastructure packages: the scan read nothing")
	}
	if healthRows != 1 {
		t.Errorf("found %d plugins health rows, want 1", healthRows)
	}
	index, err := indexTree(root, nil)
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	if _, declared := index.coveredCodes()[pluginsHealthCode]; !declared {
		t.Errorf("the plugins health row reads %s, which no doctor check declares", pluginsHealthCode)
	}
}
