// Design: website/AI.md -- the vendor command map refuses what a reader cannot check or type
package site

import (
	"encoding/json"
	"strings"
	"testing"
)

// ruleCatalog is one command with a pipe operation of each kind the rules
// judge: with and without a value, keyed, and provided by one protocol only.
func ruleCatalog() []catalogCommand {
	return []catalogCommand{
		{Path: "show rib", Usage: "show rib [detail]", PipeOperations: []catalogPipeOperation{
			{Name: "json", Source: pipeSourceGeneric, Argument: pipeArgumentOptional},
			{Name: "first", Source: pipeSourceGeneric, Argument: "count"},
			{Name: "best", Source: pipeSourceCommand, Argument: pipeArgumentNone},
			{Name: "limit", Source: pipeSourceCommand, Argument: "text", Keys: []string{"protocol", "prefix"}},
			{Name: "limit", Source: pipeSourceProvider, Argument: "text", Keys: []string{"peer"}, Protocol: "bgp"},
			{Name: "pre-policy", Source: pipeSourceProvider, Argument: pipeArgumentNone, Protocol: "bgp"},
		}},
		{Path: "show version"},
	}
}

func ruleLine(command string) equivalentCommand {
	return equivalentCommand{Command: command, Mode: vendorModeOperational,
		Confidence: confidenceVerified, SourceRefs: []string{"doc"}}
}

// ruleMapping is a map every rule accepts. Each case breaks one thing in it.
func ruleMapping() *equivalentMapping {
	lines := func(command string) map[string][]equivalentCommand {
		return map[string][]equivalentCommand{"router": {ruleLine(command)}}
	}
	return &equivalentMapping{
		SchemaVersion: 1,
		Vendors: map[string]equivalentVendor{"router": {Label: "Router",
			Documentation: []equivalentSourceDoc{{ID: "doc", Label: "Guide", URL: "https://example.net/guide"}}}},
		Entries: []equivalentEntry{
			{ID: "routes", Intent: "List the routes", Ze: []string{"show rib"}, Vendors: lines("show route")},
			{ID: "version", Intent: "Show the version", Ze: []string{"show version"}, Vendors: lines("show version")},
			{ID: "gap", Intent: "List the neighbors", Vendors: lines("show neighbors")},
		},
		Configuration: []equivalentTask{
			{Task: "Name a peer", Ze: "set bgp peer <name>", Vendors: lines("set peer <name>")},
			{Task: "Apply the change", Ze: "commit now", Vendors: lines("commit")},
		},
	}
}

func assertRefusal(t *testing.T, err error, wants []string) {
	t.Helper()
	if err == nil {
		t.Fatalf("the map was accepted, want a refusal holding %q", wants)
	}
	for _, want := range wants {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal omits %q: %v", want, err)
		}
	}
}

// VALIDATES: each rule of the vendor map refuses the one thing it names, and
// the map every case starts from is accepted, so a refusal comes from the
// broken part and not from the fixture.
func TestTheVendorMapRefusesEachBrokenRule(t *testing.T) {
	if err := ruleMapping().validate(ruleCatalog()); err != nil {
		t.Fatalf("the unbroken map was refused: %v", err)
	}
	for _, tc := range []struct {
		name  string
		spoil func(*equivalentMapping)
		wants []string
	}{
		{"duplicate id", func(m *equivalentMapping) { m.Entries[1].ID = "routes" },
			[]string{`id "routes"`, "its own id"}},
		{"duplicate intent", func(m *equivalentMapping) { m.Entries[1].Intent = "list the  routes" },
			[]string{"routes and version", `the intent "list the  routes"`, "Merge them"}},
		{"empty intent", func(m *equivalentMapping) { m.Entries[0].Intent = " " },
			[]string{"entry routes has no intent"}},
		{"duplicate Ze command", func(m *equivalentMapping) { m.Entries[1].Ze = []string{"show rib"} },
			[]string{"routes and version", `the Ze command "show rib"`}},
		{"duplicate filtered Ze command", func(m *equivalentMapping) {
			for index := range 2 {
				m.Entries[index].Ze = []string{"show rib | best"}
				m.Entries[index].Option = "detail"
			}
		}, []string{"routes and version", `"show rib detail | best"`}},
		{"no command at all", func(m *equivalentMapping) {
			m.Entries[2].Vendors = map[string][]equivalentCommand{"router": {}}
		}, []string{"entry gap has neither"}},
		{"option with no Ze command", func(m *equivalentMapping) { m.Entries[2].Option = "detail" },
			[]string{"entry gap", `option "detail"`, "no Ze command"}},
		{"unknown option", func(m *equivalentMapping) { m.Entries[0].Option = "wide" },
			[]string{"entry routes", `unknown option "wide"`, "show rib [detail]"}},
		{"empty vendor command", func(m *equivalentMapping) { m.Entries[0].Vendors["router"][0].Command = " " },
			[]string{"entry routes", "empty router command"}},
		{"vendor command with no source", func(m *equivalentMapping) { m.Entries[0].Vendors["router"][0].SourceRefs = nil },
			[]string{"entry routes", `"show route" cites no source`, "source-refs"}},
		{"unknown vendor", func(m *equivalentMapping) {
			m.Entries[0].Vendors["other"] = []equivalentCommand{ruleLine("show route")}
		}, []string{"entry routes", "unknown vendor other"}},
		{"unknown confidence", func(m *equivalentMapping) { m.Entries[0].Vendors["router"][0].Confidence = "likely" },
			[]string{"entry routes", `unknown confidence "likely"`}},
		{"unused source", func(m *equivalentMapping) {
			vendor := m.Vendors["router"]
			vendor.Documentation = append(vendor.Documentation, equivalentSourceDoc{ID: "spare"})
			m.Vendors["router"] = vendor
		}, []string{`router source "spare"`, "no command cites"}},
		{"duplicate configuration task", func(m *equivalentMapping) { m.Configuration[1].Task = "name a peer" },
			[]string{"two configuration rows", `"name a peer"`}},
		{"configuration row with no task", func(m *equivalentMapping) { m.Configuration[0].Task = "" },
			[]string{`"set bgp peer <name>"`, "needs a task description"}},
		{"configuration row with no Ze line", func(m *equivalentMapping) { m.Configuration[0].Ze = "" },
			[]string{"incomplete configuration row", "Name a peer"}},
		{"configuration row with an unknown vendor", func(m *equivalentMapping) {
			m.Configuration[0].Vendors["other"] = []equivalentCommand{ruleLine("set peer")}
		}, []string{"Name a peer", `unknown vendor "other"`}},
		{"empty configuration statement", func(m *equivalentMapping) { m.Configuration[0].Vendors["router"][0].Command = "" },
			[]string{"Name a peer", "empty router command"}},
		{"configuration statement with no source", func(m *equivalentMapping) {
			m.Configuration[0].Vendors["router"][0].SourceRefs = nil
		}, []string{"Name a peer", "cites no source"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mapping := ruleMapping()
			tc.spoil(mapping)
			assertRefusal(t, mapping.validate(ruleCatalog()), tc.wants)
		})
	}
}

// VALIDATES: a pipe stage Ze would refuse is refused, and each form it accepts
// is accepted, a protocol selected after the view it opens included.
func TestTheVendorMapChecksEachPipeStage(t *testing.T) {
	for _, tc := range []struct {
		ze    string
		wants []string // empty when the spelling is accepted
	}{
		{"show rib | best", nil},
		{"show rib | first 5", nil},
		{"show rib | json", nil},
		{"show rib | json compact", nil},
		{"show rib | limit prefix <prefix>", nil},
		{"show rib | limit protocol bgp | pre-policy", nil},
		{"show rib | pre-policy | limit protocol bgp", nil},
		{"show rib | limit protocol bgp | limit peer <peer>", nil},
		{"show rib | best 5", []string{"| best of show rib takes no value", `"5"`, "Remove"}},
		{"show rib | first", []string{"| first of show rib needs a value", "Add the value"}},
		{"show rib | limit", []string{`"limit" has no value`}},
		{"show rib | limit prefix", []string{`"limit prefix" has no value`, "Supply a value"}},
		{"show rib | limit color red", []string{`"limit color red"`, "Choose a limit key"}},
		{"show rib | pre-policy", []string{`"pre-policy"`, "Add | limit protocol bgp"}},
		{"show rib | limit protocol ospf | pre-policy", []string{"Add | limit protocol bgp"}},
		{"show rib | limit peer <peer>", []string{`"limit peer <peer>"`, "Add | limit protocol bgp"}},
	} {
		t.Run(tc.ze, func(t *testing.T) {
			mapping := ruleMapping()
			mapping.Entries[0].Ze = []string{tc.ze}
			err := mapping.validate(ruleCatalog())
			if len(tc.wants) != 0 {
				assertRefusal(t, err, append(tc.wants, "entry routes"))
				return
			}
			if err != nil {
				t.Errorf("a stage Ze accepts was refused: %v", err)
			}
		})
	}
}

// ruleConfigTree is a schema with each kind of node a set line can cross.
const ruleConfigTree = `{"bgp":{"name":"bgp","kind":"container","children":[
	{"name":"peer","kind":"list[name]","children":[
		{"name":"shutdown","kind":"leaf","type":"empty"},
		{"name":"description","kind":"leaf","type":"string"},
		{"name":"family","kind":"leaf-list","type":"string"},
		{"name":"source","kind":"choice","children":[{"name":"fixed","kind":"case","children":[
			{"name":"local-address","kind":"leaf","type":"ip-address"}]}]}]},
	{"name":"session","kind":"list[peer vrf]"}]}}`

// VALIDATES: a set line names a path of the published schema, and any other Ze
// line of the configuration table is one the editor lists.
func TestTheConfigurationTableChecksEachZeLine(t *testing.T) {
	var tree map[string]configNode
	if err := json.Unmarshal([]byte(ruleConfigTree), &tree); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		ze    string
		wants []string // empty when the line is accepted
	}{
		{"set bgp peer <name> description <text>", nil},
		{"set bgp peer <name> shutdown", nil},
		{"set bgp peer <name> family [ a b ]", nil},
		{"set bgp peer <name> local-address <address>", nil},
		{"set bgp session <peer> <vrf>", nil},
		{"show | compare", nil},
		{"commit now", nil},
		{"set", []string{"no configuration path"}},
		{"set nonesuch peer <name>", []string{`"nonesuch"`, "not a configuration section", configTreeFile}},
		{"set bgp peer", []string{"gives no name for peer"}},
		{"set bgp session <peer>", []string{"gives no vrf for session"}},
		{"set bgp peer <name> nonesuch red", []string{`"nonesuch"`, "peer does not hold"}},
		{"set bgp peer <name> source fixed", []string{`"source"`, "peer does not hold"}},
		{"set bgp peer <name> shutdown now", []string{`"now"`, "shutdown", "takes none"}},
		{"set bgp peer <name> description", []string{"gives no value for description"}},
		{"set bgp peer <name> family", []string{"gives no value for family"}},
		{"set bgp peer <name> description <text> more", []string{`"more"`, "after the value of description"}},
		{"show | nonesuch", []string{"neither a set line nor a command of the Ze editor", "ze config edit --help"}},
		{"commit", []string{"neither a set line nor a command of the Ze editor"}},
	} {
		t.Run(tc.ze, func(t *testing.T) {
			mapping := &equivalentMapping{Configuration: []equivalentTask{{Task: "Change a peer", Ze: tc.ze}}}
			err := mapping.validateConfiguration(tree)
			if len(tc.wants) != 0 {
				assertRefusal(t, err, append(tc.wants, "Change a peer"))
				return
			}
			if err != nil {
				t.Errorf("a line the editor takes was refused: %v", err)
			}
		})
	}
}

// VALIDATES: a key the site does not read stops the build at every level of the
// map, and so does anything after the map's object.
func TestTheVendorMapRefusesAnUnknownKey(t *testing.T) {
	for name, tc := range map[string]struct{ document, want string }{
		"map":     {`{"schema-version":1,"vendor":{}}`, `"vendor"`},
		"entry":   {`{"entries":[{"id":"a","intents":"b"}]}`, `"intents"`},
		"command": {`{"entries":[{"vendors":{"v":[{"command":"a","source-ref":["b"]}]}}]}`, `"source-ref"`},
		"task":    {`{"configuration":[{"task":"a","kind":"b"}]}`, `"kind"`},
		"trailer": {`{"vendors":{}} {}`, "after its JSON object"},
	} {
		t.Run(name, func(t *testing.T) {
			output := t.TempDir()
			writeArtifactFile(t, output, equivalentsFile, tc.document)
			_, err := loadEquivalentMapping(output)
			assertRefusal(t, err, []string{tc.want, equivalentsFile})
		})
	}
}

// renderRuleMap publishes one map holding a configuration-mode command, an
// unconfirmed one and a configuration table, and answers its artifact.
func renderRuleMap(t *testing.T, commit string) (Paths, error) {
	t.Helper()
	paths := commandSurfacePaths(t)
	writeArtifactFile(t, paths.Output, configTreeFile, ruleConfigTree)
	writeArtifactFile(t, paths.Output, equivalentsFile, `{"schema-version":1,
		"vendors":{"router":{"label":"Router","documentation":[{"id":"doc","label":"Guide","url":"https://example.net/guide"}]}},
		"configuration":[{"task":"Apply the change","ze":"`+commit+`",
			"vendors":{"router":[{"command":"commit","source-refs":["doc"]}]}}],
		"entries":[
			{"id":"peers","category":"BGP","intent":"Check the peers","ze":["show bgp"],"vendors":{"router":[
				{"command":"commit check","mode":"configuration-mode","confidence":"verified","source-refs":["doc"]},
				{"command":"show peers","mode":"operational","confidence":"unknown","source-refs":["doc"]}]}},
			{"id":"gap","category":"Gap","intent":"Save elsewhere","ze":[],"vendors":{"router":[
				{"command":"save there","mode":"configuration-mode","confidence":"verified","source-refs":["doc"]}]}}]}`)
	writeCommandSurfaceFacts(t, paths.Output)
	_, err := renderCommandEquivalents(paths)
	return paths, err
}

// VALIDATES: the index, the detail page and both Markdown mirrors name the
// configuration mode beside a command typed there and beside no other, and each
// says when the behavior of a command is not confirmed.
func TestEveryPageNamesTheModeAndTheUnconfirmedCommand(t *testing.T) {
	paths, err := renderRuleMap(t, "commit now")
	if err != nil {
		t.Fatal(err)
	}
	detail := equivalentsDirectory + "/show-bgp/"
	for _, tc := range []struct {
		file, open, end string
		modes           []string
		wants           []string
	}{
		{equivalentsIndexDest, "<code>", "</code>", []string{"commit check", "save there"},
			[]string{unconfirmedLegend, `<code>show peers</code> <span title="Behavior not confirmed">?</span>`}},
		{equivalentsDirectory + "/" + pageMirrorFile, "`", "`", []string{"commit check", "save there"},
			[]string{unconfirmedLegend, "`show peers` ?"}},
		{detail + pageIndexFile, "<code>", "</code>", []string{"commit check"}, []string{unconfirmedDetail}},
		{detail + pageMirrorFile, "`", "`", []string{"commit check"}, []string{unconfirmedDetail}},
	} {
		page := readArtifact(t, paths.Output, tc.file)
		for _, command := range tc.modes {
			spelled := tc.open + command + tc.end
			labeled := strings.Count(page, spelled+" (configuration mode)")
			if labeled == 0 || labeled != strings.Count(page, spelled) {
				t.Errorf("%s names the mode beside %d of the %d uses of %q", tc.file, labeled, strings.Count(page, spelled), command)
			}
		}
		if strings.Contains(page, tc.open+"show peers"+tc.end+" (configuration mode)") {
			t.Errorf("%s names the configuration mode beside an operational command", tc.file)
		}
		for _, want := range tc.wants {
			if !strings.Contains(page, want) {
				t.Errorf("%s omits %q", tc.file, want)
			}
		}
	}
}

// VALIDATES: the second table is titled for both kinds of line it holds, on the
// page and in the mirror, and the anchor it had before still reaches it.
func TestTheConfigurationTableNamesItsEditorCommands(t *testing.T) {
	paths, err := renderRuleMap(t, "commit now")
	if err != nil {
		t.Fatal(err)
	}
	page := readArtifact(t, paths.Output, equivalentsIndexDest)
	for _, want := range []string{
		"<summary>Configuration statements and editor commands</summary>",
		`id="configuration-statements-and-editor-commands"`,
		`href="#configuration-statements-and-editor-commands"`,
		`id="configuration-statements"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the index omits %q", want)
		}
	}
	mirror := readArtifact(t, paths.Output, equivalentsDirectory+"/"+pageMirrorFile)
	if !strings.Contains(mirror, "\n## Configuration statements and editor commands\n") {
		t.Error("the index mirror does not carry the heading")
	}
}

// PREVENTS: the schema check existing but never running when the site is built.
func TestABuildChecksTheConfigurationTable(t *testing.T) {
	_, err := renderRuleMap(t, "commit nonesuch")
	assertRefusal(t, err, []string{"Apply the change", "commit nonesuch"})
}
