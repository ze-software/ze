// Design: docs/architecture/api/process-protocol.md -- Stage 1 command example validation and lifecycle
// Related: startup.go -- validateExampleDecls and registerPluginExamples
// Related: stage1_checks.go -- command-examples check entry
// Related: system.go -- BuildCommandHelp examples field and system command help examples

package server

import (
	"context"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestStage1ValidateExampleDecls verifies Stage 1 command-examples validation
// across numeric bounds, control-character bans, prefix rules, duplicate
// refusal, clamping, JudgeDeclaration parity, live plugin lifecycle
// registration and withdrawal, BuildCommandHelp exposure, rollback on Stage 1
// failure, conflict refusal without panicking, and real init()-registered
// canonical examples on `system command help`.
//
// VALIDATES: spec-cli-catalog-and-pipe-gates AC-3 -- Stage 1 plugin example
// validation, rollback, lifecycle cleanup, and BuildCommandHelp exposure.
// PREVENTS: invalid or conflicting plugin examples panicking the daemon,
// leaking into undeclared commands, or surviving plugin stop to block restart.
func TestStage1ValidateExampleDecls(t *testing.T) {
	t.Run("system command help registers canonical examples", func(t *testing.T) {
		resp := BuildCommandHelp(CommandHelpText{Name: cmdSystemCommandHelp, Source: sourceBuiltin})
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok)
		examples, ok := data[fieldExamples].([]command.CommandExample)
		require.True(t, ok, "BuildCommandHelp(%q) missing examples: %#v", cmdSystemCommandHelp, data)
		require.GreaterOrEqual(t, len(examples), 2)
		assert.Equal(t, `system command help name "system command list"`, examples[0].Command)
		assert.NotEmpty(t, examples[0].Summary)
		assert.Equal(t, `system command help name "system command list" | json`, examples[1].Command)
		assert.NotEmpty(t, examples[1].Summary)
	})

	t.Run("bounds and control characters", func(t *testing.T) {
		const (
			validCmd     = "show ok"
			validSummary = "Show ok status."
			over512Err   = "513 bytes (max 512)"
		)

		makeDistinctExamples := func(count int) []rpc.CommandExampleDecl {
			out := make([]rpc.CommandExampleDecl, count)
			for i := range count {
				out[i] = rpc.CommandExampleDecl{
					Command: validCmd + " | first " + strconv.Itoa(i+1),
					Summary: "Example " + strconv.Itoa(i+1),
				}
			}
			return out
		}

		at512Summary := strings.Repeat("a", command.MaxExampleFieldBytes)
		at513Summary := strings.Repeat("a", command.MaxExampleFieldBytes+1)
		at512Cmd := validCmd + " " + strings.Repeat("x", command.MaxExampleFieldBytes-len(validCmd)-1)
		at513Cmd := validCmd + " " + strings.Repeat("x", command.MaxExampleFieldBytes-len(validCmd))

		cases := []struct {
			name     string
			commands []rpc.CommandDecl
			wantErr  []string
		}{
			{
				name:     "nil examples valid",
				commands: []rpc.CommandDecl{{Name: validCmd}},
			},
			{
				name:     "16 examples at upper bound valid",
				commands: []rpc.CommandDecl{{Name: validCmd, Examples: makeDistinctExamples(command.MaxExamplesPerCommand)}},
			},
			{
				name:     "17 examples past upper bound refused",
				commands: []rpc.CommandDecl{{Name: validCmd, Examples: makeDistinctExamples(command.MaxExamplesPerCommand + 1)}},
				wantErr:  []string{validCmd, "17", "16"},
			},
			{
				name: "512 bytes valid",
				commands: []rpc.CommandDecl{{
					Name:     validCmd,
					Examples: []rpc.CommandExampleDecl{{Command: at512Cmd, Summary: at512Summary}},
				}},
			},
			{
				name: "513-byte command refused",
				commands: []rpc.CommandDecl{{
					Name:     validCmd,
					Examples: []rpc.CommandExampleDecl{{Command: at513Cmd, Summary: validSummary}},
				}},
				wantErr: []string{"command", over512Err},
			},
			{
				name: "513-byte summary refused",
				commands: []rpc.CommandDecl{{
					Name:     validCmd,
					Examples: []rpc.CommandExampleDecl{{Command: validCmd, Summary: at513Summary}},
				}},
				wantErr: []string{"summary", over512Err},
			},
			{
				name: "control character in summary refused",
				commands: []rpc.CommandDecl{{
					Name:     validCmd,
					Examples: []rpc.CommandExampleDecl{{Command: validCmd, Summary: "bad\x1b[31m"}},
				}},
				wantErr: []string{"summary", "control character 0x1b"},
			},
			{
				name: "leading ze prefix refused",
				commands: []rpc.CommandDecl{{
					Name:     validCmd,
					Examples: []rpc.CommandExampleDecl{{Command: "ze " + validCmd, Summary: validSummary}},
				}},
				wantErr: []string{`leading "ze " prefix`},
			},
			{
				name: "wrong command prefix refused",
				commands: []rpc.CommandDecl{{
					Name:     validCmd,
					Examples: []rpc.CommandExampleDecl{{Command: "show other", Summary: validSummary}},
				}},
				wantErr: []string{"must start with command path", validCmd},
			},
			{
				name: "duplicate command refused",
				commands: []rpc.CommandDecl{{
					Name: validCmd,
					Examples: []rpc.CommandExampleDecl{
						{Command: validCmd + " | json", Summary: "First."},
						{Command: validCmd + " | json", Summary: "Second."},
					},
				}},
				wantErr: []string{"duplicate example"},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var err error
				require.NotPanics(t, func() {
					err = validateExampleDecls(tc.commands)
				})
				judgement := JudgeDeclaration("example-bounds-plugin", &rpc.DeclareRegistrationInput{
					ProtocolVersion: rpc.ProtocolVersion,
					Commands:        tc.commands,
				})
				verdict := verdictNamed(t, judgement, "command-examples")

				if len(tc.wantErr) == 0 {
					require.NoError(t, err)
					require.NoError(t, verdict.Err)
					return
				}
				require.Error(t, err)
				require.Error(t, verdict.Err)
				for _, want := range tc.wantErr {
					assert.Contains(t, err.Error(), want)
					assert.Contains(t, verdict.Err.Error(), want)
				}
			})
		}

		longErr := validateExampleDecls([]rpc.CommandDecl{{
			Name: strings.Repeat("z", 4096),
			Examples: []rpc.CommandExampleDecl{{
				Command: strings.Repeat("c", 4096),
				Summary: validSummary,
			}},
		}})
		require.Error(t, longErr)
		assert.Less(t, len(longErr.Error()), 512, "refusal must clamp untrusted plugin strings: %q", longErr.Error())
	})

	t.Run("lifecycle help exposure rollback and conflict without panic", func(t *testing.T) {
		snap := registry.Snapshot()
		registry.Reset()
		t.Cleanup(func() { registry.Restore(snap) })
		t.Cleanup(command.EmptyExamplesForTest())

		const (
			pluginName     = "lifecycle-examples"
			visibleCmd     = "show lifecycle example visible"
			hiddenCmd      = "request lifecycle example hidden"
			undeclaredCmd  = "show lifecycle example none"
			rollbackPlugin = "lifecycle-examples-rollback"
			rollbackCmd    = "show lifecycle example rollback"
			conflictPlugin = "lifecycle-examples-conflict"
			conflictCmd    = "show lifecycle example conflict"
		)

		visibleExamples := []sdk.CommandExampleDecl{
			{Command: visibleCmd, Summary: "Show visible lifecycle example output."},
			{Command: visibleCmd + " | json", Summary: "Show visible lifecycle example output as JSON."},
		}
		hiddenExamples := []sdk.CommandExampleDecl{
			{Command: hiddenCmd, Summary: "Run hidden lifecycle example."},
		}

		registerLifecyclePlugin(t, pluginName, nil, func(conn net.Conn) int {
			p := sdk.NewWithConn(pluginName, conn)
			err := p.Run(context.Background(), &sdk.Registration{
				Commands: []sdk.CommandDecl{
					{
						Name:      visibleCmd,
						ShortHelp: "Visible command with declared examples.",
						Examples:  visibleExamples,
					},
					{
						Name:      hiddenCmd,
						ShortHelp: "Hidden command with declared examples.",
						Examples:  hiddenExamples,
					},
					{
						Name:      undeclaredCmd,
						ShortHelp: "Visible command without examples.",
					},
				},
			})
			if err != nil {
				return 1
			}
			return 0
		})

		s, spawner := newLifecycleStartupServer(t)
		// The hidden command is hidden by ze:hidden on its node (AC-100).
		bindCommandNodes(s.dispatcher.Registry(),
			commandNodeFixture{path: visibleCmd, summary: "Visible command with declared examples."},
			commandNodeFixture{path: hiddenCmd, summary: "Hidden command with declared examples.", hidden: true},
			commandNodeFixture{path: undeclaredCmd, summary: "Visible command without examples."},
		)
		configs := []plugin.PluginConfig{{Name: pluginName, Internal: true, Encoder: plugin.EncodingJSON}}
		require.NoError(t, s.runPluginPhase(configs))

		ctx := &CommandContext{Server: s}

		// Visible command emits "examples" in CommandHelpResponse.
		visResp, err := CommandHelpResponse(ctx, systemCommandHelpArgs(t, visibleCmd), leafName)
		require.NoError(t, err)
		visData, ok := visResp.Data.(plugin.Map)
		require.True(t, ok)
		wantVisible := []command.CommandExample{
			{Command: visibleExamples[0].Command, Summary: visibleExamples[0].Summary},
			{Command: visibleExamples[1].Command, Summary: visibleExamples[1].Summary},
		}
		assert.Equal(t, wantVisible, visData[fieldExamples])

		// Hidden command answers exact lookup while staying omitted from visible entries.
		hidResp, err := CommandHelpResponse(ctx, systemCommandHelpArgs(t, hiddenCmd), leafName)
		require.NoError(t, err)
		hidData, ok := hidResp.Data.(plugin.Map)
		require.True(t, ok)
		wantHidden := []command.CommandExample{
			{Command: hiddenExamples[0].Command, Summary: hiddenExamples[0].Summary},
		}
		assert.Equal(t, wantHidden, hidData[fieldExamples])

		hidden := s.dispatcher.Registry().Lookup(hiddenCmd)
		require.NotNil(t, hidden)
		assert.True(t, hidden.Hidden, "hidden command's row must be marked hidden, so no client tree lists it")
		offered := make(map[string]bool)
		for _, completion := range s.dispatcher.Registry().Complete("") {
			offered[completion.Value] = true
		}
		assert.True(t, offered[visibleCmd], "visible command must be offered")
		assert.False(t, offered[hiddenCmd], "hidden command must stay out of visible entries")

		// Undeclared command omits "examples" key.
		noneResp, err := CommandHelpResponse(ctx, systemCommandHelpArgs(t, undeclaredCmd), leafName)
		require.NoError(t, err)
		noneData, ok := noneResp.Data.(plugin.Map)
		require.True(t, ok)
		_, hasExamples := noneData[fieldExamples]
		assert.False(t, hasExamples, "undeclared command must omit examples key")

		// Stopping / rolling back withdraws examples via releasePluginRegistrations.
		require.NotNil(t, spawner.pm)
		proc := spawner.pm.GetProcess(pluginName)
		require.NotNil(t, proc)
		require.NoError(t, s.rollbackStartupProcess(proc))

		assert.Nil(t, command.ExamplesForCommand(visibleCmd))
		assert.Nil(t, command.ExamplesForCommand(hiddenCmd))
		afterStop := BuildCommandHelp(CommandHelpText{Name: visibleCmd, Source: pluginName})
		afterStopData, ok := afterStop.Data.(plugin.Map)
		require.True(t, ok)
		_, stillHasExamples := afterStopData[fieldExamples]
		assert.False(t, stillHasExamples, "examples must disappear after releasePluginRegistrations")

		// Restart re-registers cleanly without conflict.
		require.NoError(t, s.runPluginPhase(configs), "plugin must restart cleanly after example withdrawal")
		assert.Equal(t, wantVisible, command.ExamplesForCommand(visibleCmd))
		assert.Equal(t, wantHidden, command.ExamplesForCommand(hiddenCmd))

		// Stage 1 failure after registerPluginExamples unwinds written examples.
		rbProc := process.NewProcess(plugin.PluginConfig{Name: rollbackPlugin, Internal: true})
		rbSink := &engineStartupSink{s: s, proc: rbProc}
		rbErr := rbSink.onRegistration(&rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion,
			Commands: []rpc.CommandDecl{{
				Name:     rollbackCmd,
				Examples: []rpc.CommandExampleDecl{{Command: rollbackCmd, Summary: "Should unwind."}},
			}},
			Families: []rpc.FamilyDecl{
				{Name: "not-ipv4/examples", Mode: "both", AFI: uint16(family.AFIIPv4), SAFI: 206},
			},
		})
		require.Error(t, rbErr)
		assert.Contains(t, rbErr.Error(), "family")
		assert.Nil(t, command.ExamplesForCommand(rollbackCmd), "failed Stage 1 must unwind command examples")

		// Conflicting Stage 1 example declaration returns error without panicking.
		existing := command.CommandExample{Command: conflictCmd, Summary: "Existing in-tree example."}
		command.RegisterExamples([]string{conflictCmd}, existing)
		cfProc := process.NewProcess(plugin.PluginConfig{Name: conflictPlugin, Internal: true})
		cfSink := &engineStartupSink{s: s, proc: cfProc}
		var cfErr error
		require.NotPanics(t, func() {
			cfErr = cfSink.onRegistration(&rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				Commands: []rpc.CommandDecl{{
					Name:     conflictCmd,
					Examples: []rpc.CommandExampleDecl{{Command: conflictCmd + " | json", Summary: "Conflicting."}},
				}},
			})
		})
		require.Error(t, cfErr)
		assert.Contains(t, cfErr.Error(), conflictPlugin)
		assert.Contains(t, cfErr.Error(), conflictCmd)
		assert.Equal(t, []command.CommandExample{existing}, command.ExamplesForCommand(conflictCmd))
		assert.Empty(t, s.registry.LookupCommand(conflictCmd), "refused plugin must not leave registry rows behind")
	})
}
