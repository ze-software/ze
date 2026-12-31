// Design: docs/architecture/aaa-tacacs.md -- inner-word authorization for ArgumentCommandLine
// Design: docs/architecture/cli/command-completion.md -- second completer form and path-value hints

package dispatch

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	plugin "github.com/ze-software/ze/internal/component/plugin"
)

type recordingCommandArgsAuthz struct {
	typedCalls  []recordedTypedAuthz
	stringCalls []string
	explicit    []recordedExplicitAuthz
	denyWord    string
}

type recordedTypedAuthz struct {
	cmd      string
	args     []string
	readOnly bool
}

type recordedExplicitAuthz struct {
	path   string
	tokens []string
}

func (a *recordingCommandArgsAuthz) Authorize(_, _, input string, _ bool) bool {
	a.stringCalls = append(a.stringCalls, input)
	if a.denyWord == "" {
		return true
	}
	return !slices.Contains(stringsFieldsFold(input), a.denyWord)
}

func (a *recordingCommandArgsAuthz) AuthorizeCommandArgs(_, _, cmd string, args []string, _ string, readOnly bool) bool {
	a.typedCalls = append(a.typedCalls, recordedTypedAuthz{
		cmd:      cmd,
		args:     slices.Clone(args),
		readOnly: readOnly,
	})
	if a.denyWord == "" {
		return true
	}
	if cmd == a.denyWord {
		return false
	}
	return !slices.Contains(args, a.denyWord)
}

func (a *recordingCommandArgsAuthz) AuthorizeExplicit(_, _, canonicalPath string, tokens []string, _ bool) bool {
	a.explicit = append(a.explicit, recordedExplicitAuthz{
		path:   canonicalPath,
		tokens: slices.Clone(tokens),
	})
	if a.denyWord == "" {
		return true
	}
	return !slices.Contains(tokens, a.denyWord)
}

type recordingStringOnlyAuthz struct {
	inputs []string
}

func (a *recordingStringOnlyAuthz) Authorize(_, _, input string, _ bool) bool {
	a.inputs = append(a.inputs, input)
	return true
}

type recordingAccountant struct {
	starts []string
}

func (a *recordingAccountant) CommandStart(_, _, cmd string) string {
	a.starts = append(a.starts, cmd)
	return "task-1"
}

func (a *recordingAccountant) CommandStop(string, string, string, string) {}

func stringsFieldsFold(s string) []string {
	return slices.Collect(slices.Values(commandFields(s)))
}

func commandFields(s string) []string {
	var fields []string
	start := -1
	for i := range len(s) {
		if s[i] == ' ' {
			if start >= 0 {
				fields = append(fields, s[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		fields = append(fields, s[start:])
	}
	return fields
}

func relayLikeTestDefs() []command.ArgDef {
	deviceName := commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{Mandatory: true}))
	deviceName = deviceName.WithAnchor("device")
	inner := commandtest.Must(command.NewStringArg("command", nil, nil, command.ArgOptions{Mandatory: true, Rest: true}))
	return []command.ArgDef{deviceName, inner}
}

func relaySingleArgTestDefs() []command.ArgDef {
	deviceName := commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{Mandatory: true}))
	deviceName = deviceName.WithAnchor("device")
	inner := commandtest.Must(command.NewStringArg("line", nil, nil, command.ArgOptions{Mandatory: true}))
	return []command.ArgDef{deviceName, inner}
}

func TestArgumentCommandLineRequiresRestLeaf(t *testing.T) {
	d := NewDispatcher()
	name := commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{Mandatory: true}))
	name = name.WithAnchor("device")
	err := d.RegisterWithOptions("request test device run", kioskDone, "Run command", RegisterOptions{
		ArgDefs:             []command.ArgDef{name},
		CompletePathValues:  []string{"name"},
		ArgumentCommandLine: true,
	})
	require.ErrorIs(t, err, ErrArgumentCommandLineRequiresRestLeaf)

	require.NoError(t, d.RegisterWithOptions("request test device run", kioskDone, "Run command", RegisterOptions{
		ArgDefs:             relayLikeTestDefs(),
		ArgumentCommandLine: true,
	}))

	dSingle := NewDispatcher()
	require.NoError(t, dSingle.RegisterWithOptions("request test device run", kioskDone, "Run command", RegisterOptions{
		ArgDefs:             relaySingleArgTestDefs(),
		ArgumentCommandLine: true,
	}))
}

func TestWireAndWithArgCompletionPathValues(t *testing.T) {
	d := NewDispatcher()
	called := false
	require.NoError(t, d.RegisterWithOptions("request test device run", kioskDone, "Run command", RegisterOptions{
		ArgDefs: relayLikeTestDefs(),
		CompleteWithContext: func(*CommandContext, ArgCompletionRequest) ([]Completion, error) {
			called = true
			return []Completion{{Value: "edge-01"}}, nil
		},
		CompleteOnRequest:   true,
		ArgumentCommandLine: true,
		CompletePathValues:  []string{"name"},
	}))

	root := &command.Node{
		Children: map[string]*command.Node{
			"request": {
				Name: "request",
				Children: map[string]*command.Node{
					"test": {
						Name: "test",
						Children: map[string]*command.Node{
							"device": {
								Name: "device",
								Children: map[string]*command.Node{
									"run": {
										Name:       "run",
										WireMethod: "ze-test:device-run",
									},
								},
							},
						},
					},
				},
			},
		},
	}

	var queries []string
	query := func(line string) (string, error) {
		queries = append(queries, line)
		return `{"completions":[{"value":"edge-01"}]}`, nil
	}

	overlay := WithArgCompletion(d, root, query)
	// Source tree stays untouched.
	assert.Nil(t, command.FindNode(root, []string{"request", "test", "device"}).PathValueHints)
	assert.Nil(t, command.FindNode(root, []string{"request", "test", "device", "run"}).ArgumentHints)
	assert.False(t, command.FindNode(root, []string{"request", "test", "device"}).CompleteOnRequest)

	deviceNode := command.FindNode(overlay, []string{"request", "test", "device"})
	require.NotNil(t, deviceNode.PathValueHints)
	assert.True(t, deviceNode.CompleteOnRequest)
	assert.Nil(t, deviceNode.ArgumentHints)

	runNode := command.FindNode(overlay, []string{"request", "test", "device", "run"})
	require.NotNil(t, runNode.ArgumentHints)
	assert.True(t, runNode.CompleteOnRequest)
	assert.True(t, runNode.ArgumentCommandLine)

	hints, err := deviceNode.PathValueHints(command.HintRequest{Partial: "ed"})
	require.NoError(t, err)
	assert.Equal(t, []command.Suggestion{{Text: "edge-01", Type: command.SuggestionValue}}, hints)
	assert.Equal(t, []string{`system command complete args "request test device" ed`}, queries)
	assert.False(t, called)
}

func TestArgumentCommandLineInnerWordAuthz(t *testing.T) {
	runForms := []struct {
		name string
		line string
		want []string
	}{
		{
			name: "quoted command",
			line: `request test device edge-01 run "show bgp peer x"`,
			want: []string{"test", "device", "edge-01", "run", "show", "bgp", "peer", "x"},
		},
		{
			name: "unquoted command",
			line: `request test device edge-01 run show bgp peer x`,
			want: []string{"test", "device", "edge-01", "run", "show", "bgp", "peer", "x"},
		},
		{
			name: "quoted pipe command",
			line: `request test device edge-01 run "show bgp peer | count"`,
			want: []string{"test", "device", "edge-01", "run", "show", "bgp", "peer", "|", "count"},
		},
		{
			name: "unquoted pipe command",
			line: `request test device edge-01 run show bgp peer | count`,
			want: []string{"test", "device", "edge-01", "run", "show", "bgp", "peer", "|", "count"},
		},
		{
			name: "keyword before quoted command",
			line: `request test device edge-01 run command "show bgp peer x"`,
			want: []string{"test", "device", "edge-01", "run", "show", "bgp", "peer", "x"},
		},
	}

	for _, tc := range runForms {
		t.Run("dispatch/"+tc.name, func(t *testing.T) {
			d := NewDispatcher()
			var gotHandlerArgs []string
			handler := func(_ *CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
				val, ok := validated.Value("command")
				require.True(t, ok)
				gotHandlerArgs = []string{val}
				return &plugin.Response{Status: plugin.StatusDone}, nil
			}
			require.NoError(t, d.RegisterWithOptions("request test device run", handler, "Run", RegisterOptions{
				ArgDefs:             relayLikeTestDefs(),
				ArgumentCommandLine: true,
			}))

			authz := &recordingCommandArgsAuthz{}
			acct := &recordingAccountant{}
			d.SetAuthorizer(authz)
			d.SetAccountingHook(acct)

			resp, err := d.Dispatch(kioskCaller(), tc.line)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, resp.Status)
			require.Len(t, authz.typedCalls, 1)
			assert.Equal(t, "request", authz.typedCalls[0].cmd)
			assert.Equal(t, tc.want, authz.typedCalls[0].args)
			assert.NotEmpty(t, gotHandlerArgs)
			// Handler and accounting keep the outer line as typed.
			require.Len(t, acct.starts, 1)
			if tc.name == "quoted command" {
				assert.Equal(t, `show bgp peer x`, gotHandlerArgs[0])
				assert.Contains(t, acct.starts[0], `"show bgp peer x"`)
			}

			// String authorizer receives the expanded words joined.
			strAuthz := &recordingStringOnlyAuthz{}
			d.SetAuthorizer(strAuthz)
			_, err = d.Dispatch(kioskCaller(), tc.line)
			require.NoError(t, err)
			require.Len(t, strAuthz.inputs, 1)
			assert.Equal(t, "request "+slicesJoin(tc.want, " "), strAuthz.inputs[0])
		})
	}

	t.Run("explicit authz and deny parity", func(t *testing.T) {
		d := NewDispatcher()
		require.NoError(t, d.RegisterWithOptions("request test device run", kioskDone, "Run", RegisterOptions{
			ArgDefs:              relayLikeTestDefs(),
			ArgumentCommandLine:  true,
			RequireExplicitAuthz: true,
		}))
		authz := &recordingCommandArgsAuthz{denyWord: "x"}
		ctx := &CommandContext{Username: "operator", Authorizer: authz}
		for _, tc := range runForms[:2] {
			_, err := d.Dispatch(ctx, tc.line)
			require.ErrorIs(t, err, ErrUnauthorized)
			last := authz.explicit[len(authz.explicit)-1]
			assert.Equal(t, append([]string{"request"}, tc.want...), last.tokens)
		}
	})

	t.Run("IsAuthorized and IsAuthorizedCommandArgs and IsAuthorizedExplicit", func(t *testing.T) {
		d := NewDispatcher()
		require.NoError(t, d.RegisterWithOptions("request test device run", kioskDone, "Run", RegisterOptions{
			ArgDefs:             relayLikeTestDefs(),
			ArgumentCommandLine: true,
		}))
		authz := &recordingCommandArgsAuthz{}
		ctx := &CommandContext{Username: "operator", Authorizer: authz}

		assert.True(t, d.IsAuthorized(ctx, `request test device edge-01 run "show bgp peer x"`, false))
		assert.Equal(t, []string{"test", "device", "edge-01", "run", "show", "bgp", "peer", "x"}, authz.typedCalls[0].args)

		assert.True(t, d.IsAuthorizedCommandArgs(ctx, "request test device edge-01 run", []string{"show bgp peer x"}, "*", false))
		assert.Equal(t, []string{"test", "device", "edge-01", "run", "show", "bgp", "peer", "x"}, authz.typedCalls[1].args)

		assert.True(t, d.IsAuthorizedExplicit(ctx, "request test device run", []string{"request", "test", "device", "edge-01", "run", "show bgp peer x"}, false))
		assert.Equal(t, []string{"request", "test", "device", "edge-01", "run", "show", "bgp", "peer", "x"}, authz.explicit[0].tokens)
	})

	t.Run("unparseable inner line refused before authorization", func(t *testing.T) {
		d := NewDispatcher()
		require.NoError(t, d.RegisterWithOptions("request test device run", kioskDone, "Run", RegisterOptions{
			ArgDefs:             relayLikeTestDefs(),
			ArgumentCommandLine: true,
		}))
		authz := &recordingCommandArgsAuthz{}
		d.SetAuthorizer(authz)

		// Outer line closes its outer quotes around a malformed unclosed inner quote.
		_, err := d.Dispatch(kioskCaller(), `request test device edge-01 run "show \"unterminated"`)
		require.Error(t, err)
		assert.Empty(t, authz.typedCalls, "authorizer must not be called for an unparseable inner line")
		assert.Implements(t, (*aaa.CommandArgsAuthorizer)(nil), authz)
	})

	t.Run("single argument command line without rest leaf", func(t *testing.T) {
		d := NewDispatcher()
		var gotLine string
		handler := func(_ *CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
			val, ok := validated.Value("line")
			require.True(t, ok)
			gotLine = val
			return &plugin.Response{Status: plugin.StatusDone}, nil
		}
		require.NoError(t, d.RegisterWithOptions("request test device run", handler, "Run", RegisterOptions{
			ArgDefs:             relaySingleArgTestDefs(),
			ArgumentCommandLine: true,
		}))
		authz := &recordingCommandArgsAuthz{}
		d.SetAuthorizer(authz)
		resp, err := d.Dispatch(kioskCaller(), `request test device edge-01 run "show bgp peer | count"`)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status)
		assert.Equal(t, "show bgp peer | count", gotLine)
		require.Len(t, authz.typedCalls, 1)
		assert.Equal(t, []string{"test", "device", "edge-01", "run", "show", "bgp", "peer", "|", "count"}, authz.typedCalls[0].args)
	})
}

func slicesJoin(parts []string, sep string) string {
	var out string
	for i, part := range parts {
		if i > 0 {
			out += sep
		}
		out += part
	}
	return out
}
