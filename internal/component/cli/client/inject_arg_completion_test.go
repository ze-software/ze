package client

import (
	"errors"
	"testing"

	cmd "github.com/ze-software/ze/internal/component/command"
)

// TestClientAsksTheDaemonForInstanceNames proves `ze cli` offers the instance
// names the daemon answers, after a verb that has a command for an instance,
// though this process knows none of them.
//
// VALIDATES: the names come from `system command complete args "show network
// instance"`, which the daemon authorizes for the user.
// PREVENTS: a client that offers `default` alone.
//
// MUTATION: in instanceNames of the command package, answer NetworkInstances in
// place of the query.
func TestClientAsksTheDaemonForInstanceNames(t *testing.T) {
	t.Cleanup(cmd.EmptyInstanceCommandsForTest())
	t.Cleanup(cmd.ReplaceNetworkInstancesForTest(nil))
	cmd.RegisterInstanceCommand("clear testproto")
	tree := &cmd.Node{Children: map[string]*cmd.Node{
		"show": {Name: "show", Children: map[string]*cmd.Node{
			"network": {Name: "network", Children: map[string]*cmd.Node{"instance": {Name: "instance"}}},
		}},
		"clear": {Name: "clear", Children: map[string]*cmd.Node{"testproto": {Name: "testproto"}}},
	}}
	var asked []string
	wireDaemonArgCompletion(tree, []commandEntry{{Value: "show network instance", Completable: true}}, func(line string) (string, error) {
		asked = append(asked, line)
		return `{"completions":[{"value":"blue"},{"value":"red"}]}`, nil
	})
	offered, err := cmd.NewTreeCompleter(tree).CompleteChecked("clear network instance ")
	if err != nil {
		t.Fatal(err)
	}
	if len(offered) != 2 || offered[0].Text != "blue" || offered[1].Text != "red" {
		t.Errorf("offered %+v, want blue and red", offered)
	}
	if len(asked) != 1 || asked[0] != `system command complete args "show network instance" ""` {
		t.Errorf("asked %q, want one question for the argument of show network instance", asked)
	}
}

// TestDaemonArgCompletionAsksTheDaemon proves the `ze cli` tree completes the
// argument of a command the daemon marks completable by asking the daemon.
//
// Goal: Tab after `request plugin restart` in `ze cli` offers the plugin names
// the daemon answers, and a command not marked completable gets no hint.
// Method: a tree holding both commands, a command list marking only the
// restart command, and a fake daemon that records the line it was asked and
// answers two candidates; then the same fake failing.
func TestDaemonArgCompletionAsksTheDaemon(t *testing.T) {
	tree := &cmd.Node{Children: map[string]*cmd.Node{
		"request": {Name: "request", Children: map[string]*cmd.Node{
			"plugin": {Name: "plugin", Children: map[string]*cmd.Node{
				"restart": {Name: "restart"},
			}},
			"shutdown": {Name: "shutdown"},
		}},
	}}
	commands := []commandEntry{
		{Value: "request plugin restart", Completable: true},
		{Value: "request shutdown"},
	}
	var asked []string
	fail := false
	query := func(line string) (string, error) {
		asked = append(asked, line)
		if fail {
			return "", errors.New("daemon unreachable")
		}
		return `{"completions":[{"value":"alpha","short-help":"configured plugin, not running"},{"value":"beta"}]}`, nil
	}

	wireDaemonArgCompletion(tree, commands, query)

	restart := cmd.FindNode(tree, []string{"request", "plugin", "restart"})
	if restart.ArgumentHints == nil {
		t.Fatal("the restart node got no value hint")
	}
	if shutdown := cmd.FindNode(tree, []string{"request", "shutdown"}); shutdown.ArgumentHints != nil {
		t.Error("a command the daemon does not mark completable got a value hint")
	}

	hints, hintErr := restart.ArgumentHints(cmd.HintRequest{})
	if hintErr != nil {
		t.Fatal(hintErr)
	}
	if len(hints) != 2 || hints[0].Text != "alpha" || hints[1].Text != "beta" {
		t.Fatalf("hints = %+v, want alpha and beta", hints)
	}
	if hints[0].Description != "configured plugin, not running" {
		t.Errorf("hint description = %q, want the daemon's short help", hints[0].Description)
	}
	if hints[0].Type != cmd.SuggestionValue {
		t.Errorf("hint type = %q, want %q", hints[0].Type, cmd.SuggestionValue)
	}
	if len(asked) != 1 || asked[0] != `system command complete args "request plugin restart" ""` {
		t.Errorf("asked %q, want one system command complete args line for the restart command", asked)
	}

	fail = true
	hints, hintErr = restart.ArgumentHints(cmd.HintRequest{})
	if hintErr == nil {
		t.Fatal("an unreachable daemon must return its failure")
	}
	if hintErr.Error() != "daemon unreachable" {
		t.Errorf("wrong daemon failure: %v", hintErr)
	}
	if len(hints) != 0 {
		t.Errorf("an unreachable daemon must offer nothing, got %+v", hints)
	}

	decoded, err := decodeCommandList([]byte(`{"commands":[{"value":"request plugin restart","short-help":"x","completable":true}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 1 || !decoded[0].Completable {
		t.Errorf("decodeCommandList lost the completable flag: %+v", decoded)
	}
}

func TestDaemonArgCompletionOnRequest(t *testing.T) {
	nameDef, err := cmd.NewStringArg("name", nil, nil, cmd.ArgOptions{Anchor: "device", Mandatory: true})
	if err != nil {
		t.Fatal(err)
	}
	cmdDef, err := cmd.NewStringArg("command", nil, nil, cmd.ArgOptions{Mandatory: true, Rest: true})
	if err != nil {
		t.Fatal(err)
	}
	prevArgDefs := cmd.ReplaceArgDefSourceForTest(func(path string) ([]cmd.ArgDef, error) {
		if path == "request fleet command device run" {
			return []cmd.ArgDef{nameDef, cmdDef}, nil
		}
		return nil, nil
	})
	t.Cleanup(func() { cmd.ReplaceArgDefSourceForTest(prevArgDefs) })

	rawList := []byte(`{"commands":[
		{
			"value":"request fleet command device run",
			"short-help":"Run command",
			"completable":true,
			"complete-on-request":true,
			"argument-command-line":true,
			"complete-path-values":["name"]
		},
		{
			"value":"request plugin restart",
			"short-help":"Restart plugin",
			"completable":true
		}
	]}`)
	decoded, err := decodeCommandList(rawList)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 2 {
		t.Fatalf("decoded %d commands, want 2", len(decoded))
	}
	entry := decoded[0]
	if !entry.CompleteOnRequest || !entry.ArgumentCommandLine {
		t.Fatalf("decodeCommandList lost flags: %+v", entry)
	}
	if len(entry.CompletePathValues) != 1 || entry.CompletePathValues[0] != "name" {
		t.Fatalf("decodeCommandList lost complete-path-values: %+v", entry.CompletePathValues)
	}

	// Build a definitionless client command tree using MergeCommandPaths (matching injectPluginCommands)
	// and verify argDefSource + ancestor path-value wiring.
	tree := &cmd.Node{Children: map[string]*cmd.Node{}}
	cmd.MergeCommandPaths(tree, []cmd.CommandEntry{
		{Name: "request fleet command device run", ShortHelp: "Run command"},
		{Name: "request plugin restart", ShortHelp: "Restart plugin"},
	})

	var asked []string
	wireDaemonArgCompletion(tree, decoded, func(line string) (string, error) {
		asked = append(asked, line)
		switch line {
		case `system command complete args "request fleet command device" ed`:
			return `{"completions":[{"value":"edge-01"}]}`, nil
		case `system command complete args "request fleet command device edge-01 run" sh`:
			return `{"completions":[{"value":"show"}]}`, nil
		case `system command complete args "request fleet command device edge-01 run" "show bgp pe"`:
			return `{"completions":[{"value":"peer"}]}`, nil
		case `system command complete args "request plugin restart" al`:
			return `{"completions":[{"value":"alpha"}]}`, nil
		default:
			return `{"completions":[]}`, nil
		}
	})

	completer := cmd.NewTreeCompleter(tree)

	// Ordinary command row without the new fields still completes on typing.
	ordAns, err := completer.CompleteTypingAnswer("request plugin restart al")
	if err != nil {
		t.Fatal(err)
	}
	if ordAns.Pending || len(ordAns.Suggestions) != 1 || ordAns.Suggestions[0].Text != "alpha" {
		t.Fatalf("ordinary typing suggestions = %+v (asked=%q), want [alpha] immediately", ordAns, asked)
	}
	asked = nil

	// Typing sends 0 queries for the path value and both unquoted and quoted command lines.
	for _, typingInput := range []string{
		"request fleet command device ed",
		"request fleet command device edge-01 run sh",
		`request fleet command device edge-01 run "show bgp pe`,
	} {
		ans, err := completer.CompleteTypingAnswer(typingInput)
		if err != nil {
			t.Fatal(err)
		}
		if !ans.Pending || len(asked) != 0 {
			t.Fatalf("typing %q: pending=%v asked=%v, want pending=true and 0 queries", typingInput, ans.Pending, asked)
		}
	}

	// Tab (checked) asks exact system command complete args for path value and inner lines.
	ans, err := completer.CompleteCheckedAnswer("request fleet command device ed")
	if err != nil {
		t.Fatal(err)
	}
	if len(ans.Suggestions) != 1 || ans.Suggestions[0].Text != "edge-01" {
		t.Fatalf("checked path value suggestions = %+v, want [edge-01]", ans.Suggestions)
	}
	ans, err = completer.CompleteCheckedAnswer("request fleet command device edge-01 run sh")
	if err != nil {
		t.Fatal(err)
	}
	if len(ans.Suggestions) != 1 || ans.Suggestions[0].Text != "show" {
		t.Fatalf("checked unquoted command-line suggestions = %+v, want [show]", ans.Suggestions)
	}
	ans, err = completer.CompleteCheckedAnswer(`request fleet command device edge-01 run "show bgp pe`)
	if err != nil {
		t.Fatal(err)
	}
	if len(ans.Suggestions) != 1 || ans.Suggestions[0].Text != "peer" {
		t.Fatalf("checked quoted command-line suggestions = %+v, want [peer]", ans.Suggestions)
	}
	wantAsked := []string{
		`system command complete args "request fleet command device" ed`,
		`system command complete args "request fleet command device edge-01 run" sh`,
		`system command complete args "request fleet command device edge-01 run" "show bgp pe"`,
	}
	if len(asked) != len(wantAsked) {
		t.Fatalf("asked = %q, want %q", asked, wantAsked)
	}
	for i := range wantAsked {
		if asked[i] != wantAsked[i] {
			t.Errorf("asked[%d] = %q, want %q", i, asked[i], wantAsked[i])
		}
	}
}
