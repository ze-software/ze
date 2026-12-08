// VALIDATES: AC-12, AC-13, AC-14, AC-15, D-5, and the security input-validation
// checklist. Covers dependency-closure selection, full-set plugin-host and
// daemon triggers, zero-case docs-only runs, strict named-plugin lookup, and
// combined-case skip handling.
// PREVENTS: running unrelated plugins on narrow changes or missing full-set
// runs on host changes. Also prevents docs-only failures, path-like plugin
// names, and combined-case failures on `# smoke-no-combine:` fixtures.
package testsmoke

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
	"github.com/ze-software/ze/internal/test/runner"
	"github.com/ze-software/ze/internal/test/tmpfs"
)

func setPublishedScopeFile(t *testing.T, root string, packages ...string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "scope-packages.txt")
	if err := repochanged.WriteScopePackages(path, root, packages); err != nil {
		t.Fatalf("write published scope file: %v", err)
	}
	previous := env.Get(repochanged.ScopeFileKey)
	if err := env.Set(repochanged.ScopeFileKey, path); err != nil {
		t.Fatalf("set %s: %v", repochanged.ScopeFileKey, err)
	}
	t.Cleanup(func() {
		if err := env.Set(repochanged.ScopeFileKey, previous); err != nil {
			t.Fatalf("restore %s: %v", repochanged.ScopeFileKey, err)
		}
	})
}

func samplePluginEntries() []PluginEntry {
	return []PluginEntry{
		{
			Name:        "alpha",
			PackagePath: modulePath + "/internal/plugins/alpha",
			PackageDir:  "/unused/internal/plugins/alpha",
		},
		{
			Name:        "beta",
			PackagePath: modulePath + "/internal/plugins/beta",
			PackageDir:  "/unused/internal/plugins/beta",
		},
		{
			Name:        "gamma",
			PackagePath: modulePath + "/internal/component/bgp/plugins/gamma",
			PackageDir:  "/unused/internal/component/bgp/plugins/gamma",
		},
	}
}

func TestSmokeSelectsCasesFromPublishedScope(t *testing.T) {
	entries := samplePluginEntries()
	stubDeps := func(_ []string) (map[string][]string, error) {
		return map[string][]string{
			modulePath + "/internal/plugins/alpha": {
				modulePath + "/internal/core/alphahelper",
				modulePath + "/internal/core/shared",
			},
			modulePath + "/internal/plugins/beta": {
				modulePath + "/internal/core/betahelper",
			},
			modulePath + "/internal/component/bgp/plugins/gamma": {
				modulePath + "/internal/component/bgp/wire",
			},
		}, nil
	}

	t.Run("single-plugin-dependency-closure", func(t *testing.T) {
		root := t.TempDir()
		setPublishedScopeFile(t, root, "./internal/core/alphahelper")

		sel, err := SelectPlugins(context.Background(), root, entries, SelectOptions{
			DepsFunc: stubDeps,
		})
		if err != nil {
			t.Fatalf("SelectPlugins returned error: %v", err)
		}
		if sel.Kind != SelectionDependencyClosure {
			t.Fatalf("Selection.Kind = %s, want %s", sel.Kind, SelectionDependencyClosure)
		}
		if sel.IncludeCombined {
			t.Errorf("Selection.IncludeCombined = true for narrow scope, want false")
		}
		got := pluginEntryNames(sel.Plugins)
		want := []string{"alpha"}
		if !slices.Equal(got, want) {
			t.Errorf("selected plugins = %v, want %v", got, want)
		}
	})

	t.Run("direct-plugin-package-match", func(t *testing.T) {
		root := t.TempDir()
		setPublishedScopeFile(t, root, "./internal/plugins/beta")

		sel, err := SelectPlugins(context.Background(), root, entries, SelectOptions{
			DepsFunc: stubDeps,
		})
		if err != nil {
			t.Fatalf("SelectPlugins returned error: %v", err)
		}
		if sel.Kind != SelectionDependencyClosure {
			t.Fatalf("Selection.Kind = %s, want %s", sel.Kind, SelectionDependencyClosure)
		}
		got := pluginEntryNames(sel.Plugins)
		want := []string{"beta"}
		if !slices.Equal(got, want) {
			t.Errorf("selected plugins = %v, want %v", got, want)
		}
	})

	t.Run("published-all-scope-enables-combined", func(t *testing.T) {
		root := t.TempDir()
		setPublishedScopeFile(t, root, "./...")

		depsCalled := false
		sel, err := SelectPlugins(context.Background(), root, entries, SelectOptions{
			DepsFunc: func(_ []string) (map[string][]string, error) {
				depsCalled = true
				return map[string][]string{}, nil
			},
		})
		if err != nil {
			t.Fatalf("SelectPlugins returned error: %v", err)
		}
		if depsCalled {
			t.Errorf("DepsFunc was called for ./..., want full population directly")
		}
		if sel.Kind != SelectionFullScope {
			t.Fatalf("Selection.Kind = %s, want %s", sel.Kind, SelectionFullScope)
		}
		if !sel.IncludeCombined {
			t.Errorf("Selection.IncludeCombined = false for ./..., want true")
		}
		got := pluginEntryNames(sel.Plugins)
		want := []string{"alpha", "beta", "gamma"}
		if !slices.Equal(got, want) {
			t.Errorf("selected plugins = %v, want %v", got, want)
		}
	})

	t.Run("widened-scope-enables-combined", func(t *testing.T) {
		sel, err := SelectPlugins(context.Background(), t.TempDir(), entries, SelectOptions{
			Scope: &repochanged.ScopeReport{
				Packages: []string{"./..."},
				Widened:  true,
				Reason:   "unreadable published scope",
			},
		})
		if err != nil {
			t.Fatalf("SelectPlugins returned error: %v", err)
		}
		if sel.Kind != SelectionFullScope {
			t.Fatalf("Selection.Kind = %s, want %s", sel.Kind, SelectionFullScope)
		}
		if !sel.IncludeCombined {
			t.Errorf("Selection.IncludeCombined = false for widened scope, want true")
		}
		if len(sel.Plugins) != len(entries) {
			t.Errorf("len(sel.Plugins) = %d, want %d", len(sel.Plugins), len(entries))
		}
	})

	t.Run("all-flag-enables-combined", func(t *testing.T) {
		sel, err := SelectPlugins(context.Background(), t.TempDir(), entries, SelectOptions{
			All: true,
		})
		if err != nil {
			t.Fatalf("SelectPlugins returned error: %v", err)
		}
		if sel.Kind != SelectionAll {
			t.Fatalf("Selection.Kind = %s, want %s", sel.Kind, SelectionAll)
		}
		if !sel.IncludeCombined {
			t.Errorf("Selection.IncludeCombined = false for all, want true")
		}
		if len(sel.Plugins) != len(entries) {
			t.Errorf("len(sel.Plugins) = %d, want %d", len(sel.Plugins), len(entries))
		}
	})
}

func TestSmokeSelectsEveryCaseForPluginHost(t *testing.T) {
	entries := samplePluginEntries()
	cases := []struct {
		name string
		pkg  string
	}{
		{name: "plugin-host-root", pkg: "./internal/component/plugin"},
		{name: "plugin-host-subpackage", pkg: "./internal/component/plugin/server"},
		{name: "daemon-entry-root", pkg: "./cmd/ze"},
		{name: "daemon-entry-subpackage", pkg: "./cmd/ze/hub"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			setPublishedScopeFile(t, root, tc.pkg)

			depsCalled := false
			sel, err := SelectPlugins(context.Background(), root, entries, SelectOptions{
				DepsFunc: func(_ []string) (map[string][]string, error) {
					depsCalled = true
					return map[string][]string{}, nil
				},
			})
			if err != nil {
				t.Fatalf("SelectPlugins returned error: %v", err)
			}
			if depsCalled {
				t.Errorf("DepsFunc was called for %s, want immediate full selection", tc.pkg)
			}
			if sel.Kind != SelectionPluginHost {
				t.Fatalf("Selection.Kind = %s, want %s", sel.Kind, SelectionPluginHost)
			}
			if sel.IncludeCombined {
				t.Errorf("Selection.IncludeCombined = true for %s, want false", tc.pkg)
			}
			got := pluginEntryNames(sel.Plugins)
			want := []string{"alpha", "beta", "gamma"}
			if !slices.Equal(got, want) {
				t.Errorf("selected plugins = %v, want %v", got, want)
			}
		})
	}

	t.Run("sibling-cmd-prefix-does-not-trigger", func(t *testing.T) {
		root := t.TempDir()
		setPublishedScopeFile(t, root, "./cmd/ze-installer")

		sel, err := SelectPlugins(context.Background(), root, entries, SelectOptions{
			DepsFunc: func(_ []string) (map[string][]string, error) {
				return map[string][]string{}, nil
			},
		})
		if err != nil {
			t.Fatalf("SelectPlugins returned error: %v", err)
		}
		if sel.Kind != SelectionEmpty {
			t.Fatalf("Selection.Kind = %s for ./cmd/ze-installer, want %s", sel.Kind, SelectionEmpty)
		}
	})
}

func TestSmokeSelectsNothingForDocsOnlyChange(t *testing.T) {
	entries := samplePluginEntries()
	root := t.TempDir()
	setPublishedScopeFile(t, root, "./internal/le/doc/wiring")

	report, err := RunSmoke(context.Background(), root, RunOptions{
		Entries: entries,
		DepsFunc: func(_ []string) (map[string][]string, error) {
			return map[string][]string{
				modulePath + "/internal/plugins/alpha":               {modulePath + "/internal/core/alphahelper"},
				modulePath + "/internal/plugins/beta":                {modulePath + "/internal/core/betahelper"},
				modulePath + "/internal/component/bgp/plugins/gamma": {modulePath + "/internal/component/bgp/wire"},
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("RunSmoke returned error for docs-only change: %v", err)
	}
	if !report.Passed {
		t.Fatalf("RunSmoke.Passed = false, want true")
	}
	if report.ExitCode() != 0 {
		t.Fatalf("RunSmoke.ExitCode() = %d, want 0", report.ExitCode())
	}
	if report.SelectionKind != SelectionEmpty {
		t.Errorf("RunSmoke.SelectionKind = %s, want %s", report.SelectionKind, SelectionEmpty)
	}
	if len(report.SelectedPlugins) != 0 {
		t.Errorf("len(report.SelectedPlugins) = %d, want 0", len(report.SelectedPlugins))
	}
	if len(report.Cases) != 0 {
		t.Errorf("len(report.Cases) = %d, want 0", len(report.Cases))
	}
	text := report.Text()
	if !strings.Contains(text, "reaches no plugin") {
		t.Errorf("RunReport.Text() = %q, want message stating change set reaches no plugin", text)
	}
}

func TestSmokeSelectNamedRejectsUnknownPlugin(t *testing.T) {
	entries := samplePluginEntries()

	t.Run("rejects-path-traversal-and-unknown-name", func(t *testing.T) {
		for _, bad := range []string{"../etc/passwd", "internal/plugins/alpha", "nonexistent-plugin"} {
			_, err := SelectPlugins(context.Background(), t.TempDir(), entries, SelectOptions{
				NamedPlugins: []string{bad},
			})
			if err == nil {
				t.Fatalf("SelectPlugins accepted unknown plugin %q, want error", bad)
			}
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Errorf("error for %q is %T, want *opererr.Error", bad, err)
			}
			msg := err.Error()
			if !strings.Contains(msg, bad) {
				t.Errorf("error %q does not name unknown plugin %q", msg, bad)
			}
			if !strings.Contains(msg, "./le test smoke check") {
				t.Errorf("error %q does not suggest ./le test smoke check", msg)
			}
		}
	})

	t.Run("accepts-valid-registered-names-deduplicated", func(t *testing.T) {
		sel, err := SelectPlugins(context.Background(), t.TempDir(), entries, SelectOptions{
			NamedPlugins: []string{"beta", "alpha", "beta"},
		})
		if err != nil {
			t.Fatalf("SelectPlugins returned error for valid names: %v", err)
		}
		if sel.Kind != SelectionNamed {
			t.Fatalf("Selection.Kind = %s, want %s", sel.Kind, SelectionNamed)
		}
		if sel.IncludeCombined {
			t.Errorf("Selection.IncludeCombined = true for named run, want false")
		}
		got := pluginEntryNames(sel.Plugins)
		want := []string{"beta", "alpha"}
		if !slices.Equal(got, want) {
			t.Errorf("selected plugins = %v, want %v", got, want)
		}
	})
}

func TestSmokeCombineSkipsNonCombinableFixture(t *testing.T) {
	makePlugin := func(name, fixtureBody string) PluginEntry {
		t.Helper()
		dir := t.TempDir()
		td := filepath.Join(dir, fixtureSubdir)
		if err := os.MkdirAll(td, 0o750); err != nil {
			t.Fatalf("mkdir testdata: %v", err)
		}
		if err := os.WriteFile(filepath.Join(td, fixtureFile), []byte(fixtureBody), 0o600); err != nil {
			t.Fatalf("write smoke.ci: %v", err)
		}
		return PluginEntry{
			Name:        name,
			PackagePath: modulePath + "/internal/plugins/" + name,
			PackageDir:  dir,
		}
	}

	alphaFixture := `option=timeout:value=30s
tmpfs=running.conf:terminator=EOF_CONF
system {
	authentication {
		user admin {
			password "$2a$04$UlwuiuH82Unfsq.XEMPGJeDkXwbm3KW.nvVaVXOd/JeFK8VjMjrQO"
		}
	}
	hostname smoke-alpha;
}
environment {
	ssh {
		enabled true
		server main {
			ip 127.0.0.1;
			port $PORT;
		}
	}
}
static {
	route 192.0.2.0/24 {
		next-hop blackhole;
	}
}
bus {
	endpoint alpha {
		internal alpha;
	}
}
EOF_CONF
cmd=background:seq=1:exec=ze start running.conf:ready=Ze running.
`

	betaFixture := `option=timeout:value=30s
tmpfs=running.conf:terminator=EOF_CONF
system {
	authentication {
		user admin {
			password "$2a$04$UlwuiuH82Unfsq.XEMPGJeDkXwbm3KW.nvVaVXOd/JeFK8VjMjrQO"
		}
	}
}
environment {
	ssh {
		enabled true
		server main {
			ip 127.0.0.1;
			port $PORT;
		}
	}
}
ntp {
	server 127.0.0.1;
}
bus {
	endpoint beta {
		internal beta;
	}
}
EOF_CONF
cmd=background:seq=1:exec=ze start running.conf:ready=Ze running.
`

	noCombineFixture := `# smoke-no-combine: binds exclusive netlink multicast socket
option=timeout:value=30s
tmpfs=running.conf:terminator=EOF_CONF
bus {
	endpoint exclusive-one {
		internal exclusive-one;
	}
}
EOF_CONF
cmd=background:seq=1:exec=ze start running.conf:ready=Ze running.
`

	optOutFixture := `# smoke-opt-out: requires hardware HSM device
`

	linuxFixture := `option=needs-linux
tmpfs=running.conf:terminator=EOF_CONF
bus {
	endpoint linux-only {
		internal linux-only;
	}
}
EOF_CONF
cmd=background:seq=1:exec=ze start running.conf:ready=Ze running.
`

	entries := []PluginEntry{
		makePlugin("alpha", alphaFixture),
		makePlugin("beta", betaFixture),
		makePlugin("exclusive-one", noCombineFixture),
		makePlugin("hw-optout", optOutFixture),
		makePlugin("linux-only", linuxFixture),
	}

	// Non-combinable plugin must STILL be selected for individual runs.
	allSel, err := SelectPlugins(context.Background(), t.TempDir(), entries, SelectOptions{All: true})
	if err != nil {
		t.Fatalf("SelectPlugins(All) error: %v", err)
	}
	if !slices.Contains(pluginEntryNames(allSel.Plugins), "exclusive-one") {
		t.Errorf("exclusive-one was dropped from individual selection; non-combinable plugins must still run individually")
	}

	assembly, err := AssembleCombined(entries, "darwin")
	if err != nil {
		t.Fatalf("AssembleCombined returned error: %v", err)
	}

	gotIncluded := pluginEntryNames(assembly.Plugins)
	wantIncluded := []string{"alpha", "beta"}
	if !slices.Equal(gotIncluded, wantIncluded) {
		t.Errorf("combined included plugins = %v, want %v", gotIncluded, wantIncluded)
	}

	skipByPlugin := make(map[string]string, len(assembly.Skipped))
	for _, skip := range assembly.Skipped {
		skipByPlugin[skip.Plugin] = skip.Reason
	}
	if reason := skipByPlugin["exclusive-one"]; !strings.Contains(reason, "binds exclusive netlink multicast socket") {
		t.Errorf("exclusive-one skip reason = %q, want # smoke-no-combine reason", reason)
	}
	if reason := skipByPlugin["hw-optout"]; !strings.Contains(reason, "requires hardware HSM device") {
		t.Errorf("hw-optout skip reason = %q, want # smoke-opt-out reason", reason)
	}
	if reason := skipByPlugin["linux-only"]; !strings.Contains(reason, "needs-linux") {
		t.Errorf("linux-only skip reason = %q, want needs-linux", reason)
	}

	merged := assembly.MergedConfig
	for _, once := range []string{"system {", "authentication {", "environment {", "ssh {", "bus {"} {
		if count := strings.Count(merged, once); count != 1 {
			t.Errorf("merged config has %d occurrences of %q, want 1:\n%s", count, once, merged)
		}
	}
	for _, want := range []string{
		"hostname smoke-alpha;",
		"static {",
		"ntp {",
		"endpoint alpha {",
		"endpoint beta {",
	} {
		if !strings.Contains(merged, want) {
			t.Errorf("merged config missing %q:\n%s", want, merged)
		}
	}
	if strings.Contains(merged, "exclusive-one") {
		t.Errorf("merged config included non-combinable plugin exclusive-one:\n%s", merged)
	}
}

func TestSmokeParseGoListDepsAndCombinedRunningSet(t *testing.T) {
	raw := modulePath + "/internal/plugins/a\t" + modulePath + "/internal/core/x " + modulePath + "/internal/core/y\n" +
		modulePath + "/internal/plugins/b\t\n"
	deps := parseGoListDeps(raw)
	if !slices.Equal(deps[modulePath+"/internal/plugins/a"], []string{modulePath + "/internal/core/x", modulePath + "/internal/core/y"}) {
		t.Errorf("parsed deps for a = %v", deps[modulePath+"/internal/plugins/a"])
	}
	if len(deps[modulePath+"/internal/plugins/b"]) != 0 {
		t.Errorf("parsed deps for b = %v, want empty", deps[modulePath+"/internal/plugins/b"])
	}

	rows := []SubsystemRow{
		{Name: "alpha", Stage: "Running", Running: true, ProcessMode: ProcessModeInternal},
		{Name: "beta", Stage: "Running", Running: true, ProcessMode: ProcessModeInternal},
	}
	if class, detail := JudgeCombinedRunningSet(rows, []string{"alpha", "beta"}); class != FailureNone {
		t.Errorf("JudgeCombinedRunningSet(all running) = (%s, %q), want FailureNone", class, detail)
	}
	if class, _ := JudgeCombinedRunningSet(rows, []string{"alpha", "missing"}); class != FailureAbsentPlugin {
		t.Errorf("JudgeCombinedRunningSet(one missing) = %s, want %s", class, FailureAbsentPlugin)
	}
}

func TestSmokeRunReportsMissingFixtureWithoutBuildingDUT(t *testing.T) {
	missingDir := t.TempDir()
	entry := PluginEntry{
		Name:        "missing-one",
		PackagePath: modulePath + "/internal/plugins/missingone",
		PackageDir:  missingDir,
	}

	report, err := RunSmoke(context.Background(), t.TempDir(), RunOptions{
		NamedPlugins: []string{"missing-one"},
		Entries:      []PluginEntry{entry},
	})
	if err != nil {
		t.Fatalf("RunSmoke returned unexpected error: %v", err)
	}
	if report.Passed {
		t.Fatalf("RunSmoke.Passed = true for missing fixture, want false")
	}
	if report.ExitCode() != 1 {
		t.Fatalf("RunSmoke.ExitCode() = %d, want 1", report.ExitCode())
	}
	if len(report.Cases) != 1 {
		t.Fatalf("len(report.Cases) = %d, want 1", len(report.Cases))
	}
	if report.Cases[0].Verdict.Class != FailureMissingFixture {
		t.Errorf("case failure class = %s, want %s", report.Cases[0].Verdict.Class, FailureMissingFixture)
	}
	text := report.Text()
	for _, want := range []string{"missing-one", entry.PackagePath, FixturePath(entry)} {
		if !strings.Contains(text, want) {
			t.Errorf("RunReport.Text() missing %q:\n%s", want, text)
		}
	}
}

func TestSmokeFixtureUsesExtraPorts(t *testing.T) {
	baseConfig := "environment {\n\tssh {\n\t\tserver main {\n\t\t\tport $PORT;\n\t\t}\n\t}\n}\n"

	cases := []struct {
		name string
		part combinedFixturePart
		want bool
	}{
		{
			name: "shared-ssh-port-only-no-extra-lease",
			part: combinedFixturePart{
				configName:    "running.conf",
				configContent: baseConfig,
				rec: &runner.Record{
					EnvVars: []string{"ze.ssh.port=$PORT"},
				},
			},
			want: false,
		},
		{
			name: "port2-in-config-content",
			part: combinedFixturePart{
				configName:    "running.conf",
				configContent: baseConfig + "gnmi { listen 127.0.0.1:$PORT2; }\n",
				rec:           &runner.Record{},
			},
			want: true,
		},
		{
			name: "port3-in-config-content",
			part: combinedFixturePart{
				configName:    "running.conf",
				configContent: baseConfig + "telemetry { listen 127.0.0.1:$PORT3; }\n",
				rec:           &runner.Record{},
			},
			want: true,
		},
		{
			name: "port-plus-in-config-content",
			part: combinedFixturePart{
				configName:    "running.conf",
				configContent: baseConfig + "listen 127.0.0.1:$PORT+1;\n",
				rec:           &runner.Record{},
			},
			want: true,
		},
		{
			name: "port2-in-env-vars",
			part: combinedFixturePart{
				configName:    "running.conf",
				configContent: baseConfig,
				rec: &runner.Record{
					EnvVars: []string{"ze.ssh.port=$PORT", "ZE_EXTRA_PORT=$PORT2"},
				},
			},
			want: true,
		},
		{
			name: "port3-in-env-vars",
			part: combinedFixturePart{
				configName:    "running.conf",
				configContent: baseConfig,
				rec: &runner.Record{
					EnvVars: []string{"ZE_THIRD_PORT=$PORT3"},
				},
			},
			want: true,
		},
		{
			name: "port-in-auxiliary-tmpfs-file",
			part: combinedFixturePart{
				configName:    "running.conf",
				configContent: baseConfig,
				rec: &runner.Record{
					TmpfsFiles: map[string]tmpfs.File{
						"running.conf": {Content: []byte(baseConfig)},
						"peer.conf":    {Content: []byte("port $PORT\n")},
					},
				},
			},
			want: true,
		},
		{
			name: "explicit-record-port",
			part: combinedFixturePart{
				configName:    "running.conf",
				configContent: baseConfig,
				rec:           &runner.Record{Port: 17900},
			},
			want: true,
		},
		{
			name: "background-helper-step",
			part: combinedFixturePart{
				configName:    "running.conf",
				configContent: baseConfig,
				rec:           &runner.Record{},
				bgSteps:       []runner.RunCommand{{Exec: "mock-peer"}},
			},
			want: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := fixtureUsesExtraPorts(tc.part); got != tc.want {
				t.Errorf("fixtureUsesExtraPorts(%s) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func pluginEntryNames(entries []PluginEntry) []string {
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name
	}
	return names
}
