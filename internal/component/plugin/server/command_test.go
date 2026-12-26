package server

import (
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/redact"
)

// handlerMarking returns a handler that records it ran in *ran.
func handlerMarking(ran *bool) dispatch.Handler {
	return func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		*ran = true
		return plugin.NewResponse(plugin.StatusDone, nil), nil
	}
}

// TestDispatcherRefusesADuplicateName proves a second builtin cannot take a
// command name another builtin holds.
//
// VALIDATES: AC-11. RegisterWithOptions returns dispatch.ErrCommandHeld for a name
// already held, case-insensitively, the message names the holding owner, and
// the holder's handler stays the one that runs. Register refuses the same way
// and names a holder that declared no owner as such.
// PREVENTS: the silent last-init()-wins overwrite of d.commands, where one
// component's handler replaced another's with no error and no log.
func TestDispatcherRefusesADuplicateName(t *testing.T) {
	d := dispatch.NewDispatcher()

	var firstRan, secondRan bool
	if err := d.RegisterWithOptions("show alpha", handlerMarking(&firstRan), "", dispatch.RegisterOptions{Owner: "ze-alpha:show"}); err != nil {
		t.Fatalf("first registration refused: %v", err)
	}

	err := d.RegisterWithOptions("Show Alpha", handlerMarking(&secondRan), "", dispatch.RegisterOptions{Owner: "ze-intruder:show"})
	if !errors.Is(err, dispatch.ErrCommandHeld) {
		t.Fatalf("second registration of a held name: got %v, want dispatch.ErrCommandHeld", err)
	}
	if !strings.Contains(err.Error(), "ze-alpha:show") {
		t.Errorf("refusal %q does not name the holder ze-alpha:show", err)
	}

	held := d.Lookup("show alpha")
	if held.Owner != "ze-alpha:show" {
		t.Errorf("holder after refusal = %q, want ze-alpha:show", held.Owner)
	}
	if _, err := held.dispatch.Handler(nil, commandtest.Args()); err != nil {
		t.Fatalf("holder handler: %v", err)
	}
	if !firstRan {
		t.Error("the holder's handler did not run")
	}
	if secondRan {
		t.Error("the refused handler ran: the second registration overwrote the first")
	}

	if err := d.Register("show beta", handlerMarking(&firstRan), "beta"); err != nil {
		t.Fatalf("first Register refused: %v", err)
	}
	err = d.Register("show beta", handlerMarking(&secondRan), "beta again")
	if !errors.Is(err, dispatch.ErrCommandHeld) {
		t.Fatalf("second Register of a held name: got %v, want dispatch.ErrCommandHeld", err)
	}
	if !strings.Contains(err.Error(), "declared no owner") {
		t.Errorf("refusal %q does not say the holder declared no owner", err)
	}
}

// TestLoadBuiltinsRefusesADuplicateWireMethod proves the builtin load refuses
// two linked registrations that carry one wire method.
//
// VALIDATES: AC-12, wire-method half. loadBuiltinsWithAliases returns
// ErrWireMethodHeld naming the method, before it registers any path.
// PREVENTS: the bare wireTodispatch.Handler assignment that kept whichever handler came
// last and served it under both owners' names.
func TestLoadBuiltinsRefusesADuplicateWireMethod(t *testing.T) {
	var ran bool
	regs := []dispatch.RPCRegistration{
		{WireMethod: "ze-alpha:dup", dispatch.Handler: handlerMarking(&ran)},
		{WireMethod: "ze-alpha:dup", dispatch.Handler: handlerMarking(&ran)},
	}
	wireToPaths := map[string][]string{"ze-alpha:dup": {"show alpha dup"}}

	d := dispatch.NewDispatcher()
	err := dispatch.LoadBuiltinsWithAliases(d, regs, wireToPaths, nil, nil, nil, nil)
	if !errors.Is(err, dispatch.ErrWireMethodHeld) {
		t.Fatalf("got %v, want ErrWireMethodHeld", err)
	}
	if !strings.Contains(err.Error(), "ze-alpha:dup") {
		t.Errorf("refusal %q does not name the wire method", err)
	}
	if len(d.List()) != 0 {
		t.Errorf("refused load registered %d commands, want 0", len(d.List()))
	}
}

// TestLoadBuiltinsRefusesTwoOwnersOnOnePath proves two wire methods that reach
// one command path cannot both register it.
//
// VALIDATES: AC-12, name half. The second owner gets dispatch.ErrCommandHeld naming the
// first owner's wire method, and the alias load stops there.
// PREVENTS: one owner taking another's command because its init() ran later.
func TestLoadBuiltinsRefusesTwoOwnersOnOnePath(t *testing.T) {
	var ran bool
	regs := []dispatch.RPCRegistration{
		{WireMethod: "ze-alpha:one", dispatch.Handler: handlerMarking(&ran)},
		{WireMethod: "ze-beta:one", dispatch.Handler: handlerMarking(&ran)},
	}
	wireToPaths := map[string][]string{
		"ze-alpha:one": {"show shared"},
		"ze-beta:one":  {"show shared"},
	}

	err := dispatch.LoadBuiltinsWithAliases(dispatch.NewDispatcher(), regs, wireToPaths, nil, nil, nil, nil)
	if !errors.Is(err, dispatch.ErrCommandHeld) {
		t.Fatalf("got %v, want dispatch.ErrCommandHeld", err)
	}
	if !strings.Contains(err.Error(), "ze-alpha:one") {
		t.Errorf("refusal %q does not name the holder ze-alpha:one", err)
	}
}

// TestNewServerRefusesABuiltinCollision proves the server refuses to serve
// when two linked builtins carry one wire method.
//
// VALIDATES: AC-12 at the real startup path: NewServer returns the
// ErrWireMethodHeld refusal instead of a server.
// PREVENTS: a daemon that starts with one owner's command silently served by
// another owner's handler.
func TestNewServerRefusesABuiltinCollision(t *testing.T) {
	saved := dispatch.AllBuiltinRPCs()

	var held dispatch.RPCRegistration
	for _, reg := range saved {
		if reg.WireMethod == "ze-plugin:system-daemon-reload" {
			held = reg
		}
	}
	if held.WireMethod == "" {
		t.Fatal("ze-plugin:system-daemon-reload is not linked; the test needs a registration the server package owns")
	}
	t.Cleanup(dispatch.SwapBuiltinRPCs(append(saved, held)))

	s, err := NewServer(&ServerConfig{}, nil)
	if !errors.Is(err, dispatch.ErrWireMethodHeld) {
		t.Fatalf("NewServer with a duplicated wire method: got (%v, %v), want ErrWireMethodHeld", s, err)
	}
}

// TestLoadBuiltinsServesLocalCommands proves the dispatcher serves every
// local-data command a YANG ze:command node declares, derived from the
// registries rather than from a list.
//
// VALIDATES: AC-4, AC-11 (bridge half). For each local-data registration
// linked into this binary whose exact path a YANG node declares, the
// dispatcher holds a command under that path, owned by the node's wire
// method, ReadOnly as the verb says unless the registration declares
// NotReadOnly, with the node's argument definitions. At least one is checked,
// so the test cannot pass on an empty population.
// PREVENTS: a local-data command answering only on `ze` while every daemon
// surface (MCP, REST, gRPC, SSH, web) reports it unknown.
func TestLoadBuiltinsServesLocalCommands(t *testing.T) {
	d, wireToPaths := localBridgeDispatcher(t)
	declared := make(map[string]string)
	for wire, paths := range wireToPaths {
		for _, path := range paths {
			declared[path] = wire
		}
	}
	loader, err := yang.DefaultLoader()
	if err != nil {
		t.Fatal(err)
	}
	argDefs := yang.PathToArgDefs(loader)

	checked := 0
	for _, entry := range command.ListLocal() {
		wire, hasNode := declared[entry.Path]
		if !hasNode {
			continue
		}
		handler, rest := command.LookupLocalData(strings.Fields(entry.Path))
		if handler == nil || len(rest) != 0 {
			continue
		}
		checked++
		cmd := d.Lookup(entry.Path)
		if cmd == nil {
			t.Errorf("%q: local-data command with YANG node %s is not served by the dispatcher", entry.Path, wire)
			continue
		}
		if cmd.Name != entry.Path {
			t.Errorf("%q: served under %q, want its own path", entry.Path, cmd.Name)
		}
		if cmd.Owner != wire {
			t.Errorf("%q: owner %q, want the node's wire method %q", entry.Path, cmd.Owner, wire)
		}
		wantReadOnly := dispatch.IsReadOnlyPath(entry.Path) && !entry.Meta.NotReadOnly
		if cmd.ReadOnly != wantReadOnly {
			t.Errorf("%q: ReadOnly %v, want %v", entry.Path, cmd.ReadOnly, wantReadOnly)
		}
		if len(cmd.ArgDefs) != len(argDefs[entry.Path]) {
			t.Errorf("%q: %d argument definitions, want the node's %d", entry.Path, len(cmd.ArgDefs), len(argDefs[entry.Path]))
		}
	}
	if checked == 0 {
		t.Fatal("no local-data command with a YANG node is linked into this binary: the check proved nothing")
	}
	t.Logf("%d local-data commands served by the dispatcher", checked)
}

// TestAccountingRecordsMaskedContent proves the accounting record of a command
// line that carries caller bytes holds the placeholder in place of them.
//
// VALIDATES: AC-8 of spec-data-store-maintenance-through-the-daemon, its
// accounting half. The START and STOP records of `update data key <key>
// content <base64>` and `update data config name <name> content <base64>` hold
// the command path, the key or name, and redact.Placeholder, on the text
// accountant, on the typed accountant, and on the typed inter-plugin route.
// PREVENTS: a credential written through the daemon reaching the TACACS+
// accounting server in clear.
// Method: dispatch each line with a capturing accountant and compare the
// records with the masked line. Accounting runs at admission, before lookup and
// validation (BeginAccounting), so the test registers no handler and does not
// judge the dispatch result: phase 5 builds the commands themselves.
func TestAccountingRecordsMaskedContent(t *testing.T) {
	const content = "c2VjcmV0LWNyZWRlbnRpYWw="
	cases := []struct {
		command string
		args    []string
	}{
		{command: "update data key", args: []string{"meta/ddos-flowspec/announcement", "content", content}},
		{command: "update data config", args: []string{"name", "router.conf", "content", content}},
	}
	for _, c := range cases {
		line := c.command + " " + strings.Join(c.args, " ")
		masked := strings.TrimSuffix(line, content) + redact.Placeholder
		maskedTokens := strings.Fields(masked)

		t.Run(c.command+" text accountant", func(t *testing.T) {
			d := dispatch.NewDispatcher()
			acct := &fakeAccountant{}
			d.SetAccountingHook(acct)
			// The dispatch result is not this test's question: see Method.
			_, _ = d.Dispatch(&dispatch.CommandContext{Username: "alice"}, line)
			assertRecords(t, "START", acct.starts, masked, content)
			assertRecords(t, "STOP", acct.stops, masked, content)
		})

		t.Run(c.command+" typed accountant", func(t *testing.T) {
			d := dispatch.NewDispatcher()
			acct := &typedAccountingCapture{}
			d.SetAccountingHook(acct)
			// The dispatch result is not this test's question: see Method.
			_, _ = d.Dispatch(&dispatch.CommandContext{Username: "alice"}, line)
			assertTokenRecords(t, "START", acct.startTokens, maskedTokens)
			assertTokenRecords(t, "STOP", acct.stopTokens, maskedTokens)
		})

		t.Run(c.command+" typed inter-plugin route", func(t *testing.T) {
			d := dispatch.NewDispatcher()
			acct := &typedAccountingCapture{}
			d.SetAccountingHook(acct)
			stop := d.beginAccountingArgs(&dispatch.CommandContext{Username: "alice"}, c.command, c.args, "")
			stop()
			assertTokenRecords(t, "START", acct.startTokens, maskedTokens)
			assertTokenRecords(t, "STOP", acct.stopTokens, maskedTokens)
		})
	}
}

// assertRecords checks that a text accountant recorded exactly one line, the
// masked one, and that the content appears in no record.
func assertRecords(t *testing.T, kind string, got []string, want, content string) {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("%s records = %q, want one", kind, got)
	}
	if got[0] != want {
		t.Errorf("%s record = %q, want %q", kind, got[0], want)
	}
	if strings.Contains(got[0], content) {
		t.Errorf("%s record carries the content: %q", kind, got[0])
	}
}

// assertTokenRecords checks that a typed accountant recorded exactly one token
// list, the masked one.
func assertTokenRecords(t *testing.T, kind string, got [][]string, want []string) {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("%s records = %q, want one", kind, got)
	}
	if strings.Join(got[0], "\x00") != strings.Join(want, "\x00") {
		t.Errorf("%s tokens = %q, want %q", kind, got[0], want)
	}
}

// TestBuiltinPeerGuardChecksEffectiveSelector proves that admission requires the
// exact leaf the dispatcher reads, including when a caller has no wire owner.
// VALIDATES: the rejected spelling is neither served nor reserved. A corrected
// registration can claim it. A held name retains its original owner.
// PREVENTS: a command the operator cannot target, or a valid command lost on retry.
func TestBuiltinPeerGuardChecksEffectiveSelector(t *testing.T) {
	const path = "request model check"
	const owner = "ze-test:model-check"
	selector := commandtest.Must(command.NewStringArg(dispatch.SelectorLeaf, nil, nil, command.ArgOptions{}))
	name := commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{Mandatory: true}))
	wrongCase := commandtest.Must(command.NewStringArg("Selector", nil, nil, command.ArgOptions{}))
	for _, tc := range []struct {
		label string
		defs  []command.ArgDef
		owner string
	}{
		{"nil", nil, owner},
		{"empty", []command.ArgDef{}, owner},
		{"mandatory name", []command.ArgDef{name}, owner},
		{"case-sensitive", []command.ArgDef{wrongCase}, owner},
		{"anonymous", nil, ""},
	} {
		t.Run(tc.label, func(t *testing.T) {
			d := dispatch.NewDispatcher()
			opts := dispatch.RegisterOptions{RequiresSelector: true, ArgDefs: tc.defs, Owner: tc.owner}
			err := d.RegisterWithOptions(path, nil, "", opts)
			requirePeerGuardModelRefusal(t, err, path, tc.owner)
			require.Nil(t, d.Lookup(path))
			require.NotContains(t, d.sortedKeys, path)
			require.False(t, d.Registry().builtins[path], "the rejected name must remain available to a process")
			opts.ArgDefs = []command.ArgDef{selector.WithAnchor("model")}
			require.NoError(t, d.RegisterWithOptions(path, nil, "", opts))
			require.True(t, d.Lookup(path).RequiresSelector)
		})
	}

	t.Run("caller supplies the peer out of band", func(t *testing.T) {
		d := dispatch.NewDispatcher()
		var peer string
		handler := func(ctx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			peer = ctx.PeerSelector()
			return plugin.NewResponse(plugin.StatusDone, nil), nil
		}
		opts := dispatch.RegisterOptions{RequiresSelector: true, ArgDefs: []command.ArgDef{selector, name}}
		require.NoError(t, d.RegisterWithOptions(path, handler, "", opts))
		ctx := &dispatch.CommandContext{Peer: "192.0.2.17"}
		_, err := d.Dispatch(ctx, path)
		require.ErrorContains(t, err, "required argument missing: name")
		require.Empty(t, peer, "an out-of-band peer cannot fill the independent name leaf")
		_, err = d.Dispatch(ctx, path+" name example")
		require.NoError(t, err)
		require.Equal(t, ctx.Peer, peer)
	})

	t.Run("unflagged forms and held-name precedence", func(t *testing.T) {
		d := dispatch.NewDispatcher()
		for _, candidate := range []struct {
			path string
			defs []command.ArgDef
		}{
			{path, []command.ArgDef{name}},
			{"show model check", []command.ArgDef{selector}},
		} {
			require.NoError(t, d.RegisterWithOptions(candidate.path, nil, "", dispatch.RegisterOptions{Owner: owner, ArgDefs: candidate.defs}))
			require.False(t, d.Lookup(candidate.path).RequiresSelector)
		}
		err := d.RegisterWithOptions(strings.ToUpper(path), nil, "", dispatch.RegisterOptions{Owner: "ze-other:claim", RequiresSelector: true})
		require.ErrorIs(t, err, dispatch.ErrCommandHeld)
		require.ErrorContains(t, err, owner)
		require.Equal(t, owner, d.Lookup(path).Owner)
	})
}

func requirePeerGuardModelRefusal(t *testing.T, err error, path, owner string) {
	t.Helper()
	require.ErrorIs(t, err, dispatch.ErrSelectorLeafMissing)
	require.ErrorContains(t, err, path)
	require.ErrorContains(t, err, "cannot serve")
	require.ErrorContains(t, err, "cannot start")
	if owner != "" {
		require.ErrorContains(t, err, owner)
	}
	require.ErrorContains(t, err, "remove RequiresSelector")
	require.ErrorContains(t, err, "declare or inherit the selector leaf")
	require.ErrorContains(t, err, "fix: Contact your Ze maintainer for a corrected build.")
}

// TestBuiltinPeerGuardChecksEachAlias exercises both orders so validating only
// the canonical path, first spelling, or last spelling cannot pass.
// PREVENTS: a valid sibling alias masking a command that no operator can target.
func TestBuiltinPeerGuardChecksEachAlias(t *testing.T) {
	const owner = "ze-test:model-check"
	const first = "request model first"
	const second = "request model second"
	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	paths := yang.WireMethodToPaths(loader)
	defs := yang.PathToArgDefs(loader)
	selector := commandtest.Must(command.NewStringArg(dispatch.SelectorLeaf, nil, nil, command.ArgOptions{}))
	defs[first] = []command.ArgDef{selector}
	defs[second] = []command.ArgDef{selector.WithAnchor("model")}
	reg := dispatch.RPCRegistration{WireMethod: owner, RequiresSelector: true}
	// An unmapped registration represents a command outside this build.
	regs := []dispatch.RPCRegistration{reg, {WireMethod: "ze-test:absent", RequiresSelector: true}}
	paths[owner] = []string{first, second}
	d := dispatch.NewDispatcher()
	require.NoError(t, dispatch.LoadBuiltinsWithAliases(d, regs, paths, nil, nil, defs, nil))
	for _, path := range paths[owner] {
		cmd := d.Lookup(path)
		require.NotNil(t, cmd)
		require.True(t, cmd.RequiresSelector)
		require.Equal(t, defs[path], cmd.ArgDefs)
	}
	delete(defs, second)
	for _, order := range [][]string{{first, second}, {second, first}} {
		paths[owner] = order
		d = dispatch.NewDispatcher()
		err = dispatch.LoadBuiltinsWithAliases(d, regs, paths, nil, nil, defs, nil)
		requirePeerGuardModelRefusal(t, err, second, owner)
		require.Nil(t, d.Lookup(second))
		require.NoError(t, d.Register(second, nil, "corrected"))
	}
	err = dispatch.LoadBuiltinsWithAliases(dispatch.NewDispatcher(), []dispatch.RPCRegistration{reg, reg}, paths, nil, nil, defs, nil)
	require.ErrorIs(t, err, dispatch.ErrWireMethodHeld)
}

// TestBuiltinStartupRefusesUnmodeledPeerGuard restores the historical erroneous
// restart flag only in a child process. The public loader and the same
// constructor both startup services call must refuse the actual linked model.
// PREVENTS: either loader publishing a restart whose required peer cannot be named.
func TestBuiltinStartupRefusesUnmodeledPeerGuard(t *testing.T) {
	const child = "ZE_TEST_RESTART_WITH_PEER_GUARD"
	const owner = "ze-plugin:system-plugin-restart"
	const path = "request plugin restart"
	if os.Getenv(child) != "1" {
		executable, err := os.Executable()
		require.NoError(t, err)
		cmd := exec.dispatch.CommandContext(t.Context(), executable, "-test.run=^TestBuiltinStartupRefusesUnmodeledPeerGuard$")
		cmd.Env = append(os.Environ(), child+"=1")
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
		return
	}

	server, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)
	require.NotNil(t, server.Dispatcher().Lookup(path))
	rpcs := dispatch.AllBuiltinRPCs()
	i := slices.IndexFunc(rpcs, func(reg dispatch.RPCRegistration) bool { return reg.WireMethod == owner })
	require.NotEqual(t, -1, i, "the linked restart declaration is the reproduction")
	require.False(t, rpcs[i].RequiresSelector)
	rpcs[i].RequiresSelector = true
	t.Cleanup(dispatch.SwapBuiltinRPCs(rpcs))
	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	t.Run("public loader", func(t *testing.T) {
		d := dispatch.NewDispatcher()
		err := dispatch.LoadBuiltins(d, yang.WireMethodToPath(loader), nil, nil, yang.PathToArgDefs(loader), yang.BuildCommandTree(loader))
		requirePeerGuardModelRefusal(t, err, path, owner)
		require.Nil(t, d.Lookup(path))
	})
	t.Run("constructor", func(t *testing.T) {
		server, err := NewServer(&ServerConfig{}, nil)
		require.ErrorContains(t, err, "builtin commands")
		require.Nil(t, server)
		requirePeerGuardModelRefusal(t, err, path, owner)
	})
}

// TestMissingPeerFixPreservesInlineValues checks the suggested line against
// the same dispatcher that read the request. The ID and name were bound while
// matching the path, before validation received its empty argument tail.
// PREVENTS: a selector fix dropping another typed target or splitting quoted data.
func TestMissingPeerFixPreservesInlineValues(t *testing.T) {
	const path = "request target apply id name"
	const id = "group alpha"
	const name = "bravo|charlie"
	defs := []command.ArgDef{
		commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true, Anchor: "target"})),
		commandtest.Must(command.NewStringArg("id", nil, nil, command.ArgOptions{Mandatory: true})),
		commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{Mandatory: true})),
	}
	d := dispatch.NewDispatcher()
	var gotPeer, gotID, gotName string
	handler := func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		gotPeer = ctx.Peer
		gotID, _ = args.Value("id")
		gotName, _ = args.Value("name")
		return plugin.NewResponse(plugin.StatusDone, nil), nil
	}
	require.NoError(t, d.RegisterWithOptions(path, handler, "", dispatch.RegisterOptions{RequiresSelector: true, ArgDefs: defs}))
	_, err := d.Dispatch(&dispatch.CommandContext{}, `request target apply id "group alpha" name "bravo|charlie"`)
	require.ErrorContains(t, err, path+" requires a selector")
	require.Empty(t, gotPeer)
	_, fix, found := strings.Cut(err.Error(), "\nfix: ")
	require.True(t, found)
	require.Equal(t, `request target <selector> apply id "group alpha" name "bravo|charlie"`, fix)
	_, err = d.Dispatch(&dispatch.CommandContext{}, strings.Replace(fix, "<selector>", "edge-7", 1))
	require.NoError(t, err)
	require.Equal(t, "edge-7", gotPeer)
	require.Equal(t, id, gotID)
	require.Equal(t, name, gotName)
}

// TestMissingPeerFixMasksInlineCredentials checks the same redaction the
// argument tail gets for a sensitive leaf name and a sensitive path anchor.
// PREVENTS: a missing-selector notice exposing data the operator already typed.
func TestMissingPeerFixMasksInlineCredentials(t *testing.T) {
	const path = "request target password plaintext-token apply"
	const password = "example protected phrase"
	const token = "second|sensitive"
	defs := []command.ArgDef{
		commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true, Anchor: "target"})),
		commandtest.Must(command.NewStringArg("password", nil, nil, command.ArgOptions{Mandatory: true})),
		commandtest.Must(command.NewStringArg("payload", nil, nil, command.ArgOptions{Mandatory: true, Anchor: "plaintext-token"})),
	}
	d := dispatch.NewDispatcher()
	var ran bool
	require.NoError(t, d.RegisterWithOptions(path, handlerMarking(&ran), "", dispatch.RegisterOptions{RequiresSelector: true, ArgDefs: defs}))
	ctx := &dispatch.CommandContext{}
	_, err := d.Dispatch(ctx, `request target password "example protected phrase" plaintext-token "second|sensitive" apply`)
	require.ErrorContains(t, err, path+" requires a selector")
	require.False(t, ran)
	require.NotContains(t, err.Error(), "protected")
	require.NotContains(t, err.Error(), "sensitive")
	require.True(t, strings.HasSuffix(err.Error(), "fix: request target <selector> password "+redact.Placeholder+" plaintext-token "+redact.Placeholder+" apply"))
	require.Equal(t, password, ctx.Selector("password"), "rendering the error must not mutate the caller's bindings")
	require.Equal(t, token, ctx.Selector("payload"))
}
