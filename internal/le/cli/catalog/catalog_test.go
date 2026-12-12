package clicatalog

import (
	"net"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	pluginregistry "github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/test/yangtest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: AC-8 at the wiki producer. Every column order, answer shape and
// address-field list this catalog publishes comes from
// command.DeclaredForCommand, which reads the declaration registries and then a
// plugin's registry.Registration.Commands. cmd/ze/help_command.go reads the
// same function, so the two catalogs agree by derivation rather than because
// compareWikiCatalogProducer reconciles them afterwards.
// PREVENTS: a second join in this package that reads the registries directly
// and drifts from the product binary's catalog.
func TestWikiCatalogDerivesEveryDeclarationFromOneReader(t *testing.T) {
	entries := collectForTest(t)
	if len(entries) == 0 {
		t.Fatal("the catalog is empty, so this test proves nothing")
	}

	checked := 0
	for _, entry := range entries {
		if entry.AnswerShape == "" && len(entry.ColumnOrders) == 0 && len(entry.AddressFields) == 0 {
			continue
		}
		checked++
		declared := command.DeclaredForCommand(entry.Path)
		assertSameOrders(t, entry.Path, command.ColumnNames(declared.Columns), entry.ColumnOrders)
		assertSameNames(t, entry.Path, "address field", declared.AddressFields, entry.AddressFields)
		if entry.AnswerShape == "" {
			continue
		}
		if !declared.ShapeDeclared {
			t.Errorf("%q publishes shape %q and the declaration reader calls it undeclared",
				entry.Path, entry.AnswerShape)
			continue
		}
		if got := declared.Shape.String(); got != entry.AnswerShape {
			t.Errorf("%q publishes shape %q and the declaration reader answers %q",
				entry.Path, entry.AnswerShape, got)
		}
	}
	if checked < 10 {
		t.Fatalf("only %d declaring commands were compared", checked)
	}
}

// VALIDATES: AC-5 at the wiki producer. The published catalog carries the
// column order a command declares. It published none before this, so the wiki
// stated which operators a command supports and never the order of its columns.
// PREVENTS: a catalog that names the rows and stays silent about their keys.
func TestWikiCatalogReportsTheDeclaredColumnOrder(t *testing.T) {
	const path = "show env list"
	want := []string{"key", "type", "default", "current", "description"}

	for _, entry := range collectForTest(t) {
		if entry.Path != path {
			continue
		}
		assertSameOrders(t, path, [][]string{want}, entry.ColumnOrders)
		return
	}
	t.Fatalf("the catalog names no %q", path)
}

func assertSameOrders(t *testing.T, path string, want, got [][]string) {
	t.Helper()
	if len(want) != len(got) {
		t.Errorf("%q publishes %d column orders, want %d", path, len(got), len(want))
		return
	}
	for index := range want {
		assertSameNames(t, path, "column", want[index], got[index])
	}
}

func assertSameNames(t *testing.T, path, subject string, want, got []string) {
	t.Helper()
	if len(want) != len(got) {
		t.Errorf("%q publishes %d %s names %v, want %v", path, len(got), subject, got, want)
		return
	}
	for index := range want {
		if want[index] != got[index] {
			t.Errorf("%q publishes %s names %v, want %v", path, subject, got, want)
			return
		}
	}
}

// VALIDATES: AC-3 at the wiki producer, the twin of
// TestHelpCommandNamesAPluginCommand in cmd/ze. The two catalogs are compared
// field for field (internal/le/doc/yangcontract, compareWikiCatalogProducer), so a
// plugin command reaching one and not the other is a gate failure with a
// confusing message; this states the requirement where a reader of this package
// meets it.
//
// The probe plugin registered here is the subject. Its command's node, in a
// -cmd fixture module, carries its summary as ze:help and no ze:command, so no
// wire method names it, and it has no in-tree declaration, which the test
// checks before it reads the catalog: its row reaches the catalog through
// appendPluginCommands alone, its summary from its node alone (spec
// cli-command-rationalization-families AC-99), and its shape, column order and
// address field through registry.Registration.Commands alone. `show bgp rpki` was the subject until
// it gained a YANG node with a builtin RPC (ze-bgp:show-rpki) and declared its
// shape in-tree at init (command.RegisterDeclaredShapes in its register.go):
// its row now comes from the YANG loop and its declaration from the in-tree
// registry, which wins over the plugin entry, so it no longer reaches either
// plugin route. It stays asserted after the probe, because the catalog must
// still publish what it declares, whichever channel carries it.
// PREVENTS: the wiki and the website publishing a command list that omits every
// purely plugin-provided command, or publishes one without its shape, column
// order and address fields.
func TestWikiCatalogNamesAPluginCommand(t *testing.T) {
	const (
		probePath    = "show zz-catalog-plugin probe"
		probeSummary = "Probe command summary its node declares."
	)
	// The declaration states no summary, so a match can only come from the
	// node, the one source of a command's help.
	t.Cleanup(yangtest.UseModule(t, "catalog-plugin-probe-cmd.yang", `
module catalog-plugin-probe-cmd {
 namespace "urn:test:catalog-plugin-probe"; prefix cpp;
 import ze-extensions { prefix ze; }
 container show { config false;
  container zz-catalog-plugin { config false;
   container probe { config false; ze:help "`+probeSummary+`"; }
  }
 }
}`))
	// Neither alphabetical nor any order a reader could build, so a match can
	// only come from the declaration.
	probeColumns := []string{"state", "address", "uptime"}
	registerDeclarationProbe(t, "zz-catalog-plugin-probe", &rpc.CommandDecl{
		Name:          probePath,
		Shape:         "tab",
		Columns:       probeColumns,
		AddressFields: []string{"address"},
	})

	entries := collectForTest(t)
	probeFound := false
	for _, entry := range entries {
		if entry.Path != probePath {
			continue
		}
		probeFound = true
		if entry.WireMethod != "" {
			t.Errorf("%q publishes wire method %q, and only its plugin registration names it",
				probePath, entry.WireMethod)
		}
		if entry.AnswerShape != "tab" {
			t.Errorf("%q publishes shape %q, and its plugin registration declares tab", probePath, entry.AnswerShape)
		}
		assertSameOrders(t, probePath, [][]string{probeColumns}, entry.ColumnOrders)
		assertSameNames(t, probePath, "address field", []string{"address"}, entry.AddressFields)
		if entry.ShortHelp != probeSummary {
			t.Errorf("%q publishes summary %q, and its node declares %q",
				probePath, entry.ShortHelp, probeSummary)
		}
		break
	}
	if !probeFound {
		t.Fatalf("the catalog names no %q, so the plugin's Registration.Commands did not reach it", probePath)
	}

	const path = "show bgp rpki"
	for _, entry := range entries {
		if entry.Path != path {
			continue
		}
		if entry.AnswerShape != "tab" {
			t.Errorf("%q publishes shape %q, want tab", path, entry.AnswerShape)
		}
		assertSameOrders(t, path, [][]string{{
			"address", "port", "preference", "state", "synced", "version",
			"session-id", "serial", "refresh-interval", "retry-interval",
			"expire-interval",
		}}, entry.ColumnOrders)
		assertSameNames(t, path, "address field", []string{"address"}, entry.AddressFields)
		if entry.ShortHelp == "" {
			t.Errorf("%q publishes no summary", path)
		}
		return
	}
	t.Fatalf("the catalog names no %q", path)
}

// registerDeclarationProbe registers, for the rest of the test, a plugin whose
// only command is decl, and refuses to go on while an in-tree registry
// declares a shape, a column order or address fields for decl's path or an
// ancestor of it. That refusal is what keeps the probe on the plugin route:
// command.DeclaredForCommand answers a path from whichever channel declares
// it, so an in-tree declaration would answer the probe with the plugin route
// broken, as it came to answer `show bgp rpki`.
func registerDeclarationProbe(t *testing.T, name string, decl *rpc.CommandDecl) {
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
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
		Commands:    []rpc.CommandDecl{*decl},
	}); err != nil {
		t.Fatalf("register probe plugin %s: %v", name, err)
	}
}

// VALIDATES: AC-2 at the wiki producer. A plugin's declared pipe override
// (`show bgp rpki | summary`) and a plugin-declared pipe alias both reach the
// published catalog through registry.Registration.Pipes.
// PREVENTS: the website and the wiki listing a plugin's commands without the
// pipe overrides and aliases they answer to.
func TestWikiCatalogReportsAPluginDeclaredAlias(t *testing.T) {
	const rpkiPath = "show bgp rpki"

	foundRPKI := false
	for _, entry := range collectForTest(t) {
		if entry.Path != rpkiPath {
			continue
		}
		foundRPKI = true
		var foundSummary *command.PipeOperationEntry
		for i := range entry.PipeOperations {
			if entry.PipeOperations[i].Name == "summary" {
				foundSummary = &entry.PipeOperations[i]
				break
			}
		}
		if foundSummary == nil {
			t.Fatalf("%q publishes no summary operation", rpkiPath)
		}
		if foundSummary.Source != command.PipeSourceOverride {
			t.Errorf("%q publishes summary with source %q, want %q",
				rpkiPath, foundSummary.Source, command.PipeSourceOverride)
		}
		if foundSummary.Description == "" {
			t.Errorf("%q summary override publishes empty description", rpkiPath)
		}
		if foundSummary.Expansion != "" {
			t.Errorf("%q summary override publishes expansion %q, want empty", rpkiPath, foundSummary.Expansion)
		}
		break
	}
	if !foundRPKI {
		t.Fatalf("the catalog names no %q", rpkiPath)
	}

	const aliasPath = "show zz-catalog-alias fixture"
	snapshot := pluginregistry.Snapshot()
	t.Cleanup(func() { pluginregistry.Restore(snapshot) })
	if err := pluginregistry.Register(pluginregistry.Registration{
		Name:        "zz-catalog-alias-fixture",
		Description: "Plugin pipe alias publication fixture",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
		Commands: []rpc.CommandDecl{{
			Name:      aliasPath,
			ShortHelp: "Fixture command with a declared pipe alias.",
			Shape:     "tab",
			Columns:   []string{"state"},
		}},
		Pipes: []rpc.PipeDecl{{
			Command:     aliasPath,
			Name:        "brief",
			Description: "Show the state column alone",
			Expansion:   "select state",
		}},
	}); err != nil {
		t.Fatalf("register fixture plugin: %v", err)
	}

	collected, err := Collect()
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	for _, entry := range collected {
		if entry.Path != aliasPath {
			continue
		}
		aliases := aliasesOf(&entry)
		if len(aliases) != 1 {
			t.Fatalf("%q publishes %d aliases, want the one the plugin declares", aliasPath, len(aliases))
		}
		alias := aliases[0]
		if alias.Name != "brief" {
			t.Errorf("%q publishes alias %q, want brief", aliasPath, alias.Name)
		}
		if alias.Description == "" || alias.Expansion != "select state" {
			t.Errorf("alias %q publishes description %q and expansion %q; want non-empty description and %q",
				alias.Name, alias.Description, alias.Expansion, "select state")
		}
		return
	}
	t.Fatalf("the catalog names no %q", aliasPath)
}

// TestCatalogArgCarriesBothTexts proves an `args` entry carries the leaf's
// ze:help under `short-help` and its description under `description`, read
// off command.ArgDef, and that the wiki page prints both beside the argument.
//
// The subject is the `logger` leaf of `request log level`
// (internal/plugins/log/yang/ze-log-cmd.yang), which declares both texts, its
// description over two source lines with quotes and full stops in it.
func TestCatalogArgCarriesBothTexts(t *testing.T) {
	const subjectPath = "request log level"
	var subject *Entry
	for _, entry := range collectForTest(t) {
		if entry.Path == subjectPath {
			subject = &entry
			break
		}
	}
	if subject == nil {
		t.Fatalf("%s is not in the catalog", subjectPath)
	}
	var logger *Argument
	for i := range subject.Args {
		if subject.Args[i].Name == "logger" {
			logger = &subject.Args[i]
		}
	}
	if logger == nil {
		t.Fatalf("%s publishes no logger argument: %+v", subjectPath, subject.Args)
	}
	if logger.ShortHelp != "Logger/subsystem name" {
		t.Errorf("short-help = %q, want the leaf's ze:help", logger.ShortHelp)
	}
	if !strings.HasPrefix(logger.Description, "The name of a registered logger, as 'show log levels' lists it.") {
		t.Errorf("description = %q, want the leaf's description", logger.Description)
	}

	rendered, err := Render([]Entry{*subject})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	page := string(rendered)
	if !strings.Contains(page, "| Name | Type | Required | Values | Summary | Description |") {
		t.Errorf("the wiki argument table names no Summary and Description column:\n%s", page)
	}
	// The wiki leaves ordinary prose punctuation unescaped and joins the description's lines.
	if !strings.Contains(page, `| Logger/subsystem name | The name of a registered logger, as 'show log levels' lists it. A name no logger registered is refused. |`) {
		t.Errorf("the wiki argument row carries neither text:\n%s", page)
	}
}

// TestCatalogListsTheOneOfMembersNotTheWrapper proves the catalog's
// subcommands for a command with a `ze:modifier "one-of"` child name the
// group's members, the words the operator types, and never the group itself.
//
// The subject is `send bgp flowspec`, whose `action` container is a one-of
// over `community`, `rate-limit` and the other actions
// (internal/component/bgp/plugins/cmd/announce/yang/ze-cli-announce-cmd.yang).
// Help and completion already list the members; the catalog read every child
// name, so it published `action`, a word the handler rejects.
func TestCatalogListsTheOneOfMembersNotTheWrapper(t *testing.T) {
	var subject *Entry
	var flowspecPaths []string
	for _, entry := range collectForTest(t) {
		if strings.Contains(entry.Path, "flowspec") {
			flowspecPaths = append(flowspecPaths, entry.Path)
		}
		if entry.Path == "send bgp flowspec" {
			subject = &entry
			break
		}
	}
	if subject == nil {
		t.Fatalf("send bgp flowspec is not in the catalog; flowspec paths: %v", flowspecPaths)
	}
	if slices.Contains(subject.Subcommands, "action") {
		t.Errorf("subcommands name the one-of wrapper action: %v", subject.Subcommands)
	}
	for _, member := range []string{"community", "rate-limit"} {
		if !slices.Contains(subject.Subcommands, member) {
			t.Errorf("subcommands omit the one-of member %q: %v", member, subject.Subcommands)
		}
	}
}

// TestCollectLabelsLocalByKind proves the catalog labels a command by its
// registrations (G3): a path a daemon RPC serves under its YANG node and that
// also holds a local handler (local data, or a local command the daemon
// serves) shows both routes, never the daemon's alone, and a path with no
// local handler shows the daemon route only. The paths are read from the
// local command registry, so the test names no command; it requires at least
// one two-route command, so an empty registry cannot pass it.
func TestCollectLabelsLocalByKind(t *testing.T) {
	bothRoutes := 0
	for _, entry := range collectForTest(t) {
		if entry.WireMethod == "" {
			continue // no daemon route: labeled by the local registry alone
		}
		hasLocalRoute := strings.HasSuffix(entry.Mode, ", "+modeOffline)
		if command.HasLocal(entry.Path) || mainPackageLocal(entry.Path) {
			bothRoutes++
			if !hasLocalRoute {
				t.Errorf("%q: daemon RPC %s and a local handler, labeled %q: the local route is missing",
					entry.Path, entry.WireMethod, entry.Mode)
			}
			continue
		}
		if hasLocalRoute {
			t.Errorf("%q: labeled %q, but no local handler serves it", entry.Path, entry.Mode)
		}
	}
	if bothRoutes == 0 {
		t.Fatal("no catalog command holds both a daemon RPC and a local handler: the check proved nothing")
	}
}

// mainPackageLocal answers whether path is one of cmd/ze's main-package local
// handlers, which this package declares because it cannot import them.
func mainPackageLocal(path string) bool {
	locals := mainPackageLocals()
	for index := range locals {
		if locals[index].Path == path {
			return true
		}
	}
	return false
}

// aliasesOf answers the alias entries of a catalog row's pipe-operations list.
func aliasesOf(entry *Entry) []command.PipeOperationEntry {
	var aliases []command.PipeOperationEntry
	for _, operation := range entry.PipeOperations {
		if operation.Source == command.PipeSourceAlias {
			aliases = append(aliases, operation)
		}
	}
	return aliases
}

// VALIDATES: Collect omits commands under ze:hidden schema paths while keeping
// public fleet commands, matching internal/plugins/help/help_command.go.
// PREVENTS: doc-drift between the wiki catalog producer and live `ze help command`.
func TestCollectOmitsHiddenSchemaCommands(t *testing.T) {
	var sawPublic bool
	for _, entry := range collectForTest(t) {
		if strings.HasPrefix(entry.Path, "show fleet source ") {
			t.Errorf("hidden schema command %q must not appear in the wiki catalog", entry.Path)
		}
		if entry.Path == "show fleet sample latest" {
			sawPublic = true
		}
	}
	if !sawPublic {
		t.Fatal("public command \"show fleet sample latest\" is missing from the catalog")
	}
}
