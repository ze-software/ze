// Design: docs/architecture/api/commands.md — every route validates
// Related: server.go — wrapHandler, the RPC wrapper route R4

package server

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// wordFlagPath is a command no model declares, given one retired spelling by
// the test, so the tail judgment refuses every word typed after it: `all` by
// its retired spelling, any other word as a leftover.
const (
	wordFlagPath       = "show route test retired"
	wordFlagRetiredWhy = "all is the recursive view now"
	wordFlagUndeclared = "--bogus-flag"
)

// TestWrapHandlerRefusesWordBesideUndeclaredFlag proves the RPC wrapper route
// (R4) refuses a word typed beside a flag the command does not declare before
// the handler runs.
//
// VALIDATES: the tail judgment keeps such a line as typed (command.judgeTail,
// which leaves the flag to the route), and R4 then refuses the flag by name,
// as the dispatcher does (firstFlagToken, flagRefusal), with the code
// `invalid-params`: an operator's mistake, never an unknown command or a
// missing plugin. The same words without the flag are refused by the tail
// judgment, and the bare command reaches the handler, so the refusal is the
// flag's and the route runs a handler it does not refuse.
// PREVENTS: a retired spelling or a leftover word reaching the handler unread
// on R4 and answered as the bare command. It replaces the handler-level test
// of `show host` (TestShowHostHandlerRefusesWordBesideFlag) that held this
// refusal in one handler before the handlers stopped reading words.
func TestWrapHandlerRefusesWordBesideUndeclaredFlag(t *testing.T) {
	command.RegisterRetiredSpellings([]string{wordFlagPath},
		command.RetiredSpelling{Pattern: "all", Why: wordFlagRetiredWhy, Replacement: wordFlagPath + " | recursive"})

	s := &Server{dispatcher: NewDispatcher()}
	ran := false
	rpcHandler := s.wrapHandler(func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		ran = true
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, wordFlagPath, true)
	call := func(args []string) error {
		t.Helper()
		encoded, err := json.Marshal(rpcParams{Args: args})
		require.NoError(t, err)
		_, err = rpcHandler("m", encoded)
		return err
	}

	require.NoError(t, call(nil), "the bare command was refused")
	require.True(t, ran, "the bare command did not reach the handler")

	for _, args := range [][]string{{"all"}, {"not-a-section"}} {
		ran = false
		err := call(args)
		require.Error(t, err, "%q was accepted", args)
		require.False(t, ran, "%q reached the handler", args)
		require.NotContains(t, err.Error(), "unexpected flag", "%q holds no flag", args)
	}

	for _, args := range [][]string{
		{"all", wordFlagUndeclared},
		{wordFlagUndeclared, "all"},
		{"not-a-section", wordFlagUndeclared},
	} {
		ran = false
		err := call(args)
		require.Error(t, err, "%q was accepted", args)
		require.False(t, ran, "%q reached the handler", args)
		coded, isCoded := errors.AsType[*rpc.CodedError](err)
		require.True(t, isCoded, "refusal of %q is not a coded error: %v", args, err)
		require.Equal(t, "invalid-params", coded.Code, "refusal of %q", args)
		require.Contains(t, err.Error(), `unexpected flag "`+wordFlagUndeclared+`"`, "refusal of %q", args)
	}
}
