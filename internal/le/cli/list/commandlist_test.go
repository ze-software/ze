// The tool is called as a function here, which is the whole point of compiling
// it. Its predecessor, internal/le/cli/list/commandlist_test.go, forked `go run` and
// asserted on the process's combined output; every case below says what the old
// assertion proved and where that proof now lives.

package clilist

import (
	"encoding/json"
	"net"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	pluginregistry "github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/test/yangtest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestClassifyVerb pins the taxonomy. The verb is the first word when
// command.Verbs holds it, whatever its case, and "-" when it is not: a path
// whose first word is unrecognized must not be filed under a verb it does not
// have.
func TestClassifyVerb(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"show bgp peer", "show"},
		{"set interface", "set"},
		{"delete peer", "delete"},
		{"update policy", "update"},
		{"monitor bgp", "monitor"},
		{"request peer 192.0.2.1 teardown", "request"},
		{"clear bgp counters", "clear"},
		{"SHOW bgp", "show"},
		{"peer-list", "-"},
		{"", "-"},
		{"showdown now", "-"},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			if got := classifyVerb(tc.path); got != tc.want {
				t.Errorf("classifyVerb(%q) = %q, want %q", tc.path, got, tc.want)
			}
		})
	}
}

// TestCollectReadsTheLiveRegistry is what the old TestCommandInventoryRuns
// proved -- that the tool produces an inventory at all -- without forking a
// process to prove it. It also pins what the old test could not see: the row
// contract each entry satisfies.
func TestCollectReadsTheLiveRegistry(t *testing.T) {
	commands, err := Collect()
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if len(commands) == 0 {
		t.Fatal("the registry answered no command: the composition root registered nothing")
	}

	sources := map[string]bool{"builtin": true, "streaming": true, "cli": true, "plugin": true}
	for _, entry := range commands {
		if entry.Path == "" {
			t.Errorf("a %s command carries no path: %+v", entry.Source, entry)
		}
		if !sources[entry.Source] {
			t.Errorf("%q carries source %q, which names no registration kind", entry.Path, entry.Source)
		}
		if entry.Verb != classifyVerb(entry.Path) {
			t.Errorf("%q is filed under %q, and its path classifies as %q",
				entry.Path, entry.Verb, classifyVerb(entry.Path))
		}
	}
}

// TestCollectSortsByVerbThenPath pins the order the page is read in. It is part
// of the answer rather than an implementation detail: a reader scans the table
// by verb.
func TestCollectSortsByVerbThenPath(t *testing.T) {
	commands, err := Collect()
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	ordered := sort.SliceIsSorted(commands, func(i, j int) bool {
		if commands[i].Verb != commands[j].Verb {
			return commands[i].Verb < commands[j].Verb
		}
		return commands[i].Path < commands[j].Path
	})
	if !ordered {
		t.Error("the answer is not sorted by verb and then by path")
	}
}

// TestCollectNamesTheDashboard pins the one command reached through neither an
// RPC nor a streaming prefix. Dropping it would leave the inventory silent
// about a command an operator can type.
func TestCollectNamesTheDashboard(t *testing.T) {
	commands, err := Collect()
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if !hasPath(commands, dashboardPath, func(a, b string) bool { return a == b }) {
		t.Errorf("the inventory names no %q", dashboardPath)
	}
}

// TestCollectNamesEachPathOnce is the deduplication the collector does across
// its three sources. A streaming prefix that a builtin RPC already named must
// not appear twice, or every count derived from the answer doubles it.
func TestCollectNamesEachPathOnce(t *testing.T) {
	commands, err := Collect()
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	seen := make(map[string]string, len(commands))
	for _, entry := range commands {
		key := strings.ToLower(entry.Path)
		if first, repeat := seen[key]; repeat {
			t.Errorf("%q is listed twice: once from %s and once from %s", entry.Path, first, entry.Source)
			continue
		}
		seen[key] = entry.Source
	}
}

// TestHasPathComparesTheWayItsCallerNeeds pins the two equalities the collector
// uses. A streaming prefix is matched case-insensitively, because the wire
// method and the CLI path can differ in case; the dashboard path is matched
// exactly.
func TestHasPathComparesTheWayItsCallerNeeds(t *testing.T) {
	commands := Commands{{Path: "Show BGP Peer"}}
	insensitive := strings.EqualFold
	exact := func(a, b string) bool { return a == b }

	if !hasPath(commands, "show bgp peer", insensitive) {
		t.Error("a streaming prefix differing only in case was treated as new")
	}
	if hasPath(commands, "show bgp peer", exact) {
		t.Error("an exact comparison matched a path that differs in case")
	}
}

// TestTextRendersTheMarkdownTable is the other half of what the old
// TestCommandInventoryRuns proved: the output carries the page header and the
// total line. It reads the rendering directly rather than a subprocess's stdout.
func TestTextRendersTheMarkdownTable(t *testing.T) {
	commands := Commands{
		{
			Verb: "show", Path: "show bgp peer", WireMethod: "peer-list", Source: "builtin",
			Shape:         "tab",
			ColumnOrders:  [][]string{{"peer", "state"}, {"up"}},
			AddressFields: []string{"peer"},
			PipeOperations: []command.PipeOperationEntry{
				{Name: "json", Source: command.PipeSourceGeneric, Available: command.PipeAvailableAlways},
				{Name: "brief", Source: command.PipeSourceAlias, Description: "the aggregate half", Expansion: "select router-id"},
			},
		},
		{Verb: "-", Path: "raw-thing", Source: "streaming"},
	}
	text := commands.Text()

	for _, want := range []string{
		"# Command Inventory",
		"| Verb | CLI Path | Wire Method | Source | Shape | Column Order | Address Fields | Aliases |",
		"| show | show bgp peer | peer-list | builtin | tab | peer, state; up | peer | brief |",
		"| - | raw-thing |  | streaming | - | - | - | - |",
		"Total: 2 commands",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the rendering is missing %q:\n%s", want, text)
		}
	}
	if !strings.HasSuffix(text, "\n") {
		t.Error("the rendering does not end in a newline")
	}
}

// TestTextCountsWhatItRendered guards the one number the page states about
// itself: a total that disagrees with the rows is worse than no total.
func TestTextCountsWhatItRendered(t *testing.T) {
	var commands Commands
	for range 7 {
		commands = append(commands, Command{Verb: "show", Path: "show thing", Source: "builtin"})
	}
	if !strings.Contains(commands.Text(), "Total: 7 commands") {
		t.Errorf("seven rows did not render a total of seven:\n%s", commands.Text())
	}
}

// TestAnswerRefusesArguments: the tree and the registry are this process's, so
// there is nothing for an argument to select. Accepting one silently would let
// `le cli list --json` look like it worked while doing nothing.
func TestAnswerRefusesArguments(t *testing.T) {
	payload, code := Answer([]string{"--json"})
	if code == 0 {
		t.Error("an argument was accepted")
	}
	if payload != nil {
		t.Errorf("a refused call answered a payload: %v", payload)
	}
}

// TestAnswerAnswersRows is AC-7 at the tool's own boundary: the payload is the
// data, never a rendering of it. A string here would mean the tool formatted
// the answer and left the operator's pipe chain nothing to act on.
func TestAnswerAnswersRows(t *testing.T) {
	payload, code := Answer(nil)
	if code != 0 {
		t.Fatalf("collecting the inventory answered %d", code)
	}
	commands, ok := payload.(Commands)
	if !ok {
		t.Fatalf("the payload is %T, want Commands", payload)
	}
	if len(commands) == 0 {
		t.Error("the payload holds no command")
	}
}

// TestCommandListReportsAPluginDeclaredShape is the wiring test: the inventory
// must report the answer shape a PLUGIN declared, not only the shape of what
// the reader's own process compiled in. A plugin's declaration reaches the
// daemon in its Stage 1 message, which no reader of the compiled tree ever
// sees, so outside a daemon registry.Registration.Commands is the only place it
// exists (command.DeclaredForCommand).
//
// The probe plugin registered here is the subject of that route. Its command
// has no YANG node, no builtin RPC, no streaming prefix and no in-tree
// declaration, which the test checks before it reads the inventory, so its
// row, its shape and its column order can only have come from
// Registration.Commands. `show bgp rs` and `show bgp rpki` were the subject
// until both declared their shapes in-tree at init
// (command.RegisterDeclaredShapes in their register.go): DeclaredForCommand
// answers them from the in-tree registry, which wins over the plugin entry,
// so they no longer reach this route. They stay asserted after the probe,
// because the inventory must still report what each declares, whichever
// channel carries it.
//
// VALIDATES: a shape and a column order declared only on a plugin's
// Registration.Commands reach `./le cli list`.
// PREVENTS: the inventory reporting plugin commands with no shape or column
// order once the reader stops consulting the registrations.
func TestCommandListReportsAPluginDeclaredShape(t *testing.T) {
	const probePath = "show zz-list-shape probe"
	// Neither alphabetical nor any order a reader could build, so a match can
	// only come from the declaration.
	probeColumns := []string{"state", "address", "uptime"}
	registerDeclarationProbe(t, "zz-list-shape-probe", rpc.CommandDecl{
		Name:          probePath,
		Shape:         "tab",
		Columns:       probeColumns,
		AddressFields: []string{"address"},
	}, func(net.Conn) int { return 0 })

	commands, err := Collect()
	if err != nil {
		t.Fatalf("collect: %v", err)
	}

	byPath := make(map[string]Command, len(commands))
	for _, entry := range commands {
		byPath[entry.Path] = entry
	}

	probe, found := byPath[probePath]
	if !found {
		t.Fatalf("the inventory names no %q, so the plugin's Registration.Commands did not reach it", probePath)
	}
	if probe.Source != "plugin" {
		t.Errorf("%q is listed from %s, and only its plugin registration names it", probePath, probe.Source)
	}
	if probe.Shape != "tab" {
		t.Errorf("%q reports shape %q, and its plugin registration declares tab", probePath, probe.Shape)
	}
	if !slices.EqualFunc(probe.ColumnOrders, [][]string{probeColumns}, slices.Equal) {
		t.Errorf("%q reports column orders %v, and its plugin registration declares %v",
			probePath, probe.ColumnOrders, [][]string{probeColumns})
	}

	// The real commands. Each is answered by its in-tree declaration now, so
	// these checks hold the published values, not the plugin route.
	const shapePath = "show bgp rs"
	entry, found := byPath[shapePath]
	if !found {
		t.Fatalf("the inventory names no %q", shapePath)
	}
	if entry.Shape != "tab" {
		t.Errorf("%q reports shape %q, and the plugin declares tab", shapePath, entry.Shape)
	}

	// The column order is the other half of AC-5, and this reader is the
	// fourth to publish one. The order below is neither alphabetical nor the
	// order the rows are built in, so it can only have come from the
	// declaration (internal/component/bgp/plugins/rpki/rpki.go, commandDecls,
	// which register.go declares in-tree at init).
	const orderPath = "show bgp rpki"
	entry, found = byPath[orderPath]
	if !found {
		t.Fatalf("the inventory names no %q", orderPath)
	}
	want := [][]string{{
		"address", "port", "preference", "state", "synced", "version",
		"session-id", "serial", "refresh-interval", "retry-interval",
		"expire-interval",
	}}
	if !slices.EqualFunc(entry.ColumnOrders, want, slices.Equal) {
		t.Errorf("%q reports column orders %v, and the plugin declares %v",
			orderPath, entry.ColumnOrders, want)
	}
}

// registerDeclarationProbe registers, for the rest of the test, a plugin whose
// only command is decl, and refuses to go on while an in-tree registry
// declares a shape, a column order or address fields for decl's path or an
// ancestor of it. That refusal is what keeps the probe on the plugin route:
// command.DeclaredForCommand answers a path from whichever channel declares
// it, so an in-tree declaration would answer the probe with the plugin route
// broken, as it came to answer `show bgp rs` and `show bgp rpki`.
//
// runEngine is the probe's engine. The registry stores it as given, unlike a
// field set on a registration registry.All handed out, which is a copy.
func registerDeclarationProbe(t *testing.T, name string, decl rpc.CommandDecl, runEngine func(net.Conn) int) {
	t.Helper()
	if shape, declared := command.ShapeForCommand(decl.Name); declared {
		t.Fatalf("an in-tree package declares shape %s for %q, so the probe would not reach Registration.Commands",
			shape, decl.Name)
	}
	if orders := command.ColumnsForCommand(decl.Name); len(orders) != 0 {
		t.Fatalf("an in-tree package declares column orders %v for %q, so the probe would not reach Registration.Commands",
			orders, decl.Name)
	}
	if fields := command.AddressFieldsForCommand(decl.Name); len(fields) != 0 {
		t.Fatalf("an in-tree package declares address fields %v for %q, so the probe would not reach Registration.Commands",
			fields, decl.Name)
	}

	snapshot := pluginregistry.Snapshot()
	t.Cleanup(func() { pluginregistry.Restore(snapshot) })
	if err := pluginregistry.Register(pluginregistry.Registration{
		Name:        name,
		Description: "Probe for a command declared only on its plugin registration",
		RunEngine:   runEngine,
		CLIHandler:  func([]string) int { return 0 },
		Commands:    []rpc.CommandDecl{decl},
	}); err != nil {
		t.Fatalf("register probe plugin %s: %v", name, err)
	}
}

// TestRegistrationCarriesTheDeclaredCommands is AC-4 of
// spec-daemon-backed-command-catalog: a reader answers a plugin's
// command declarations, and answers them with NO engine started.
//
// The guard is the point of the test, so it is driven through Collect, the
// reader `./le cli list` runs. A plugin's declarations used to exist only
// after its runner sent them in the Stage 1 registration message, so the
// rejected way to read them was to RUN the plugin -- which, for two of the 97
// runners, programs nftables or writes XFRM policy before it declares anything.
//
// The subject is a probe plugin registered for the test, whose engine records
// its own call into started and whose command is declared on its
// Registration.Commands and nowhere else. Collect reads every registration in
// one loop, so a reader that went back to running plugins to learn their
// declarations would run the probe's engine with the rest, and fail here by
// name. The test used to replace the RunEngine of every registration
// pluginregistry.All answered, but All answers detached copies
// (registration_clone.go), so those replacements reached no stored
// registration and could not see an engine start.
//
// The probe sits in the shared registry until the cleanup restores it, so this
// test MUST NOT call t.Parallel.
func TestRegistrationCarriesTheDeclaredCommands(t *testing.T) {
	var started []string

	const probePath = "show zz-list-declared probe"
	const probePlugin = "zz-list-declared-probe"
	registerDeclarationProbe(t, probePlugin, rpc.CommandDecl{
		Name: probePath,
	}, func(net.Conn) int {
		started = append(started, probePlugin)
		return 1
	})

	commands, err := Collect()
	if err != nil {
		t.Fatalf("collect: %v", err)
	}

	reported := make(map[string]string, len(commands))
	for _, entry := range commands {
		reported[entry.Path] = entry.Source
	}

	// The probe has no YANG node, no builtin RPC and no streaming prefix, so
	// only the reader's loop over the plugin registrations can name it.
	// A missing row reads as source "", so one comparison covers both failures.
	if source := reported[probePath]; source != "plugin" {
		t.Errorf("%q is listed from source %q, want plugin: only its plugin registration names it, "+
			"and no source at all means Registration.Commands did not reach the reader", probePath, source)
	}

	// One plugin for each way a declaration reaches the registration:
	// bgp-rpki carries a commandDecls function, mrt's runner carried
	// a one-line literal, and sysctl's carried a six-entry block. Each also
	// owns a YANG node served by a builtin RPC now (ze-bgp:show-rpki,
	// ze-mrt:dump-rib, ze-sysctl:show-sysctl), so the reader names each from
	// its builtin-RPC loop before it reads the registrations: these checks hold
	// that the inventory keeps the commands, and the probe above holds the
	// registration route.
	for _, path := range []string{
		"show bgp rpki",
		"request mrt dump-rib",
		"show sysctl",
	} {
		if _, found := reported[path]; !found {
			t.Errorf("the inventory names no %q", path)
		}
	}

	if len(started) > 0 {
		t.Errorf("reading the declarations started %d engine(s): %v", len(started), started)
	}
}

// TestClassifyVerbAnswersForEveryCanonicalVerb asserts the taxonomy covers the
// whole registry, so a verb added to command.Verbs is filed under itself rather
// than under "-". Written against Verbs, not against a list of words: the five
// words this function held until 2026-09-14 filed all 33 request commands and
// all 19 clear commands under "-" (docs/architecture/cli/command-verbs.md, T-9).
func TestClassifyVerbAnswersForEveryCanonicalVerb(t *testing.T) {
	for verb := range command.Verbs {
		if got := classifyVerb(verb + " something"); got != verb {
			t.Errorf("classifyVerb(%q ...) = %q, want %q: it is a canonical verb", verb, got, verb)
		}
	}
	if got := classifyVerb("validate config"); got != "-" {
		t.Errorf("classifyVerb(validate config) = %q, want \"-\": validate is not a canonical verb", got)
	}
}

// TestCommandListIncludesDeclaredFailures verifies that Collect populates
// Command.Failures from command.DeclaredForCommand for both visible and hidden
// commands and omits the "failures" key in JSON for undeclared commands.
//
// VALIDATES: AC-1, AC-2 -- `./le cli list` carries failures on visible and hidden commands.
// PREVENTS: command inventory dropping declared failures or emitting empty failure keys.
func TestCommandListIncludesDeclaredFailures(t *testing.T) {
	t.Cleanup(command.EmptyFailuresForTest())
	snapshot := pluginregistry.Snapshot()
	t.Cleanup(func() { pluginregistry.Restore(snapshot) })

	const (
		visiblePath = "show zz-list-failure visible"
		hiddenPath  = "request zz-list-failure hidden"
		plainPath   = "show zz-list-failure plain"
	)

	t.Cleanup(yangtest.UseModule(t, "list-failure-cmd.yang", `
module list-failure-cmd {
 namespace "urn:test:list-failure"; prefix lf;
 import ze-extensions { prefix ze; }
 container request { config false;
  container zz-list-failure { config false;
   container hidden {
    config false;
    ze:command "lf:hidden";
    ze:help "Hidden command with failure.";
    ze:hidden true;
   }
  }
 }
}`))
	resolved, err := yang.DefaultLoader()
	if err != nil {
		t.Fatal(err)
	}
	if !command.HiddenAtPath(yang.BuildCommandTree(resolved), strings.Fields(hiddenPath)) {
		t.Fatalf("fixture command %q is not hidden", hiddenPath)
	}

	if err := pluginregistry.Register(pluginregistry.Registration{
		Name:        "zz-list-failure-fixture",
		Description: "Fixture for cli list failure declarations",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
		Commands: []rpc.CommandDecl{
			{
				Name: visiblePath,
				Failures: []rpc.CommandFailureDecl{{
					Message: "visible backend unavailable",
					Why:     "The backend is restarting.",
					Fix:     "ze show zz-list-failure plain",
				}},
			},
			{
				Name: hiddenPath,
				Failures: []rpc.CommandFailureDecl{{
					Message: "hidden replay refused",
					Fix:     "ze request plugin restart zz-list-failure-fixture",
				}},
			},
			{
				Name: plainPath,
			},
		},
	}); err != nil {
		t.Fatalf("register fixture plugin: %v", err)
	}

	commands, err := Collect()
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	byPath := make(map[string]Command, len(commands))
	for _, entry := range commands {
		byPath[entry.Path] = entry
	}

	visible, found := byPath[visiblePath]
	if !found {
		t.Fatalf("visible command %q missing from Collect()", visiblePath)
	}
	wantVisible := []command.CommandFailure{{
		Message: "visible backend unavailable",
		Why:     "The backend is restarting.",
		Fix:     "ze show zz-list-failure plain",
	}}
	if !slices.Equal(visible.Failures, wantVisible) {
		t.Errorf("visible failures = %+v, want %+v", visible.Failures, wantVisible)
	}

	hidden, found := byPath[hiddenPath]
	if !found {
		t.Fatalf("hidden command %q missing from Collect()", hiddenPath)
	}
	wantHidden := []command.CommandFailure{{
		Message: "hidden replay refused",
		Fix:     "ze request plugin restart zz-list-failure-fixture",
	}}
	if !slices.Equal(hidden.Failures, wantHidden) {
		t.Errorf("hidden failures = %+v, want %+v", hidden.Failures, wantHidden)
	}

	plain, found := byPath[plainPath]
	if !found {
		t.Fatalf("plain command %q missing from Collect()", plainPath)
	}
	if len(plain.Failures) != 0 {
		t.Errorf("plain command carried unexpected failures: %+v", plain.Failures)
	}

	encoded, err := json.Marshal([]Command{visible, hidden, plain})
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var raw []map[string]any
	if err := json.Unmarshal(encoded, &raw); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if _, hasKey := raw[0]["failures"]; !hasKey {
		t.Errorf("visible command JSON missing failures key: %s", encoded)
	}
	if _, hasKey := raw[1]["failures"]; !hasKey {
		t.Errorf("hidden command JSON missing failures key: %s", encoded)
	}
	if _, hasKey := raw[2]["failures"]; hasKey {
		t.Errorf("undeclared command JSON must omit failures key: %s", encoded)
	}
}
