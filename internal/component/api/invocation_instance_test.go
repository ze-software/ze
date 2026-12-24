// Design: docs/architecture/api/commands.md -- the instance form of a command
// Related: invocation.go -- APIEngine.prepareCommand, which reads the metadata of the bare command

package api

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
)

// VALIDATES: spec-vrf-4a AC-13: a line of the instance form has the read-only
// class of its bare command, its parameters are placed as for the bare command,
// and the line that runs names the instance.
// PREVENTS: a caller limited to reads running a command marked as no read by
// typing it for an instance, because the line matches the read-only
// `show network instance`.
//
// MUTATION: scan `input` in place of `bare` in prepareCommand (the refused
// lines run), or drop its InstanceLine call (the lines that run lose the
// instance).
func TestExecuteInstanceLineHasTheClassOfItsBareCommand(t *testing.T) {
	commands := func() ([]CommandMeta, error) {
		return []CommandMeta{
			{Name: "show network instance", ReadOnly: true},
			{Name: "show key", ReadOnly: false},
			{Name: "show rib", ReadOnly: true, Params: []ParamMeta{{Name: "family", Type: "string"}}},
		}, nil
	}
	var ran []string
	executor := func(_ context.Context, _ CallerIdentity, line string) (*plugin.Response, error) {
		ran = append(ran, line)
		return plugin.NewResponse(StatusDone, plugin.RawJSON(`{}`)), nil
	}
	engine := NewAPIEngine(executor, commands, allowAllAuth(), nil)
	run := func(readOnly bool, line string, params map[string]string) error {
		_, err := engine.Execute(t.Context(), &ExecuteRequest{
			Caller:  CallerIdentity{Username: "reader", ReadOnly: readOnly},
			Command: line,
			Params:  params,
		})
		return err
	}

	for _, line := range []string{
		"show key",
		"show network instance red key",
		"show Network INSTANCE red key",
	} {
		require.ErrorIs(t, run(true, line, nil), ErrUnauthorized, line)
	}
	assert.Empty(t, ran, "a refused line reached the executor")

	require.NoError(t, run(true, "show network instance red", nil))
	require.NoError(t, run(true, "show network instance red rib | count", nil))
	require.NoError(t, run(true, "show network instance red rib | count", map[string]string{"family": "ipv4/unicast"}))
	require.NoError(t, run(false, "show network instance red key", nil))
	assert.Equal(t, []string{
		"show network instance red",
		"show network instance red rib | count",
		"show network instance red rib family ipv4/unicast | count",
		"show network instance red key",
	}, ran)
}

// VALIDATES: the pipe list of a request follows a line of the instance form once,
// after the chain the caller typed in the line.
// PREVENTS: a chain run twice, or lost, when the command names an instance.
//
// MUTATION: read the words of `bare` with ScanInvocation in command.InstanceLine:
// the chain is written twice.
func TestExecuteInstanceLineKeepsThePipeListOnce(t *testing.T) {
	commands := func() ([]CommandMeta, error) {
		return []CommandMeta{{Name: "show rib", ReadOnly: true}}, nil
	}
	var ran []string
	executor := func(_ context.Context, _ CallerIdentity, line string) (*plugin.Response, error) {
		ran = append(ran, line)
		return plugin.NewResponse(StatusDone, plugin.RawJSON(`{}`)), nil
	}
	engine := NewAPIEngine(executor, commands, allowAllAuth(), nil)
	for _, line := range []string{"show network instance red rib", `show network instance red rib | match "a|b"`} {
		_, err := engine.Execute(t.Context(), &ExecuteRequest{
			Caller:  CallerIdentity{Username: "reader", ReadOnly: true},
			Command: line,
			Pipe:    []command.PipeListElement{{Name: "count"}},
		})
		require.NoError(t, err, line)
	}
	assert.Equal(t, []string{
		"show network instance red rib | count",
		`show network instance red rib | match "a|b" | count`,
	}, ran)
}
