package command

import (
	"reflect"
	"strings"
	"testing"
)

// testOwner names the declaring caller of a test that has only one. Removal is
// by owner, so a test that declares under two names spells both.
const testOwner = "declaring-plugin"

// resetAliasTables clears the three registries an alias test writes to, before
// the test and again after it. A registry that survived a test would decide the
// next one. An in-tree refusal in this file is a panic and a plugin-facing one
// is an error, and either can leave the tables half written.
func resetAliasTables(t *testing.T) {
	t.Helper()

	reset := func() {
		ResetAliasesForTest()
		ResetPipeFiltersForTest()
		ResetColumnsForTest()
	}
	reset()
	t.Cleanup(reset)
}

// refusalMessage runs register and returns the message it panicked with. It
// fails the test when the registration is accepted, because a silent
// acceptance is the failure every refusal test in this file is about.
func refusalMessage(t *testing.T, register func()) string {
	t.Helper()

	message := ""
	func() {
		defer func() {
			recovered := recover()
			if recovered == nil {
				return
			}
			text, ok := recovered.(string)
			if !ok {
				t.Fatalf("panic value is %T, want the string a panic(\"BUG:\") carries", recovered)
			}
			message = text
		}()
		register()
	}()

	if message == "" {
		t.Fatal("the registration was accepted, and a shadowed alias reports nothing at use time")
	}
	return message
}

// requireMentions fails when the message leaves out a word the reader needs to
// act on it.
func requireMentions(t *testing.T, message string, words ...string) {
	t.Helper()

	for _, word := range words {
		if !strings.Contains(message, word) {
			t.Errorf("the refusal does not name %q: %s", word, message)
		}
	}
}

// VALIDATES: AC-7. An alias registered for every command resolves for a command
// that declares none of its own.
// PREVENTS: the global table being registered on the empty command path, where
// commandRegistry.register drops it and commandMatchesPrefix would refuse it
// anyway. Such a registration matches nothing and reports nothing, so the
// assertion here is that the answer CHANGED.
func TestAliasResolvesGlobal(t *testing.T) {
	resetAliasTables(t)

	RegisterAliases(nil, Alias{Name: "peers", Description: "The peer rows alone", Expansion: "select peers"})

	payload := `{"router-id":"192.0.2.254","local-as":65000,"peers":[{"address":"192.0.2.1","state":"established"}]}`
	got := renderThroughPipes(t, "show test summary | peers | json", payload)

	if !strings.Contains(got, "192.0.2.1") {
		t.Errorf("the peer rows the alias asked for are missing: %s", got)
	}
	if strings.Contains(got, "192.0.2.254") {
		t.Errorf("the alias did not resolve, so the aggregates are still there: %s", got)
	}
	if aliases := AliasesForCommand("show test summary"); len(aliases) != 1 || aliases[0].Name != "peers" {
		t.Errorf("AliasesForCommand = %v, want the one global alias", aliases)
	}
}

// VALIDATES: AC-11. A command-specific alias wins over a global one of the same
// name, by the longest-prefix rule the column registry uses.
// PREVENTS: the two tables being merged in either fixed order, which would make
// one of them unreachable for every name the other carries.
func TestAliasCommandSpecificBeatsGlobal(t *testing.T) {
	resetAliasTables(t)

	RegisterAliases(nil, Alias{Name: "peers", Description: "Global", Expansion: "select local-as"})
	RegisterAliases([]string{"show test summary"}, Alias{Name: "peers", Description: "Per command", Expansion: "select peers"})

	payload := `{"router-id":"192.0.2.254","local-as":65000,"peers":[{"address":"192.0.2.1","state":"established"}]}`

	specific := renderThroughPipes(t, "show test summary | peers | json", payload)
	if !strings.Contains(specific, "192.0.2.1") {
		t.Errorf("the command-specific alias lost to the global one: %s", specific)
	}

	global := renderThroughPipes(t, "show test other | peers | json", payload)
	if !strings.Contains(global, "65000") || strings.Contains(global, "192.0.2.1") {
		t.Errorf("a command with no alias of its own did not reach the global one: %s", global)
	}

	aliases := AliasesForCommand("show test summary")
	if len(aliases) != 1 || aliases[0].Description != "Per command" {
		t.Errorf("AliasesForCommand = %v, want the command-specific alias alone", aliases)
	}
}

// VALIDATES: AC-9, R-2. An alias name a pipe filter of the same command already
// carries is refused at registration, whichever of the two registers second.
// PREVENTS: the filter winning in silence at use time. partitionPipeChain resolves a
// command's own filter before anything generic, so the operator sees the filter
// and never learns the alias existed.
func TestAliasRegistrationRefusesFilterCollision(t *testing.T) {
	t.Run("the filter registered first", func(t *testing.T) {
		resetAliasTables(t)

		RegisterPipeFilters([]string{"show bgp rib"}, PipeFilter{Name: "histogram", Description: "Count routes by prefix length"})

		message := refusalMessage(t, func() {
			RegisterAliases([]string{"show bgp rib"}, Alias{Name: "histogram", Expansion: "select prefix"})
		})
		requireMentions(t, message, "histogram", "show bgp rib", "pipe filter")
	})

	t.Run("the alias registered first", func(t *testing.T) {
		resetAliasTables(t)

		RegisterAliases([]string{"show bgp rib"}, Alias{Name: "histogram", Expansion: "select prefix"})

		message := refusalMessage(t, func() {
			RegisterPipeFilters([]string{"show bgp rib"}, PipeFilter{Name: "histogram", Description: "Count routes by prefix length"})
		})
		requireMentions(t, message, "histogram", "show bgp rib", "pipe alias")
	})

	t.Run("a global alias against a filter of one command", func(t *testing.T) {
		resetAliasTables(t)

		RegisterPipeFilters([]string{"show bgp rib"}, PipeFilter{Name: "histogram", Description: "Count routes by prefix length"})

		message := refusalMessage(t, func() {
			RegisterAliases(nil, Alias{Name: "histogram", Expansion: "select prefix"})
		})
		requireMentions(t, message, "histogram", "show bgp rib")
	})

	t.Run("paths that do not overlap are no collision", func(t *testing.T) {
		resetAliasTables(t)

		RegisterPipeFilters([]string{"show bgp rib"}, PipeFilter{Name: "histogram", Description: "Count routes by prefix length"})
		RegisterAliases([]string{"show bgp health"}, Alias{Name: "histogram", Expansion: "select peers"})

		if aliases := AliasesForCommand("show bgp health"); len(aliases) != 1 {
			t.Errorf("AliasesForCommand = %v, want the alias on the unrelated path", aliases)
		}
	})
}

// VALIDATES: AC-10, A-4. An alias whose expansion names another alias is
// refused at registration, and so is one that names no operator at all.
// PREVENTS: an alias that half expands. Expansion is one pass, so a name
// reached by a second alias would arrive at ValidatePipes as an unknown
// operator, telling the operator their own alias does not exist.
func TestAliasRecursionIsRefused(t *testing.T) {
	t.Run("an expansion naming a registered alias", func(t *testing.T) {
		resetAliasTables(t)

		RegisterAliases(nil, Alias{Name: "peers", Expansion: "select peers"})

		message := refusalMessage(t, func() {
			RegisterAliases(nil, Alias{Name: "broad", Expansion: "peers"})
		})
		requireMentions(t, message, "broad", "peers", "another alias")
	})

	t.Run("an expansion naming nothing known", func(t *testing.T) {
		resetAliasTables(t)

		message := refusalMessage(t, func() {
			RegisterAliases(nil, Alias{Name: "broad", Expansion: "sideways"})
		})
		requireMentions(t, message, "broad", "sideways", "not a pipe operator")
	})

	t.Run("an empty expansion", func(t *testing.T) {
		resetAliasTables(t)

		message := refusalMessage(t, func() {
			RegisterAliases(nil, Alias{Name: "broad", Expansion: "  "})
		})
		requireMentions(t, message, "broad", "expands to nothing")
	})
}

// VALIDATES: A-4. Expansion is one pass, and a second pass over its result
// changes nothing.
// PREVENTS: a re-entrant rewrite arriving with the aliases. Nothing in the pipe
// layer re-parses its own output today, and this test is what says so after the
// alias table exists.
func TestAliasExpandsOnce(t *testing.T) {
	resetAliasTables(t)

	RegisterAliases(nil, Alias{Name: "peers", Expansion: "select peers | count"})

	_, ops := ParsePipe("show test summary | peers | json")
	once := expandAliases("show test summary", ops)

	kinds := make([]pipeKind, 0, len(once))
	for _, op := range once {
		kinds = append(kinds, op.kind)
	}
	want := []pipeKind{pipeSelect, pipeCount, pipeJSON}
	if len(kinds) != len(want) {
		t.Fatalf("expanded chain = %v, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("expanded chain = %v, want %v", kinds, want)
		}
	}
	if once[0].arg != "peers" {
		t.Errorf("the expansion lost its field name: %q", once[0].arg)
	}

	twice := expandAliases("show test summary", once)
	if len(twice) != len(once) {
		t.Fatalf("a second pass changed the chain: %d ops, want %d", len(twice), len(once))
	}
	for i := range once {
		if !reflect.DeepEqual(twice[i], once[i]) {
			t.Errorf("a second pass rewrote op %d: %+v, want %+v", i, twice[i], once[i])
		}
	}
}

// VALIDATES: an alias carries no argument, and a word after its name is
// refused by name.
// PREVENTS: the word being dropped in silence, which would answer an operator
// who typed a filter with the unfiltered table and no explanation.
func TestAliasTakesNoArgument(t *testing.T) {
	resetAliasTables(t)

	RegisterAliases(nil, Alias{Name: "peers", Expansion: "select peers"})

	_, _, errMsg := processPipesChecked("show test summary | peers established")
	if errMsg == "" {
		t.Fatal("an argument after an alias was accepted, so the word went nowhere")
	}
	requireMentions(t, errMsg, "peers", "argument")
}

// VALIDATES: a name a pipe operator already carries is refused.
// PREVENTS: an alias that can never resolve. ParsePipe reads the operator
// first, so knownPipeOps wins every collision at use time.
func TestAliasRegistrationRefusesOperatorName(t *testing.T) {
	resetAliasTables(t)

	message := refusalMessage(t, func() {
		RegisterAliases(nil, Alias{Name: "select", Expansion: "select peers"})
	})
	requireMentions(t, message, "select", "pipe operator")
}

// pluginRefusal declares the aliases through the plugin-facing entry point and
// returns the text of the refusal. It fails the test when the declaration is
// accepted, and it fails the test when the entry point panics: a declaration
// arrives over a socket, so its author is told what to change and the daemon
// stays up.
func pluginRefusal(t *testing.T, declared ...PluginAlias) string {
	t.Helper()

	var err error
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				t.Fatalf("the plugin-facing entry point panicked on a declaration it must report: %v", recovered)
			}
		}()
		err = RegisterPluginAliases(testOwner, nil, declared)
	}()

	if err == nil {
		t.Fatal("the declaration was accepted, and a refused alias reports nothing at use time")
	}
	return err.Error()
}

// VALIDATES: every registration RegisterAliases refuses with a panic("BUG:") is
// refused with an error on the plugin-facing entry point, and the message names
// what the declaring author has to change.
// PREVENTS: a plugin's typo taking the daemon down. RegisterAliases states that
// only a registration in this repository reaches it and that no operator input
// does, and a plugin's declaration breaks that premise.
func TestRegisterPluginAliasesReturnsErrorNotPanic(t *testing.T) {
	cases := []struct {
		name     string
		setup    func()
		alias    Alias
		mentions []string
	}{
		{
			name:     "an alias with no name",
			alias:    Alias{Expansion: "select peers"},
			mentions: []string{"no name"},
		},
		{
			name:     "a name a pipe operator carries",
			alias:    Alias{Name: "count", Expansion: "select peers"},
			mentions: []string{"count", "pipe operator"},
		},
		{
			name:     "a name a pipe filter of an overlapping path carries",
			setup:    func() { RegisterPipeFilters([]string{"show test"}, PipeFilter{Name: "histogram"}) },
			alias:    Alias{Name: "histogram", Expansion: "select peers"},
			mentions: []string{"histogram", "show test", "pipe filter"},
		},
		{
			name:     "an expansion naming no operator",
			alias:    Alias{Name: "broad", Expansion: "sideways"},
			mentions: []string{"broad", "sideways", "not a pipe operator"},
		},
		{
			name:     "an expansion naming nothing at all",
			alias:    Alias{Name: "broad", Expansion: "  "},
			mentions: []string{"broad", "expands to nothing"},
		},
		{
			name:     "a declaration naming no command path",
			alias:    Alias{Name: "broad", Expansion: "select peers"},
			mentions: []string{"broad", "no command path"},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			resetAliasTables(t)
			if testCase.setup != nil {
				testCase.setup()
			}

			command := "show test summary"
			if testCase.name == "a declaration naming no command path" {
				command = "   "
			}

			message := pluginRefusal(t, PluginAlias{Command: command, Alias: testCase.alias})
			requireMentions(t, message, testCase.mentions...)

			if aliases := AliasesForCommand("show test summary"); len(aliases) != 0 {
				t.Errorf("a refused declaration reached the registry: %v", aliases)
			}
		})
	}
}

// VALIDATES: AC-2. A plugin naming a built-in pipe operator is refused, and the
// message names the operator.
// PREVENTS: an alias nothing can reach. ParsePipe reads the built-in name
// first, so the operator answers every command and the alias is never resolved.
func TestRegisterPluginAliasesRefusesBuiltinOperatorName(t *testing.T) {
	resetAliasTables(t)

	message := pluginRefusal(t, PluginAlias{
		Command: "show test summary",
		Alias:   Alias{Name: "select", Description: "Taken", Expansion: "select peers"},
	})
	requireMentions(t, message, "select", "pipe operator")

	payload := `{"router-id":"192.0.2.254","peers":[{"address":"192.0.2.1"}]}`
	got := renderThroughPipes(t, "show test summary | select router-id | json", payload)
	if !strings.Contains(got, "192.0.2.254") {
		t.Errorf("the built-in operator stopped answering: %s", got)
	}
}

// VALIDATES: AC-3, and that the population of this check is OVERLAPPING command
// paths. partitionPipeChain resolves a command's own filter for the whole subtree the
// filter covers, so an alias admitted anywhere in that subtree is dark.
// PREVENTS: the check being read as the exact path, which would admit an alias
// under a filter's subtree where nothing reports that the filter always wins.
func TestRegisterPluginAliasesRefusesFilterNameOnOverlappingPath(t *testing.T) {
	t.Run("a filter on a shorter path", func(t *testing.T) {
		resetAliasTables(t)

		RegisterPipeFilters([]string{"show bgp rib"}, PipeFilter{Name: "histogram", Description: "Count routes by prefix length"})

		message := pluginRefusal(t, PluginAlias{
			Command: "show bgp rib best",
			Alias:   Alias{Name: "histogram", Expansion: "select prefix"},
		})
		requireMentions(t, message, "histogram", "show bgp rib", "pipe filter")
	})

	t.Run("a filter on a longer path", func(t *testing.T) {
		resetAliasTables(t)

		RegisterPipeFilters([]string{"show bgp rib best"}, PipeFilter{Name: "histogram", Description: "Count routes by prefix length"})

		message := pluginRefusal(t, PluginAlias{
			Command: "show bgp rib",
			Alias:   Alias{Name: "histogram", Expansion: "select prefix"},
		})
		requireMentions(t, message, "histogram", "show bgp rib best", "pipe filter")
	})

	t.Run("a filter on a path that does not overlap", func(t *testing.T) {
		resetAliasTables(t)

		RegisterPipeFilters([]string{"show bgp rib"}, PipeFilter{Name: "histogram", Description: "Count routes by prefix length"})

		if err := RegisterPluginAliases(testOwner, nil, []PluginAlias{{
			Command: "show bgp health",
			Alias:   Alias{Name: "histogram", Expansion: "select peers"},
		}}); err != nil {
			t.Fatalf("an alias on a path the filter cannot reach was refused: %v", err)
		}
		if aliases := AliasesForCommand("show bgp health"); len(aliases) != 1 {
			t.Errorf("AliasesForCommand = %v, want the alias on the unrelated path", aliases)
		}
	})
}

// VALIDATES: R-1. `brief` on `show bgp rpki` is accepted while `show bgp`
// already carries `brief`, and each path answers its own.
// PREVENTS: the alias-versus-alias check being read as overlapping paths, which
// refuses the consumer this channel exists to serve. A longer path shadows a
// shorter one, and shadowing is the declared inheritance mechanism.
func TestRegisterPluginAliasesAllowsSameNameOnLongerPath(t *testing.T) {
	resetAliasTables(t)

	RegisterAliases([]string{"show bgp"}, Alias{
		Name:        "brief",
		Description: "The aggregate fields, without the peer rows",
		Expansion:   "select router-id",
	})

	if err := RegisterPluginAliases(testOwner, nil, []PluginAlias{{
		Command: "show bgp rpki",
		Alias:   Alias{Name: "brief", Description: "The RPKI counters", Expansion: "select vrp-count"},
	}}); err != nil {
		t.Fatalf("the longer path was refused the name the shorter path carries: %v", err)
	}

	payload := `{"router-id":"192.0.2.254","vrp-count":7}`

	longer := renderThroughPipes(t, "show bgp rpki | brief | json", payload)
	if !strings.Contains(longer, "vrp-count") {
		t.Errorf("the longer path did not answer its own expansion: %s", longer)
	}
	if strings.Contains(longer, "192.0.2.254") {
		t.Errorf("the longer path answered the shorter path's expansion: %s", longer)
	}

	shorter := renderThroughPipes(t, "show bgp | brief | json", payload)
	if !strings.Contains(shorter, "192.0.2.254") {
		t.Errorf("the shorter path lost its own expansion: %s", shorter)
	}
	if strings.Contains(shorter, "vrp-count") {
		t.Errorf("the shorter path answered the longer path's expansion: %s", shorter)
	}
}

// VALIDATES: AC-4, and that the population of this check is the EXACT command
// path. lookupAlias reads the set on the longest registered prefix and never
// falls back, so two aliases of one name collide only where one hides the other.
// PREVENTS: a plugin taking a name a command already answers to. The registry
// stored one set per path and replaced what the path held, so the aliases
// `show bgp` carries were one declaration away from being lost in silence.
func TestRegisterPluginAliasesRefusesSameNameOnSamePath(t *testing.T) {
	declareInTree := func() {
		RegisterAliases([]string{"show bgp"},
			Alias{Name: "brief", Description: "In tree", Expansion: "select router-id"},
			Alias{Name: "peers", Description: "In tree", Expansion: "select peers"},
		)
	}

	t.Run("the name is refused", func(t *testing.T) {
		resetAliasTables(t)
		declareInTree()

		message := pluginRefusal(t, PluginAlias{
			Command: "show bgp",
			Alias:   Alias{Name: "brief", Description: "Plugin", Expansion: "select vrp-count"},
		})
		requireMentions(t, message, "brief", "show bgp")
	})

	t.Run("the alias already serving keeps serving unchanged", func(t *testing.T) {
		resetAliasTables(t)
		declareInTree()

		pluginRefusal(t, PluginAlias{
			Command: "show bgp",
			Alias:   Alias{Name: "brief", Description: "Plugin", Expansion: "select vrp-count"},
		})

		aliases := AliasesForCommand("show bgp")
		if len(aliases) != 2 {
			t.Fatalf("AliasesForCommand = %v, want the two the command already carried", aliases)
		}
		for _, alias := range aliases {
			if alias.Description != "In tree" {
				t.Errorf("the alias %s was replaced: %+v", alias.Name, alias)
			}
		}

		payload := `{"router-id":"192.0.2.254","vrp-count":7,"peers":[{"address":"192.0.2.1"}]}`
		got := renderThroughPipes(t, "show bgp | brief | json", payload)
		if !strings.Contains(got, "192.0.2.254") || strings.Contains(got, "vrp-count") {
			t.Errorf("`show bgp | brief` no longer answers what it answered: %s", got)
		}
	})

	t.Run("the path is read in the spelling the registry stores", func(t *testing.T) {
		resetAliasTables(t)
		declareInTree()

		message := pluginRefusal(t, PluginAlias{
			Command: "  SHOW   BGP  ",
			Alias:   Alias{Name: " Brief ", Expansion: "select vrp-count"},
		})
		requireMentions(t, message, "brief", "show bgp")
	})
}

// VALIDATES: AC-6. An expansion naming another alias is refused, and the
// message says why.
// PREVENTS: an alias that half expands. expandAliases runs one pass and never
// reads its own result, so the second name would reach the operator as an
// unknown pipe operator.
func TestRegisterPluginAliasesRefusesExpansionNamingAnAlias(t *testing.T) {
	resetAliasTables(t)

	RegisterAliases([]string{"show test summary"}, Alias{Name: "peers", Expansion: "select peers"})

	message := pluginRefusal(t, PluginAlias{
		Command: "show test summary",
		Alias:   Alias{Name: "broad", Expansion: "peers"},
	})
	requireMentions(t, message, "broad", "peers", "another alias")
}

// VALIDATES: AC-5. An expansion naming a word that is no pipe operator is
// refused, and the message names the word.
// PREVENTS: the word reaching ApplyPipes, where the operator is told their own
// alias does not exist.
func TestRegisterPluginAliasesRefusesUnknownOperatorInExpansion(t *testing.T) {
	resetAliasTables(t)

	message := pluginRefusal(t, PluginAlias{
		Command: "show test summary",
		Alias:   Alias{Name: "broad", Expansion: "select kind | sideways"},
	})
	requireMentions(t, message, "broad", "sideways", "not a pipe operator")
}

// VALIDATES: AC-15. Two aliases of one name on one path in a single message are
// refused, and neither is registered.
// PREVENTS: the later entry winning in silence. The message is built into one
// set per path, so a map assignment would drop the earlier declaration and the
// author would never learn which of the two the daemon serves.
func TestRegisterPluginAliasesRefusesDuplicateNameInOneBatch(t *testing.T) {
	t.Run("the same name on the same path", func(t *testing.T) {
		resetAliasTables(t)

		message := pluginRefusal(t,
			PluginAlias{Command: "show test summary", Alias: Alias{Name: "totals", Description: "First", Expansion: "select kind"}},
			PluginAlias{Command: "show test summary", Alias: Alias{Name: "totals", Description: "Second", Expansion: "select vrp-count"}},
		)
		requireMentions(t, message, "totals", "show test summary")

		if aliases := AliasesForCommand("show test summary"); len(aliases) != 0 {
			t.Errorf("a refused message reached the registry: %v", aliases)
		}
	})

	t.Run("the same name on two paths", func(t *testing.T) {
		resetAliasTables(t)

		if err := RegisterPluginAliases(testOwner, nil, []PluginAlias{
			{Command: "show test summary", Alias: Alias{Name: "totals", Expansion: "select kind"}},
			{Command: "show test detail", Alias: Alias{Name: "totals", Expansion: "select vrp-count"}},
		}); err != nil {
			t.Fatalf("one name on two paths was refused: %v", err)
		}
		if aliases := AliasesForCommand("show test summary"); len(aliases) != 1 {
			t.Errorf("AliasesForCommand(show test summary) = %v, want the one alias", aliases)
		}
		if aliases := AliasesForCommand("show test detail"); len(aliases) != 1 {
			t.Errorf("AliasesForCommand(show test detail) = %v, want the one alias", aliases)
		}
	})
}

// VALIDATES: one refused declaration refuses the whole message, whichever
// position it sits in.
// PREVENTS: a partial registration the declaring author never asked for and
// cannot see. Stage 1 either accepts the message or the plugin does not start.
func TestRegisterPluginAliasesIsAllOrNothing(t *testing.T) {
	resetAliasTables(t)

	err := RegisterPluginAliases(testOwner, nil, []PluginAlias{
		{Command: "show test summary", Alias: Alias{Name: "totals", Expansion: "select kind"}},
		{Command: "show test detail", Alias: Alias{Name: "broad", Expansion: "sideways"}},
		{Command: "show test other", Alias: Alias{Name: "rows", Expansion: "select peers"}},
	})
	if err == nil {
		t.Fatal("a message carrying one bad declaration was accepted")
	}
	requireMentions(t, err.Error(), "sideways")

	for _, command := range []string{"show test summary", "show test detail", "show test other"} {
		if aliases := AliasesForCommand(command); len(aliases) != 0 {
			t.Errorf("%s carries %v, and a refused message registers nothing", command, aliases)
		}
	}
}

// VALIDATES: a declaration adds to the command path and never replaces what the
// path already carries.
// PREVENTS: the hazard the exact-path name check alone leaves open.
// commandRegistry.register stores one value per path, so a declaration carrying
// a name nobody holds still dropped every alias that path already answered to.
// `show bgp rpki` carries the empty declaration the in-tree BGP command plugin
// puts on every child of `show bgp`, so the consumer this channel exists to
// serve registers onto an occupied path.
func TestRegisterPluginAliasesKeepsWhatThePathAlreadyCarries(t *testing.T) {
	t.Run("beside the aliases the path answers to", func(t *testing.T) {
		resetAliasTables(t)

		RegisterAliases([]string{"show bgp"},
			Alias{Name: "brief", Description: "In tree", Expansion: "select router-id"},
			Alias{Name: "peers", Description: "In tree", Expansion: "select peers"},
		)

		if err := RegisterPluginAliases(testOwner, nil, []PluginAlias{{
			Command: "show bgp",
			Alias:   Alias{Name: "broad", Description: "Plugin", Expansion: "select vrp-count"},
		}}); err != nil {
			t.Fatalf("a name the path does not carry was refused: %v", err)
		}

		aliases := AliasesForCommand("show bgp")
		if len(aliases) != 3 {
			t.Fatalf("AliasesForCommand = %v, want the two in-tree aliases and the declared one", aliases)
		}

		payload := `{"router-id":"192.0.2.254","vrp-count":7,"peers":[{"address":"192.0.2.1"}]}`
		got := renderThroughPipes(t, "show bgp | brief | json", payload)
		if !strings.Contains(got, "192.0.2.254") {
			t.Errorf("the alias the path already answered to was dropped: %s", got)
		}
	})

	t.Run("beside the empty declaration that stops inheritance", func(t *testing.T) {
		resetAliasTables(t)

		RegisterAliases([]string{"show bgp"}, Alias{Name: "brief", Description: "In tree", Expansion: "select router-id"})
		RegisterAliases([]string{"show bgp rpki"})

		if err := RegisterPluginAliases(testOwner, nil, []PluginAlias{{
			Command: "show bgp rpki",
			Alias:   Alias{Name: "cache", Description: "Plugin", Expansion: "select servers"},
		}}); err != nil {
			t.Fatalf("a declaration on a path carrying the empty declaration was refused: %v", err)
		}

		aliases := AliasesForCommand("show bgp rpki")
		if len(aliases) != 1 || aliases[0].Name != "cache" {
			t.Errorf("AliasesForCommand = %v, want the declared alias alone", aliases)
		}
	})
}

// otherOwner is the second declaring caller of the removal tests. One command
// path holds the aliases of both owners, and removal takes back one owner's.
const otherOwner = "second-declaring-plugin"

// declareForRemoval registers the in-tree table and the two owners the removal
// tests share: `show bgp` carries two in-tree aliases, and each owner adds one
// name of its own to the same command path.
func declareForRemoval(t *testing.T) {
	t.Helper()
	resetAliasTables(t)

	RegisterAliases([]string{"show bgp"},
		Alias{Name: "brief", Description: "In tree", Expansion: "select router-id"},
		Alias{Name: "peers", Description: "In tree", Expansion: "select peers"},
	)
	if err := RegisterPluginAliases(testOwner, nil, []PluginAlias{{
		Command: "show bgp",
		Alias:   Alias{Name: "broad", Description: "Declared", Expansion: "select vrp-count"},
	}}); err != nil {
		t.Fatalf("the first owner was refused a name the path does not carry: %v", err)
	}
	if err := RegisterPluginAliases(otherOwner, nil, []PluginAlias{{
		Command: "show bgp",
		Alias:   Alias{Name: "rows", Description: "Declared", Expansion: "select peers"},
	}}); err != nil {
		t.Fatalf("the second owner was refused a name the path does not carry: %v", err)
	}
}

// VALIDATES: AC-9. The name an owner declared stops resolving when that owner
// leaves, the in-tree aliases on the same command path keep answering, another
// owner's name on that path keeps answering, and the owner can declare its name
// again.
// PREVENTS: removal by command PATH. commandRegistry stores one set for each
// path and mergedAliases adds to it, so one path holds the aliases of two
// owners and the in-tree declaration beside them. Removing the path takes all
// three, and the in-tree half never comes back.
func TestUnregisterPluginAliasesRemovesOnlyThatOwner(t *testing.T) {
	const payload = `{"router-id":"192.0.2.254","vrp-count":7,"peers":[{"address":"192.0.2.1"}]}`

	t.Run("the name the owner declared stops resolving", func(t *testing.T) {
		declareForRemoval(t)
		UnregisterPluginAliases(testOwner)

		_, _, errMsg := processPipesChecked("show bgp | broad")
		if errMsg == "" {
			t.Fatal("`| broad` still resolves, so the name outlived the owner that declared it")
		}
		requireMentions(t, errMsg, "broad")

		for _, alias := range AliasesForCommand("show bgp") {
			if alias.Name == "broad" {
				t.Errorf("the removed name is still offered: %v", AliasesForCommand("show bgp"))
			}
		}
	})

	t.Run("the in-tree aliases on the same path are untouched", func(t *testing.T) {
		declareForRemoval(t)
		UnregisterPluginAliases(testOwner)

		got := renderThroughPipes(t, "show bgp | brief | json", payload)
		if !strings.Contains(got, "192.0.2.254") {
			t.Errorf("`show bgp | brief` stopped answering what it answered: %s", got)
		}
		got = renderThroughPipes(t, "show bgp | peers | json", payload)
		if !strings.Contains(got, "192.0.2.1") {
			t.Errorf("`show bgp | peers` stopped answering what it answered: %s", got)
		}
	})

	t.Run("the other owner keeps the name it declared", func(t *testing.T) {
		declareForRemoval(t)
		UnregisterPluginAliases(testOwner)

		got := renderThroughPipes(t, "show bgp | rows | json", payload)
		if !strings.Contains(got, "192.0.2.1") {
			t.Errorf("the other owner's alias stopped answering: %s", got)
		}
	})

	t.Run("the owner declares the same name again", func(t *testing.T) {
		declareForRemoval(t)
		UnregisterPluginAliases(testOwner)

		if err := RegisterPluginAliases(testOwner, nil, []PluginAlias{{
			Command: "show bgp",
			Alias:   Alias{Name: "broad", Description: "Declared again", Expansion: "select vrp-count"},
		}}); err != nil {
			t.Fatalf("the owner was refused its own name after it left: %v", err)
		}

		got := renderThroughPipes(t, "show bgp | broad | json", payload)
		if !strings.Contains(got, "vrp-count") {
			t.Errorf("the redeclared alias does not answer: %s", got)
		}
	})
}

// VALIDATES: AC-8 and A-2. An alias declared on a command path is offered on
// that command and on none of the owner's commands below it, and it leaves the
// commands beside it resolving as they did.
// PREVENTS: an alias offered over an answer that cannot carry it. lookupAlias
// reads the LONGEST declared prefix, so a leaf that declares nothing answers its
// nearest declared ancestor, and `| totals` over a row list would leave the row
// whole with nothing reporting why.
func TestPluginAliasDoesNotLeakToSiblingLeaf(t *testing.T) {
	const parent = "show probe counters"
	const leaf = "show probe counters rows"
	const sibling = "show probe other"
	const payload = `{"kind":"probe","vrp-count":7,"rows":[{"address":"192.0.2.1"}]}`

	resetAliasTables(t)

	// The in-tree declaration every command under `show` inherits. It is what
	// makes the barrier observable: a command that inherits it answers `|
	// inherited`, and a command that carries the barrier answers nothing.
	RegisterAliases([]string{"show"}, Alias{Name: "inherited", Description: "In tree", Expansion: "select kind"})

	if err := RegisterPluginAliases(testOwner, []string{parent, leaf, sibling}, []PluginAlias{{
		Command: parent,
		Alias:   Alias{Name: "totals", Description: "The counters alone", Expansion: "select vrp-count"},
	}}); err != nil {
		t.Fatalf("the declaration was refused: %v", err)
	}

	aliases := AliasesForCommand(parent)
	if len(aliases) != 1 || aliases[0].Name != "totals" {
		t.Fatalf("AliasesForCommand(%s) = %v, want the declared alias", parent, aliases)
	}
	got := renderThroughPipes(t, parent+" | totals | json", payload)
	if !strings.Contains(got, "vrp-count") || strings.Contains(got, "192.0.2.1") {
		t.Errorf("the declaring command does not answer its own alias: %s", got)
	}

	// The leaf the owner declared below it answers neither the alias nor the
	// in-tree name it would have inherited.
	if aliases := AliasesForCommand(leaf); len(aliases) != 0 {
		t.Errorf("AliasesForCommand(%s) = %v, want none: the leaf declares no alias of its own", leaf, aliases)
	}
	_, _, errMsg := processPipesChecked(leaf + " | totals")
	if errMsg == "" {
		t.Fatal("the alias reached a command below the one it was declared for")
	}
	requireMentions(t, errMsg, "totals")

	// The barrier covers the commands below the alias and nothing else. The
	// sibling declares no alias, sits below no alias of the owner's, and keeps
	// inheriting.
	aliases = AliasesForCommand(sibling)
	if len(aliases) != 1 || aliases[0].Name != "inherited" {
		t.Errorf("AliasesForCommand(%s) = %v, want the in-tree alias it inherits", sibling, aliases)
	}

	// The barrier is the owner's, so it leaves with the owner and the leaf
	// inherits again.
	UnregisterPluginAliases(testOwner)

	for _, command := range []string{parent, leaf, sibling} {
		aliases := AliasesForCommand(command)
		if len(aliases) != 1 || aliases[0].Name != "inherited" {
			t.Errorf("AliasesForCommand(%s) = %v after removal, want the in-tree alias it inherits", command, aliases)
		}
	}
}

// VALIDATES: AC-10 and AC-11 at their source. AliasesForCommand is the one
// reader completion and help share, and it answers a declared alias with the
// description and the expansion the declaration carried.
// PREVENTS: a name that resolves and is never offered. The completer and the
// help handler each read this function and nothing else, so an answer that
// dropped the declared half would leave the alias discoverable only by an
// operator who already knew it.
func TestAliasesForCommandListsPluginAliases(t *testing.T) {
	const declaring = "show probe counters"

	resetAliasTables(t)

	RegisterAliases([]string{"show"}, Alias{
		Name: "kind", Description: "The kind alone", Expansion: "select kind",
	})

	if err := RegisterPluginAliases(testOwner, []string{declaring}, []PluginAlias{{
		Command: declaring,
		Alias: Alias{
			Name: "totals", Description: "The counters alone", Expansion: "select vrp-count",
		},
	}}); err != nil {
		t.Fatalf("the declaration was refused: %v", err)
	}

	aliases := AliasesForCommand(declaring)
	if len(aliases) != 1 {
		t.Fatalf("AliasesForCommand(%s) = %v, want the declared alias alone", declaring, aliases)
	}

	// Every field the declaration carried reaches the reader. The name is what
	// an operator types, the description is the line beside it, and the
	// expansion is what tells a reader what the name does.
	got := aliases[0]
	want := Alias{Name: "totals", Description: "The counters alone", Expansion: "select vrp-count"}
	if got != want {
		t.Errorf("AliasesForCommand(%s) = %+v, want %+v", declaring, got, want)
	}

	// The same answer reaches the completer, which offers the name and the
	// description in the operator slot of a pipe segment.
	offered, err := completePipeForCommand(declaring, "", "tot")
	if err != nil {
		t.Fatalf("completePipeForCommand(%s, %q): %v", declaring, "tot", err)
	}
	if len(offered) != 1 || offered[0].Text != "totals" || offered[0].Description != want.Description {
		t.Errorf("completePipeForCommand(%s, %q) = %+v, want the declared alias", declaring, "tot", offered)
	}
}

// TestLimitAndExtensiveRegistrationDoesNotCollide proves registering `limit`
// (with Keys) and `extensive` beside `summary` and `peers` aliases on a
// `show bgp`-shaped path succeeds, defensively copies Keys on write and read,
// and refuses invalid key tokens or incompatible argument kinds at both
// RegisterPipeFilters (panic) and RegisterPluginPipeFilters (error).
//
// VALIDATES: spec-fixit-selector-narrows-through-a-pipe A-3, Phase 1 wiring.
// PREVENTS: init-time panics against existing BGP aliases, caller mutation of
// registered Keys slices, or malformed keyed-pipe declarations entering the
// registry.
func TestLimitAndExtensiveRegistrationDoesNotCollide(t *testing.T) {
	resetAliasTables(t)

	RegisterAliases([]string{"show bgp"},
		Alias{Name: "brief", Description: "Brief view", Expansion: "select state"},
		Alias{Name: "peers", Description: "Peer rows", Expansion: "select peers"},
	)

	inputKeys := []string{"Peer"}
	RegisterPipeFilters([]string{"show bgp peer"},
		PipeFilter{Name: "limit", Description: "Narrow peers by selector", Argument: ArgText, Keys: inputKeys},
		PipeFilter{Name: "extensive", Description: "Include full peer detail", Argument: ArgNone},
	)

	// Mutating the caller's slice must not mutate the registry.
	inputKeys[0] = "tampered"
	filters := PipeFiltersForCommand("show bgp peer")
	if len(filters) != 2 || filters[0].Name != "extensive" || filters[1].Name != "limit" {
		t.Fatalf("PipeFiltersForCommand = %+v, want [extensive, limit]", filters)
	}
	if !reflect.DeepEqual(filters[1].Keys, []string{"peer"}) {
		t.Fatalf("limit.Keys = %v, want [peer]", filters[1].Keys)
	}

	// Mutating the returned slice must not mutate the registry.
	filters[1].Keys[0] = "mutated"
	again := PipeFiltersForCommand("show bgp peer")
	if !reflect.DeepEqual(again[1].Keys, []string{"peer"}) {
		t.Fatalf("registry Keys mutated through read: %v", again[1].Keys)
	}

	invalid := []struct {
		name   string
		filter PipeFilter
		want   string
	}{
		{
			name:   "empty key",
			filter: PipeFilter{Name: "limit", Argument: ArgText, Keys: []string{""}},
			want:   "invalid key",
		},
		{
			name:   "whitespace-only key",
			filter: PipeFilter{Name: "limit", Argument: ArgText, Keys: []string{"  "}},
			want:   "invalid key",
		},
		{
			name:   "key containing space",
			filter: PipeFilter{Name: "limit", Argument: ArgText, Keys: []string{"my key"}},
			want:   "invalid key",
		},
		{
			name:   "key with leading and trailing spaces",
			filter: PipeFilter{Name: "limit", Argument: ArgText, Keys: []string{" peer "}},
			want:   "invalid key",
		},
		{
			name:   "key containing pipe",
			filter: PipeFilter{Name: "limit", Argument: ArgText, Keys: []string{"a|b"}},
			want:   "invalid key",
		},
		{
			name:   "key containing quote",
			filter: PipeFilter{Name: "limit", Argument: ArgText, Keys: []string{`a"b`}},
			want:   "invalid key",
		},
		{
			name:   "key containing control character",
			filter: PipeFilter{Name: "limit", Argument: ArgText, Keys: []string{"a\nb"}},
			want:   "invalid key",
		},
		{
			name:   "key starting with hyphen",
			filter: PipeFilter{Name: "limit", Argument: ArgText, Keys: []string{"-peer"}},
			want:   "invalid key",
		},
		{
			name:   "duplicate keys",
			filter: PipeFilter{Name: "limit", Argument: ArgText, Keys: []string{"peer", "Peer"}},
			want:   "duplicate key",
		},
		{
			name:   "keys with ArgNone",
			filter: PipeFilter{Name: "limit", Argument: ArgNone, Keys: []string{"peer"}},
			want:   "must use argument text",
		},
		{
			name:   "keys with ArgCount",
			filter: PipeFilter{Name: "limit", Argument: ArgCount, Keys: []string{"peer"}},
			want:   "must use argument text",
		},
		{
			name:   "keys with ArgPath",
			filter: PipeFilter{Name: "limit", Argument: ArgPath, Keys: []string{"peer"}},
			want:   "must use argument text",
		},
		{
			name:   "generic override with keys",
			filter: PipeFilter{Name: "match", Argument: ArgText, Keys: []string{"peer"}},
			want:   "cannot declare keys",
		},
	}

	for _, tc := range invalid {
		t.Run("in-tree "+tc.name, func(t *testing.T) {
			resetAliasTables(t)
			msg := refusalMessage(t, func() {
				RegisterPipeFilters([]string{"show bad keys"}, tc.filter)
			})
			requireMentions(t, msg, tc.want)
		})
		t.Run("plugin "+tc.name, func(t *testing.T) {
			resetAliasTables(t)
			err := RegisterPluginPipeFilters(testOwner, []string{"show bad keys"}, []PluginPipeFilter{
				{Command: "show bad keys", Filter: tc.filter},
			})
			if err == nil {
				t.Fatalf("RegisterPluginPipeFilters accepted %+v", tc.filter)
			}
			requireMentions(t, err.Error(), tc.want)
			if got := PipeFiltersForCommand("show bad keys"); got != nil {
				t.Errorf("refused plugin registration left filters: %+v", got)
			}
		})
	}
}
