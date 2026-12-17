// Design: website/AI.md -- every field the live catalog publishes reaches a reader
package site

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/textbuf"
	clicatalog "github.com/ze-software/ze/internal/le/cli/catalog"
	docyangcontract "github.com/ze-software/ze/internal/le/doc/yangcontract"
)

// enrichedCommandCatalog is one command carrying every field the live catalog
// publishes, so one render exercises every branch a command surface can take.
//
// The values are realistic rather than arbitrary: `usage` is what
// command.UsageLine writes for the `grammar` beside it, so the test can state
// where each grammar token reaches a reader.
const enrichedCommandCatalog = `[{
 "path": "show test",
 "short-help": "Show the rows of the test table.",
 "description": "Each row is one entry of the test table, in the order the table holds them.",
 "mode": "read-only",
 "wire-method": "ze-test:rows",
 "backend": ["kernel", "vpp"],
 "task-support": "required",
 "args": [
  {"name": "family", "type": "enum", "values": ["ipv4", "ipv6"], "mandatory": true,
   "short-help": "The address family to show", "description": "Rows of the other family are left out."},
  {"name": "level", "type": "string"}
 ],
 "usage": "show test <ipv4|ipv6> [detail <level>]",
 "grammar": [
  {"text": "show", "kind": "keyword"},
  {"text": "test", "kind": "keyword"},
  {"text": "family", "values": ["ipv4", "ipv6"], "kind": "value"},
  {"text": "detail", "group": [{"text": "level", "kind": "value"}], "kind": "group"}
 ],
 "pipe-operations": [
  {"name": "match", "source": "generic", "argument": "text", "available": "with-rows", "class": "data",
   "overridable": true, "local-only": true, "description": "Keep the rows holding this text"},
  {"name": "limit", "source": "command", "argument": "text", "keys": ["name", "type"], "available": "always",
   "description": "Narrow by key"},
  {"name": "peer", "source": "command", "argument": "text", "available": "always",
   "description": "Filter by peer"},
  {"name": "brief", "source": "alias", "argument": "none", "available": "always",
   "description": "The aggregate fields", "expansion": "select router-id"},
  {"name": "extensive", "source": "provider", "protocol": "bgp", "argument": "none", "available": "always",
   "description": "Every path attribute of each route"}
 ],
 "answer-shape": "tab",
 "address-fields": ["target"],
 "column-orders": [["peer", "state"], ["prefix", "next-hop"]],
 "failures": [
  {"message": "no active refresh worker for target", "fix": "ze show bgp rib status"},
  {"message": "selected output dispatcher failed fatally",
   "why": "The dispatcher stopped deciding output for every destination.",
   "fix": "ze request plugin restart bgp-rib"}
 ],
 "examples": [
  {"command": "show test ipv4 | brief", "summary": "Show a compact IPv4 test overview."}
 ],
 "subcommands": ["neighbor", "status"]
}]`

// catalogFieldRendering states where a reader meets one published catalog field.
//
// Reason says why the field is presented that way, and it is owed for every
// field: a surface that carries nothing has to say what carries it instead.
// Reference and Detail hold the words the surface publishes, and each one is
// asserted against BOTH that surface's page and its Markdown mirror, so a
// mirror that drops a fact the page shows is a failure. LLMS holds the words
// asserted against llms.txt when the field is also published there.
type catalogFieldRendering struct {
	Reason    string
	Reference []string
	Detail    []string
	LLMS      []string
}

// catalogFieldRenderings is the disposition of every field the live catalog
// publishes. A field the producer adds and this table does not name fails
// TestEveryPublishedCatalogFieldReachesAReader by that name.
var catalogFieldRenderings = map[string]catalogFieldRendering{
	"path": {
		Reason:    "the registry path is the command's identity and the anchor each surface is keyed on.",
		Reference: []string{"show test"},
		Detail:    []string{"show test"},
	},
	"short-help": {
		Reason:    "the description is what the command model says the command does.",
		Reference: []string{"Show the rows of the test table."},
		Detail:    []string{"Show the rows of the test table."},
	},
	"description": {
		Reason: "the long form is what the command's own page explains, and it is the half a " +
			"list row has no space for. The CLI reference is a table an operator scans, so " +
			"the long form is published on the detail page alone.",
		Detail: []string{"Each row is one entry of the test table"},
	},
	"mode": {
		Reason:    "the mode says whether an operator needs a running daemon.",
		Reference: []string{"Read-only"},
		Detail:    []string{"Read-only"},
	},
	"wire-method": {
		Reason: "the wire method is the name the dispatcher answers to. It serves a tool author " +
			"rather than an operator scanning 395 rows, so it is published on the detail page only.",
		Detail: []string{"ze-test:rows"},
	},
	"backend": {
		Reason:    "the backends say which data plane implements the command.",
		Reference: []string{"kernel"},
		Detail:    []string{"kernel"},
	},
	"task-support": {
		Reason:    "task support says whether the MCP server answers this command with a task handle.",
		Reference: []string{"required", "task handle"},
		Detail:    []string{"required", "task handle"},
	},
	"args.name": {
		Reason:    "an argument's name is what the operator supplies a value for.",
		Reference: []string{"family"},
		Detail:    []string{"family"},
	},
	"args.type": {
		Reason:    "the type says what shape of value the argument takes.",
		Reference: []string{"enum"},
		Detail:    []string{"enum"},
	},
	"args.values": {
		Reason: "the enumerated set is what the argument accepts. Without it a reader has to " +
			"guess what an argument of type enum takes.",
		Reference: []string{"one of", "ipv4"},
		Detail:    []string{"Values", "ipv4"},
	},
	"args.mandatory": {
		Reason:    "a reader who cannot see that an argument is owed will type the command without it.",
		Reference: []string{"required: yes"},
		Detail:    []string{"Required", "yes"},
	},
	"args.short-help": {
		Reason:    "the summary is the one line that says what the argument is for.",
		Reference: []string{"The address family to show"},
		Detail:    []string{"Summary", "The address family to show"},
	},
	"args.description": {
		Reason:    "the explanation is what the leaf's author wrote for a reader who needs more than the summary.",
		Reference: []string{"Rows of the other family are left out."},
		Detail:    []string{"Description", "Rows of the other family are left out."},
	},
	"usage": {
		Reason:    "the usage line is the invocation form an operator types.",
		Reference: []string{"[detail <level>]"},
		Detail:    []string{"[detail <level>]"},
	},
	"grammar.text": {
		Reason: "grammar is the usage line as a token list, for a machine reader that must not " +
			"parse brackets out of a string. A person reads the line itself, which " +
			"command.UsageLine writes from these same tokens, so each token's text reaches " +
			"the reader there and a second rendering would state one fact twice.",
		Reference: []string{"show test"},
		Detail:    []string{"show test"},
	},
	"grammar.values": {
		Reason:    "a token's closed set reaches the reader inside the usage line the tokens produce.",
		Reference: []string{"ipv4"},
		Detail:    []string{"ipv4"},
	},
	"grammar.group": {
		Reason:    "a group's members reach the reader as one bracketed unit of the usage line.",
		Reference: []string{"[detail <level>]"},
		Detail:    []string{"[detail <level>]"},
	},
	"grammar.kind": {
		Reason: "the kind reaches the reader as the punctuation of the usage line: a value in " +
			"angle brackets, an optional group in square ones.",
		Reference: []string{"<ipv4"},
		Detail:    []string{"<ipv4"},
	},
	"pipe-operations.name": {
		Reason:    "a pipe operation is a word this command answers to after a bar.",
		Reference: []string{"match", "limit", "peer", "brief"},
		Detail:    []string{"match", "limit", "peer", "brief"},
	},
	"pipe-operations.source": {
		Reason: "the source decides which list publishes the entry: the command's own pipes, " +
			"its aliases, the operations its protocol providers add, or the operators grouped " +
			"by availability. An override is published in both the first and the last, because " +
			"both facts are true of it.",
		Reference: []string{"Protocol pipes"},
		Detail:    []string{"Command pipes", "Pipe aliases", "Protocol pipes"},
	},
	"pipe-operations.argument": {
		Reason:    "an operation that takes a value is written with the placeholder the operator fills.",
		Reference: []string{"<value>"},
		Detail:    []string{"<value>"},
	},
	"pipe-operations.keys": {
		Reason:    "the keys name the YANG selector keys a keyed command pipe accepts before the value.",
		Reference: []string{"limit <name|type> <value>"},
		Detail:    []string{"limit <name|type> <value>"},
	},
	"pipe-operations.available": {
		Reason:    "availability says what an answer must hold before the operator applies.",
		Reference: []string{"With rows"},
		Detail:    []string{"on its rows"},
	},
	"pipe-operations.class": {
		Reason: "the class groups the operators for a reader learning the set. It belongs to the " +
			"operator rather than to the command, so it is published once, in the CLI " +
			"reference's operator table, rather than on each of 395 detail pages.",
		Reference: []string{"Row data"},
	},
	"pipe-operations.overridable": {
		Reason: "whether a command may run its own operation under the generic's name belongs to " +
			"the operator, so it is published once, in the CLI reference's operator table.",
		Reference: []string{docyangcontract.OperatorOverridableNote},
	},
	"pipe-operations.local-only": {
		Reason:    "a local-only operator is refused in a daemon-expanded chain.",
		Reference: []string{"Local process only"},
		Detail:    []string{"local process only"},
	},
	"pipe-operations.description": {
		Reason: "an operator's description belongs to the operator and is published once beside " +
			"its class, in the CLI reference's operator table; a command pipe's and an alias's " +
			"say what that command's operation answers, beside it.",
		Reference: []string{"Keep the rows holding this text", "Filter by peer", "The aggregate fields"},
		Detail:    []string{"Filter by peer", "The aggregate fields"},
	},
	"pipe-operations.expansion": {
		Reason:    "the expansion is the chain the alias stands for.",
		Reference: []string{"select router-id"},
		Detail:    []string{"select router-id"},
	},
	"pipe-operations.protocol": {
		Reason: "a protocol provider's operation is reached only on a line that selects its " +
			"protocol, so every surface names the protocol beside the operation, or a reader " +
			"would type it on a line that refuses it.",
		Reference: []string{"extensive (protocol bgp)", "Every path attribute of each route"},
		Detail:    []string{"extensive (protocol bgp)", "Every path attribute of each route"},
		LLMS:      []string{"protocol-pipes bgp:extensive"},
	},
	"answer-shape": {
		Reason:    "the declared shape is what decides which operators are always available.",
		Reference: []string{"tab"},
		Detail:    []string{"tab"},
	},
	"address-fields": {
		Reason:    "the address fields are what `resolve` and `origin` act on.",
		Reference: []string{"target"},
		Detail:    []string{"target"},
	},
	"column-orders": {
		Reason: "the column order is what `| table` prints and what `| json` deliberately " +
			"ignores, so a reader comparing the two renderings has to be told it rather " +
			"than left to infer it from one of them. One record shape per order is " +
			"published, because a command answering an outer record and a list of rows " +
			"declares two and a flattened list would state neither.",
		Reference: []string{"peer, state; prefix, next-hop"},
		Detail:    []string{"peer, state; prefix, next-hop"},
	},
	"failures.message": {
		Reason:    "the failure message is what the operator sees when the command refuses or fails.",
		Reference: []string{"no active refresh worker for target", "selected output dispatcher failed fatally"},
		Detail:    []string{"no active refresh worker for target", "selected output dispatcher failed fatally"},
		LLMS:      []string{"no active refresh worker for target", "selected output dispatcher failed fatally"},
	},
	"failures.why": {
		Reason:    "the optional why explains why the declared failure happens or matters.",
		Reference: []string{"The dispatcher stopped deciding output for every destination."},
		Detail:    []string{"The dispatcher stopped deciding output for every destination."},
		LLMS:      []string{"The dispatcher stopped deciding output for every destination."},
	},
	"failures.fix": {
		Reason:    "the fix names the exact corrective command or action for the declared failure.",
		Reference: []string{"ze show bgp rib status", "ze request plugin restart bgp-rib"},
		Detail:    []string{"ze show bgp rib status", "ze request plugin restart bgp-rib"},
		LLMS:      []string{"ze show bgp rib status", "ze request plugin restart bgp-rib"},
	},
	"examples.command": {
		Reason:    "the example command shows an operator a canonical invocation they can run directly.",
		Reference: []string{"show test ipv4 | brief"},
		Detail:    []string{"show test ipv4 | brief"},
		LLMS:      []string{"show test ipv4 | brief"},
	},
	"examples.summary": {
		Reason:    "the example summary explains what the canonical example invocation shows or does.",
		Reference: []string{"Show a compact IPv4 test overview."},
		Detail:    []string{"Show a compact IPv4 test overview."},
		LLMS:      []string{"Show a compact IPv4 test overview."},
	},
	"subcommands": {
		Reason:    "the subcommands say what an operator can type after this command.",
		Reference: []string{"neighbor"},
		Detail:    []string{"neighbor"},
	},
}

// VALIDATES: every field the live command catalog publishes reaches a reader on
// both command surfaces, in the page and in its Markdown mirror.
//
// The field list is READ FROM THE PRODUCER'S SOURCE rather than listed here, so
// a field added to `internal/plugins/help/help_command.go` fails this test on the day it is
// added rather than being decoded into nothing and dropped in silence. That is
// how the site came to publish neither `backend`, `task-support`, `subcommands`
// nor an argument's enumerated `values`: the model never named them, and no
// check compared the model against what the catalog carries.
func TestEveryPublishedCatalogFieldReachesAReader(t *testing.T) {
	published := publishedCatalogFields(t)
	for _, field := range published {
		if _, stated := catalogFieldRenderings[field]; !stated {
			t.Errorf("the live catalog publishes %q and no surface states what it does with it: "+
				"render it, then add its row to catalogFieldRenderings", field)
		}
	}
	for field := range catalogFieldRenderings {
		if !slices.Contains(published, field) {
			t.Errorf("catalogFieldRenderings states %q, which the live catalog no longer publishes", field)
		}
	}
	if t.Failed() {
		return
	}

	reference, referenceMirror, detail, detailMirror, llmsText := renderEnrichedCommandSurfaces(t)
	for _, field := range published {
		rendering := catalogFieldRenderings[field]
		if rendering.Reason == "" {
			t.Errorf("%q states no reason for the way it is presented", field)
		}
		if len(rendering.Reference) == 0 && len(rendering.Detail) == 0 {
			t.Errorf("%q reaches no reader on either command surface", field)
			continue
		}
		assertEvidence(t, field, "the CLI reference", rendering.Reference, reference)
		assertEvidence(t, field, "the CLI reference mirror", rendering.Reference, referenceMirror)
		assertEvidence(t, field, "the detail page", rendering.Detail, detail)
		assertEvidence(t, field, "the detail mirror", rendering.Detail, detailMirror)
		assertEvidence(t, field, "llms.txt", rendering.LLMS, llmsText)
	}
	if got := pipeDisplayName(catalogPipe{Name: "limit", Argument: "text", Keys: []string{"peer"}}); got != "limit peer <value>" {
		t.Errorf("single-key pipeDisplayName = %q, want %q", got, "limit peer <value>")
	}
	if got := pipeDisplayName(catalogPipe{Name: "limit", Argument: "text", Keys: []string{"name", "type"}}); got != "limit <name|type> <value>" {
		t.Errorf("multi-key pipeDisplayName = %q, want %q", got, "limit <name|type> <value>")
	}
	if got := pipeDisplayName(catalogPipe{Name: "extensive", Argument: pipeArgumentNone}); got != "extensive" {
		t.Errorf("no-arg pipeDisplayName = %q, want %q", got, "extensive")
	}
}

// VALIDATES: a protocol provider's operation reaches the command surfaces only
// with the protocol a line selects to reach it, and no other entry carries one.
// PREVENTS: an operation published with no way to reach it, or a protocol the
// surfaces drop in silence because only provider entries render it.
func TestAProviderPipeIsPublishedOnlyWithItsProtocol(t *testing.T) {
	for _, refused := range []struct {
		name, operation, want string
	}{
		{
			name: "provider entry without a protocol",
			operation: `{"name": "extensive", "source": "provider", "argument": "none", "available": "always",
			 "description": "Every path attribute"}`,
			want: `provider pipe operation "extensive" names no protocol`,
		},
		{
			name: "command entry with a protocol",
			operation: `{"name": "peer", "source": "command", "protocol": "bgp", "argument": "text",
			 "available": "always", "description": "Filter by peer"}`,
			want: `pipe operation "peer" of source "command" names the protocol "bgp"`,
		},
	} {
		t.Run(refused.name, func(t *testing.T) {
			paths := commandSurfacePaths(t)
			writeCatalog(t, paths.Output, `[{"path": "show test", "mode": "read-only", "pipe-operations": [`+
				refused.operation+`]}]`)
			_, err := loadCommandCatalog(paths.Output)
			if err == nil {
				t.Fatalf("the catalog loaded, and it must refuse: %s", refused.want)
			}
			if !strings.Contains(err.Error(), refused.want) {
				t.Fatalf("the refusal reads %q, and it must say %q", err, refused.want)
			}
		})
	}
}

// assertEvidence reports each word one surface owes and does not carry.
func assertEvidence(t *testing.T, field, surface string, evidence []string, text string) {
	t.Helper()
	for _, want := range evidence {
		if !strings.Contains(text, want) {
			t.Errorf("%s does not carry %q, which is how a reader meets %q", surface, want, field)
		}
	}
}

// renderEnrichedCommandSurfaces publishes both command surfaces and the
// llms.txt command section from the enriched catalog and answers what a reader
// sees on each: the visible text of the page and the rendered Markdown mirror
// beside it.
func renderEnrichedCommandSurfaces(t *testing.T) (reference, referenceMirror, detail, detailMirror, llmsText string) {
	t.Helper()
	paths := commandSurfacePaths(t)
	writeCatalog(t, paths.Output, enrichedCommandCatalog)
	writeEquivalentMapping(t, paths.Output)

	if _, err := renderCLIReference(paths); err != nil {
		t.Fatal(err)
	}
	if _, err := renderCommandEquivalents(paths); err != nil {
		t.Fatal(err)
	}
	commands, err := loadCommandCatalog(paths.Output)
	if err != nil {
		t.Fatal(err)
	}
	var llms textbuf.Buffer
	writeLLMSCommands(&llms, &llmsInputs{Commands: commands})
	detailDirectory := equivalentsDirectory + "/" + commandSlug("show test") + "/"
	return visibleText(mainContent(t, readArtifact(t, paths.Output, cliReferenceDest))),
		markdownVisibleText(t, readArtifact(t, paths.Output, strings.TrimSuffix(cliReferenceDest, pageIndexFile)+pageMirrorFile)),
		visibleText(mainContent(t, readArtifact(t, paths.Output, detailDirectory+pageIndexFile))),
		markdownVisibleText(t, readArtifact(t, paths.Output, detailDirectory+pageMirrorFile)),
		markdownVisibleText(t, llms.String())
}

// vendorOnlyMapping is the smallest vendor map the detail page renders against:
// one vendor and no curated intent, so the page states what Ze itself says
// about the command and nothing else.
//
// It is what every caller of writeEquivalentMapping needs, so the map is stated
// once here rather than passed in. Two callers declared the same bytes under two
// names until 2026-09-02.
const vendorOnlyMapping = `{"schema-version": 1,
 "vendors": {"vyos": {"label": "VyOS", "short-label": "VyOS"}}, "entries": []}`

// writeEquivalentMapping replaces the curated vendor map of one artifact with
// the vendor-only map above.
func writeEquivalentMapping(t *testing.T, output string) {
	t.Helper()
	path := filepath.Join(output, filepath.FromSlash(equivalentsFile))
	if err := os.WriteFile(path, []byte(vendorOnlyMapping), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The files that between them spell the published catalog: the producer, and
// the files of the package that own the grammar token, pipe operation entry,
// and declared failure types it embeds.
var catalogProducerFiles = []string{
	"internal/plugins/help/help_command.go",
	"internal/component/command/usage.go",
	"internal/component/command/pipe_operations.go",
	"internal/component/command/failure.go",
	"internal/component/command/example.go",
}

// publishedCatalogFields answers every JSON field the live command catalog
// publishes, as dotted paths such as `args.values`.
//
// The shape is read from the producer's SOURCE so an unexported field type
// still participates in the census. Reading the source makes the answer
// follow the producer instead of a copy somebody remembered to update.
func publishedCatalogFields(t *testing.T) []string {
	t.Helper()
	root := repositoryRoot(t)
	structures := make(map[string]*ast.StructType, 16)
	for _, file := range catalogProducerFiles {
		collectStructures(t, filepath.Join(root, filepath.FromSlash(file)), structures)
	}
	entry, found := structures["commandEntry"]
	if !found {
		t.Fatalf("internal/plugins/help/help_command.go declares no commandEntry: the catalog's shape moved, "+
			"and %v is where this test looks for it", catalogProducerFiles)
	}
	var fields []string
	appendFieldPaths(t, structures, entry, "", []string{"commandEntry"}, &fields)
	return fields
}

// collectStructures reads one file and indexes every struct type it declares.
func collectStructures(t *testing.T, path string, structures map[string]*ast.StructType) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatalf("read the catalog producer %s: %v", path, err)
	}
	ast.Inspect(file, func(node ast.Node) bool {
		declaration, isType := node.(*ast.TypeSpec)
		if !isType {
			return true
		}
		if structure, isStruct := declaration.Type.(*ast.StructType); isStruct {
			structures[declaration.Name.Name] = structure
		}
		return true
	})
}

// appendFieldPaths walks one struct and records the JSON path of every field.
//
// A field whose type is another struct of the catalog contributes its own
// fields under a dotted prefix. The recursion is bounded by `seen`, which holds
// the types on the path: UsageToken carries a slice of itself, so a group token
// is recorded as one leaf rather than descended into forever.
func appendFieldPaths(
	t *testing.T, structures map[string]*ast.StructType,
	structure *ast.StructType, prefix string, seen []string, fields *[]string,
) {
	t.Helper()
	for _, field := range structure.Fields.List {
		name := jsonFieldName(t, field)
		if name == "" {
			continue
		}
		path := prefix + name
		nested, isNested := structures[elementTypeName(field.Type)]
		if !isNested || slices.Contains(seen, elementTypeName(field.Type)) {
			*fields = append(*fields, path)
			continue
		}
		appendFieldPaths(t, structures, nested, path+".",
			append(seen, elementTypeName(field.Type)), fields)
	}
}

// jsonFieldName answers the key one field publishes, and "" for a field the
// catalog does not carry.
func jsonFieldName(t *testing.T, field *ast.Field) string {
	t.Helper()
	if field.Tag == nil {
		return ""
	}
	literal, err := strconv.Unquote(field.Tag.Value)
	if err != nil {
		t.Fatalf("read a struct tag of the catalog producer: %v", err)
	}
	name, _, _ := strings.Cut(reflect.StructTag(literal).Get("json"), ",")
	if name == "-" {
		return ""
	}
	return name
}

// elementTypeName answers the name of one field's type, looking through a slice
// and through the package qualifier of an imported type.
func elementTypeName(expression ast.Expr) string {
	switch typed := expression.(type) {
	case *ast.ArrayType:
		return elementTypeName(typed.Elt)
	case *ast.StarExpr:
		return elementTypeName(typed.X)
	case *ast.SelectorExpr:
		return typed.Sel.Name
	case *ast.Ident:
		return typed.Name
	default:
		return ""
	}
}

// VALIDATES: Choice C-1(a). data/hidden-command-failures.json feeds a
// collapsible "<details>" section at the bottom of the CLI reference page and
// its Markdown mirror, omitted completely when empty, with HTML/Markdown
// escaping and without adding hidden commands to operator rows.
// PREVENTS: hidden commands leaking into operator tables or raw characters
// breaking rendered HTML or Markdown tables.
func TestCLIReferenceHiddenCommandFailuresSection(t *testing.T) {
	t.Run("omitted when empty", func(t *testing.T) {
		paths := commandSurfacePaths(t)
		writeArtifactFile(t, paths.Output, hiddenCommandFailuresFile, "[]\n")
		if _, err := renderCLIReference(paths); err != nil {
			t.Fatal(err)
		}
		page := readArtifact(t, paths.Output, cliReferenceDest)
		mirror := readArtifact(t, paths.Output, strings.TrimSuffix(cliReferenceDest, pageIndexFile)+pageMirrorFile)
		if strings.Contains(page, "cli-hidden-failures") || strings.Contains(page, "Hidden commands with declared failures") {
			t.Errorf("CLI reference rendered hidden-command section when data file was empty")
		}
		if strings.Contains(mirror, "Hidden commands with declared failures") {
			t.Errorf("CLI reference mirror rendered hidden-command section when data file was empty")
		}
	})

	t.Run("renders collapsible section and escapes text", func(t *testing.T) {
		paths := commandSurfacePaths(t)
		commands, err := loadCommandCatalog(paths.Output)
		if err != nil {
			t.Fatal(err)
		}
		writeArtifactFile(t, paths.Output, hiddenCommandFailuresFile, `[{
			"path": "request bgp rib refresh-selected",
			"owner": "bgp-rib",
			"short-help": "Refresh <selected> & active routes",
			"failures": [
				{
					"message": "worker <missing> | stalled & blocked",
					"why": "Dispatcher *stopped* deciding output; no retry.",
					"fix": "ze show bgp rib status | count"
				}
			]
		}]`)
		if _, err := renderCLIReference(paths); err != nil {
			t.Fatal(err)
		}
		page := readArtifact(t, paths.Output, cliReferenceDest)
		mirror := readArtifact(t, paths.Output, strings.TrimSuffix(cliReferenceDest, pageIndexFile)+pageMirrorFile)

		if !strings.Contains(page, `<section class="cli-hidden-failures"`) {
			t.Fatalf("CLI reference missing hidden-command section")
		}
		if !strings.Contains(page, "<details>\n<summary id=\"cli-hidden-failures-title\">Hidden commands with declared failures <span>1</span></summary>") {
			t.Errorf("CLI reference hidden-command section is not a closed collapsible <details>")
		}
		if strings.Contains(page, "worker <missing>") {
			t.Errorf("CLI reference left unescaped HTML in hidden failure message")
		}
		for _, want := range []string{
			"<code>request bgp rib refresh-selected</code>",
			"<code>bgp-rib</code>",
			"Refresh &lt;selected&gt; &amp; active routes",
			"worker &lt;missing&gt; | stalled &amp; blocked",
			"Dispatcher *stopped* deciding output; no retry.",
			"fix: <code>ze show bgp rib status | count</code>",
		} {
			if !strings.Contains(page, want) {
				t.Errorf("CLI reference HTML missing %q", want)
			}
		}
		if rows := len(publishedRow.FindAllString(page, -1)); rows != len(commands) {
			t.Errorf("operator command rows = %d, want %d (hidden command must not get a cmd- row)", rows, len(commands))
		}

		if !strings.Contains(mirror, "## Hidden commands with declared failures\n") {
			t.Fatalf("CLI reference mirror missing hidden-command heading")
		}
		mirrorText := markdownVisibleText(t, mirror)
		for _, want := range []string{
			"request bgp rib refresh-selected",
			"bgp-rib",
			"Refresh <selected> & active routes",
			"worker <missing> | stalled & blocked",
			"Dispatcher *stopped* deciding output; no retry.",
			"ze show bgp rib status | count",
		} {
			if !strings.Contains(mirrorText, want) {
				t.Errorf("CLI reference mirror visible text missing %q", want)
			}
		}
	})

	t.Run("refuses incomplete hidden entry", func(t *testing.T) {
		paths := commandSurfacePaths(t)
		writeArtifactFile(t, paths.Output, hiddenCommandFailuresFile, `[{
			"path": "request bgp rib refresh-selected",
			"owner": "bgp-rib",
			"failures": [{"message": "broken"}]
		}]`)
		if _, err := renderCLIReference(paths); err == nil {
			t.Fatal("renderCLIReference accepted a hidden command failure with no fix")
		}
	})
}

// VALIDATES: publishHiddenCommandFailures writes data/hidden-command-failures.json
// as a registered named artifact and round-trips through loadHiddenCommandFailures.
// PREVENTS: a build omitting the file or publishing invalid JSON when empty.
func TestPublishHiddenCommandFailuresWritesNamedArtifact(t *testing.T) {
	if !slices.Contains(namedArtifacts, hiddenCommandFailuresFile) {
		t.Fatalf("%s is not listed in namedArtifacts", hiddenCommandFailuresFile)
	}
	previous := liveHiddenCommandFailures
	t.Cleanup(func() { liveHiddenCommandFailures = previous })

	t.Run("empty list writes non-empty JSON array", func(t *testing.T) {
		liveHiddenCommandFailures = func() ([]clicatalog.HiddenFailureEntry, error) { return nil, nil }
		output := t.TempDir()
		if err := publishHiddenCommandFailures(Paths{Output: output}); err != nil {
			t.Fatal(err)
		}
		if got := readArtifact(t, output, hiddenCommandFailuresFile); got != "[]\n" {
			t.Fatalf("empty hidden failures file = %q, want %q", got, "[]\n")
		}
		if missing := checkNamedArtifacts(output); slices.Contains(missing, hiddenCommandFailuresFile) {
			t.Fatalf("checkNamedArtifacts reported %s missing", hiddenCommandFailuresFile)
		}
	})

	t.Run("populated list round-trips", func(t *testing.T) {
		liveHiddenCommandFailures = func() ([]clicatalog.HiddenFailureEntry, error) {
			return []clicatalog.HiddenFailureEntry{{
				Path:      "request bgp rib refresh-selected",
				Owner:     "bgp-rib",
				ShortHelp: "Refresh selected routes",
				Failures: []command.CommandFailure{{
					Message: "dispatcher failed fatally",
					Why:     "No destination can settle.",
					Fix:     "ze request plugin restart bgp-rib",
				}},
			}}, nil
		}
		output := t.TempDir()
		if err := publishHiddenCommandFailures(Paths{Output: output}); err != nil {
			t.Fatal(err)
		}
		loaded, err := loadHiddenCommandFailures(output)
		if err != nil {
			t.Fatal(err)
		}
		if len(loaded) != 1 || loaded[0].Path != "request bgp rib refresh-selected" ||
			loaded[0].Owner != "bgp-rib" || len(loaded[0].Failures) != 1 ||
			loaded[0].Failures[0].Fix != "ze request plugin restart bgp-rib" {
			t.Fatalf("unexpected round-tripped hidden failures: %+v", loaded)
		}
	})
}

// VALIDATES: writeAtomicFile and publishHiddenCommandFailures publish named
// files via atomic rename without leaving staging temp files behind, and leave
// an existing target untouched when replacement fails.
// PREVENTS: partial writes reaching readers or leftover .tmp-* files leaking
// into the published site artifact.
func TestWriteAtomicFilePublishesCleanlyAndPreservesTargetOnFailure(t *testing.T) {
	t.Run("replaces file cleanly with requested mode and no temp leftovers", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "published.json")
		if err := writeAtomicFile(target, []byte("initial\n"), 0o600); err != nil {
			t.Fatalf("initial writeAtomicFile: %v", err)
		}
		if err := writeAtomicFile(target, []byte("updated\n"), 0o644); err != nil {
			t.Fatalf("replacement writeAtomicFile: %v", err)
		}
		got, err := os.ReadFile(target)
		if err != nil {
			t.Fatalf("read target: %v", err)
		}
		if string(got) != "updated\n" {
			t.Fatalf("target content = %q, want %q", string(got), "updated\n")
		}
		info, err := os.Stat(target)
		if err != nil {
			t.Fatalf("stat target: %v", err)
		}
		if info.Mode().Perm() != 0o644 {
			t.Fatalf("target mode = %o, want 644", info.Mode().Perm())
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read dir: %v", err)
		}
		if len(entries) != 1 {
			t.Fatalf("directory entries = %d, want only target file (no leftover temp files)", len(entries))
		}
		if entries[0].Name() != "published.json" {
			t.Fatalf("directory entry = %q, want published.json", entries[0].Name())
		}
	})

	t.Run("preserves target directory and cleans up temp file when rename fails", func(t *testing.T) {
		dir := t.TempDir()
		targetDir := filepath.Join(dir, "blocked-target")
		if err := os.Mkdir(targetDir, 0o755); err != nil {
			t.Fatalf("mkdir targetDir: %v", err)
		}
		sentinel := filepath.Join(targetDir, "keep.txt")
		if err := os.WriteFile(sentinel, []byte("untouched\n"), 0o600); err != nil {
			t.Fatalf("write sentinel: %v", err)
		}
		if err := writeAtomicFile(targetDir, []byte("replacement\n"), 0o644); err == nil {
			t.Fatal("writeAtomicFile succeeded over an existing directory; expected error")
		}
		got, err := os.ReadFile(sentinel)
		if err != nil {
			t.Fatalf("read sentinel after failed replace: %v", err)
		}
		if string(got) != "untouched\n" {
			t.Fatalf("sentinel content = %q, want untouched", string(got))
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read dir: %v", err)
		}
		if len(entries) != 1 {
			t.Fatalf("directory entries after failed replace = %d, want 1 (staging temp file leaked)", len(entries))
		}
		if entries[0].Name() != "blocked-target" {
			t.Fatalf("remaining entry = %q, want blocked-target", entries[0].Name())
		}
	})

	t.Run("publishHiddenCommandFailures leaves no temp files and preserves target on failure", func(t *testing.T) {
		previous := liveHiddenCommandFailures
		t.Cleanup(func() { liveHiddenCommandFailures = previous })
		liveHiddenCommandFailures = func() ([]clicatalog.HiddenFailureEntry, error) {
			return []clicatalog.HiddenFailureEntry{{
				Path:  "request bgp rib refresh-selected",
				Owner: "bgp-rib",
				Failures: []command.CommandFailure{{
					Message: "dispatcher failed fatally",
					Fix:     "ze request plugin restart bgp-rib",
				}},
			}}, nil
		}

		output := t.TempDir()
		if err := publishHiddenCommandFailures(Paths{Output: output}); err != nil {
			t.Fatalf("publishHiddenCommandFailures: %v", err)
		}
		dataDir := filepath.Join(output, "data")
		entries, err := os.ReadDir(dataDir)
		if err != nil {
			t.Fatalf("read data dir: %v", err)
		}
		if len(entries) != 1 {
			t.Fatalf("data dir entries = %d, want 1 (no staging temp files)", len(entries))
		}
		if entries[0].Name() != filepath.Base(hiddenCommandFailuresFile) {
			t.Fatalf("data dir entry = %q, want %q", entries[0].Name(), filepath.Base(hiddenCommandFailuresFile))
		}

		blockedOutput := t.TempDir()
		blockedTarget := filepath.Join(blockedOutput, filepath.FromSlash(hiddenCommandFailuresFile))
		if err := os.MkdirAll(blockedTarget, 0o755); err != nil {
			t.Fatalf("mkdir blocked target: %v", err)
		}
		sentinel := filepath.Join(blockedTarget, "keep.txt")
		if err := os.WriteFile(sentinel, []byte("existing\n"), 0o600); err != nil {
			t.Fatalf("write sentinel: %v", err)
		}
		if err := publishHiddenCommandFailures(Paths{Output: blockedOutput}); err == nil {
			t.Fatal("publishHiddenCommandFailures succeeded when target path is a directory")
		}
		got, err := os.ReadFile(sentinel)
		if err != nil {
			t.Fatalf("read sentinel: %v", err)
		}
		if string(got) != "existing\n" {
			t.Fatalf("sentinel = %q, want existing", string(got))
		}
		blockedEntries, err := os.ReadDir(filepath.Dir(blockedTarget))
		if err != nil {
			t.Fatalf("read blocked data dir: %v", err)
		}
		if len(blockedEntries) != 1 {
			t.Fatalf("blocked data dir entries = %d, want 1 (staging temp file leaked)", len(blockedEntries))
		}
	})
}
