package server

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// refusedDeclaration is one Stage 1 declaration the decoder refuses, the
// parts of the operator error it must answer, and the parts it must not.
type refusedDeclaration struct {
	name   string
	params string
	want   []string
	absent []string
}

// refusedDeclarations are the declarations both decoder entries refuse. Each
// declares protocol version 1, so the refusal is the decoder's and never the
// version check's.
var refusedDeclarations = []refusedDeclaration{
	{
		name:   "a former top-level key",
		params: `{"protocol-version":1,"schema":{"module":"acme-conf","namespace":"urn:acme","yang-text":"module acme-conf {}"}}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "schema"`,
			rpc.DeclarationSection,
		},
	},
	{
		name:   "an unknown top-level key",
		params: `{"protocol-version":1,"shade":"blue"}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
	},
	{
		// Ze cannot start one copy of a plugin for each network instance yet.
		// A plugin that asks for it is refused, and never runs as if it had
		// not asked. MUTATION: a field of rpc.DeclareRegistrationInput with
		// this key turns the case red. The commit that adds the field replaces
		// the case.
		name:   "one copy for each network instance",
		params: `{"protocol-version":1,"per-instance":true}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "per-instance"`,
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
	},
	{
		name:   "an unknown key inside a module entry",
		params: `{"protocol-version":1,"schemas":[{"module":"acme-conf","namespace":"urn:acme","yang-text":"module acme-conf {}","revision":"2026-01-01"}]}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			rpc.DeclarationSection,
		},
	},
	{
		name:   "former command key help",
		params: `{"protocol-version":1,"commands":[{"name":"show x","help":""}]}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "help"`,
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
		absent: []string{"retired key", "-cmd module"},
	},
	{
		name:   "former command key short-help",
		params: `{"protocol-version":1,"commands":[{"name":"show x","short-help":"Old summary"}]}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "short-help"`,
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
		absent: []string{"retired key", "-cmd module"},
	},
	{
		name:   "former command key description",
		params: `{"protocol-version":1,"commands":[{"name":"show x","description":"Old explanation"}]}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "description"`,
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
		absent: []string{"retired key", "-cmd module"},
	},
	{
		name:   "former command key hidden",
		params: `{"protocol-version":1,"commands":[{"name":"show x","hidden":false}]}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "hidden"`,
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
		absent: []string{"retired key", "-cmd module"},
	},
	{
		name:   "former command key args",
		params: `{"protocol-version":1,"commands":[{"name":"show x","args":["target"]}]}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "args"`,
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
		absent: []string{"retired key", "-cmd module"},
	},
	{
		// AC-119: the member that declared a command's former spellings is
		// deleted, so the strict decode refuses it as any unknown key.
		name:   "former command key retired-spellings",
		params: `{"protocol-version":1,"commands":[{"name":"show x","retired-spellings":[{"pattern":"old","why":"gone","fix":"show x"}]}]}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "retired-spellings"`,
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
		absent: []string{"retired key", "-cmd module"},
	},
	{
		// AC-119: the deprecated-command-alias member is deleted whole.
		name:   "former command key deprecated-names",
		params: `{"protocol-version":1,"commands":[{"name":"show x","deprecated-names":["show old-x"]}]}`,
		want: []string{
			"sent a Stage 1 declaration that carries a key ze does not know",
			`unknown field "deprecated-names"`,
			"fix: remove the key, or spell it as docs/plugin-development/protocol.md lists the keys",
			rpc.DeclarationSection,
		},
		absent: []string{"retired key", "-cmd module", "show old-x"},
	},
}

// TestStage1HandshakeRefusesUndecodableDeclaration proves the startup
// handshake refuses a declaration that carries a key ze does not know, a
// former key ("schema") among them: the handshake fails with the operator
// error naming the plugin and the fix, the plugin reads that same text as its
// Stage 1 answer, and no stage hook runs, so the sink publishes no module.
//
// Method: a real PluginConn over a pipe, the plugin end sending the raw JSON
// a plugin in another language would write.
func TestStage1HandshakeRefusesUndecodableDeclaration(t *testing.T) {
	t.Parallel()

	for _, tc := range refusedDeclarations {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			engineConn, pluginMux := newDriverPipe(t)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			callErr := make(chan error, 1)
			go func() {
				_, err := pluginMux.CallRPC(ctx, rpc.MethodDeclareRegistration, json.RawMessage(tc.params))
				callErr <- err
			}()

			sink := &recordingSink{pc: engineConn}
			err := runStartupHandshake(ctx, sink)
			require.Error(t, err)
			_, refused := errors.AsType[*opererr.Error](err)
			assert.True(t, refused, "the refusal is an operator error, got %T: %v", err, err)
			assert.Contains(t, err.Error(), `plugin "widget"`)
			for _, want := range tc.want {
				assert.Contains(t, err.Error(), want)
			}
			for _, absent := range tc.absent {
				assert.NotContains(t, err.Error(), absent, "the refusal names no replacement")
			}
			assert.NotContains(t, err.Error(), "declared no protocol version", "the decoder refuses it, not the version check")

			select {
			case answerErr := <-callErr:
				require.Error(t, answerErr, "the plugin's Stage 1 call is answered with the refusal")
				for _, want := range tc.want {
					assert.Contains(t, answerErr.Error(), want, "the plugin reads the operator's text")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("the plugin did not receive the refusal")
			}
			assert.Equal(t, []string{"Conn"}, sink.order, "the refusal is the only answer: OnRegistration never runs, so no module is published")
		})
	}
}

// TestEarlyStage1RefusesUndecodableDeclaration proves the early read at
// `ze start` gives the same refusal as the handshake: the plugin's outcome is
// the decoder's operator error, no module is answered, and the plugin stays
// held, so its tier refuses the request it kept on the wire.
//
// Method: HoldDeclaredPlugins over a real PluginConn, the plugin end sending
// the raw JSON.
func TestEarlyStage1RefusesUndecodableDeclaration(t *testing.T) {
	for _, tc := range refusedDeclarations {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			cfg := plugin.PluginConfig{Name: "acme", Run: "acme-plugin", StageTimeout: 2 * time.Second}
			manager := process.NewProcessManager(nil)
			proc, pluginSide := heldPlugin(t, manager, cfg)
			spawner := &fakeDeclaredSpawner{manager: manager}
			go func() {
				pluginConn := rpc.NewConn(pluginSide, pluginSide)
				//nolint:errcheck // the test ends the call by canceling ctx
				pluginConn.CallRPC(ctx, rpc.MethodDeclareRegistration, json.RawMessage(tc.params))
			}()

			declarations := HoldDeclaredPlugins(ctx, spawner, []plugin.PluginConfig{cfg}, nil)

			require.Len(t, declarations, 1)
			require.Error(t, declarations[0].Err)
			_, refused := errors.AsType[*opererr.Error](declarations[0].Err)
			assert.True(t, refused, "the outcome is the decoder's operator error, got %T", declarations[0].Err)
			assert.Contains(t, declarations[0].Err.Error(), `plugin "acme"`)
			for _, want := range tc.want {
				assert.Contains(t, declarations[0].Err.Error(), want)
			}
			for _, absent := range tc.absent {
				assert.NotContains(t, declarations[0].Err.Error(), absent, "the refusal names no replacement")
			}
			assert.NotContains(t, declarations[0].Err.Error(), "sent no declaration", "the declaration was read; its key was refused")
			assert.Empty(t, declarations[0].Schemas, "a refused declaration publishes no module")
			assert.Empty(t, spawner.failed, "the plugin stays held: its tier refuses the request on the wire")

			request, err := proc.Conn().ReadRequest(ctx)
			require.NoError(t, err)
			assert.Equal(t, rpc.MethodDeclareRegistration, request.Method, "the tier reads the request the early step kept")
		})
	}
}
