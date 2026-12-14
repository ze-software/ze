package cli

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	ifacepkg "github.com/ze-software/ze/internal/component/iface"
)

// These enter `ze show interface` where the CLI does (command.LookupLocal,
// then command.InvokeLocal on the matched path), so the line is judged as the
// operator's line is before the handler runs. They answer AC-9 of
// spec-cli-command-rationalization-families for the local route: one word
// after the command runs as its view or its `| limit name`, and the shorthand
// answers exactly as the pipe form and the daemon route do.

// showInterfaceWords is the command as the operator types it after `ze`.
var showInterfaceWords = []string{"show", "interface"}

// noArgDefs installs an argument-definition source that declares no leaf for
// any command, as the model declares none for `show interface`, and puts the
// one it replaced back when the test ends.
func noArgDefs(t *testing.T) {
	t.Helper()
	replaced := command.ReplaceArgDefSourceForTest(func(string) ([]command.ArgDef, error) { return nil, nil })
	t.Cleanup(func() { command.ReplaceArgDefSourceForTest(replaced) })
}

// lookupShowInterface answers the handler LookupLocal serves for `ze show
// interface <args>`, and the arguments it hands that handler.
func lookupShowInterface(t *testing.T, args ...string) (command.LocalHandler, []string) {
	t.Helper()
	words := append(append([]string(nil), showInterfaceWords...), args...)
	handler, rest, err := command.LookupLocal(words, func(string) (bool, error) { return false, nil })
	require.NoError(t, err)
	require.NotNil(t, handler, "no local handler serves show interface")
	return handler, rest
}

// invokeShowInterface runs the handler LookupLocal serves for `ze show
// interface <args>` through InvokeLocal, and answers its exit code, stdout
// and stderr.
func invokeShowInterface(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	handler, rest := lookupShowInterface(t, args...)
	return captureStreams(t, func() int { return command.InvokeLocal(ifacepkg.ShowInterfaceCommand, handler, rest) })
}

// judgedShowInterface answers the value the judgment of `ze show interface
// <args>` hands its handler, read by a handler that records it and answers.
func judgedShowInterface(t *testing.T, args ...string) command.ValidatedArgs {
	t.Helper()
	var judged command.ValidatedArgs
	ran := false
	code := command.InvokeLocal(ifacepkg.ShowInterfaceCommand, func(validated command.ValidatedArgs) int {
		judged = validated
		ran = true
		return 0
	}, args)
	require.Equal(t, 0, code, "the judgment refused show interface %q", args)
	require.True(t, ran, "the judgment did not run the handler for show interface %q", args)
	return judged
}

// captureStreams uses files because a host's full interface list can fill a
// pipe before fn returns and the test gets a chance to read it.
func captureStreams(t *testing.T, fn func() int) (code int, stdout, stderr string) {
	t.Helper()
	dir := t.TempDir()
	outWriter, err := os.CreateTemp(dir, "stdout")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, outWriter.Close()) })
	errWriter, err := os.CreateTemp(dir, "stderr")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, errWriter.Close()) })
	savedOut, savedErr := os.Stdout, os.Stderr
	defer func() { os.Stdout, os.Stderr = savedOut, savedErr }()
	os.Stdout, os.Stderr = outWriter, errWriter
	code = fn()
	out, err := os.ReadFile(outWriter.Name())
	require.NoError(t, err)
	errOut, err := os.ReadFile(errWriter.Name())
	require.NoError(t, err)
	return code, string(out), string(errOut)
}

// useShowBackend loads a backend answering ifs under name, and puts the
// backend that was active back when the test ends: the parallel tests of this
// package read the kernel backend the package's init loaded.
func useShowBackend(t *testing.T, name string, ifs []ifacepkg.InterfaceInfo) {
	t.Helper()
	backend := &showBackend{ifs: ifs}
	require.NoError(t, ifacepkg.RegisterBackend(name, func() (ifacepkg.Backend, error) { return backend, nil }))
	previous := ifacepkg.ActiveBackendName()
	require.NoError(t, ifacepkg.LoadBackend(name))
	t.Cleanup(func() {
		if previous == "" {
			if err := ifacepkg.CloseBackend(); err != nil {
				t.Errorf("close backend: %v", err)
			}
			return
		}
		if err := ifacepkg.LoadBackend(previous); err != nil {
			t.Errorf("restore backend %q: %v", previous, err)
		}
	})
}

// TestShowInterfaceLocalWordsArriveAsPipes asks whether the judgment hands the
// local handler a word typed after `show interface` as its pipe form, with no
// token left that the handler could read as an interface name.
//
// VALIDATES: AC-9 on the local route: `errors` runs as `| errors`, `eth0` as
// `| limit name eth0`, leaving no token. An undeclared flag beside the word
// never reaches the handler: the route refuses it by name
// (TestShowInterfaceLocalWordAfterFlagRefused).
// PREVENTS: the handler reading Tokens() for a name and answering every
// interface for `ze show interface eth0` or `ze show interface errors`.
func TestShowInterfaceLocalWordsArriveAsPipes(t *testing.T) {
	noArgDefs(t)

	errorsView := judgedShowInterface(t, "errors")
	require.Len(t, errorsView.PipeOperations(), 1)
	assert.Equal(t, ifacepkg.ShowInterfaceOpErrors, errorsView.PipeOperations()[0].Name)
	assert.Empty(t, errorsView.PipeOperations()[0].Args)
	assert.Empty(t, errorsView.Tokens())

	named := judgedShowInterface(t, "eth0")
	assert.Equal(t, []command.PipeOperation{{Name: ifacepkg.ShowInterfaceOpLimit, Args: []string{ifacepkg.ShowInterfaceKeyName, "eth0"}}}, named.PipeOperations())
	assert.Empty(t, named.Tokens())
}

// TestShowInterfaceLocalJSONWordIsAName pins what the judgment answers for the
// word `json` typed after `show interface` on the local route: the trailing
// output-format keyword reaches this route as an argument, and the name kind
// of the default key accepts it, so it arrives as `| limit name json`.
//
// VALIDATES: what InvokeLocal does with a `json` argument it is handed. The
// `ze <verb>` client hands it none for `ze show interface json`: it turns a
// trailing format word into `| json` before the line reaches here
// (cmdutil.localInvocation), as the daemon route takes it as the format.
// PREVENTS: a change to that judgment going unseen by this route.
func TestShowInterfaceLocalJSONWordIsAName(t *testing.T) {
	noArgDefs(t)
	judged := judgedShowInterface(t, "json")
	assert.Equal(t, []command.PipeOperation{{Name: ifacepkg.ShowInterfaceOpLimit, Args: []string{ifacepkg.ShowInterfaceKeyName, "json"}}}, judged.PipeOperations())
	assert.Empty(t, judged.Tokens())
}

// TestShowInterfaceLocalTwoWordsRefused asks whether two words after `ze show
// interface` are refused before the handler runs, with the `| limit` fix.
//
// VALIDATES: AC-9 (two words refused with the `| limit` fix) on the local route.
// PREVENTS: `ze show interface eth0 extra` answered as one interface or all.
func TestShowInterfaceLocalTwoWordsRefused(t *testing.T) {
	noArgDefs(t)
	code, stdout, stderr := invokeShowInterface(t, "eth0", "extra")
	assert.Equal(t, 1, code)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "fix: show interface | limit name name1")
}

// TestShowInterfaceLocalWordAfterFlagRefused asks whether the flag `--json`,
// alone, before a word or after one, is refused by name before the backend is
// loaded, with the command's help as its fix, and whether a word typed beside
// it is never read as an interface name.
//
// VALIDATES: item 17 of the rationalization (ai/rules/cli.md: no rendering
// flag exists): `--json` is refused by name with the fix `show command help
// "show interface"` and no pipe named in its place, whatever words surround
// it. `brief` alone is the value of the default selector like any other word:
// the judgment hands the handler `| limit name brief` and no token
// (TestShowInterfaceLocalBriefIsAnInterfaceName checks the answer the real
// handler then gives on Linux).
// PREVENTS: a word beside `--json` read as an interface name, `--json` read
// as a rendering flag again, or `brief` recognized as a former spelling.
func TestShowInterfaceLocalWordAfterFlagRefused(t *testing.T) {
	noArgDefs(t)

	for _, args := range [][]string{{"--json"}, {"--json", "brief"}, {"--json", "eth0"}, {"eth0", "--json"}} {
		code, stdout, stderr := invokeShowInterface(t, args...)
		assert.Equal(t, 1, code, "show interface %q", args)
		assert.Empty(t, stdout, "show interface %q", args)
		assert.Contains(t, stderr, `unexpected flag "--json"`, "show interface %q", args)
		assert.Contains(t, stderr, `fix: show command help "show interface"`, "show interface %q", args)
		assert.NotContains(t, stderr, "show interface | json", "show interface %q", args)
	}

	judged := judgedShowInterface(t, "brief")
	assert.Equal(t, []command.PipeOperation{{Name: ifacepkg.ShowInterfaceOpLimit, Args: []string{ifacepkg.ShowInterfaceKeyName, "brief"}}}, judged.PipeOperations())
	assert.Empty(t, judged.Tokens())
}

// TestShowInterfaceLocalUnknownFlagRefused asks whether a flag `show
// interface` does not declare is refused by name before the backend is
// loaded, with the command's help as the fix.
//
// VALIDATES: the local route applies or refuses every token it is handed.
// PREVENTS: an unknown flag dropped unseen.
func TestShowInterfaceLocalUnknownFlagRefused(t *testing.T) {
	noArgDefs(t)
	code, stdout, stderr := invokeShowInterface(t, "--bogus")
	assert.Equal(t, 1, code)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, `unexpected flag "--bogus"`)
	assert.Contains(t, stderr, `fix: show command help "show interface"`)
}

// TestShowInterfaceLocalAnswersAsTheDaemon asks whether each line, typed as
// its one-word shorthand on the local route, answers exactly the payload the
// daemon's `show interface` handler answers for its pipe form.
//
// Method: a backend holding interfaces no host has is loaded; the local line
// is judged as InvokeLocal judges it, answered by the local route's answer
// step, and compared with the daemon RPC's payload for the pipe
// operations of the pipe form. A route that listed every interface for a
// view word or a name, or projected a view itself, would differ.
//
// VALIDATES: AC-9 ("the shorthand and the pipe form give the same answer")
// across both routes, for every view and the default key.
// PREVENTS: `ze show interface errors` answering the plain list.
func TestShowInterfaceLocalAnswersAsTheDaemon(t *testing.T) {
	noArgDefs(t)
	useShowBackend(t, "show-interface-local-test", []ifacepkg.InterfaceInfo{
		{Name: "local-a", Index: 911, Type: "dummy", State: "up", MTU: 1500,
			Stats: &ifacepkg.InterfaceStats{RxErrors: 3, TxDropped: 1}},
		{Name: "local-b", Index: 912, Type: "veth", State: "down", MTU: 9000,
			Stats: &ifacepkg.InterfaceStats{}},
	})

	for _, line := range []struct {
		words []string
		pipes []command.PipeOperation
	}{
		{nil, nil},
		{[]string{"local-a"}, []command.PipeOperation{{Name: "limit", Args: []string{"name", "local-a"}}}},
		{[]string{"errors"}, []command.PipeOperation{{Name: "errors"}}},
		{[]string{"summary"}, []command.PipeOperation{{Name: "summary"}}},
		{[]string{"status"}, []command.PipeOperation{{Name: "status"}}},
		{[]string{"counters"}, []command.PipeOperation{{Name: "counters"}}},
		{[]string{"extensive"}, []command.PipeOperation{{Name: "extensive"}}},
	} {
		judged := judgedShowInterface(t, line.words...)
		query, refusal := ifacepkg.NewShowInterfaceQuery(judged.PipeOperations())
		require.Nil(t, refusal, "show interface %q", line.words)
		answer := answerShowInterface(query)
		require.Equal(t, 0, answer.Code, "show interface %q: %s", line.words, answer.Diagnostic)
		encoded, err := json.Marshal(answer.Payload)
		require.NoError(t, err, "show interface %q", line.words)
		var local any
		require.NoError(t, json.Unmarshal(encoded, &local), "show interface %q: %s", line.words, encoded)
		assert.Equal(t, callShowInterfaceRPC(t, line.pipes), compactJSON(t, local),
			"show interface %q", line.words)
	}
}

// TestShowInterfaceLocalUnknownNameRefused asks whether the local route
// refuses an interface its backend does not hold, as the daemon does, listing
// the ones it holds.
//
// VALIDATES: AC-13's name-kind exception on the local route.
// PREVENTS: an unknown name answered with every interface or no rows.
func TestShowInterfaceLocalUnknownNameRefused(t *testing.T) {
	noArgDefs(t)
	useShowBackend(t, "show-interface-local-unknown-test", []ifacepkg.InterfaceInfo{
		{Name: "local-c", Index: 913, Type: "dummy", State: "up", MTU: 1500},
	})
	query, refusal := ifacepkg.NewShowInterfaceQuery(judgedShowInterface(t, "nosuch0").PipeOperations())
	require.Nil(t, refusal)
	answer := answerShowInterface(query)
	assert.Equal(t, 1, answer.Code)
	assert.Nil(t, answer.Payload)
	assert.Contains(t, answer.Diagnostic, `unknown interface "nosuch0"`)
	assert.Contains(t, answer.Diagnostic, "the interfaces on this host are local-c")
	assert.Contains(t, answer.Diagnostic, "fix: show interface | limit name local-c")
}
