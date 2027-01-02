// VALIDATES: a commit, and the whole tree, are refused for a metric registered
// by its whole name that the list of old names does not hold, for a new row of
// that list, and for a row whose metric is gone; and they are accepted for what
// the form allows (AC-19 and AC-20 of
// plan/release/fixes/spec-metrics-one-form-1-interfaces.md). Method: fixture
// checkouts, judged by the function that the commit runs and by the one that
// the command runs.
// PREVENTS: a metric outside the one form of Ze, and a list that no longer says
// what still has to be converted.
package archmetricform

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
)

const (
	oldFile     = "internal/plugins/old/metrics.go"
	siblingFile = "internal/plugins/old/other.go"
	keptFile    = "internal/plugins/kept/metrics.go"
	newFile     = "internal/plugins/fresh/metrics.go"
	trafficFile = "internal/component/traffic/metrics.go"

	registersOld  = `reg.Counter("ze_old_total", "help")`
	registersKept = `reg.GaugeVec("ze_kept", "help", labels)`
	registersNew  = `reg.Counter("ze_new_total", "help")`

	declareFix = `fix: declare a subject, as "Naming Policy" in docs/plugin-development/metrics.md says`
)

// source is a file whose function f runs calls, the first of them on line 4.
func source(calls ...string) string {
	return "package fixture\n\nfunc f(reg registry, prefix string) {\n\t" + strings.Join(calls, "\n\t") + "\n}\n"
}

// list is the list of old names with a row of child 1 for each name, the first
// of them on line 2.
func list(names ...string) string {
	var text strings.Builder
	text.WriteString("old name\tnew name\tstates and options\texists for\taction\tnote\tchild\n")
	for _, name := range names {
		text.WriteString(name + "\tnew\t-\tobject\trename\t-\t1\n")
	}
	return text.String()
}

// write puts files under root.
func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for file, content := range files {
		full := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// commitOf is a commit whose parent holds parent, in a checkout that holds
// disk. It carries paths as disk has them and removes removed, whose files stay
// on disk until the commit script runs.
func commitOf(t *testing.T, parent, disk map[string]string, paths, removed []string) changecheck.Change {
	t.Helper()
	root := t.TempDir()
	write(t, root, disk)
	for _, file := range removed {
		write(t, root, map[string]string{file: parent[file]})
	}
	return changecheck.Change{
		Root:    root,
		Paths:   paths,
		Removed: removed,
		Before: func(file string) (string, bool, error) {
			text, present := parent[file]
			return text, present, nil
		},
		After: func(file string) (string, bool, error) {
			if slices.Contains(removed, file) {
				return "", false, nil
			}
			text, present := disk[file]
			return text, present, nil
		},
	}
}

// requireRefusal holds that text says every part of want, or nothing when want
// is empty, and that the last line of a refusal is a fix.
func requireRefusal(t *testing.T, text string, want []string) {
	t.Helper()
	if len(want) == 0 {
		if text != "" {
			t.Fatalf("refused, want accepted:\n%s", text)
		}
		return
	}
	for _, part := range want {
		if !strings.Contains(text, part) {
			t.Errorf("the refusal does not say %q:\n%s", part, text)
		}
	}
	lines := strings.Split(text, "\n")
	if !strings.HasPrefix(lines[len(lines)-1], "fix: ") {
		t.Errorf("the last line of the refusal is no fix:\n%s", text)
	}
}

func TestMetricFormCheck(t *testing.T) {
	t.Parallel()
	// Every case starts from this parent and changes it.
	base := map[string]string{
		listPath: list("ze_old_total", "ze_kept"),
		oldFile:  source(registersOld),
		keptFile: source(registersKept),
	}
	built := map[string]string{
		listPath:    list("ze_old_total", "ze_kept", "ze_traffic_qdisc_bytes", "ze_traffic_class_bytes"),
		trafficFile: "package traffic\n\nfunc newStatsGaugeSet(reg registry, prefix string) {\n\treg.GaugeVec(prefix+\"bytes\", \"help\", labels)\n}\n",
	}
	newIsRefused := []string{newFile + ":4: ze_new_total is registered in the old way", declareFix}

	for _, one := range []struct {
		name string
		// parent changes the base for both sides. disk changes the checkout
		// after that, and an empty text takes a file away.
		parent, disk   map[string]string
		paths, removed []string
		want           []string
	}{
		// The names of the registrations.
		{
			name: "a new registration whose name has no row",
			disk: map[string]string{newFile: source(registersNew)}, paths: []string{newFile},
			want: newIsRefused,
		},
		{
			name: "a registration of an old name",
			disk: map[string]string{newFile: source(registersOld)}, paths: []string{newFile},
		},
		{
			name: "a placeholder with an empty name",
			disk: map[string]string{newFile: source(`reg.Counter("", "")`)}, paths: []string{newFile},
		},
		{
			name: "a method of the same name that registers nothing",
			disk: map[string]string{newFile: source(`reg.Histogram()`, `reg.Counter("ze_new_total")`)}, paths: []string{newFile},
		},
		{
			name: "a sum of literals and a constant",
			disk: map[string]string{
				newFile: "package fixture\n\nfunc f(reg registry) {\n\treg.Counter(start+(\"new\"+\"_total\"), \"help\")\n}\n\nconst start = \"ze_\"\n",
			}, paths: []string{newFile},
			want: newIsRefused,
		},
		{
			name: "a constant of another file that the commit does not carry",
			disk: map[string]string{
				newFile:                           source(`reg.Counter(metricNew, "help")`, `reg.Counter(metricOld, "help")`),
				"internal/plugins/fresh/names.go": "package fixture\n\nconst (\n\tmetricNew = \"ze_new_total\"\n\tmetricOld = \"ze_old_total\"\n)\n",
			}, paths: []string{newFile},
			want: newIsRefused,
		},
		{
			name: "a constant of another package, under its own name and under an alias",
			disk: map[string]string{
				newFile:                     "package fixture\n\nimport (\n\t\"github.com/ze-software/ze/internal/core/first\"\n\tother \"github.com/ze-software/ze/internal/core/second\"\n)\n\nfunc f(reg registry) {\n\treg.Counter(names.Old, \"help\")\n\treg.Counter(other.New, \"help\")\n}\n",
				"internal/core/first/n.go":  "package names\n\nconst Old = \"ze_old_total\"\n",
				"internal/core/second/n.go": "package second\n\nconst New = \"ze_new_total\"\n",
			}, paths: []string{newFile},
			want: []string{newFile + ":10: ze_new_total is registered in the old way", declareFix},
		},
		{
			name: "a name that cannot be read: a parameter with the name of a constant",
			disk: map[string]string{
				newFile:                           source(`reg.Counter(prefix+"_total", "help")`),
				"internal/plugins/fresh/names.go": "package fixture\n\nconst prefix = \"ze_old\"\n",
			}, paths: []string{newFile},
			want: []string{newFile + `:4: a metric is registered with the name prefix + "_total", which the check cannot read`, declareFix},
		},
		{
			name: "a name that cannot be read: a constant that names itself",
			disk: map[string]string{
				newFile: "package fixture\n\nfunc f(reg registry) {\n\treg.Counter(loop, \"help\")\n}\n\nconst loop = loop + loop\n",
			}, paths: []string{newFile},
			want: []string{newFile + ":4: a metric is registered with the name loop, which the check cannot read"},
		},
		{
			name: "the package of the Netdata-compatible metrics",
			disk: map[string]string{
				"internal/component/telemetry/collector/load.go": source(`reg.Gauge(prefix+"_system_load", "help")`),
			}, paths: []string{"internal/component/telemetry/collector/load.go"},
		},
		{
			name: "what a plugin declared",
			disk: map[string]string{
				"internal/component/plugin/server/dispatch_metrics.go": "package server\n\nfunc (set *pluginMetricSet) create(d *declaration) {\n\tset.reg.Counter(d.Name, d.Help)\n}\n",
			}, paths: []string{"internal/component/plugin/server/dispatch_metrics.go"},
		},
		{
			name: "another function of that file",
			disk: map[string]string{
				"internal/component/plugin/server/dispatch_metrics.go": "package server\n\nfunc create(d *declaration) {\n\tset.reg.Counter(d.Name, d.Help)\n}\n",
			}, paths: []string{"internal/component/plugin/server/dispatch_metrics.go"},
			want: []string{"a metric is registered with the name d.Name, which the check cannot read"},
		},
		{
			name: "a test, a tool and the package of the registry",
			disk: map[string]string{
				"internal/plugins/fresh/metrics_test.go":     source(registersNew),
				"internal/plugins/fresh/testdata/metrics.go": source(registersNew),
				"internal/le/tool/metrics.go":                source(registersNew),
				"internal/test/fixture/metrics.go":           source(registersNew),
				"internal/core/metrics/subject.go":           source(registersNew),
			}, paths: []string{
				"internal/plugins/fresh/metrics_test.go", "internal/plugins/fresh/testdata/metrics.go",
				"internal/le/tool/metrics.go", "internal/test/fixture/metrics.go", "internal/core/metrics/subject.go",
			},
		},
		// The rows of the list.
		{
			name: "a commit with the list alone that adds a row",
			disk: map[string]string{listPath: list("ze_old_total", "ze_kept", "ze_back_total")}, paths: []string{listPath},
			want: []string{listPath + ":4: the row of ze_back_total is new in " + listPath, declareFix[len("fix: "):]},
		},
		{
			name: "a row is added with its registration",
			disk: map[string]string{
				listPath: list("ze_old_total", "ze_kept", "ze_new_total"),
				newFile:  source(registersNew),
			}, paths: []string{listPath, newFile},
			want: []string{listPath + ":4: the row of ze_new_total is new in " + listPath},
		},
		{
			name: "a commit with the list alone that removes a row",
			disk: map[string]string{listPath: list("ze_kept")}, paths: []string{listPath},
		},
		{
			name: "a registration goes and its row stays",
			disk: map[string]string{oldFile: source()}, paths: []string{oldFile},
			want: []string{listPath + ":2: the row of ze_old_total stays in " + listPath, "fix: take the row of ze_old_total out of " + listPath},
		},
		{
			name: "a registration goes with its row",
			disk: map[string]string{oldFile: source(), listPath: list("ze_kept")}, paths: []string{oldFile, listPath},
		},
		{
			name: "a row goes and its registration stays",
			disk: map[string]string{oldFile: source("touched()", registersOld), listPath: list("ze_kept")}, paths: []string{oldFile, listPath},
			want: []string{oldFile + ":5: ze_old_total is registered in the old way", declareFix},
		},
		{
			name:    "a file is gone and its row stays",
			disk:    map[string]string{oldFile: ""},
			removed: []string{oldFile},
			want:    []string{listPath + ":2: the row of ze_old_total stays in " + listPath},
		},
		{
			name: "a file is gone with its row",
			disk: map[string]string{oldFile: "", listPath: list("ze_kept")}, paths: []string{listPath},
			removed: []string{oldFile},
		},
		{
			name: "a file has a new name",
			disk: map[string]string{oldFile: "", siblingFile: source(registersOld)}, paths: []string{siblingFile},
			removed: []string{oldFile},
		},
		{
			name: "a registration moves to another package",
			disk: map[string]string{oldFile: source(), newFile: source(registersOld)}, paths: []string{oldFile, newFile},
		},
		{
			name:   "a package that the commit does not touch registers the name too",
			parent: map[string]string{newFile: source(registersOld)},
			disk:   map[string]string{oldFile: source()}, paths: []string{oldFile},
		},
		{
			name: "a row loses the number of its child",
			disk: map[string]string{listPath: strings.Replace(base[listPath], "\t1\n", "\t\n", 1)}, paths: []string{listPath},
			want: []string{listPath + ":2: the row of ze_old_total in " + listPath + " has no number in its last column, child"},
		},
		{
			name:   "a place that builds names stays",
			parent: built,
			disk:   map[string]string{trafficFile: built[trafficFile] + "\n// touched\n"}, paths: []string{trafficFile},
		},
		{
			name:   "a place that builds names goes and its rows stay",
			parent: built,
			disk:   map[string]string{trafficFile: "package traffic\n"}, paths: []string{trafficFile},
			want: []string{"the row of ze_traffic_qdisc_bytes stays", "the row of ze_traffic_class_bytes stays"},
		},
		// What is not of this commit.
		{
			name: "the unfinished work of another session",
			disk: map[string]string{
				listPath:    list("ze_kept", "ze_back_total"),
				siblingFile: source(registersNew),
				newFile:     source(registersNew) + "func {",
				oldFile:     source("touched()", registersOld),
			}, paths: []string{oldFile},
		},
		{
			name:   "a metric outside the form that the parent has already",
			parent: map[string]string{newFile: source(registersNew)},
			disk:   map[string]string{newFile: source("touched()", registersNew)}, paths: []string{newFile},
		},
		{
			name:   "the repair of a file that did not parse",
			parent: map[string]string{oldFile: source(registersOld) + "func {"},
			disk:   map[string]string{oldFile: source(registersOld)}, paths: []string{oldFile},
		},
		{
			name: "a commit with no Go file and without the list",
			disk: map[string]string{"docs/page.md": "text\n"}, paths: []string{"docs/page.md"},
		},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			parent := overlaid(base, one.parent)
			text, err := judgeChange(commitOf(t, parent, overlaid(parent, one.disk), one.paths, one.removed))
			if err != nil {
				t.Fatal(err)
			}
			requireRefusal(t, text, one.want)
		})
	}
}

// overlaid is base with the files of change in place of its own. An empty text
// takes a file away.
func overlaid(base, change map[string]string) map[string]string {
	files := map[string]string{}
	for _, side := range []map[string]string{base, change} {
		for file, text := range side {
			if text == "" {
				delete(files, file)
				continue
			}
			files[file] = text
		}
	}
	return files
}

// TestMetricFormCheckCannotJudgeABrokenFile holds that a carried file which
// does not parse is a commit that was not judged, never an accepted one.
func TestMetricFormCheckCannotJudgeABrokenFile(t *testing.T) {
	t.Parallel()
	change := commitOf(t, nil, map[string]string{newFile: source(registersNew) + "func {"}, []string{newFile}, nil)
	text, err := judgeChange(change)
	if err == nil {
		t.Fatalf("a file that does not parse was judged, with the answer %q", text)
	}
	if !strings.Contains(err.Error(), newFile) {
		t.Errorf("the error does not name %s: %v", newFile, err)
	}
}

// TestMetricFormCheckOfTheWholeTree holds the column "In the whole tree" of the
// spec: each case is a checkout, and the findings name the file and the metric.
func TestMetricFormCheckOfTheWholeTree(t *testing.T) {
	t.Parallel()
	places := []place{{dir: "internal/plugins/built", function: "set.build", starts: []string{"ze_built_"}, reason: "a fixture"}}
	clean := map[string]string{
		listPath:                       list("ze_old_total", "ze_built_bytes", "ze_built_packets"),
		oldFile:                        source(registersOld, `reg.Counter("", "")`),
		"internal/plugins/built/b.go":  "package built\n\nfunc (s *set) build(reg registry, start string) {\n\treg.Gauge(start+\"bytes\", \"help\")\n}\n",
		"internal/core/metrics/reg.go": source(registersNew),
	}
	for _, one := range []struct {
		name   string
		change map[string]string
		want   []string
	}{
		{name: "nothing is outside the form"},
		{
			name:   "a registration whose name has no row",
			change: map[string]string{newFile: source(registersNew)},
			want:   []string{newFile + ":4: ze_new_total is registered in the old way"},
		},
		{
			name:   "a name that cannot be read",
			change: map[string]string{newFile: source(`reg.Counter(prefix, "help")`)},
			want:   []string{newFile + ":4: a metric is registered with the name prefix"},
		},
		{
			name:   "a row whose name no code has",
			change: map[string]string{oldFile: source()},
			want:   []string{listPath + ":2: the row of ze_old_total stays"},
		},
		{
			name:   "a row with a text that is no number in its last column",
			change: map[string]string{listPath: strings.Replace(clean[listPath], "\t1\n", "\tone\n", 1)},
			want:   []string{listPath + ":2: the row of ze_old_total in " + listPath + " has no number in its last column"},
		},
		{
			name:   "an entry of the small list that matches nothing",
			change: map[string]string{"internal/plugins/built/b.go": "package built\n"},
			want: []string{
				placesPath + ": the small list of the check has set.build in internal/plugins/built",
				"the row of ze_built_bytes stays", "the row of ze_built_packets stays",
			},
		},
		{
			name:   "a start of the small list that no row has",
			change: map[string]string{listPath: list("ze_old_total")},
			want:   []string{placesPath + ": the small list of the check says that set.build in internal/plugins/built builds names that begin with ze_built_"},
		},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			write(t, root, overlaid(clean, one.change))
			report, err := checkTree(root, places)
			if err != nil {
				t.Fatal(err)
			}
			requireRefusal(t, report.Findings.Text(), one.want)
		})
	}
}

// TestMetricFormCheckOfATreeItCannotRead holds that a tree with a broken file,
// or without the list, is an error and never a tree with nothing to refuse.
func TestMetricFormCheckOfATreeItCannotRead(t *testing.T) {
	t.Parallel()
	for name, files := range map[string]map[string]string{
		"a file that does not parse": {listPath: list(), oldFile: "package"},
		"no list":                    {oldFile: source()},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			write(t, root, files)
			if report, err := checkTree(root, nil); err == nil {
				t.Fatalf("the tree was judged: %+v", report)
			}
		})
	}
}

// TestMetricFormReport holds what the report counts: the rows of each child, a
// place for each old name, the placeholders, and the calls of the small list.
func TestMetricFormReport(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, map[string]string{
		listPath:                      strings.Replace(list("ze_old_total", "ze_kept", "ze_gone"), "\t1\n", "\t2\n", 1),
		oldFile:                       source(registersOld, `reg.Counter("", "")`),
		keptFile:                      source(registersKept),
		"internal/plugins/built/b.go": source(`reg.Gauge(prefix+"bytes", "help")`, `reg.Gauge(prefix+"packets", "help")`),
	})
	report, err := checkTree(root, []place{{dir: "internal/plugins/built", reason: "a fixture"}})
	if err != nil {
		t.Fatal(err)
	}
	want := Report{
		Registrations: 5,
		Placeholders:  1,
		Names: []OldName{
			{Name: "ze_gone", Child: 1},
			{Name: "ze_kept", Child: 1, File: keptFile, Line: 4},
			{Name: "ze_old_total", Child: 2, File: oldFile, Line: 4},
		},
		Children: []ChildRows{{Child: 1, Rows: 2}, {Child: 2, Rows: 1}},
		Places:   []PlaceCalls{{Place: "internal/plugins/built", Reason: "a fixture", Calls: 2}},
		Findings: report.Findings,
	}
	if !reflect.DeepEqual(report, want) {
		t.Errorf("report = %+v\nwant %+v", report, want)
	}
	requireRefusal(t, report.Findings.Text(), []string{"the row of ze_gone stays"})
}

// TestRegisteringMatchesTheRegistry holds registering to the interface that it
// restates: every method of metrics.Registry that takes a name and a help text,
// with its number of arguments.
func TestRegisteringMatchesTheRegistry(t *testing.T) {
	t.Parallel()
	registry := reflect.TypeFor[metrics.Registry]()
	declared := map[string]int{}
	for method := range registry.Methods() {
		if method.Type.NumIn() < 2 {
			continue
		}
		if method.Type.In(0).Kind() != reflect.String {
			continue
		}
		if method.Type.In(1).Kind() != reflect.String {
			continue
		}
		declared[method.Name] = method.Type.NumIn()
	}
	if !reflect.DeepEqual(registering, declared) {
		t.Errorf("registering = %v, and metrics.Registry has %v", registering, declared)
	}
}

// TestCheckCommitToleratesUnparseableUncarriedFile proves that an uncarried
// empty or malformed Go file (failing parser.ParseFile before package) does not
// panic when reading a package or matching qualified constants.
func TestCheckCommitToleratesUnparseableUncarriedFile(t *testing.T) {
	t.Parallel()
	const brokenFile = "internal/plugins/fresh/broken.go"
	const emptyFile = "internal/plugins/fresh/empty.go"
	const validSource = "package fresh\n\nconst metricPrefix = \"ze_fresh_\"\n\nfunc f(reg registry) {\n\treg.Counter(metricPrefix+\"ok\", \"help\")\n}\n"
	disk := map[string]string{
		listPath:   list("ze_old_total"),
		oldFile:    source(registersOld),
		brokenFile: "not go syntax",
		emptyFile:  "",
		newFile:    validSource,
	}
	parent := map[string]string{
		listPath:   list("ze_old_total"),
		oldFile:    source(registersOld),
		brokenFile: "not go syntax",
		emptyFile:  "",
	}
	text, err := judgeChange(commitOf(t, parent, disk, []string{newFile}, nil))
	if err != nil {
		t.Fatal(err)
	}
	requireRefusal(t, text, []string{newFile + ":6"})
}
