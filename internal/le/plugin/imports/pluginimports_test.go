// Related: pluginimports.go -- the generator these tests call as a function

package pluginimports

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const module = "example.test/imports"

func write(t *testing.T, root, rel, content string) {
	t.Helper()

	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create the fixture directory for %s: %v", rel, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write the fixture %s: %v", rel, err)
	}
}

// fixture builds a checkout holding one package of each category the generator
// discovers, plus one it must skip.
func fixture(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	write(t, root, "go.mod", "module "+module+"\n\ngo 1.26\n")
	write(t, root, "feature-gates.txt", "ze_lg internal/plugins/looking\n")

	// A plugin: any register.go under a search root that is not schema/ or yang/.
	write(t, root, "internal/plugins/host/register.go", "package host\n")
	// A plugin the generator must skip, because importing it would cycle.
	write(t, root, "internal/plugins/cli/register.go", "package cli\n\n// codegen:skip -- wired by cmd/ze/main.go\n")
	// A schema package: a yang/register.go importing the registry.
	write(t, root, "internal/plugins/host/yang/register.go",
		"package yang\n\nimport (\n\t_ \""+module+"/internal/component/config/yang\"\n)\n")
	// A yang/register.go that imports nothing is not a schema package.
	write(t, root, "internal/plugins/quiet/yang/register.go", "package yang\n")
	// config/yang is the REGISTRY a schema package registers into. It names
	// itself, so only its exclusion keeps it out of the composition root -- and
	// naming it there would be a package blank-importing its own init().
	write(t, root, "internal/component/config/yang/register.go",
		"package yang\n\nimport (\n\t_ \""+module+"/internal/component/config/yang\"\n)\n")
	// A schema-shaped package under testdata is parser input, not a production
	// registration package.
	write(t, root, "internal/le/migration/testdata/case/internal/component/demo/yang/register.go",
		"package yang\n\nimport (\n\t_ \""+module+"/internal/component/config/yang\"\n)\n")
	// An RPC command package.
	write(t, root, "internal/component/ping/cmd/rpc.go",
		"package cmd\n\nfunc init() {\n\tpluginserver.RegisterRPCs(handlers)\n}\n")
	// An event namespace package.
	write(t, root, "internal/component/bgp/events.go",
		"package bgp\n\nfunc init() {\n\tevents.RegisterNamespace(\"bgp\")\n}\n")
	// Development tools describe the registration syntax but are not product
	// namespaces. The scanner must not import its own implementation.
	write(t, root, "internal/le/plugin/imports/self.go",
		"package pluginimports\n\nfunc describe() { _ = \".RegisterNamespace(\" }\n")
	// A gated package: feature-gates.txt names it, so it leaves all.go for its
	// own build-tag group.
	write(t, root, "internal/plugins/looking/register.go", "package looking\n")
	// The composition root's own directory.
	if err := os.MkdirAll(filepath.Join(root, allDir), 0o755); err != nil {
		t.Fatalf("create the composition root: %v", err)
	}

	return root
}

// VALIDATES: each of the four categories is discovered from the tree, the
// codegen:skip marker excludes a package, and a gated package leaves the
// universal file for its own tag group.
// PREVENTS: a plugin that registers nothing because nobody imports it, and an
// import cycle from a CLI-only package the composition root must not name.
func TestDiscoveryFindsEachCategory(t *testing.T) {
	root := fixture(t)

	found, err := derive(root)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}

	if strings.Join(found.Plugins, ",") != module+"/internal/plugins/host" {
		t.Errorf("the plugins are %v, want only host (cli carries codegen:skip, lg is gated)", found.Plugins)
	}
	if strings.Join(found.Schemas, ",") != module+"/internal/plugins/host/yang" {
		t.Errorf("the schemas are %v, want only host/yang", found.Schemas)
	}
	if strings.Join(found.RPCs, ",") != module+"/internal/component/ping/cmd" {
		t.Errorf("the rpcs are %v, want only ping/cmd", found.RPCs)
	}
	if strings.Join(found.Namespaces, ",") != module+"/internal/component/bgp" {
		t.Errorf("the namespaces are %v, want only bgp", found.Namespaces)
	}
	if strings.Join(found.ByTag["ze_lg"], ",") != module+"/internal/plugins/looking" {
		t.Errorf("the ze_lg group is %v, want the gated package", found.ByTag["ze_lg"])
	}
}

// VALIDATES: a nested component-domain plugin root is discovered structurally.
// PREVENTS: clustering edge plugins under l2tp/plugins or ike/plugins dropping
// their registrations, which is a feature that vanishes with no build error.
//
// This is the proof internal/le/plugin/imports/pluginimports_test.go
// TestClusterPluginDiscovery carried as a subprocess run of `--check` over a
// fixture tree. It asserts the same fact, from the discovery function.
func TestNestedComponentDomainPluginsAreFound(t *testing.T) {
	root := t.TempDir()
	write(t, root, "go.mod", "module "+module+"\n\ngo 1.26\n")
	write(t, root, "feature-gates.txt", "")
	write(t, root, "internal/component/ike/plugins/sitevpn/register.go", "package sitevpn\n")
	write(t, root, "internal/component/l2tp/plugins/edgeauth/register.go", "package edgeauth\n")

	found, err := derive(root)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}

	want := module + "/internal/component/ike/plugins/sitevpn," + module + "/internal/component/l2tp/plugins/edgeauth"
	if strings.Join(found.Plugins, ",") != want {
		t.Fatalf("the plugins are %v, want both nested cluster plugins", found.Plugins)
	}
}

// VALIDATES: the generated all.go carries the exact bytes the committed
// composition root holds, in the exact order and grouping.
// PREVENTS: a rewritten generator whose first run rewrites the composition root
// of the whole product.
func TestGeneratedAllGoIsByteExact(t *testing.T) {
	got := string(allSource(imports{
		Plugins: []string{"m/a"},
		Schemas: []string{"m/s/yang"},
		RPCs:    []string{"m/r/cmd"},
		Namespaces: []string{
			"m/n",
		},
		RootHandlers:  []string{"m/c/cli"},
		ServiceBlocks: []string{"m/b/svc"},
	}))

	want := "// Code generated by ./le plugin imports update; DO NOT EDIT.\n\n" +
		"// Package all imports all internal plugins and schema packages,\n" +
		"// triggering their init() registration.\n" +
		"//\n" +
		"// To add a plugin, create internal/component/bgp/plugins/<name>/register.go with an init()\n" +
		"// that calls registry.Register(). Then run: ./le repo update\n" +
		"package all\n\n" +
		"import (\n" +
		"\t// Infrastructure schema packages — YANG module registration.\n" +
		"\t_ \"m/s/yang\"\n\n" +
		"\t// Plugin packages — plugin + schema registration.\n" +
		"\t_ \"m/a\"\n\n" +
		"\t// Event namespace packages -- events.RegisterNamespace registration.\n" +
		"\t_ \"m/n\"\n\n" +
		"\t// RPC command packages -- pluginserver.RegisterRPCs registration.\n" +
		"\t_ \"m/r/cmd\"\n\n" +
		"\t// CLI command packages -- command/registry registration.\n" +
		"\t_ \"m/c/cli\"\n\n" +
		"\t// Service block packages -- config.RegisterServiceBlock / RegisterServiceChildren / RegisterCandidateVerifier registration.\n" +
		"\t_ \"m/b/svc\"\n" +
		")\n"

	if got != want {
		t.Errorf("all.go is\n%q\nwant\n%q", got, want)
	}
}

// VALIDATES: a gated package nested under other gates ANDs every ancestor tag,
// and the answer does not depend on the map iteration order Go randomizes.
// PREVENTS: a build requesting the child tag alone dragging an ancestor's whole
// subtree back in, and a generated file whose //go:build line changes between
// two runs over the same tree.
//
// This is the proof internal/le/plugin/imports/pluginimports.go carried as its own
// --selftest flag, driven by a subprocess in
// TestPluginImportsConstraintSelftest. The tags are a parameter here rather than
// a package-level variable, so the cases are ordinary table rows and the flag
// has nothing left to do.
func TestConstraintAndsEveryAncestorAndIsDeterministic(t *testing.T) {
	nested := map[string]string{
		"internal/a":     "ze_gp",
		"internal/a/b":   "ze_p",
		"internal/a/b/c": "ze_c",
		"internal/solo":  "ze_solo",
	}
	cases := []struct {
		name   string
		imp    string
		tag    string
		expect string
	}{
		{"depth 0", "example.com/m/internal/a", "ze_gp", "ze_gp"},
		{"depth 1", "example.com/m/internal/a/b", "ze_p", "ze_gp && ze_p"},
		{"depth 2", "example.com/m/internal/a/b/c", "ze_c", "ze_gp && ze_p && ze_c"},
		{"independent", "example.com/m/internal/solo", "ze_solo", "ze_solo"},
	}
	for _, one := range cases {
		if got := constraintForImport(nested, nil, one.imp, one.tag); got != one.expect {
			t.Errorf("%s: the constraint is %q, want %q", one.name, got, one.expect)
		}
	}

	// Two gate paths of the SAME length both segment-align as ancestors of one
	// import. Selecting the longest returned whichever the map yielded first,
	// so every ancestor is collected and sorted instead.
	tie := map[string]string{"seg/aaa": "ze_two", "seg/bbb": "ze_one"}
	const tieImport = "example.com/m/seg/aaa/seg/bbb/leaf"
	const tieWant = "ze_one && ze_two && ze_leaf"
	for range 200 {
		if got := constraintForImport(tie, nil, tieImport, "ze_leaf"); got != tieWant {
			t.Fatalf("the constraint is %q on one of 200 runs, want %q every time", got, tieWant)
		}
	}

	order, groups := constraintGroups(tie, nil, "ze_leaf", []string{tieImport})
	if strings.Join(order, "|") != tieWant {
		t.Errorf("the group order is %v, want one group named %q", order, tieWant)
	}
	if len(groups[tieWant]) != 1 {
		t.Errorf("the group holds %v, want the one import", groups[tieWant])
	}
}

// VALIDATES: a tag whose packages take different constraints is split into
// groups, and the plain-tag group keeps the historic file name.
// PREVENTS: a mixed tag forcing every one of its packages under an ancestor
// gate, so a feature usable alone stops compiling without it.
func TestAMixedTagSplitsAndKeepsTheHistoricName(t *testing.T) {
	tags := map[string]string{
		"internal/component/l2tp":                    "ze_l2tp",
		"internal/component/radius":                  "ze_radius",
		"internal/component/l2tp/plugins/authradius": "ze_radius",
	}
	imports := []string{
		"m/internal/component/radius",
		"m/internal/component/l2tp/plugins/authradius",
	}

	order, _ := constraintGroups(tags, nil, "ze_radius", imports)
	if strings.Join(order, "|") != "ze_radius|ze_l2tp && ze_radius" {
		t.Fatalf("the group order is %v, want the plain tag first", order)
	}
	if name := taggedGroupFileName("ze_radius", "ze_radius", false); name != "all_ze_radius.go" {
		t.Errorf("the plain group is named %s, want all_ze_radius.go", name)
	}
	if name := taggedGroupFileName("ze_radius", "ze_l2tp && ze_radius", false); name != "all_ze_radius_ze_l2tp.go" {
		t.Errorf("the dependent group is named %s, want all_ze_radius_ze_l2tp.go", name)
	}
	if name := taggedGroupFileName("ze_lg", "ze_lg", true); name != "all_ze_lg.go" {
		t.Errorf("a sole group is named %s, want all_ze_lg.go", name)
	}
}

// VALIDATES: a tag the manifest declares dependent ("<tag> requires <parent>")
// gets the parent in its generated //go:build line and in the GateIndex
// answer, though its package nests under no other gate; a parent named by both
// the path and the declaration is stated once.
// PREVENTS: the ExaBGP shape, where a gate whose package sits outside the BGP
// tree links with -tags ze_exabgp alone and fails at run time on every route
// whose codec only ze_bgp registers.
func TestADeclaredDependencyIsAndedIntoEveryReader(t *testing.T) {
	root := t.TempDir()
	write(t, root, "go.mod", "module "+module+"\n\ngo 1.26\n")
	write(t, root, "feature-gates.txt", strings.Join([]string{
		"ze_engine  internal/plugins/engine",
		"ze_wrapper internal/plugins/wrapper",
		"ze_wrapper requires ze_engine",
		"",
	}, "\n"))
	write(t, root, "internal/plugins/engine/register.go", "package engine\n")
	write(t, root, "internal/plugins/wrapper/register.go", "package wrapper\n")
	if err := os.MkdirAll(filepath.Join(root, allDir), 0o755); err != nil {
		t.Fatalf("create the composition root: %v", err)
	}

	if _, code := runWrite(root); code != 0 {
		t.Fatalf("write answered %d over a manifest with a dependency line, want 0", code)
	}
	wrapper := readFile(t, root, filepath.Join(allDir, "all_ze_wrapper.go"))
	if !strings.Contains(wrapper, "\n//go:build ze_engine && ze_wrapper\n") {
		t.Errorf("all_ze_wrapper.go does not AND the declared parent:\n%s", wrapper)
	}
	engine := readFile(t, root, filepath.Join(allDir, "all_ze_engine.go"))
	if !strings.Contains(engine, "\n//go:build ze_engine\n") {
		t.Errorf("the parent's own group changed its constraint:\n%s", engine)
	}

	gates, err := LoadGateIndexForTest(root)
	if err != nil {
		t.Fatalf("load the gate index: %v", err)
	}
	if got := gates.Requirement("internal/plugins/wrapper"); !slices.Equal(got, []string{"ze_engine", "ze_wrapper"}) {
		t.Errorf("the index requires %v for the dependent package, want [ze_engine ze_wrapper]", got)
	}
	if got := gates.Requirement("internal/plugins/engine"); !slices.Equal(got, []string{"ze_engine"}) {
		t.Errorf("the index requires %v for the parent package, want [ze_engine]", got)
	}

	nested := map[string]string{"internal/a": "ze_p", "internal/a/b": "ze_c"}
	requires := map[string][]string{"ze_c": {"ze_p"}}
	if got := constraintForImport(nested, requires, "m/internal/a/b", "ze_c"); got != "ze_p && ze_c" {
		t.Errorf("a parent both nested and declared reads %q, want it stated once: \"ze_p && ze_c\"", got)
	}
}

// VALIDATES: write generates every file, check then passes, and a second write
// reports nothing.
// PREVENTS: a generator whose own check rejects its output.
func TestWriteThenCheckAgree(t *testing.T) {
	root := fixture(t)

	written, code := runWrite(root)
	if code != 0 {
		t.Fatalf("write answered %d, want 0", code)
	}
	if len(written.Written) != 2 {
		t.Fatalf("write reported %v, want all.go and the ze_lg group", written.Written)
	}

	report, code := runCheck(root)
	if code != 0 {
		t.Fatalf("check after write answered %d; stale %q", code, report.Stale)
	}
	if report.Plugins != 1 || report.Schemas != 1 || report.RPCs != 1 || report.Namespaces != 1 || report.GatedGroups != 1 {
		t.Errorf("the counts are %+v, want one of each", report)
	}
}

// VALIDATES: check reports the composition root as stale when a plugin was added
// and all.go was not regenerated, and writes nothing.
// PREVENTS: --check passing while the product's composition root is missing a
// plugin, which is a feature that vanishes with no build error.
func TestCheckReportsAStaleCompositionRoot(t *testing.T) {
	root := fixture(t)
	if _, code := runWrite(root); code != 0 {
		t.Fatal("the first write failed")
	}

	before := readFile(t, root, filepath.Join(allDir, "all.go"))
	write(t, root, "internal/plugins/later/register.go", "package later\n")

	report, code := runCheck(root)
	if code != 1 {
		t.Fatalf("check answered %d over a tree whose all.go is stale, want 1", code)
	}
	if report.Stale != filepath.ToSlash(filepath.Join(allDir, "all.go")) || report.Reason != reasonStale {
		t.Errorf("check named %q %q, want all.go stale", report.Stale, report.Reason)
	}
	if after := readFile(t, root, filepath.Join(allDir, "all.go")); after != before {
		t.Error("check rewrote all.go")
	}
}

// VALIDATES: a generated tag file that is missing, and one no tag needs any
// more, are each reported by name; the write removes the second.
// PREVENTS: a gated group nobody generates, and a leftover file that keeps
// blank-importing a package the manifest no longer gates.
func TestTaggedFilesAreCheckedAndTidied(t *testing.T) {
	root := fixture(t)
	if _, code := runWrite(root); code != 0 {
		t.Fatal("the first write failed")
	}

	if err := os.Remove(filepath.Join(root, allDir, "all_ze_lg.go")); err != nil {
		t.Fatalf("remove the generated tag file: %v", err)
	}
	report, code := runCheck(root)
	if code != 1 || report.Reason != reasonMissing {
		t.Fatalf("check answered %d %q for a missing tag file, want 1 and missing", code, report.Reason)
	}

	if _, code := runWrite(root); code != 0 {
		t.Fatal("the second write failed")
	}

	// A group file left behind by a gate that is gone. all.go stays current, so
	// the check reaches the stray comparison rather than stopping before it.
	write(t, root, filepath.Join(allDir, "all_ze_gone.go"),
		generatedMarker+"\n\n//go:build ze_gone\n\npackage all\n")

	report, code = runCheck(root)
	if code != 1 || report.Reason != reasonUngated {
		t.Fatalf("check answered %d %q for an ungated tag file, want 1 and ungated", code, report.Reason)
	}

	if _, code := runWrite(root); code != 0 {
		t.Fatal("the third write failed")
	}
	if _, err := os.Stat(filepath.Join(root, allDir, "all_ze_gone.go")); !os.IsNotExist(err) {
		t.Errorf("the write left the ungated tag file behind: %v", err)
	}

	// A file the tool did not generate is left alone, whatever it is named.
	write(t, root, filepath.Join(allDir, "all_hand_written.go"), "package all\n")
	if _, code := runWrite(root); code != 0 {
		t.Fatal("the fourth write failed")
	}
	if _, err := os.Stat(filepath.Join(root, allDir, "all_hand_written.go")); err != nil {
		t.Errorf("the write removed a file it did not generate: %v", err)
	}
}

// VALIDATES: a source file the walk LISTS and cannot read stops the run, in each
// of the four discovery walks.
// PREVENTS: the fail-open this port fixes. The script's readers answer false on
// an unreadable file, so a schema package, an RPC package or an event namespace
// is silently DROPPED from the composition root -- and the write half then
// commits a composition root with it gone, which is a registration that vanishes
// with no build error and no message.
func TestAFileTheWalkCannotReadStopsTheRun(t *testing.T) {
	// A dangling symbolic link: the walk lists it as a file, os.Open fails with
	// ErrNotExist, and no permission or ownership makes it readable. That is
	// what makes this deterministic for root as well.
	cases := map[string]string{
		"a plugin register.go":  "internal/plugins/ghost/register.go",
		"a schema register.go":  "internal/plugins/ghost/yang/register.go",
		"an rpc command file":   "internal/component/ghost/cmd/rpc.go",
		"an event namespace go": "internal/component/ghost/events.go",
	}

	for name, rel := range cases {
		t.Run(name, func(t *testing.T) {
			root := fixture(t)
			link := filepath.Join(root, rel)
			if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
				t.Fatalf("create the fixture directory: %v", err)
			}
			if err := os.Symlink(filepath.Join(root, "nowhere"), link); err != nil {
				t.Fatalf("create the dangling link: %v", err)
			}

			if _, err := derive(root); err == nil {
				t.Fatal("derive passed over a file it could not read")
			}
			if _, code := runCheck(root); code != 1 {
				t.Error("check answered 0 for a tree it could not read")
			}
		})
	}
}

// VALIDATES: composition retains registered schemas, RPCs and namespaces when
// valid compiled Go contains a source line larger than 128 KiB.
// PREVENTS: the generated schema blocking the tool that wires it into Ze.
func TestDiscoveryHandlesLongGeneratedLines(t *testing.T) {
	root := fixture(t)
	write(t, root, "internal/plugins/host/yang/register.go",
		"package yang\n\nimport (\n\t_ \""+module+"/internal/component/config/yang\"\n)\n\n"+
			"// "+strings.Repeat("x", 128*1024)+"\n")

	yang := "module host { namespace \"urn:host\"; prefix host; description \"" +
		strings.Repeat("x", 128*1024) + "\"; }\n"
	source := "const compiledSource = " + strconv.Quote(yang) + "\n"
	write(t, root, "internal/plugins/host/yang/compiled.go", "package yang\n\n"+source)
	write(t, root, "internal/component/ping/cmd/rpc.go",
		"package cmd\n\n"+source+"\nfunc init() {\n\tpluginserver.RegisterRPCs(handlers)\n}\n")
	write(t, root, "internal/component/bgp/events.go",
		"package bgp\n\n"+source+"\nfunc init() {\n\tevents.RegisterNamespace(\"bgp\")\n}\n")

	found, err := derive(root)
	if err != nil {
		t.Fatalf("derive with compiled source: %v", err)
	}
	if !slices.Equal(found.Schemas, []string{module + "/internal/plugins/host/yang"}) {
		t.Errorf("schemas = %v, want only host/yang", found.Schemas)
	}
	if !slices.Equal(found.RPCs, []string{module + "/internal/component/ping/cmd"}) {
		t.Errorf("RPCs = %v, want only ping/cmd", found.RPCs)
	}
	if !slices.Equal(found.Namespaces, []string{module + "/internal/component/bgp"}) {
		t.Errorf("namespaces = %v, want only bgp", found.Namespaces)
	}
}

// VALIDATES: both answers render themselves as actionable native verdicts.
// PREVENTS: a report a developer cannot read at a terminal.
func TestBothReportsRenderNativeWording(t *testing.T) {
	var current CheckReport
	current.Counts = Counts{Plugins: 2, Schemas: 3, RPCs: 4, Namespaces: 5, RootHandlers: 6, ServiceBlocks: 7, GatedGroups: 8}
	want := "internal/component/plugin/all/all.go is current (2 plugins, 3 schemas, 4 rpcs, 5 namespaces, 6 cli commands, 7 service blocks, 8 gated groups)\n"
	if got := current.Text(); got != want {
		t.Errorf("a current check renders\n%q\nwant\n%q", got, want)
	}

	stale := CheckReport{Stale: "internal/component/plugin/all/all.go", Reason: reasonStale}
	if got := stale.Text(); got != "./le plugin imports check: internal/component/plugin/all/all.go is stale; run ./le plugin imports update\n" {
		t.Errorf("a stale check renders %q", got)
	}

	var written WriteReport
	written.Plugins = 1
	wantWritten := "Generated internal/component/plugin/all/all.go with 1 plugins, 0 schemas, 0 rpcs, 0 namespaces, 0 cli commands, 0 service blocks, 0 gated groups\n"
	if got := written.Text(); got != wantWritten {
		t.Errorf("a write renders\n%q\nwant\n%q", got, wantWritten)
	}
}

func readFile(t *testing.T, root, rel string) string {
	t.Helper()

	body, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(body)
}

// VALIDATES: a package whose init() registers a CLI command, and which no blank
// import reaches, is reported by the check with exit 1.
// PREVENTS: the failure the fifth discovery kind exists to close. A correctly
// written internal/component/<x>/cli compiles, links nowhere and registers
// nothing, so `ze <x>` answers "unknown command" while the build, the lint and
// every gate stay green.
func TestUnimportedRootHandlerIsReported(t *testing.T) {
	root := fixture(t)
	if _, code := runWrite(root); code != 0 {
		t.Fatal("the first write failed")
	}

	// A command owner outside every plugin search root, which is where one
	// normally lives: the component owns the command, and pluginDirs states
	// where a PLUGIN may live rather than where a command owner may.
	write(t, root, "internal/component/firewall/cli/register.go",
		"package cli\n\nimport (\n\t\""+registryImport+"\"\n)\n\n"+
			"func init() {\n\tregistry.MustRegisterRootHandler(\"firewall\", dispatch, registry.Meta{})\n}\n")

	report, code := runCheck(root)
	if code != 1 {
		t.Fatalf("check answered %d over a tree whose command owner is unimported, want 1", code)
	}
	if report.Stale != filepath.ToSlash(filepath.Join(allDir, "all.go")) || report.Reason != reasonStale {
		t.Errorf("check named %q %q, want all.go stale", report.Stale, report.Reason)
	}

	found, err := derive(root)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	if strings.Join(found.RootHandlers, ",") != module+"/internal/component/firewall/cli" {
		t.Errorf("the cli commands are %v, want the firewall command owner", found.RootHandlers)
	}
}

// registryImport and commandImport are the fixture's spellings of the two
// packages that declare command registrars.
const (
	registryImport = module + "/internal/component/command/registry"
	commandImport  = module + "/internal/component/command"
)

// VALIDATES: a command owner is found by what its registrar call RESOLVES to
// through the file's imports, not by the call's text.
// PREVENTS: three wrong answers the textual ".RegisterRoot(" match gave. A
// dot-imported registrar called unqualified was missed, so its owner linked
// nowhere. A same-named function of an unrelated package, and the registry
// package's own plumbing calling a registrar on another package's behalf, were
// each taken for a command owner and blank-imported for no init(). It also
// pins that the qualifier decides, not the selector name alone: a file that
// imports a registrar package and calls a same-named function of another
// package, or calls a registrar on the declaring package that does not declare
// it, registers nothing.
func TestCommandOwnerIsFoundByResolution(t *testing.T) {
	root := fixture(t)
	write(t, root, "internal/component/firewall/cli/register.go",
		"package cli\n\nimport . \""+commandImport+"\"\n\n"+
			"func init() {\n\tMustRegisterLocal(\"firewall show\", show)\n}\n")
	write(t, root, "internal/component/widget/cli/register.go",
		"package cli\n\nimport cmdregistry \""+registryImport+"\"\n\n"+
			"func init() {\n\tcmdregistry.MustRegisterRootHandler(\"widget\", run, cmdregistry.Meta{})\n}\n")
	write(t, root, "internal/component/other/thing/thing.go",
		"package thing\n\nimport \""+module+"/internal/component/other/registry\"\n\n"+
			"// registry.RegisterRoot(\"x\") in a comment registers nothing.\n"+
			"var s = \"registry.RegisterRoot(\"\n\n"+
			"func init() {\n\tregistry.RegisterRoot(\"thing\")\n}\n")
	// Imports command/registry, but the RegisterRoot it calls is other's.
	write(t, root, "internal/component/decoy/cli/register.go",
		"package cli\n\nimport (\n\t\""+registryImport+"\"\n\t\""+module+"/internal/component/other\"\n)\n\n"+
			"var _ registry.Meta\n\n"+
			"func init() {\n\tother.RegisterRoot(\"decoy\")\n}\n")
	// Imports both declaring packages, and calls RegisterRoot on command,
	// which declares no such registrar: RegisterRoot lives in command/registry.
	write(t, root, "internal/component/mixup/cli/register.go",
		"package cli\n\nimport (\n\t\""+commandImport+"\"\n\t\""+registryImport+"\"\n)\n\n"+
			"var _ registry.Meta\n\n"+
			"func init() {\n\tcommand.RegisterRoot(\"mixup\")\n}\n")
	write(t, root, "internal/component/command/local_data.go",
		"package command\n\nfunc RegisterLocalData(path string) error {\n\treturn RegisterLocalMeta(path)\n}\n")

	found, err := derive(root)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	want := []string{module + "/internal/component/firewall/cli", module + "/internal/component/widget/cli"}
	if !slices.Equal(found.RootHandlers, want) {
		t.Errorf("the cli commands are %v, want only the dot-importing and the aliasing owner %v", found.RootHandlers, want)
	}
}

// VALIDATES: a package whose one registrar call is a local answer registrar is
// a command owner, for each of the three spellings.
// PREVENTS: an owner that registers its command only through
// RegisterLocalAnswer, MustRegisterLocalAnswer or MustRegisterLocalAnswerMeta
// being left out of the composition root, where `ze <command>` then answers
// unknown command and nothing else goes red.
func TestALocalAnswerRegistrarMakesACommandOwner(t *testing.T) {
	for _, registrar := range []string{"RegisterLocalAnswer", "MustRegisterLocalAnswer", "MustRegisterLocalAnswerMeta"} {
		t.Run(registrar, func(t *testing.T) {
			root := fixture(t)
			write(t, root, "internal/component/widget/cli/register.go",
				"package cli\n\nimport \""+commandImport+"\"\n\n"+
					"func init() {\n\tcommand."+registrar+"(\"show widget\", show, render)\n}\n")

			found, err := derive(root)
			if err != nil {
				t.Fatalf("derive: %v", err)
			}
			want := []string{module + "/internal/component/widget/cli"}
			if !slices.Equal(found.RootHandlers, want) {
				t.Errorf("the cli commands are %v, want the one owner %v", found.RootHandlers, want)
			}
		})
	}
}

// VALIDATES: a command owner that reaches the composition root, and one marked
// codegen:skip, are both left out of the generated imports.
// PREVENTS: two ways of breaking the product. all.go naming a package that
// imports all.go does not compile, and the universal file naming a package that
// a build-tagged personality root wires links that personality's commands into
// every binary.
func TestACyclingOrSkippedCommandOwnerIsNotGenerated(t *testing.T) {
	root := fixture(t)

	// One hop: the client imports the composition root, and the command owner
	// imports the client.
	write(t, root, "internal/component/cli/client/main.go",
		"package client\n\nimport (\n\t_ \""+module+"/"+allDir+"\"\n)\n")
	write(t, root, "internal/plugins/completion/complete.go",
		"package completion\n\nimport (\n\t_ \""+module+"/internal/component/cli/client\"\n\t\""+registryImport+"\"\n)\n\n"+
			"func init() {\n\tregistry.MustRegisterRootHandler(\"completion\", run, registry.Meta{})\n}\n")
	// Declared out: another composition root owns it.
	write(t, root, "internal/perf/cli/register.go",
		"// codegen:skip -- the le perf personality wires this.\n\npackage cli\n\nimport \""+registryImport+"\"\n\n"+
			"func init() {\n\tregistry.MustRegisterRootHandler(\"perf\", run, registry.Meta{})\n}\n")

	found, err := derive(root)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	if len(found.RootHandlers) != 0 {
		t.Errorf("the cli commands are %v, want neither the cycling owner nor the skipped one", found.RootHandlers)
	}
}

const configImport = module + "/internal/component/config"

// VALIDATES: production component packages calling config.RegisterServiceBlock
// or config.RegisterServiceChildren are discovered by import resolution, routed
// into their feature-gate group when gated, and excluded when cycling, marked
// codegen:skip, or inside internal/component/config itself.
// PREVENTS: gated hub components whose YANG schema is linked in plugin/all from
// missing their init() service-block registrations during schema and startup
// exclusion checks.
func TestServiceBlockOwnerIsFoundByResolution(t *testing.T) {
	root := fixture(t)
	write(t, root, "feature-gates.txt",
		"ze_lg internal/plugins/looking\n"+
			"ze_web internal/component/web\n")

	// Universal service-block owner using default config import name.
	write(t, root, "internal/component/hubsvc/register.go",
		"package hubsvc\n\nimport \""+configImport+"\"\n\n"+
			"func init() {\n\t_ = config.RegisterServiceChildren(\"bus/hub\", \"hub\", \"server\", \"allow-from\", \"deny-from\")\n}\n")
	// Gated service-block owner using an aliased config import.
	write(t, root, "internal/component/web/register.go",
		"package web\n\nimport zeconfig \""+configImport+"\"\n\n"+
			"func init() {\n\t_ = zeconfig.RegisterServiceBlock(\"environment/web\", \"web server\")\n}\n")
	// Declaring package itself must never be discovered.
	write(t, root, "internal/component/config/service_blocks.go",
		"package config\n\nfunc RegisterServiceBlock(path, service string) error { return nil }\n")
	// Unrelated package with a same-named function must not match.
	write(t, root, "internal/component/decoy/register.go",
		"package decoy\n\nimport \""+module+"/internal/component/other\"\n\n"+
			"func init() {\n\t_ = other.RegisterServiceBlock(\"environment/decoy\", \"decoy\")\n}\n")
	// codegen:skip package must be excluded.
	write(t, root, "internal/component/skipped/register.go",
		"// codegen:skip -- wired elsewhere.\n\npackage skipped\n\nimport \""+configImport+"\"\n\n"+
			"func init() {\n\t_ = config.RegisterServiceBlock(\"environment/skipped\", \"skipped\")\n}\n")
	// Package importing plugin/all must be excluded to prevent a cycle.
	write(t, root, "internal/component/cyclic/register.go",
		"package cyclic\n\nimport (\n\t\""+configImport+"\"\n\t_ \""+module+"/"+allDir+"\"\n)\n\n"+
			"func init() {\n\t_ = config.RegisterServiceBlock(\"environment/cyclic\", \"cyclic\")\n}\n")

	found, err := derive(root)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	wantUniversal := []string{module + "/internal/component/hubsvc"}
	if !slices.Equal(found.ServiceBlocks, wantUniversal) {
		t.Errorf("universal service blocks = %v, want %v", found.ServiceBlocks, wantUniversal)
	}
	wantGated := []string{module + "/internal/component/web"}
	if !slices.Equal(found.ByTag["ze_web"], wantGated) {
		t.Errorf("ze_web group = %v, want %v", found.ByTag["ze_web"], wantGated)
	}
}

// VALIDATES: production component packages calling
// config.RegisterCandidateVerifier are discovered automatically by import
// resolution, placed in universal all.go when ungated and in all_<tag>.go when
// gated, while decoys, declaring config, codegen:skip, and cyclic packages are
// excluded.
// PREVENTS: a shared candidate verifier such as config/segmentrouting from
// missing its init() blank import in plugin/all across all build flavors.
func TestPluginImportsDiscoversCandidateVerifier(t *testing.T) {
	root := fixture(t)
	write(t, root, "feature-gates.txt",
		"ze_lg internal/plugins/looking\n"+
			"ze_gated internal/component/gated\n")

	// Universal candidate verifier package (mirrors config/segmentrouting).
	write(t, root, "internal/component/config/segmentrouting/register.go",
		"package segmentrouting\n\nimport \""+configImport+"\"\n\n"+
			"func init() {\n\t_ = config.RegisterCandidateVerifier(\"segment-routing-srv6\", nil)\n}\n")
	// Gated candidate verifier package using an aliased config import.
	write(t, root, "internal/component/gated/register.go",
		"package gated\n\nimport zeconfig \""+configImport+"\"\n\n"+
			"func init() {\n\t_ = zeconfig.RegisterCandidateVerifier(\"gated-check\", nil)\n}\n")
	// Declaring package itself must not be discovered.
	write(t, root, "internal/component/config/plugin_verify.go",
		"package config\n\nfunc RegisterCandidateVerifier(name string, fn any) error { return nil }\n")
	// Unrelated package with same function name must not match.
	write(t, root, "internal/component/decoy/register.go",
		"package decoy\n\nimport \""+module+"/internal/component/other\"\n\n"+
			"func init() {\n\t_ = other.RegisterCandidateVerifier(\"decoy\", nil)\n}\n")
	// Package whose white-box *_test.go imports plugin/all must be excluded so
	// `go test` on that package does not hit an import cycle.
	write(t, root, "internal/component/wbcyclic/register.go",
		"package wbcyclic\n\nimport \""+configImport+"\"\n\n"+
			"func init() {\n\t_ = config.RegisterCandidateVerifier(\"wb-cyclic\", nil)\n}\n")
	write(t, root, "internal/component/wbcyclic/wbcyclic_test.go",
		"package wbcyclic\n\nimport _ \""+module+"/"+allDir+"\"\n")
	// Package whose external *_test.go (package ext_test) imports plugin/all
	// does NOT cycle and MUST still be discovered.
	write(t, root, "internal/component/extok/register.go",
		"package extok\n\nimport \""+configImport+"\"\n\n"+
			"func init() {\n\t_ = config.RegisterCandidateVerifier(\"ext-ok\", nil)\n}\n")
	write(t, root, "internal/component/extok/extok_test.go",
		"package extok_test\n\nimport _ \""+module+"/"+allDir+"\"\n")

	found, err := derive(root)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	wantUniversal := []string{
		module + "/internal/component/config/segmentrouting",
		module + "/internal/component/extok",
	}
	if !slices.Equal(found.ServiceBlocks, wantUniversal) {
		t.Errorf("universal service blocks = %v, want %v", found.ServiceBlocks, wantUniversal)
	}
	wantGated := []string{module + "/internal/component/gated"}
	if !slices.Equal(found.ByTag["ze_gated"], wantGated) {
		t.Errorf("ze_gated group = %v, want %v", found.ByTag["ze_gated"], wantGated)
	}
}
