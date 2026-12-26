// Design: docs/architecture/api/commands.md -- the message leaf of send bgp update takes the rest of the line.
// Related: update_text.go -- handleUpdate reads the encoding and message leaves.
package update

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// updatePath is the command path the model declares the update leaves under.
const updatePath = "send bgp update"

// updateSelector is the peer selector a route binds before it validates the
// leaves after update, as the dispatcher does from `send bgp <sel>`.
var updateSelector = map[string]string{"selector": "*"}

// updateArgs judges tokens against the leaves the model declares for send bgp
// update, as every route does before it calls the handler, and fails the test
// when the model refuses them.
func updateArgs(t *testing.T, tokens ...string) command.ValidatedArgs {
	t.Helper()
	validated, err := command.ValidateModelArgs(updatePath, tokens, updateSelector)
	require.NoError(t, err, "tokens %q", tokens)
	return validated
}

// TestUpdateMessageTakesRestOfLine pins what the model binds for send bgp update.
//
// VALIDATES: the message leaf carries ze:rest-of-line, so every word after the
// encoding is the message, typed bare or after its keyword, and a word naming
// another leaf of the command (encoding, message) stays a word of the message.
// PREVENTS: the update text left as words after the declared grammar, which
// the dispatcher's leftover-word refusal would refuse, or a word of the update
// read as a keyword of the command.
func TestUpdateMessageTakesRestOfLine(t *testing.T) {
	cases := []struct {
		name     string
		tokens   []string
		encoding string
		message  string
	}{
		{"bare", []string{"text", "nhop", "10.0.0.1", "nlri", "ipv4/unicast", "add", "10.0.0.0/24"},
			"text", "nhop 10.0.0.1 nlri ipv4/unicast add 10.0.0.0/24"},
		{"keyword form", []string{"encoding", "hex", "message", "attr", "set", "40010100"},
			"hex", "attr set 40010100"},
		{"words naming leaves", []string{"cursor", "encoding", "message", "done"},
			"cursor", "encoding message done"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			validated := updateArgs(t, tc.tokens...)
			encoding, found := validated.Value(updateLeafEncoding)
			require.True(t, found, "encoding not bound")
			assert.Equal(t, tc.encoding, encoding)
			message, typed := validated.Keyed(updateLeafMessage)
			require.True(t, typed, "message not bound")
			assert.Equal(t, tc.message, message)
		})
	}
}

// TestUpdateMessageLongerThanArgumentCap proves the declared length lifts the
// 1024-byte cap an undeclared string leaf keeps.
//
// VALIDATES: an update whose words join to more than 1024 bytes is accepted by
// the model and reaches the reactor whole.
// PREVENTS: a batch of routes a plugin sends as one update refused as "argument
// too long" once its words are one value.
func TestUpdateMessageLongerThanArgumentCap(t *testing.T) {
	tokens := []string{"text", "nhop", "10.0.0.1", "nlri", "add"}
	const prefixes = 200
	for i := range prefixes {
		tokens = append(tokens, "10.0."+strconv.Itoa(i)+".0/24")
	}
	validated := updateArgs(t, tokens...)
	message, typed := validated.Keyed(updateLeafMessage)
	require.True(t, typed)
	require.Greater(t, len(message), 1024, "the message must pass the undeclared cap to prove anything")

	reactor := &mockReactorBatch{}
	ctx := &plugindispatch.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "*",
	}
	resp, err := handleUpdate(ctx, validated)
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)
	announced := 0
	for _, batch := range reactor.announceCalls {
		announced += len(batch.NLRIs)
	}
	assert.Equal(t, prefixes, announced)
}

// TestHandleUpdate_UnknownEncoding verifies the handler's own refusal of an
// encoding it has no reader for.
//
// VALIDATES: an encoding word no reader serves fails with a clear error. The
// model refuses such a word before any handler runs, so the value is judged
// against a free string leaf here, which reaches the second check of the pair.
// PREVENTS: Silent failure or panic.
func TestHandleUpdate_UnknownEncoding(t *testing.T) {
	reactor := &mockReactorBatch{}
	ctx := &plugindispatch.CommandContext{
		Server: mustNewServer(&pluginserver.ServerConfig{}, reactor),
		Peer:   "*",
	}
	defs := []command.ArgDef{
		commandtest.Must(command.NewStringArg(updateLeafEncoding, nil, nil, command.ArgOptions{Mandatory: true})),
		commandtest.Must(command.NewStringArg(updateLeafMessage, []command.UintRange{{Min: 1, Max: 16777216}}, nil,
			command.ArgOptions{Rest: true})),
	}
	validated, err := command.ValidateArgs([]string{"unknown", "some", "args"}, defs, nil)
	require.NoError(t, err)

	_, err = handleUpdate(ctx, validated)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown encoding")
}
